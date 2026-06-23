// Package testschema provides a shared test schema used by the library examples.
package testschema

import (
	"database/sql"
	"fmt"
)

// InitSchema creates Vietnamese (no-diacritics) test tables and inserts sample data
// into db. It is idempotent — safe to call on every run.
func InitSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS nguoi_dung (
		id INTEGER PRIMARY KEY,
		ten TEXT NOT NULL,
		email TEXT,
		quoc_gia TEXT,
		ngay_tao TEXT
	);

	CREATE TABLE IF NOT EXISTS don_hang (
		id INTEGER PRIMARY KEY,
		nguoi_dung_id INTEGER,
		san_pham TEXT,
		so_tien REAL,
		trang_thai TEXT,
		FOREIGN KEY (nguoi_dung_id) REFERENCES nguoi_dung(id)
	);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("tao schema: %w", err)
	}

	if _, err := db.Exec("DELETE FROM don_hang"); err != nil {
		return fmt.Errorf("xoa don_hang: %w", err)
	}
	if _, err := db.Exec("DELETE FROM nguoi_dung"); err != nil {
		return fmt.Errorf("xoa nguoi_dung: %w", err)
	}

	users := [][4]any{
		{1, "Nguyen Van A", "a@example.com", "Viet Nam"},
		{2, "Tran Thi B", "b@example.com", "My"},
		{3, "Le Van C", "c@example.com", "Viet Nam"},
		{4, "Pham Thi D", "d@example.com", "Anh"},
		{5, "Hoang Van E", "e@example.com", "Viet Nam"},
	}
	for _, u := range users {
		if _, err := db.Exec("INSERT INTO nguoi_dung VALUES (?, ?, ?, ?, '2024-01-01')", u[0], u[1], u[2], u[3]); err != nil {
			return fmt.Errorf("chen nguoi_dung: %w", err)
		}
	}

	orders := [][5]any{
		{1, 1, "Laptop", 1200000.0, "hoan_thanh"},
		{2, 2, "Chuot", 25000.0, "hoan_thanh"},
		{3, 3, "Ban phim", 75000.0, "cho_xu_ly"},
		{4, 1, "Man hinh", 300000.0, "hoan_thanh"},
		{5, 4, "Tai nghe", 150000.0, "huy"},
		{6, 5, "Webcam", 80000.0, "hoan_thanh"},
		{7, 2, "Cap USB", 10000.0, "hoan_thanh"},
		{8, 3, "Ke laptop", 45000.0, "cho_xu_ly"},
	}
	for _, o := range orders {
		if _, err := db.Exec("INSERT INTO don_hang VALUES (?, ?, ?, ?, ?)", o[0], o[1], o[2], o[3], o[4]); err != nil {
			return fmt.Errorf("chen don_hang: %w", err)
		}
	}

	return nil
}
