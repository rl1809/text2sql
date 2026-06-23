#!/usr/bin/env python3
"""Batch-translate fewshot_examples.json from English to Vietnamese.

Translates only `question` and `evidence` fields. SQL, db_id, and all
schema-related fields are left untouched (they are structural content,
not natural language).

Input:  fewshot_data/fewshot_examples.json
Output: fewshot_data/fewshot_examples.vi.json

Usage:
    python3 scripts/translate_fewshot_to_vi.py
"""

import json
import sys
import time
from pathlib import Path

import torch
from transformers import AutoTokenizer, AutoModelForSeq2SeqLM

MODEL_DIR = Path("models/vinai-translate-en2vi-v2")
INPUT_PATH = Path("fewshot_data/fewshot_examples.json")
OUTPUT_PATH = Path("fewshot_data/fewshot_examples.vi.json")

BATCH_SIZE = 8  # conservative for 8GB VRAM with num_beams=5
MAX_NEW_TOKENS = 512
NUM_BEAMS = 5
USE_CACHE = True

FIELDS_TO_TRANSLATE = ("question", "evidence")


def load_json(path: Path):
    with path.open("r", encoding="utf-8") as f:
        return json.load(f)


def save_json(path: Path, data) -> None:
    with path.open("w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)


def collect_pairs(rows):
    """Return list of (row_index, field_name, text) tuples that need translation.

    Skips rows whose question is already Vietnamese (heuristic: contains
    Vietnamese diacritics) so we don't double-translate the 13 existing VI rows.
    """
    pairs = []
    for i, row in enumerate(rows):
        q = row.get("question", "")
        if not q:
            continue
        has_vi = any("\u00e0" <= c <= "\u1eef" or "\u1ea0" <= c <= "\u1ef9" for c in q)
        if has_vi:
            continue
        for field in FIELDS_TO_TRANSLATE:
            txt = row.get(field, "")
            if txt:
                pairs.append((i, field, txt))
    return pairs


def batched(items, n):
    for i in range(0, len(items), n):
        yield items[i : i + n]


def main() -> int:
    if not MODEL_DIR.exists():
        print(f"ERROR: model not found at {MODEL_DIR}", file=sys.stderr)
        return 1
    if not INPUT_PATH.exists():
        print(f"ERROR: input not found at {INPUT_PATH}", file=sys.stderr)
        return 1

    device = "cuda" if torch.cuda.is_available() else "cpu"
    print(f"Loading {MODEL_DIR} on {device}...")
    tok = AutoTokenizer.from_pretrained(MODEL_DIR, src_lang="en_XX")
    model = AutoModelForSeq2SeqLM.from_pretrained(MODEL_DIR).to(device)
    model.eval()

    print(f"Loading examples from {INPUT_PATH}...")
    rows = load_json(INPUT_PATH)
    print(f"  total rows: {len(rows)}")

    pairs = collect_pairs(rows)
    n_question = sum(1 for p in pairs if p[1] == "question")
    n_evidence = sum(1 for p in pairs if p[1] == "evidence")
    print(f"  to translate: {n_question} questions + {n_evidence} evidence fields")

    if not pairs:
        print("Nothing to translate.")
        save_json(OUTPUT_PATH, rows)
        return 0

    # Build translation map: row_index -> {field: translated_text}
    translated: dict[int, dict[str, str]] = {}
    start = time.time()
    total = len(pairs)
    done = 0

    with torch.inference_mode():
        for batch in batched(pairs, BATCH_SIZE):
            texts = [p[2] for p in batch]
            enc = tok(
                texts,
                return_tensors="pt",
                padding=True,
                truncation=True,
                max_length=1024,
            ).to(device)
            out = model.generate(
                **enc,
                decoder_start_token_id=tok.lang_code_to_id["vi_VN"],
                max_new_tokens=MAX_NEW_TOKENS,
                num_beams=NUM_BEAMS,
                early_stopping=True,
                use_cache=USE_CACHE,
            )
            for idx, (row_i, field, _src) in enumerate(batch):
                translated.setdefault(row_i, {})[field] = tok.decode(
                    out[idx], skip_special_tokens=True
                )
            done += len(batch)
            elapsed = time.time() - start
            rate = done / elapsed if elapsed > 0 else 0
            eta = (total - done) / rate if rate > 0 else 0
            print(
                f"\r  translated {done}/{total} ({done * 100 // total}%) "
                f"— {rate:.1f} fields/s — ETA {eta:.0f}s — VRAM {torch.cuda.memory_allocated() / 1e9:.2f} GB",
                end="",
                flush=True,
            )

    print()

    # Apply translations, leave everything else untouched
    for row_i, fields in translated.items():
        for field, vi_text in fields.items():
            rows[row_i][field] = vi_text

    print(f"Saving to {OUTPUT_PATH}...")
    save_json(OUTPUT_PATH, rows)
    elapsed = time.time() - start
    print(f"Done. {len(translated)} rows updated in {elapsed:.1f}s.")


if __name__ == "__main__":
    sys.exit(main())
