package library_test

import (
	"context"
	"database/sql"
	"testing"

	"fotografia/internal/library"
)

const _rio = "2026/2026-09_Serra/2026-09-06_Rio/"

// photos inserts one live photo per id/key into a database with a single folder.
func photos(t *testing.T, d *sql.DB, keys map[int]string) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO folders (id, name, path) VALUES (1, 'x', '')`); err != nil {
		t.Fatal(err)
	}
	for id, k := range keys {
		if _, err := d.Exec(`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) VALUES (?, 1, ?, 'photo', ?, 1, 'e')`, id, k, k); err != nil {
			t.Fatal(err)
		}
	}
}

func link(t *testing.T, d *sql.DB) {
	t.Helper()
	if err := library.LinkPairs(context.Background(), d); err != nil {
		t.Fatal(err)
	}
}

func editOf(t *testing.T, d *sql.DB, id int) string {
	t.Helper()
	return one(t, d, `SELECT COALESCE(CAST(edit_id AS TEXT), 'NULL') FROM assets WHERE id = ?`, id)
}

func TestLinkPairsLinksARawToItsExportInTheSameEvent(t *testing.T) {
	_, _, d := setup(t)
	photos(t, d, map[int]string{1: _rio + "1-Originals/DSC00815.ARW", 2: _rio + "2-Exports/dsc00815.JPG"})
	for range 2 { // the second run changes nothing
		link(t, d)
		if got := editOf(t, d, 1); got != "2" {
			t.Errorf("raw edit_id = %s, want 2", got)
		}
		if got := editOf(t, d, 2); got != "NULL" {
			t.Errorf("edit edit_id = %s, want NULL", got)
		}
	}
}

func TestLinkPairsIgnoresOtherEventsAndAmbiguousStems(t *testing.T) {
	_, _, d := setup(t)
	photos(t, d, map[int]string{
		1: _rio + "1-Originals/DSC00815.ARW", 2: "2026/2026-10_Outro/2026-10-01_X/dsc00815.jpg",
		3: _rio + "DSC1.ARW", 4: "2026/2026-09_Serra/2026-09-07_Mar/DSC1.ARW", 5: _rio + "DSC1.jpg",
		6: _rio + "DSC2.ARW", 11: _rio + "DSC2.png", 10: _rio + "DSC2.jpg",
	})
	link(t, d)
	for id, want := range map[int]string{1: "NULL", 3: "NULL", 4: "NULL", 6: "10"} {
		if got := editOf(t, d, id); got != want {
			t.Errorf("asset %d edit_id = %s, want %s", id, got, want)
		}
	}
}

func TestLinkPairsClearsALinkWhoseEditLeft(t *testing.T) {
	for name, gone := range map[string][2]string{
		"deleted": {`UPDATE assets SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = 2`, `UPDATE assets SET deleted_at = NULL WHERE id = 2`},
		"hidden":  {`UPDATE assets SET hidden = 1 WHERE id = 2`, `UPDATE assets SET hidden = 0 WHERE id = 2`},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, d := setup(t)
			photos(t, d, map[int]string{1: _rio + "DSC3.ARW", 2: _rio + "DSC3.jpg"})
			for i, step := range []struct{ q, want string }{{"", "2"}, {gone[0], "NULL"}, {gone[1], "2"}} {
				if step.q != "" {
					if _, err := d.Exec(step.q); err != nil {
						t.Fatal(err)
					}
				}
				link(t, d)
				if got := editOf(t, d, 1); got != step.want {
					t.Errorf("step %d: edit_id = %s, want %s", i, got, step.want)
				}
			}
		})
	}
}

func TestLinkPairsEventIsTheFirstTwoSegmentsWhateverTheirLength(t *testing.T) {
	_, _, d := setup(t)
	photos(t, d, map[int]string{
		1: "Clientes/Joao/a.ARW", 2: "Clientes/Maria/a.jpg",
		3: "Clientes/Joao/x/b.ARW", 4: "Clientes/Joao/y/b.jpg",
		5: "Clientes/c.ARW", 6: "Clientes/c.jpg",
	})
	link(t, d)
	for id, want := range map[int]string{1: "NULL", 3: "4", 5: "NULL"} {
		if got := editOf(t, d, id); got != want {
			t.Errorf("asset %d edit_id = %s, want %s", id, got, want)
		}
	}
}
