package llm

import (
	"errors"
	"fmt"
	"os"
)

var ErrInvalidProvider = errors.New("llm: unknown provider")

func NewClient(provider, apiKey, model, baseURL string) (Client, error) {
	switch provider {
	case "openai", "openai-compatible":
		return NewOpenAIClient(apiKey, model, baseURL)
	case "anthropic":
		return NewAnthropicClient(apiKey, model)
	case "gemini":
		return NewGeminiClient(apiKey, model)
	case "azure":
		return NewAzureClient(apiKey, model, baseURL)
	case "openrouter":
		if baseURL == "" {
			baseURL = "https://openrouter.ai/api/v1"
		}
		return NewOpenAIClient(apiKey, model, baseURL)
	default:
		return nil, fmt.Errorf("%w: %q (supported: openai, anthropic, gemini, azure, openrouter)", ErrInvalidProvider, provider)
	}
}

func NewClientFromEnv() (Client, error) {
	provider := os.Getenv("TEXT2SQL_PROVIDER")
	model := os.Getenv("TEXT2SQL_MODEL")
	baseURL := os.Getenv("OPENAI_BASE_URL")

	var apiKey string

	switch provider {
	case "openai", "openrouter", "openai-compatible":
		apiKey = os.Getenv("OPENAI_API_KEY")
		if model == "" {
			// OpenAI flagship as of June 2026.
			model = "gpt-5.5"
		}
	case "anthropic":
		apiKey = os.Getenv("ANTHROPIC_API_KEY")
		if model == "" {
			// Anthropic balanced model as of June 2026.
			model = "claude-sonnet-4-6"
		}
	case "gemini":
		apiKey = os.Getenv("GOOGLE_API_KEY")
		if model == "" {
			// Google flash model as of June 2026.
			model = "gemini-3.5-flash"
		}
	case "azure":
		apiKey = os.Getenv("AZURE_OPENAI_API_KEY")
		baseURL = os.Getenv("AZURE_OPENAI_ENDPOINT")
	case "":
		if apiKey = os.Getenv("OPENAI_API_KEY"); apiKey != "" {
			provider = "openai"
			model = os.Getenv("TEXT2SQL_MODEL")
			if model == "" {
				model = "gpt-5.5"
			}
		} else if apiKey = os.Getenv("ANTHROPIC_API_KEY"); apiKey != "" {
			provider = "anthropic"
			model = os.Getenv("TEXT2SQL_MODEL")
			if model == "" {
				model = "claude-sonnet-4-6"
			}
		} else if apiKey = os.Getenv("GOOGLE_API_KEY"); apiKey != "" {
			provider = "gemini"
			model = os.Getenv("TEXT2SQL_MODEL")
			if model == "" {
				model = "gemini-3.5-flash"
			}
		} else {
			return nil, fmt.Errorf("llm: no API key found (set TEXT2SQL_PROVIDER + OPENAI_API_KEY/ANTHROPIC_API_KEY/GOOGLE_API_KEY)")
		}
	default:
		return nil, fmt.Errorf("llm: no API key found for provider %q", provider)
	}

	return NewClient(provider, apiKey, model, baseURL)
}
