package pgmigration

import (
	"strings"
	"testing"
)

func TestSplitKeepsDollarQuotedFunctionBodiesTogether(t *testing.T) {
	source := `-- migration header; comment
CREATE TABLE sample (id UUID PRIMARY KEY);
CREATE FUNCTION apply_policy() RETURNS VOID LANGUAGE plpgsql AS $body$
BEGIN
    PERFORM 'semicolon; inside string';
    RAISE NOTICE 'still; inside function';
END;
$body$;
INSERT INTO sample(id) VALUES ('00000000-0000-0000-0000-000000000001');
`
	statements, err := Split(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 3 {
		t.Fatalf("statement count = %d, want 3: %#v", len(statements), statements)
	}
	if !strings.Contains(statements[1], "RAISE NOTICE 'still; inside function';") {
		t.Fatalf("function body was split: %s", statements[1])
	}
}

func TestSplitHandlesQuotedTextIdentifiersAndComments(t *testing.T) {
	source := `CREATE TABLE "semi;colon" (value TEXT DEFAULT 'can''t;split');
/* comment; with semicolon */
INSERT INTO "semi;colon"(value) VALUES (E'escaped\\;still one value'); -- trailing; comment
SELECT $tag$not a function; just a literal$tag$;
SELECT E'it\'s; still one string';
`
	statements, err := Split(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 4 {
		t.Fatalf("statement count = %d, want 4: %#v", len(statements), statements)
	}
}

func TestSplitRejectsUnterminatedQuotesAndComments(t *testing.T) {
	for _, source := range []string{
		"SELECT 'unterminated;",
		"SELECT \"unterminated;",
		"SELECT $$unterminated;",
		"/* unterminated",
	} {
		if _, err := Split(source); err == nil {
			t.Fatalf("Split(%q) unexpectedly succeeded", source)
		}
	}
}

func TestSplitRejectsEmptyMigration(t *testing.T) {
	if _, err := Split("-- only a comment;\n"); err == nil {
		t.Fatal("empty migration unexpectedly succeeded")
	}
}
