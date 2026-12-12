package rpc

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/internal/database"
	"github.com/BigJk/snd/internal/database/badger"
	"github.com/BigJk/snd/internal/database/memory"
	"github.com/BigJk/snd/internal/git"
)

// backends runs a test against the memory and the badger database. reopen closes and reopens the
// database to simulate an application restart (a no-op for the memory database).
func backends(t *testing.T, run func(t *testing.T, db func() database.Database, reopen func())) {
	t.Run("memory", func(t *testing.T) {
		db := database.Database(memory.New())
		run(t, func() database.Database { return db }, func() {})
	})
	t.Run("badger", func(t *testing.T) {
		dir := t.TempDir()
		open := func() database.Database {
			db, err := badger.New(dir)
			if err != nil {
				t.Fatal(err)
			}
			return db
		}
		db := open()
		t.Cleanup(func() { _ = db.Close() })
		run(t, func() database.Database { return db }, func() {
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = open()
		})
	})
}

func sourcePackage(version string, entries ...snd.Entry) git.Package {
	return git.Package{
		Type:       "data source",
		Version:    version,
		DataSource: &snd.DataSource{Name: "Monsters " + version, Slug: "monsters", Author: "tester", Version: version},
		Entries:    entries,
	}
}

func entry(id string, name string) snd.Entry {
	return snd.Entry{ID: id, Name: name, Data: map[string]any{"text": name}}
}

func entryNames(t *testing.T, db database.Database, id string) []string {
	t.Helper()
	entries, err := db.GetEntries(id)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range entries {
		names = append(names, entries[i].ID+"="+entries[i].Name)
	}
	sort.Strings(names)
	return names
}

func expectEntries(t *testing.T, db database.Database, id string, want ...string) {
	t.Helper()
	sort.Strings(want)
	if got := entryNames(t, db, id); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries of %s:\n got  %v\n want %v", id, got, want)
	}
}

const sourceID = "ds:tester+monsters"

func TestInstallPackageUpdateReplacesPackageEntries(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		// An unrelated data source must not be touched.
		other := snd.DataSource{Name: "House rules", Slug: "rules", Author: "me"}
		if err := db().SaveSource(other); err != nil {
			t.Fatal(err)
		}
		if err := db().SaveEntries(other.ID(), []snd.Entry{entry("a", "Hausregel – Ü")}); err != nil {
			t.Fatal(err)
		}

		v1 := sourcePackage("v1", entry("a", "Goblin"), entry("b", "Orc"), entry("c", "Troll"))
		if err := installPackage(db(), v1); err != nil {
			t.Fatal(err)
		}

		// The user adds an own entry to the installed data source.
		if err := db().SaveEntry(sourceID, entry("mine", "My Dragon")); err != nil {
			t.Fatal(err)
		}

		reopen()

		// v2 changes a, renames b to b2, removes c and adds d.
		v2 := sourcePackage("v2", entry("a", "Goblin Boss"), entry("b2", "Orc"), entry("d", "Größe – 5–6"))
		if err := installPackage(db(), v2); err != nil {
			t.Fatal(err)
		}

		expectEntries(t, db(), sourceID, "a=Goblin Boss", "b2=Orc", "d=Größe – 5–6", "mine=My Dragon")
		expectEntries(t, db(), other.ID(), "a=Hausregel – Ü")

		ds, err := db().GetSource(sourceID)
		if err != nil || ds.Version != "v2" || ds.Name != "Monsters v2" {
			t.Fatalf("data source metadata wasn't updated: %+v, %v", ds, err)
		}

		// Installing the same version again changes nothing.
		reopen()
		if err := installPackage(db(), v2); err != nil {
			t.Fatal(err)
		}
		expectEntries(t, db(), sourceID, "a=Goblin Boss", "b2=Orc", "d=Größe – 5–6", "mine=My Dragon")
	})
}

func TestInstallPackageWithoutRecordKeepsEntries(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		// A package installed by an older S&D version has no record, so it is unknown which entries
		// came from the package. Nothing may be deleted, but the record is written for the next update.
		if err := db().SaveSource(*sourcePackage("v1").DataSource); err != nil {
			t.Fatal(err)
		}
		if err := db().SaveEntries(sourceID, []snd.Entry{entry("a", "Goblin"), entry("old", "Removed upstream")}); err != nil {
			t.Fatal(err)
		}

		if err := installPackage(db(), sourcePackage("v2", entry("a", "Goblin"), entry("b", "Orc"))); err != nil {
			t.Fatal(err)
		}
		expectEntries(t, db(), sourceID, "a=Goblin", "b=Orc", "old=Removed upstream")

		reopen()
		if err := installPackage(db(), sourcePackage("v3", entry("a", "Goblin"))); err != nil {
			t.Fatal(err)
		}
		expectEntries(t, db(), sourceID, "a=Goblin", "old=Removed upstream")
	})
}

func TestInstallPackageTemplateKeepsUserEntries(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		tmpl := func(version string, entries ...snd.Entry) git.Package {
			return git.Package{Type: "template", Template: &snd.Template{Name: "Cards", Slug: "cards", Author: "tester", Version: version}, Entries: entries}
		}
		if err := installPackage(db(), tmpl("v1", entry("x", "Example"), entry("y", "Old example"))); err != nil {
			t.Fatal(err)
		}
		if err := db().SaveEntry("tmpl:tester+cards", entry("user", "My card")); err != nil {
			t.Fatal(err)
		}
		if err := installPackage(db(), tmpl("v2", entry("x", "Example 2"))); err != nil {
			t.Fatal(err)
		}
		expectEntries(t, db(), "tmpl:tester+cards", "x=Example 2", "user=My card")
	})
}

func TestInstallPackageRejectsInvalidPackage(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		if err := installPackage(db(), sourcePackage("v1", entry("a", "Goblin"))); err != nil {
			t.Fatal(err)
		}

		invalid := []git.Package{
			sourcePackage("v2", entry("a", "Goblin"), entry("a", "Goblin again")),
			sourcePackage("v2", entry("", "No id")),
			{Type: "data source"},
		}
		for i := range invalid {
			if err := installPackage(db(), invalid[i]); err == nil {
				t.Fatalf("package %d: expected an error", i)
			}
		}

		expectEntries(t, db(), sourceID, "a=Goblin")
		if ds, _ := db().GetSource(sourceID); ds.Version != "v1" {
			t.Fatalf("metadata changed to %q", ds.Version)
		}
	})
}

// failingDB fails exactly the n-th write (counted from 0). The install stops at the first error, so
// the writes of the rollback succeed again.
type failingDB struct {
	database.Database
	n int
}

var errWrite = errors.New("disk full")

func (f *failingDB) write() error {
	f.n--
	if f.n == -1 {
		return errWrite
	}
	return nil
}

func (f *failingDB) SaveSource(ds snd.DataSource) error {
	if err := f.write(); err != nil {
		return err
	}
	return f.Database.SaveSource(ds)
}

func (f *failingDB) SaveEntries(id string, entries []snd.Entry) error {
	if err := f.write(); err != nil {
		return err
	}
	return f.Database.SaveEntries(id, entries)
}

func (f *failingDB) DeleteEntry(id string, eid string) error {
	if err := f.write(); err != nil {
		return err
	}
	return f.Database.DeleteEntry(id, eid)
}

func TestInstallPackageFailedUpdateKeepsPreviousVersion(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		v1 := sourcePackage("v1", entry("a", "Goblin"), entry("b", "Orc"), entry("c", "Troll"))
		v2 := sourcePackage("v2", entry("a", "Goblin Boss"), entry("d", "Dragon"))

		// Writes of an update: data source, entries, deletion of b, deletion of c.
		for failAt := 0; failAt < 4; failAt++ {
			if err := installPackage(db(), v1); err != nil {
				t.Fatal(err)
			}
			if err := db().SaveEntry(sourceID, entry("mine", "My Dragon")); err != nil {
				t.Fatal(err)
			}

			err := installPackage(&failingDB{Database: db(), n: failAt}, v2)
			if !errors.Is(err, errWrite) || !strings.Contains(err.Error(), "previous version was kept") {
				t.Fatalf("write %d: unexpected error %v", failAt, err)
			}

			expectEntries(t, db(), sourceID, "a=Goblin", "b=Orc", "c=Troll", "mine=My Dragon")
			if ds, _ := db().GetSource(sourceID); ds.Version != "v1" {
				t.Fatalf("write %d: metadata is %q, want v1", failAt, ds.Version)
			}

			// The record still describes v1, so a later update works.
			if ids, ok := installedPackageEntries(db(), sourceID); !ok || len(ids) != 3 {
				t.Fatalf("write %d: record changed: %v", failAt, ids)
			}
		}

		if err := installPackage(db(), v2); err != nil {
			t.Fatal(err)
		}
		expectEntries(t, db(), sourceID, "a=Goblin Boss", "d=Dragon", "mine=My Dragon")
	})
}

func TestInstallPackageInterruptedUpdateIsFinishedByNextInstall(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		if err := installPackage(db(), sourcePackage("v1", entry("a", "Goblin"), entry("b", "Orc"))); err != nil {
			t.Fatal(err)
		}

		// S&D stops after the new entries were written, before obsolete entries and the record.
		v2 := sourcePackage("v2", entry("a", "Goblin Boss"), entry("c", "Troll"))
		if err := writePackage(db(), sourceID, v2.Entries, nil, func() error { return db().SaveSource(*v2.DataSource) }); err != nil {
			t.Fatal(err)
		}
		reopen()

		if err := installPackage(db(), v2); err != nil {
			t.Fatal(err)
		}
		expectEntries(t, db(), sourceID, "a=Goblin Boss", "c=Troll")
	})
}
