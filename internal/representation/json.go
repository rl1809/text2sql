package representation

import (
	"encoding/json"
	"strings"

	"github.com/rl1809/text2sql/internal/schema"
)

// jsonRepresenter produces a raw JSON representation of the schema.
type jsonRepresenter struct{}

func (r *jsonRepresenter) Format() Format { return JSONFormat }

func (r *jsonRepresenter) Represent(s schema.Schema) string {
	type colInfo struct {
		Type    string `json:"type"`
		IsPK    bool   `json:"is_primary_key,omitempty"`
		IsFK    bool   `json:"is_foreign_key,omitempty"`
	}
	type tableInfo struct {
		Columns    map[string]string         `json:"columns"`
		Keys       map[string][]string      `json:"keys,omitempty"`
		ForeignKeys map[string]fkTarget     `json:"foreign_keys,omitempty"`
	}
	type schemaRep struct {
		DBName string                `json:"db_name"`
		Tables map[string]tableInfo `json:"tables"`
	}

	rep := schemaRep{
		DBName: s.DBName,
		Tables: make(map[string]tableInfo),
	}
	for _, tbl := range s.Tables {
		ti := tableInfo{Columns: make(map[string]string)}
		for _, col := range tbl.Columns {
			ti.Columns[col.Name] = strings.ToUpper(col.Type)
		}
		for _, col := range tbl.Columns {
			if col.IsPrimaryKey {
				if ti.Keys == nil {
					ti.Keys = make(map[string][]string)
				}
				ti.Keys["primary_key"] = append(ti.Keys["primary_key"], col.Name)
			}
			if col.IsForeignKey {
				if ti.ForeignKeys == nil {
					ti.ForeignKeys = make(map[string]fkTarget)
				}
				for _, fk := range tbl.ForeignKeys {
					if fk.Column == col.Name {
						ti.ForeignKeys[col.Name] = fkTarget{
							ReferencedTable:  fk.ReferencedTable,
							ReferencedColumn: fk.ReferencedColumn,
						}
					}
				}
			}
		}
		rep.Tables[tbl.Name] = ti
	}

	data, _ := json.MarshalIndent(rep, "", "  ")
	return string(data)
}

type fkTarget struct {
	ReferencedTable  string `json:"referenced_table"`
	ReferencedColumn string `json:"referenced_column"`
}
