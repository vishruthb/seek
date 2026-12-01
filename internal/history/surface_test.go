package history

import (
	"path/filepath"
	"reflect"
	"testing"
)

// Existing databases are never migrated by CREATE IF NOT EXISTS, so the
// column set is part of the external surface.
func TestSurfaceSchemaColumnsStable(t *testing.T) {
	store, err := NewHistoryStore(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	rows, err := store.db.Query(`SELECT name FROM pragma_table_info('searches') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	want := []string{
		"id", "query", "response", "sources", "project_dir", "project_stack",
		"llm_backend", "output_format", "search_ms", "llm_ms", "total_ms",
		"is_followup", "parent_id", "created_at",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("schema columns changed:\n got %v\nwant %v", got, want)
	}
}
