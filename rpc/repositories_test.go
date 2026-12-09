package rpc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/database"
	"github.com/BigJk/snd/database/memory"
	"github.com/BigJk/snd/imexport"
	"github.com/BigJk/snd/repository"
	"github.com/BigJk/snd/secrets"
	"github.com/labstack/echo/v4"
)

const testSecret = "repo-s3cr3t"

// testRepository serves an index with one data source package. It accepts requests with the
// X-Token header set to the current token.
type testRepository struct {
	*httptest.Server
	mu    sync.Mutex
	token string
	files map[string][]byte
}

func newTestRepository(t *testing.T) *testRepository {
	r := &testRepository{token: testSecret, files: map[string][]byte{}}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if req.Header.Get("X-Token") != r.token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		data, ok := r.files[req.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(r.Close)
	return r
}

// publish publishes a version of the package. If corrupt is set, the archive doesn't match the index.
func (r *testRepository) publish(t *testing.T, version string, corrupt bool, entries ...snd.Entry) {
	t.Helper()
	buf := &bytes.Buffer{}
	if _, err := imexport.ExportSourceZIP(snd.DataSource{Name: "Monsters", Slug: "monsters", Author: "tester", Version: version}, entries, buf); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	index, _ := json.Marshal(repository.Index{Version: version, Packages: []repository.Package{{
		ID: sourceID, Type: "data source", Name: "Monsters", File: "monsters.zip", SHA256: hex.EncodeToString(sum[:]), Bytes: int64(buf.Len()),
	}}})
	archive := buf.Bytes()
	if corrupt {
		archive = bytes.Clone(archive)
		archive[len(archive)-30] ^= 0xff
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.files["/index.json"] = index
	r.files["/monsters.zip"] = archive
}

type rpcClient struct {
	t *testing.T
	e *echo.Echo
}

func newRPCClient(t *testing.T, db database.Database, store secrets.Store) rpcClient {
	e := echo.New()
	RegisterRepositories(e.Group("/api"), db, store)
	return rpcClient{t: t, e: e}
}

// call calls an RPC and decodes its result into res. It returns the error message of a failed call.
func (c rpcClient) call(res any, name string, args ...any) string {
	c.t.Helper()
	body, _ := json.Marshal(args)
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/"+name, bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		if rec.Body.Len() == 0 {
			c.t.Fatalf("%s: HTTP %d", name, rec.Code)
		}
		return rec.Body.String()
	}
	if res != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), res); err != nil {
			c.t.Fatalf("%s: %v", name, err)
		}
	}
	return ""
}

func (c rpcClient) mustCall(res any, name string, args ...any) {
	c.t.Helper()
	if msg := c.call(res, name, args...); msg != "" {
		c.t.Fatalf("%s: %s", name, msg)
	}
}

func (c rpcClient) state(id string) (state string, installed string) {
	c.t.Helper()
	var packages []RepositoryPackage
	c.mustCall(&packages, "getRepositoryPackages", id)
	return packages[0].State, packages[0].Installed
}

func (c rpcClient) credential(id string) string {
	c.t.Helper()
	var list PackageRepositories
	c.mustCall(&list, "getPackageRepositories")
	for _, r := range list.Repositories {
		if r.ID == id {
			return r.Credential
		}
	}
	c.t.Fatalf("repository %s not listed", id)
	return ""
}

func privateRepository(url string) repository.Repository {
	return repository.Repository{Name: "Private", URL: url + "/index.json", Auth: &repository.Auth{Scheme: "header", Header: "X-Token"}}
}

func TestRepositoryInstallAndUpdate(t *testing.T) {
	backends(t, func(t *testing.T, db func() database.Database, reopen func()) {
		server := newTestRepository(t)
		server.publish(t, "1", false, entry("a", "Goblin"), entry("b", "Orc"))
		store := secrets.Memory{}
		rpc := newRPCClient(t, db(), store)

		var repo RepositoryView
		rpc.mustCall(&repo, "savePackageRepository", privateRepository(server.URL), testSecret)
		if repo.Credential != "stored" {
			t.Fatalf("credential state %q", repo.Credential)
		}
		if state, _ := rpc.state(repo.ID); state != "available" {
			t.Fatalf("state %q", state)
		}
		rpc.mustCall(nil, "installRepositoryPackage", repo.ID, sourceID)
		expectEntries(t, db(), sourceID, "a=Goblin", "b=Orc")

		// The user adds an own entry, version 2 drops "b".
		if err := db().SaveEntry(sourceID, entry("mine", "Homebrew")); err != nil {
			t.Fatal(err)
		}
		server.publish(t, "2", false, entry("a", "Goblin Boss"), entry("c", "Troll"))
		reopen()
		rpc = newRPCClient(t, db(), store)

		if state, installed := rpc.state(repo.ID); state != "update" || installed != "1" {
			t.Fatalf("state %q, installed %q", state, installed)
		}
		rpc.mustCall(nil, "installRepositoryPackage", repo.ID, sourceID)
		expectEntries(t, db(), sourceID, "a=Goblin Boss", "c=Troll", "mine=Homebrew")
		if state, installed := rpc.state(repo.ID); state != "installed" || installed != "2" {
			t.Fatalf("state %q, installed %q", state, installed)
		}

		// A broken version 3 is rejected and version 2 stays installed.
		server.publish(t, "3", true, entry("x", "Broken"))
		if msg := rpc.call(nil, "installRepositoryPackage", repo.ID, sourceID); !strings.Contains(msg, "checksum") {
			t.Fatalf("corrupt archive: %q", msg)
		}
		expectEntries(t, db(), sourceID, "a=Goblin Boss", "c=Troll", "mine=Homebrew")
		if state, installed := rpc.state(repo.ID); state != "update" || installed != "2" {
			t.Fatalf("state %q, installed %q", state, installed)
		}

		// Nothing stored in the database contains the credential.
		val, _ := db().GetKey(repositoriesKey)
		settings, _ := db().GetSettings()
		settingsJSON, _ := json.Marshal(settings)
		if strings.Contains(val, testSecret) || strings.Contains(string(settingsJSON), testSecret) || !strings.Contains(val, server.URL) {
			t.Fatalf("stored repositories: %s", val)
		}
	})
}

func TestRepositoryCredential(t *testing.T) {
	server := newTestRepository(t)
	server.publish(t, "1", false, entry("a", "Goblin"))
	store := secrets.Memory{}
	rpc := newRPCClient(t, memoryDB(), store)

	// Without a credential the repository can be saved, but not used.
	var repo RepositoryView
	rpc.mustCall(&repo, "savePackageRepository", privateRepository(server.URL), "")
	if repo.Credential != "missing" {
		t.Fatalf("credential state %q", repo.Credential)
	}
	if msg := rpc.call(nil, "getRepositoryPackages", repo.ID); !strings.Contains(msg, "no credential") {
		t.Fatalf("without credential: %q", msg)
	}

	// A wrong credential is reported without repeating it.
	rpc.mustCall(&repo, "savePackageRepository", repo.Repository, "wrong-token")
	if msg := rpc.call(nil, "getRepositoryPackages", repo.ID); !strings.Contains(msg, "rejected the credential") || strings.Contains(msg, "wrong-token") {
		t.Fatalf("wrong credential: %q", msg)
	}

	// Replacing the credential.
	rpc.mustCall(&repo, "savePackageRepository", repo.Repository, testSecret)
	rpc.mustCall(nil, "getRepositoryPackages", repo.ID)
	if len(store) != 1 {
		t.Fatalf("stored credentials: %v", len(store))
	}

	// Renaming keeps the credential.
	repo.Name = "Renamed"
	rpc.mustCall(&repo, "savePackageRepository", repo.Repository, "")
	if repo.Credential != "stored" {
		t.Fatalf("credential state after rename %q", repo.Credential)
	}

	// Changing the URL drops the credential, even on the same server, so it is never used for content
	// it wasn't entered for.
	for _, url := range []string{server.URL + "/other/index.json", strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + "/index.json"} {
		rpc.mustCall(&repo, "savePackageRepository", repo.Repository, testSecret)
		moved := repo.Repository
		moved.URL = url
		rpc.mustCall(&repo, "savePackageRepository", moved, "")
		if repo.Credential != "missing" || len(store) != 0 {
			t.Fatalf("credential state after moving to %s: %q, %d stored", url, repo.Credential, len(store))
		}
	}

	rpc.mustCall(&repo, "savePackageRepository", repo.Repository, testSecret)
	rpc.mustCall(nil, "deletePackageRepositoryCredential", repo.ID)
	if rpc.credential(repo.ID) != "missing" || len(store) != 0 {
		t.Fatal("credential not removed")
	}

	rpc.mustCall(&repo, "savePackageRepository", repo.Repository, testSecret)
	rpc.mustCall(nil, "deletePackageRepository", repo.ID)
	var list PackageRepositories
	rpc.mustCall(&list, "getPackageRepositories")
	if len(list.Repositories) != 0 || len(store) != 0 {
		t.Fatalf("repository not removed: %v, %d credentials", list.Repositories, len(store))
	}
}

func TestRepositoryWithoutCredentialStore(t *testing.T) {
	server := newTestRepository(t)
	server.token = ""
	server.publish(t, "1", false, entry("a", "Goblin"))
	store := secrets.Unavailable{Reason: "no Secret Service"}
	rpc := newRPCClient(t, memoryDB(), store)

	// A credential is never stored anywhere else.
	if msg := rpc.call(nil, "savePackageRepository", privateRepository(server.URL), testSecret); !strings.Contains(msg, "no secure credential store") {
		t.Fatalf("saving a credential: %q", msg)
	}
	var list PackageRepositories
	rpc.mustCall(&list, "getPackageRepositories")
	if len(list.Repositories) != 0 || list.CredentialStore.Available {
		t.Fatalf("list: %+v", list)
	}

	// Public repositories still work.
	var repo RepositoryView
	rpc.mustCall(&repo, "savePackageRepository", repository.Repository{Name: "Public", URL: server.URL + "/index.json"}, "")
	rpc.mustCall(nil, "installRepositoryPackage", repo.ID, sourceID)
}

func memoryDB() database.Database {
	return memory.New()
}
