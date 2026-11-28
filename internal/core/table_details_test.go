package core

import (
	"strings"
	"testing"
)

func TestSynthesizeTableDDLAndValidation(t *testing.T) {
	if _, err := GetTableDetails("mariadb", EngineSettings{}, "app", ""); err == nil {
		t.Fatal("expected error for empty table name")
	}
	if _, err := GetTableDetails("redis", EngineSettings{}, "0", "keys"); err == nil {
		t.Fatal("expected error for unsupported redis engine")
	}

	defZero := "0"
	td := &TableDetails{
		Engine:   "postgresql",
		Database: "fleet",
		Schema:   "public",
		Table:    "driver_attendance",
		Columns: []ColumnInfo{
			{Name: "id", DataType: "bigint", Nullable: false, IsPrimaryKey: true, IsAutoIncrement: true},
			{Name: "driver_id", DataType: "bigint", Nullable: false},
			{Name: "late_minutes", DataType: "integer", Nullable: false, DefaultVal: &defZero},
		},
		PrimaryKeys: []string{"id"},
		ForeignKeys: []ForeignKeyInfo{
			{
				ConstraintName: "fk_driver_attendance_driver",
				FromTable:      "driver_attendance",
				FromColumn:     "driver_id",
				ToTable:        "hr.drivers",
				ToColumn:       "id",
				UpdateRule:     "CASCADE",
				DeleteRule:     "SET NULL",
			},
		},
	}

	ddl := synthesizeTableDDL(td)
	for _, want := range []string{
		`CREATE TABLE "public"."driver_attendance"`,
		`"id" bigint NOT NULL`,
		`"late_minutes" integer NOT NULL DEFAULT 0`,
		`PRIMARY KEY ("id")`,
		`CONSTRAINT "fk_driver_attendance_driver" FOREIGN KEY ("driver_id") REFERENCES "hr"."drivers" ("id") ON DELETE SET NULL ON UPDATE CASCADE`,
	} {
		if !strings.Contains(ddl, want) {
			t.Fatalf("expected DDL to contain %q, got:\n%s", want, ddl)
		}
	}
}
