package repository

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/imexport"
)

const secret = "s3cr3t-token"

// server is a package repository for tests. It serves files and records the credential headers of
// every request.
type server struct {
	*httptest.Server
	mu      sync.Mutex
	files   map[string][]byte
	auth    func(r *http.Request) bool
	headers []http.Header
}

func newServer(t *testing.T) *server {
	s := &server{files: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.headers = append(s.headers, r.Header.Clone())
		auth, data, ok := s.auth, s.files[r.URL.Path], s.files[r.URL.Path] != nil
		s.mu.Unlock()

		if auth != nil && !auth(r) {
			http.Error(w, "denied "+r.Header.Get("Authorization"), http.StatusUnauthorized)
			return
		}
		if target, isRedirect := strings.CutPrefix(string(data), "redirect:"); isRedirect {
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) set(path string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[path] = data
}

// leaked reports whether any request carried the credential.
func (s *server) leaked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.headers {
		for _, values := range h {
			for _, v := range values {
				if strings.Contains(v, secret) || strings.HasPrefix(v, "Basic ") || strings.HasPrefix(v, "Bearer ") {
					return true
				}
			}
		}
	}
	return false
}

func sourceArchive(t *testing.T, version string, entries ...string) []byte {
	t.Helper()
	ds := snd.DataSource{Name: "Monsters", Slug: "monsters", Author: "tester", Version: version}
	var list []snd.Entry
	for _, e := range entries {
		list = append(list, snd.Entry{ID: e, Name: e})
	}
	buf := &bytes.Buffer{}
	if _, err := imexport.ExportSourceZIP(ds, list, buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func describe(id string, file string, data []byte) Package {
	sum := sha256.Sum256(data)
	return Package{ID: id, Type: "data source", Name: "Monsters", File: file, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data))}
}

// publish serves archive under /repo/packages/monsters.zip and an index for it under /repo/index.json.
func (s *server) publish(t *testing.T, archive []byte, p Package) {
	t.Helper()
	index, _ := json.Marshal(Index{Version: "1", Packages: []Package{p}})
	s.set("/repo/index.json", index)
	s.set("/repo/"+p.File, archive)
}

func install(t *testing.T, repo Repository, secret string) (int, error) {
	t.Helper()
	c, err := NewClient(repo, secret)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := c.FetchIndex(context.Background())
	if err != nil {
		return 0, err
	}
	pkg, err := c.Download(context.Background(), idx, idx.Packages[0])
	return len(pkg.Entries), err
}

func TestValidate(t *testing.T) {
	valid := []Repository{
		{ID: "abcdef", Name: "Public", URL: "https://example.com/index.json"},
		{ID: "abcdef", Name: "Local", URL: "http://127.0.0.1:8080/index.json"},
		{ID: "abcdef", Name: "Token", URL: "https://example.com/i.json", Auth: &Auth{Scheme: "header", Header: "Private-Token"}},
		{ID: "abcdef", Name: "Basic", URL: "https://example.com/i.json", Auth: &Auth{Scheme: "basic", Username: "user"}},
		{ID: "abcdef", Name: "Git", Type: "git", URL: "https://example.com/group/repo.git", Auth: &Auth{Scheme: "basic", Username: "user"}},
		{ID: "abcdef", Name: "Git token", Type: "git", URL: "https://example.com/group/repo.git", Auth: &Auth{Scheme: "bearer"}},
	}
	for _, r := range valid {
		if err := r.Validate(); err != nil {
			t.Errorf("%s: %v", r.Name, err)
		}
	}

	invalid := []Repository{
		{ID: "abcdef", Name: "Plain http", URL: "http://example.com/index.json"},
		{ID: "abcdef", Name: "User info", URL: "https://user:pass@example.com/index.json"},
		{ID: "abcdef", Name: "Relative", URL: "/index.json"},
		{ID: "abcdef", Name: "", URL: "https://example.com/index.json"},
		{ID: "ABC", Name: "Bad id", URL: "https://example.com/index.json"},
		{ID: "abcdef", Name: "Cookie", URL: "https://example.com/i.json", Auth: &Auth{Scheme: "header", Header: "Cookie"}},
		{ID: "abcdef", Name: "Header injection", URL: "https://example.com/i.json", Auth: &Auth{Scheme: "header", Header: "X: y"}},
		{ID: "abcdef", Name: "No user", URL: "https://example.com/i.json", Auth: &Auth{Scheme: "basic"}},
		{ID: "abcdef", Name: "Unknown", URL: "https://example.com/i.json", Auth: &Auth{Scheme: "digest"}},
		{ID: "abcdef", Name: "Unknown type", Type: "svn", URL: "https://example.com/repo"},
		{ID: "abcdef", Name: "Git header", Type: "git", URL: "https://example.com/repo.git", Auth: &Auth{Scheme: "header", Header: "Private-Token"}},
		{ID: "abcdef", Name: "Git plain http", Type: "git", URL: "http://example.com/repo.git"},
	}
	for _, r := range invalid {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: accepted %s", r.Name, r.URL)
		}
	}
}

func TestCredentialRefFollowsURLAndScheme(t *testing.T) {
	base := Repository{ID: "abcdef", Name: "Old", URL: "https://example.com/a/index.json", Auth: &Auth{Scheme: "bearer"}}
	renamed := base
	renamed.Name = "New"
	if base.CredentialRef() != renamed.CredentialRef() {
		t.Error("renaming must keep the credential")
	}
	for name, changed := range map[string]Repository{
		"path":   {ID: "abcdef", URL: "https://example.com/b/index.json", Auth: &Auth{Scheme: "bearer"}},
		"host":   {ID: "abcdef", URL: "https://example.org/a/index.json", Auth: &Auth{Scheme: "bearer"}},
		"port":   {ID: "abcdef", URL: "https://example.com:8443/a/index.json", Auth: &Auth{Scheme: "bearer"}},
		"scheme": {ID: "abcdef", URL: "https://example.com/a/index.json", Auth: &Auth{Scheme: "header", Header: "X-Token"}},
		"id":     {ID: "ghijkl", URL: "https://example.com/a/index.json", Auth: &Auth{Scheme: "bearer"}},
		"type":   {ID: "abcdef", Type: "git", URL: "https://example.com/a/index.json", Auth: &Auth{Scheme: "bearer"}},
	} {
		if changed.CredentialRef() == base.CredentialRef() {
			t.Errorf("changing the %s must invalidate the credential", name)
		}
	}
	if (Repository{ID: "abcdef", URL: "https://example.com"}).CredentialRef() != "" {
		t.Error("public repositories have no credential")
	}
}

func TestPublicRepository(t *testing.T) {
	s := newServer(t)
	archive := sourceArchive(t, "1", "a", "b")
	s.publish(t, archive, describe("ds:tester+monsters", "packages/monsters.zip", archive))

	n, err := install(t, Repository{ID: "public1", Name: "Public", URL: s.URL + "/repo/index.json"}, "")
	if err != nil || n != 2 {
		t.Fatalf("got %d entries, %v", n, err)
	}
}

func TestAuthenticatedRepository(t *testing.T) {
	for _, tc := range []struct {
		auth  Auth
		check func(r *http.Request) bool
	}{
		{Auth{Scheme: "bearer"}, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer "+secret }},
		{Auth{Scheme: "header", Header: "Deploy-Token"}, func(r *http.Request) bool { return r.Header.Get("Deploy-Token") == secret }},
		{Auth{Scheme: "basic", Username: "reader"}, func(r *http.Request) bool {
			user, pass, ok := r.BasicAuth()
			return ok && user == "reader" && pass == secret
		}},
	} {
		t.Run(tc.auth.Scheme, func(t *testing.T) {
			s := newServer(t)
			s.auth = tc.check
			archive := sourceArchive(t, "1", "a")
			s.publish(t, archive, describe("ds:tester+monsters", "packages/monsters.zip", archive))
			auth := tc.auth
			repo := Repository{ID: "private1", Name: "Private", URL: s.URL + "/repo/index.json", Auth: &auth}

			if n, err := install(t, repo, secret); err != nil || n != 1 {
				t.Fatalf("got %d entries, %v", n, err)
			}

			_, err := install(t, repo, "")
			if err == nil || !strings.Contains(err.Error(), "no credential") {
				t.Fatalf("missing credential: %v", err)
			}

			_, err = install(t, repo, "wrong-"+secret)
			if err == nil || !strings.Contains(err.Error(), "rejected the credential") || strings.Contains(err.Error(), secret) {
				t.Fatalf("wrong credential: %v", err)
			}
		})
	}
}

func TestRedirectDoesNotLeakCredential(t *testing.T) {
	private := newServer(t)
	private.auth = func(r *http.Request) bool { return r.Header.Get("X-Token") == secret }
	other := newServer(t) // another origin (other port)

	archive := sourceArchive(t, "1", "a")
	p := describe("ds:tester+monsters", "packages/monsters.zip", archive)
	private.publish(t, archive, p)
	private.set("/repo/packages/monsters.zip", []byte("redirect:"+other.URL+"/monsters.zip"))
	other.set("/monsters.zip", archive)

	repo := Repository{ID: "private1", Name: "Private", URL: private.URL + "/repo/index.json", Auth: &Auth{Scheme: "header", Header: "X-Token"}}
	if n, err := install(t, repo, secret); err != nil || n != 1 {
		t.Fatalf("got %d entries, %v", n, err)
	}
	if other.leaked() {
		t.Fatal("the credential was sent to another origin after a redirect")
	}

	// Redirects to plain http on other hosts are refused.
	private.set("/repo/packages/monsters.zip", []byte("redirect:http://example.invalid/monsters.zip"))
	if _, err := install(t, repo, secret); err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("insecure redirect: %v", err)
	}
}

func TestPointerDocument(t *testing.T) {
	s := newServer(t)
	archive := sourceArchive(t, "2", "a")
	index, _ := json.Marshal(Index{Version: "2", Packages: []Package{describe("ds:tester+monsters", "monsters.zip", archive)}})
	s.set("/channel/stable.json", []byte(`{"index": "../versions/2/index.json"}`))
	s.set("/versions/2/index.json", index)
	s.set("/versions/2/monsters.zip", archive)

	if n, err := install(t, Repository{ID: "public1", Name: "Pointer", URL: s.URL + "/channel/stable.json"}, ""); err != nil || n != 1 {
		t.Fatalf("got %d entries, %v", n, err)
	}

	s.set("/channel/stable.json", []byte(`{"index": "https://example.com/index.json"}`))
	c, _ := NewClient(Repository{ID: "public1", Name: "Pointer", URL: s.URL + "/channel/stable.json"}, "")
	if _, err := c.FetchIndex(context.Background()); err == nil || !strings.Contains(err.Error(), "another origin") {
		t.Fatalf("pointer to another origin: %v", err)
	}
}

func TestInvalidIndex(t *testing.T) {
	archive := sourceArchive(t, "1", "a")
	for name, p := range map[string]Package{
		"parent path":   describe("ds:tester+monsters", "../monsters.zip", archive),
		"absolute path": describe("ds:tester+monsters", "/monsters.zip", archive),
		"other origin":  describe("ds:tester+monsters", "https://example.com/monsters.zip", archive),
		"bad id":        describe("tmpl:tester+monsters", "monsters.zip", archive),
		"bad checksum":  {ID: "ds:tester+monsters", Type: "data source", Name: "M", File: "m.zip", SHA256: "abc", Bytes: 1},
		"too large":     {ID: "ds:tester+monsters", Type: "data source", Name: "M", File: "m.zip", SHA256: strings.Repeat("0", 64), Bytes: DefaultLimits.ArchiveBytes + 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			s.publish(t, archive, p)
			c, _ := NewClient(Repository{ID: "public1", Name: "Public", URL: s.URL + "/repo/index.json"}, "")
			if _, err := c.FetchIndex(context.Background()); err == nil {
				t.Fatal("invalid index accepted")
			}
		})
	}
}

func TestDownloadIsVerified(t *testing.T) {
	archive := sourceArchive(t, "1", "a")
	other := sourceArchive(t, "1", "a", "b")

	t.Run("checksum", func(t *testing.T) {
		s := newServer(t)
		p := describe("ds:tester+monsters", "monsters.zip", archive)
		s.publish(t, archive, p)
		modified := bytes.Clone(archive)
		modified[len(modified)-30] ^= 0xff
		s.set("/repo/monsters.zip", modified)
		if _, err := install(t, Repository{ID: "public1", Name: "P", URL: s.URL + "/repo/index.json"}, ""); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Fatalf("modified archive: %v", err)
		}
	})

	t.Run("size", func(t *testing.T) {
		s := newServer(t)
		s.publish(t, other, describe("ds:tester+monsters", "monsters.zip", other))
		s.set("/repo/monsters.zip", archive) // shorter than announced
		if _, err := install(t, Repository{ID: "public1", Name: "P", URL: s.URL + "/repo/index.json"}, ""); err == nil || !strings.Contains(err.Error(), "incomplete") {
			t.Fatalf("short archive: %v", err)
		}
	})

	t.Run("interrupted", func(t *testing.T) {
		s := newServer(t)
		s.publish(t, archive, describe("ds:tester+monsters", "monsters.zip", archive))
		s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".zip") {
				w.Header().Set("Content-Length", strconv.Itoa(len(archive)))
				_, _ = w.Write(archive[:100])
				conn, _, _ := w.(http.Hijacker).Hijack()
				_ = conn.Close()
				return
			}
			_, _ = w.Write(s.files[r.URL.Path])
		})
		if _, err := install(t, Repository{ID: "public1", Name: "P", URL: s.URL + "/repo/index.json"}, ""); err == nil || !strings.Contains(err.Error(), "interrupted") {
			t.Fatalf("interrupted download: %v", err)
		}
	})

	t.Run("other item", func(t *testing.T) {
		s := newServer(t)
		ds := snd.DataSource{Name: "Other", Slug: "other", Author: "tester"}
		buf := &bytes.Buffer{}
		_, _ = imexport.ExportSourceZIP(ds, nil, buf)
		s.publish(t, buf.Bytes(), describe("ds:tester+monsters", "monsters.zip", buf.Bytes()))
		if _, err := install(t, Repository{ID: "public1", Name: "P", URL: s.URL + "/repo/index.json"}, ""); err == nil || !strings.Contains(err.Error(), "instead of") {
			t.Fatalf("archive with another item: %v", err)
		}
	})

	t.Run("expands too much", func(t *testing.T) {
		buf := &bytes.Buffer{}
		w := zip.NewWriter(buf)
		f, _ := w.Create("entries.json")
		_, _ = f.Write(bytes.Repeat([]byte(" "), 10<<20))
		_ = w.Close()
		s := newServer(t)
		s.publish(t, buf.Bytes(), describe("ds:tester+monsters", "monsters.zip", buf.Bytes()))

		c, _ := NewClient(Repository{ID: "public1", Name: "P", URL: s.URL + "/repo/index.json"}, "")
		c.Limits.UncompressedBytes = 1 << 20
		idx, err := c.FetchIndex(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Download(context.Background(), idx, idx.Packages[0]); err == nil || !strings.Contains(err.Error(), "expands") {
			t.Fatalf("zip bomb: %v", err)
		}
	})
}
