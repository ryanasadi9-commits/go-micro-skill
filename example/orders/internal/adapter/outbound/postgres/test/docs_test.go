package postgres_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yourorg/common/doccheck"
)

func TestDataDiagramMatchesTheSchema(t *testing.T) {
	pool := testDB(t)
	rows, err := pool.Query(t.Context(), `
		SELECT c.table_name, c.column_name, c.udt_name,
		       EXISTS (SELECT 1
		                 FROM information_schema.table_constraints tc
		                 JOIN information_schema.key_column_usage k USING (constraint_schema, constraint_name)
		                WHERE tc.constraint_type = 'PRIMARY KEY'
		                  AND k.table_schema = c.table_schema AND k.table_name = c.table_name
		                  AND k.column_name = c.column_name)
		  FROM information_schema.columns c
		 WHERE c.table_schema = current_schema()
		 ORDER BY c.table_name, c.ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	// udt_name spells some types differently from the diagram.
	spelling := map[string]string{"int4": "integer"}
	actual := map[string][]string{}
	for rows.Next() {
		var table, column, typ string
		var pk bool
		if err := rows.Scan(&table, &column, &typ, &pk); err != nil {
			t.Fatal(err)
		}
		if s, ok := spelling[typ]; ok {
			typ = s
		}
		actual[table] = append(actual[table], attribute{typ: typ, column: column, primaryKey: pk}.String())
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	diagrams := doccheck.Blocks(doccheck.Section(t, doccheck.Read(t, "docs/operations.md"), "Data"), "mermaid")
	if len(diagrams) == 0 {
		t.Fatal("docs/operations.md § Data has no diagram")
	}
	documented := entities(diagrams[0])
	for table, columns := range actual {
		if got := documented[table]; !slices.Equal(got, columns) {
			doccheck.Errorf(t, "table %s has columns %q; the diagram shows %q", table, columns, got)
		}
		delete(documented, table)
	}
	for table := range documented {
		doccheck.Errorf(t, "the diagram shows table %s, which the migrations do not create", table)
	}
}

type attribute struct {
	typ, column string
	primaryKey  bool
}

func (a attribute) String() string {
	if a.primaryKey {
		return a.typ + " " + a.column + " PK"
	}
	return a.typ + " " + a.column
}

func entities(diagram string) map[string][]string {
	out := map[string][]string{}
	entity := ""
	for line := range strings.Lines(diagram) {
		fields := strings.Fields(strings.ReplaceAll(line, ",", " "))
		switch {
		case len(fields) == 2 && fields[1] == "{":
			entity = fields[0]
			out[entity] = nil
		case len(fields) == 1 && fields[0] == "}":
			entity = ""
		case entity != "" && len(fields) >= 2:
			out[entity] = append(
				out[entity],
				attribute{typ: fields[0], column: fields[1], primaryKey: slices.Contains(fields[2:], "PK")}.String(),
			)
		}
	}
	return out
}
