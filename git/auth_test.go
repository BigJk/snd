package git

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BigJk/snd/git/gittest"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
)

// localRepo creates a git repository with one data source package and a tag v1.
func localRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "monsters"), 0o755)
	files := map[string]string{
		"README.md":             "# Private Monsters",
		"monsters/meta.json":    `{"name":"Monsters","slug":"monsters","author":"tester","version":"v1"}`,
		"monsters/entries.json": `[{"id":"a","name":"Goblin","data":{}}]`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wt, _ := repo.Worktree()
	if _, err := wt.Add("."); err != nil {
		t.Fatal(err)
	}
	hash, err := wt.Commit("v1", &gogit.CommitOptions{Author: &object.Signature{Name: "tester", When: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateTag("v1", hash, nil); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOriginAuth(t *testing.T) {
	auth := &OriginAuth{Origin: "https://git.example.com", Scheme: "basic", Username: "user", Secret: "s3cret"}
	for target, want := range map[string]bool{
		"https://git.example.com/group/repo.git/info/refs": true,
		"https://GIT.example.com/repo.git":                 true,
		"http://git.example.com/repo.git":                  false,
		"https://git.example.com:8443/repo.git":            false,
		"https://other.example.com/repo.git":               false,
		"https://example.com/repo.git":                     false,
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		auth.SetAuth(req)
		if got := req.Header.Get("Authorization") != ""; got != want {
			t.Errorf("%s: credential sent = %v, want %v", target, got, want)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "https://git.example.com/repo.git", nil)
	(&OriginAuth{Origin: "https://git.example.com", Scheme: "bearer", Secret: "tok"}).SetAuth(req)
	if req.Header.Get("Authorization") != "Bearer tok" {
		t.Errorf("bearer: got %q", req.Header.Get("Authorization"))
	}
	if strings.Contains(auth.String(), "s3cret") {
		t.Error("String() contains the secret")
	}
}

func TestPrivateRepository(t *testing.T) {
	srv := gittest.NewServer(localRepo(t))
	defer srv.Close()
	srv.Authorized = func(r *http.Request) bool {
		user, pass, ok := r.BasicAuth()
		return (ok && user == "user" && pass == "s3cret") || r.Header.Get("Authorization") == "Bearer tok"
	}

	if _, err := GetRepo(srv.URL, nil); !errors.Is(err, transport.ErrAuthenticationRequired) {
		t.Fatalf("without credential: got %v", err)
	}
	if _, err := GetRepo(srv.URL, &OriginAuth{Origin: srv.URL, Scheme: "basic", Username: "user", Secret: "wrong"}); err == nil {
		t.Fatal("wrong credential was accepted")
	} else if strings.Contains(err.Error(), "wrong") {
		t.Fatalf("error contains the credential: %v", err)
	}

	for _, auth := range []*OriginAuth{
		{Origin: srv.URL, Scheme: "basic", Username: "user", Secret: "s3cret"},
		{Origin: srv.URL, Scheme: "bearer", Secret: "tok"},
	} {
		repo, err := GetRepo(srv.URL, auth)
		if err != nil {
			t.Fatalf("%s: %v", auth.Scheme, err)
		}
		if repo.Readme != "# Private Monsters" || repo.Versions["v1"].Hash == "" {
			t.Fatalf("%s: unexpected repository %+v", auth.Scheme, repo)
		}
		repo.Auth = auth
		packages, err := repo.Fetch(repo.Versions["v1"])
		if err != nil {
			t.Fatalf("%s: fetch: %v", auth.Scheme, err)
		}
		if len(packages) != 1 || packages[0].DataSource == nil || len(packages[0].Entries) != 1 {
			t.Fatalf("%s: unexpected packages %+v", auth.Scheme, packages)
		}
	}
}

// A private repository that redirects to another host must not send the credential there, neither on
// the redirect itself nor on the requests go-git sends to the new location afterwards.
func TestRedirectKeepsCredentialOnOrigin(t *testing.T) {
	dir := localRepo(t)
	other := gittest.NewServer(dir)
	defer other.Close()
	var mu sync.Mutex
	leaked := 0
	other.Authorized = func(r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "" {
			leaked++
		}
		return true
	}

	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound)
	}))
	defer private.Close()

	repo, err := GetRepo(private.URL, &OriginAuth{Origin: private.URL, Scheme: "bearer", Secret: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	repo.Auth = &OriginAuth{Origin: private.URL, Scheme: "bearer", Secret: "tok"}
	if _, err := repo.Fetch(repo.Versions["v1"]); err != nil {
		t.Fatal(err)
	}
	if leaked > 0 {
		t.Fatalf("the credential was sent to another host %d times", leaked)
	}
}
