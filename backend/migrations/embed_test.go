package migrations

import (
	"strings"
	"testing"
)

func TestLoadEmbeddedMigrations(t *testing.T) {
	items, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("expected embedded migrations")
	}
	if items[0].Version != 1 || items[0].Name != "000001_baseline.up.sql" {
		t.Fatalf("first migration = %+v", items[0])
	}
	for i := 1; i < len(items); i++ {
		if items[i].Version <= items[i-1].Version {
			t.Fatalf("migrations not sorted/unique: %+v", items)
		}
	}
	if !strings.Contains(items[0].SQL, "CREATE TABLE sys_user") {
		t.Fatal("baseline content missing sys_user")
	}
}
