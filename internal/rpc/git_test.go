package rpc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/internal/database/memory"
	"github.com/BigJk/snd/internal/git"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/labstack/echo/v4"
)

// packageRepo creates a local git repository with a data source package and returns its path.
// Every version is committed and tagged.
func packageRepo(t *testing.T, versions map[string][]snd.Entry, order []string) string {
	t.Helper()

	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}

	for _, version := range order {
		meta, _ := json.Marshal(snd.DataSource{Name: "Monsters", Slug: "monsters", Author: "tester", Version: version})
		entries, _ := json.Marshal(versions[version])
		_ = os.MkdirAll(filepath.Join(dir, "monsters"), 0o755)
		if err := os.WriteFile(filepath.Join(dir, "monsters", "meta.json"), meta, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "monsters", "entries.json"), entries, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add("monsters"); err != nil {
			t.Fatal(err)
		}
		hash, err := wt.Commit(version, &gogit.CommitOptions{Author: &object.Signature{Name: "tester", When: time.Now()}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.CreateTag(version, hash, nil); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

func TestImportPackageUpdateRemovesObsoleteEntries(t *testing.T) {
	url := packageRepo(t, map[string][]snd.Entry{
		"v1": {entry("a", "Goblin"), entry("b", "Orc"), entry("c", "Troll")},
		"v2": {entry("a", "Goblin Boss"), entry("b2", "Orc"), entry("d", "Recharge 5–6")},
	}, []string{"v1", "v2"})

	repo, err := git.GetRepo(url)
	if err != nil {
		t.Fatal(err)
	}

	db := memory.New()
	e := echo.New()
	RegisterGit(e.Group("/api"), db)

	importVersion := func(version string, id string) (int, string) {
		args, _ := json.Marshal([]any{url, repo.Versions[version], id})
		req := httptest.NewRequest(http.MethodPost, "/api/importPackage", strings.NewReader(string(args)))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	for _, version := range []string{"v1", "v2", "v2"} {
		if code, body := importVersion(version, sourceID); code != http.StatusOK {
			t.Fatalf("import %s: %d %s", version, code, body)
		}
	}
	expectEntries(t, db, sourceID, "a=Goblin Boss", "b2=Orc", "d=Recharge 5–6")

	if code, body := importVersion("v2", "ds:tester+unknown"); code == http.StatusOK || !strings.Contains(body, "not found") {
		t.Fatalf("unknown package: %d %s", code, body)
	}
}
