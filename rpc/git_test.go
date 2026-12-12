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
	"github.com/BigJk/snd/database/memory"
	"github.com/BigJk/snd/git"
	"github.com/BigJk/snd/git/gittest"
	"github.com/BigJk/snd/repository"
	"github.com/BigJk/snd/secrets"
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

	repo, err := git.GetRepo(url, nil)
	if err != nil {
		t.Fatal(err)
	}

	db := memory.New()
	e := echo.New()
	RegisterGit(e.Group("/api"), db, secrets.Memory{})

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

// A private git repository in the package sources is cloned with its credential, which is only used for
// its exact URL.
func TestPrivateGitRepository(t *testing.T) {
	dir := packageRepo(t, map[string][]snd.Entry{"v1": {entry("a", "Goblin")}}, []string{"v1"})
	srv := gittest.NewServer(dir)
	defer srv.Close()
	srv.Authorized = func(r *http.Request) bool {
		user, pass, ok := r.BasicAuth()
		return ok && user == "user" && pass == "tok"
	}

	db := memory.New()
	store := secrets.Memory{}
	e := echo.New()
	RegisterGit(e.Group("/api"), db, store)
	RegisterRepositories(e.Group("/api"), db, store)
	c := rpcClient{t: t, e: e}

	if msg := c.call(nil, "getRepo", srv.URL); !strings.Contains(msg, "requires a credential") {
		t.Fatalf("not configured: %q", msg)
	}

	header := repository.Repository{Name: "Group", Type: "git", URL: srv.URL, Auth: &repository.Auth{Scheme: "header", Header: "X-Token"}}
	if msg := c.call(nil, "savePackageRepository", header, "tok"); msg == "" {
		t.Fatal("a custom header was accepted for a git repository")
	}

	var saved RepositoryView
	c.mustCall(&saved, "savePackageRepository", repository.Repository{Name: "Group", Type: "git", URL: srv.URL, Auth: &repository.Auth{Scheme: "basic", Username: "user"}}, "tok")
	if saved.Credential != "stored" {
		t.Fatalf("credential %q", saved.Credential)
	}

	var repo git.Repo
	c.mustCall(&repo, "getRepo", srv.URL)
	c.mustCall(nil, "importPackage", srv.URL, repo.Versions["v1"], sourceID)
	expectEntries(t, db, sourceID, "a=Goblin")

	// The HTTP repository RPCs don't handle git repositories.
	if msg := c.call(nil, "getRepositoryPackages", saved.ID); msg == "" {
		t.Fatal("getRepositoryPackages accepted a git repository")
	}

	// Another URL on the same server doesn't get the credential.
	if msg := c.call(nil, "getRepo", srv.URL+"/other.git"); !strings.Contains(msg, "requires a credential") {
		t.Fatalf("other URL: %q", msg)
	}

	// Without the credential (removed after a cached call), the repository can't be loaded any more.
	c.mustCall(nil, "deletePackageRepositoryCredential", saved.ID)
	if msg := c.call(nil, "getRepo", srv.URL); !strings.Contains(msg, "no credential is stored") {
		t.Fatalf("after removing the credential: %q", msg)
	}

	srv.Authorized = func(r *http.Request) bool { return false }
	c.mustCall(nil, "savePackageRepository", saved.Repository, "wrong")
	if msg := c.call(nil, "getRepo", srv.URL); !strings.Contains(msg, "rejected the credential") || strings.Contains(msg, "wrong") {
		t.Fatalf("rejected credential: %q", msg)
	}
}
