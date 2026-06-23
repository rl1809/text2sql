package representation

import (
	"testing"

	"github.com/rl1809/text2sql/internal/schema"
	"github.com/stretchr/testify/assert"
)

func testSchema() schema.Schema {
	return schema.Schema{
		DBName: "test_db",
		Tables: []schema.Table{
			{
				Name: "users",
				Columns: []schema.Column{
					{Name: "id", Type: "INTEGER", IsPrimaryKey: true, SampleValues: []string{"1", "2", "3"}},
					{Name: "name", Type: "TEXT", SampleValues: []string{"Alice", "Bob"}},
					{Name: "email", Type: "TEXT"},
				},
				ForeignKeys: nil,
			},
			{
				Name: "orders",
				Columns: []schema.Column{
					{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "user_id", Type: "INTEGER", IsForeignKey: true},
					{Name: "total", Type: "REAL"},
				},
				ForeignKeys: []schema.ForeignKey{
					{Column: "user_id", ReferencedTable: "users", ReferencedColumn: "id"},
				},
			},
		},
	}
}

func TestDDL(t *testing.T) {
	s := testSchema()
	repr := New(DDL)
	assert.Equal(t, DDL, repr.Format())

	out := repr.Represent(s)
	assert.Contains(t, out, "CREATE TABLE")
	assert.Contains(t, out, "users")
	assert.Contains(t, out, "orders")
	assert.Contains(t, out, "user_id")
	assert.Contains(t, out, "REFERENCES")
}

func TestMSchema(t *testing.T) {
	s := testSchema()
	repr := New(MSchema)
	assert.Equal(t, MSchema, repr.Format())

	out := repr.Represent(s)
	assert.Contains(t, out, "【DB_ID】 test_db")
	assert.Contains(t, out, "【Schema】")
	assert.Contains(t, out, "# Table: users")
	assert.Contains(t, out, "id:INTEGER")
	assert.Contains(t, out, "Primary Key")
	assert.Contains(t, out, "Examples:")
	assert.Contains(t, out, "【Foreign keys】")
	assert.Contains(t, out, "orders.user_id=users.id")
}

func TestMACSchema(t *testing.T) {
	s := testSchema()
	repr := New(MACSchema)
	assert.Equal(t, MACSchema, repr.Format())

	out := repr.Represent(s)
	assert.Contains(t, out, "# Table: users")
	assert.Contains(t, out, "id")
	assert.Contains(t, out, "email")
	assert.NotContains(t, out, "Primary Key") // MAC-Schema doesn't include PK markers
}

func TestBasic(t *testing.T) {
	s := testSchema()
	repr := New(Basic)
	assert.Equal(t, Basic, repr.Format())

	out := repr.Represent(s)
	assert.Contains(t, out, "table 'users'")
	assert.Contains(t, out, "table 'orders'")
	assert.Contains(t, out, "Relations:")
	assert.Contains(t, out, "orders.user_id -> users.id")
}

func TestJSONFormat(t *testing.T) {
	s := testSchema()
	repr := New(JSONFormat)
	assert.Equal(t, JSONFormat, repr.Format())

	out := repr.Represent(s)
	assert.Contains(t, out, `"db_name":`)
	assert.Contains(t, out, `"tables":`)
	assert.Contains(t, out, `"users"`)
	assert.Contains(t, out, `"columns"`)
	assert.Contains(t, out, `"INTEGER"`)
}

func TestSQLAlchemy(t *testing.T) {
	s := testSchema()
	repr := New(SQLAlchemy)
	assert.Equal(t, SQLAlchemy, repr.Format())

	out := repr.Represent(s)
	assert.Contains(t, out, "from sqlalchemy import")
	assert.Contains(t, out, "metadata = MetaData()")
	assert.Contains(t, out, "t_users = Table(")
	assert.Contains(t, out, "'users', metadata")
	assert.Contains(t, out, "Column('id', Integer, primary_key=True")
	assert.Contains(t, out, "Column('email', Text, nullable=True")
	assert.Contains(t, out, "ForeignKey('users.id')")
	assert.Contains(t, out, "t_orders = Table(")
}

func TestFormatFromString(t *testing.T) {
	tests := []struct {
		input    string
		want     Format
		wantOK   bool
	}{
		{"ddl", DDL, true},
		{"DDL", DDL, true},
		{"mschema", MSchema, true},
		{"M-Schema", MSchema, true},
		{"macschema", MACSchema, true},
		{"MAC-Schema", MACSchema, true},
		{"basic", Basic, true},
		{"Basic", Basic, true},
		{"json", JSONFormat, true},
		{"invalid", DDL, false},
	}

	for _, tt := range tests {
		got, ok := FormatFromString(tt.input)
		assert.Equal(t, tt.want, got, "FormatFromString(%q)", tt.input)
		assert.Equal(t, tt.wantOK, ok, "FormatFromString(%q) ok", tt.input)
	}
}

func TestFormatString(t *testing.T) {
	assert.Equal(t, "DDL", DDL.String())
	assert.Equal(t, "M-Schema", MSchema.String())
	assert.Equal(t, "MAC-Schema", MACSchema.String())
	assert.Equal(t, "Basic", Basic.String())
	assert.Equal(t, "JSON", JSONFormat.String())
	assert.Equal(t, "SQLAlchemy", SQLAlchemy.String())
}
