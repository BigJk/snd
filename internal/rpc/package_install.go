package rpc

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/internal/database"
	"github.com/BigJk/snd/internal/git"
	"github.com/BigJk/snd/internal/log"
)

// packageEntriesKey stores the ids of the entries that the installed version of a package provided.
//
// A template or data source can also contain entries the user created, so an update can't simply
// replace all entries. Only entries that the previous package version provided and the new version
// doesn't contain any more are removed.
func packageEntriesKey(id string) string {
	return "package-entries:" + id
}

// installedPackageEntries returns the entry ids recorded for an installed package. ok is false if no
// record exists, for example for packages installed by an older version of S&D or when the database
// has no key-value store (cloud sync).
func installedPackageEntries(db database.Database, id string) (ids []string, ok bool) {
	val, err := db.GetKey(packageEntriesKey(id))
	if err != nil || val == "" {
		return nil, false
	}
	if err := json.Unmarshal([]byte(val), &ids); err != nil {
		return nil, false
	}
	return ids, true
}

// installPackage installs or updates a package from the workshop.
//
// The template, generator or data source is saved together with all entries of the package. Entries
// that the previously installed version provided but the new one doesn't are removed, entries created
// by the user are kept. If a write fails, the previous state is restored as far as possible.
func installPackage(db database.Database, pkg git.Package) error {
	var (
		id       string
		saveItem func() error
		// restore saves the previously installed template, data source or generator again. It is nil
		// for a first install: the rollback never deletes an item, because a failed lookup can't be
		// told apart from a missing item and deleting would also remove the user's entries.
		restore func() error
	)

	switch {
	case pkg.Template != nil:
		id = pkg.Template.ID()
		saveItem = func() error { return db.SaveTemplate(*pkg.Template) }
		if old, err := db.GetTemplate(id); err == nil && old.ID() == id {
			restore = func() error { return db.SaveTemplate(old) }
		}
	case pkg.DataSource != nil:
		id = pkg.DataSource.ID()
		saveItem = func() error { return db.SaveSource(*pkg.DataSource) }
		if old, err := db.GetSource(id); err == nil && old.ID() == id {
			restore = func() error { return db.SaveSource(old) }
		}
	case pkg.Generator != nil:
		id = pkg.Generator.ID()
		saveItem = func() error { return db.SaveGenerator(*pkg.Generator) }
		if old, err := db.GetGenerator(id); err == nil && old.ID() == id {
			restore = func() error { return db.SaveGenerator(old) }
		}
	default:
		return errors.New("package contains no template, data source or generator")
	}

	newIDs := make(map[string]bool, len(pkg.Entries))
	for i := range pkg.Entries {
		if pkg.Entries[i].ID == "" {
			return fmt.Errorf("package %s contains an entry without id", id)
		}
		if newIDs[pkg.Entries[i].ID] {
			return fmt.Errorf("package %s contains the entry %q twice", id, pkg.Entries[i].ID)
		}
		newIDs[pkg.Entries[i].ID] = true
	}

	previous, hasRecord := installedPackageEntries(db, id)
	var obsolete []string
	for _, eid := range previous {
		if !newIDs[eid] {
			obsolete = append(obsolete, eid)
		}
	}

	// Remember every existing entry that will be overwritten or removed, so that a failed update can
	// be undone.
	affected := make(map[string]bool, len(newIDs)+len(obsolete))
	for eid := range newIDs {
		affected[eid] = true
	}
	for _, eid := range obsolete {
		affected[eid] = true
	}
	var backup []snd.Entry
	if len(affected) > 0 {
		existing, err := db.GetEntries(id)
		if err != nil {
			return err
		}
		for i := range existing {
			if affected[existing[i].ID] {
				backup = append(backup, existing[i])
			}
		}
	}

	if err := writePackage(db, id, pkg.Entries, obsolete, saveItem); err != nil {
		if rbErr := rollbackPackage(db, id, newIDs, backup, restore); rbErr != nil {
			return fmt.Errorf("could not install package %s: %w (restoring the previous version failed: %v)", id, err, rbErr)
		}
		return fmt.Errorf("could not install package %s, the previous version was kept: %w", id, err)
	}

	// The record is written last: if S&D stops in the middle of an update, the previous record is still
	// in place and installing the package again finishes the update.
	if len(pkg.Entries) > 0 || hasRecord {
		ids := make([]string, 0, len(pkg.Entries))
		for i := range pkg.Entries {
			ids = append(ids, pkg.Entries[i].ID)
		}
		data, _ := json.Marshal(ids)
		if err := db.SetKey(packageEntriesKey(id), string(data)); err != nil {
			// Without a record the next update keeps obsolete entries, like older versions did.
			_ = log.Error(err, log.WithValue("package", id))
		}
	}

	return nil
}

func writePackage(db database.Database, id string, entries []snd.Entry, obsolete []string, saveItem func() error) error {
	if err := saveItem(); err != nil {
		return err
	}
	if len(entries) > 0 {
		if err := db.SaveEntries(id, entries); err != nil {
			return err
		}
	}
	for _, eid := range obsolete {
		if err := db.DeleteEntry(id, eid); err != nil {
			return err
		}
	}
	return nil
}

func rollbackPackage(db database.Database, id string, newIDs map[string]bool, backup []snd.Entry, restore func() error) error {
	var errs []error
	if restore != nil {
		errs = append(errs, restore())
	}

	existed := make(map[string]bool, len(backup))
	for i := range backup {
		existed[backup[i].ID] = true
	}
	for eid := range newIDs {
		if !existed[eid] {
			errs = append(errs, db.DeleteEntry(id, eid))
		}
	}
	if len(backup) > 0 {
		errs = append(errs, db.SaveEntries(id, backup))
	}

	return errors.Join(errs...)
}
