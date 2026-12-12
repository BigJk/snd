package rpc

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/BigJk/snd/database"
	"github.com/BigJk/snd/git"
	"github.com/BigJk/snd/repository"
	"github.com/BigJk/snd/rpc/bind"
	"github.com/BigJk/snd/secrets"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/labstack/echo/v4"
)

// repositoriesKey stores the HTTP package repositories. They are kept out of the settings, so saving
// the settings page can't overwrite them, and they never contain a credential.
const repositoriesKey = "package-repositories"

type storedRepository struct {
	repository.Repository
	// Installed maps the ids of the packages installed from this repository to their version.
	Installed map[string]string `json:"installed,omitempty"`
}

// RepositoryView is a repository as shown in the UI.
type RepositoryView struct {
	repository.Repository
	// Credential is "none" for public repositories, otherwise "stored", "missing" or "unavailable"
	// (the credential store can't be used). The credential itself is never returned.
	Credential string `json:"credential"`
}

// PackageRepositories lists the HTTP package repositories and the credential store they use.
type PackageRepositories struct {
	Repositories    []RepositoryView `json:"repositories"`
	CredentialStore secrets.Info     `json:"credentialStore"`
}

// RepositoryPackage is a package of a repository with its install state: "available", "installed",
// "update" or "replace" (an item with the same id exists but wasn't installed from the repository).
type RepositoryPackage struct {
	repository.Package
	State     string `json:"state"`
	Installed string `json:"installed,omitempty"`
}

func newRepositoryID() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func loadRepositories(db database.Database) ([]storedRepository, error) {
	val, err := db.GetKey(repositoriesKey)
	if err != nil || val == "" {
		// A missing key is an error in some databases, so there is no way to tell it apart.
		return []storedRepository{}, nil
	}
	var repos []storedRepository
	if err := json.Unmarshal([]byte(val), &repos); err != nil {
		return nil, fmt.Errorf("could not read the package repositories: %w", err)
	}
	return repos, nil
}

// gitAuth returns the authentication for a git URL. It is nil unless the URL belongs to a private git
// repository in the package sources, so the credential is only used for the exact URL it was saved for.
func gitAuth(db database.Database, store secrets.Store, url string) (transport.AuthMethod, error) {
	repos, err := loadRepositories(db)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(repos, func(r storedRepository) bool { return r.IsGit() && r.URL == url && r.Auth != nil })
	if i < 0 {
		return nil, nil
	}
	r := repos[i].Repository
	secret, err := store.Get(r.CredentialRef())
	if errors.Is(err, secrets.ErrNotFound) {
		return nil, fmt.Errorf("no credential is stored for %q, enter it in the repository settings", r.Name)
	} else if err != nil {
		return nil, err
	}
	return &git.OriginAuth{Origin: r.Origin(), Scheme: r.Auth.Scheme, Username: r.Auth.Username, Secret: secret}, nil
}

// RegisterRepositories registers the RPCs for package repositories. Their credentials are kept in
// store.
func RegisterRepositories(route *echo.Group, db database.Database, store secrets.Store) {
	// mu guards the stored repositories, installMu makes installs run one after another.
	var mu, installMu sync.Mutex

	load := func() ([]storedRepository, error) { return loadRepositories(db) }

	save := func(repos []storedRepository) error {
		data, err := json.Marshal(repos)
		if err != nil {
			return err
		}
		return db.SetKey(repositoriesKey, string(data))
	}

	find := func(repos []storedRepository, id string) (int, error) {
		i := slices.IndexFunc(repos, func(r storedRepository) bool { return r.ID == id })
		if i < 0 {
			return i, fmt.Errorf("repository %s not found", id)
		}
		return i, nil
	}

	view := func(r repository.Repository) RepositoryView {
		v := RepositoryView{Repository: r, Credential: "none"}
		if r.Auth != nil {
			_, err := store.Get(r.CredentialRef())
			switch {
			case err == nil:
				v.Credential = "stored"
			case errors.Is(err, secrets.ErrUnavailable):
				v.Credential = "unavailable"
			default:
				v.Credential = "missing"
			}
		}
		return v
	}

	client := func(r repository.Repository) (*repository.Client, error) {
		if r.IsGit() {
			return nil, errors.New("git repositories are opened in the workshop")
		}
		var secret string
		if r.Auth != nil {
			var err error
			if secret, err = store.Get(r.CredentialRef()); err != nil && !errors.Is(err, secrets.ErrNotFound) {
				return nil, err
			}
		}
		return repository.NewClient(r, secret)
	}

	bind.MustBind(route, "/getPackageRepositories", func() (PackageRepositories, error) {
		mu.Lock()
		defer mu.Unlock()

		repos, err := load()
		if err != nil {
			return PackageRepositories{}, err
		}
		res := PackageRepositories{Repositories: []RepositoryView{}, CredentialStore: store.Info()}
		for _, r := range repos {
			res.Repositories = append(res.Repositories, view(r.Repository))
		}
		return res, nil
	})

	// savePackageRepository adds or updates a repository. credential is only stored if it isn't empty,
	// otherwise the stored one is kept as long as the origin and the way it is sent don't change.
	bind.MustBind(route, "/savePackageRepository", func(r repository.Repository, credential string) (RepositoryView, error) {
		mu.Lock()
		defer mu.Unlock()

		if r.ID == "" {
			r.ID = newRepositoryID()
		}
		if err := r.Validate(); err != nil {
			return RepositoryView{}, err
		}
		repos, err := load()
		if err != nil {
			return RepositoryView{}, err
		}

		if credential != "" {
			if r.Auth == nil {
				return RepositoryView{}, errors.New("choose how the credential is sent")
			}
			if err := store.Set(r.CredentialRef(), credential); err != nil {
				return RepositoryView{}, fmt.Errorf("could not store the credential: %w", err)
			}
		}

		var old repository.Repository
		if i := slices.IndexFunc(repos, func(x storedRepository) bool { return x.ID == r.ID }); i >= 0 {
			old = repos[i].Repository
			repos[i].Repository = r
		} else {
			repos = append(repos, storedRepository{Repository: r})
		}
		if err := save(repos); err != nil {
			return RepositoryView{}, err
		}

		// A credential belongs to the origin and scheme it was entered for.
		if ref := old.CredentialRef(); ref != "" && ref != r.CredentialRef() {
			_ = store.Delete(ref)
		}
		// Git repositories are loaded through cached RPCs, which must not keep serving private content.
		rpcCache.Flush()
		return view(r), nil
	})

	bind.MustBind(route, "/deletePackageRepositoryCredential", func(id string) error {
		mu.Lock()
		defer mu.Unlock()

		repos, err := load()
		if err != nil {
			return err
		}
		i, err := find(repos, id)
		if err != nil {
			return err
		}
		rpcCache.Flush()
		if ref := repos[i].CredentialRef(); ref != "" {
			return store.Delete(ref)
		}
		return nil
	})

	// deletePackageRepository removes a repository and its credential. Installed packages are kept.
	bind.MustBind(route, "/deletePackageRepository", func(id string) error {
		mu.Lock()
		defer mu.Unlock()

		repos, err := load()
		if err != nil {
			return err
		}
		i, err := find(repos, id)
		if err != nil {
			return err
		}
		if ref := repos[i].CredentialRef(); ref != "" {
			if err := store.Delete(ref); err != nil {
				return err
			}
		}
		rpcCache.Flush()
		return save(slices.Delete(repos, i, i+1))
	})

	bind.MustBind(route, "/getRepositoryPackages", func(id string) ([]RepositoryPackage, error) {
		mu.Lock()
		repos, err := load()
		mu.Unlock()
		if err != nil {
			return nil, err
		}
		i, err := find(repos, id)
		if err != nil {
			return nil, err
		}
		c, err := client(repos[i].Repository)
		if err != nil {
			return nil, err
		}
		idx, err := c.FetchIndex(context.Background())
		if err != nil {
			return nil, err
		}

		existing := map[string]bool{}
		if templates, err := db.GetTemplates(); err == nil {
			for _, t := range templates {
				existing[t.ID()] = true
			}
		}
		if sources, err := db.GetSources(); err == nil {
			for _, s := range sources {
				existing[s.ID()] = true
			}
		}
		if generators, err := db.GetGenerators(); err == nil {
			for _, g := range generators {
				existing[g.ID()] = true
			}
		}

		res := make([]RepositoryPackage, 0, len(idx.Packages))
		for _, p := range idx.Packages {
			rp := RepositoryPackage{Package: p, State: "available"}
			version, installed := repos[i].Installed[p.ID]
			switch {
			case existing[p.ID] && installed:
				rp.State, rp.Installed = "installed", version
				if version != p.Version {
					rp.State = "update"
				}
			case existing[p.ID]:
				rp.State = "replace"
			}
			res = append(res, rp)
		}
		return res, nil
	})

	// installRepositoryPackage installs or updates a package. If anything fails, the installed version
	// is kept.
	bind.MustBind(route, "/installRepositoryPackage", func(id string, packageID string) error {
		installMu.Lock()
		defer installMu.Unlock()

		mu.Lock()
		repos, err := load()
		mu.Unlock()
		if err != nil {
			return err
		}
		i, err := find(repos, id)
		if err != nil {
			return err
		}
		c, err := client(repos[i].Repository)
		if err != nil {
			return err
		}
		idx, err := c.FetchIndex(context.Background())
		if err != nil {
			return err
		}
		p, ok := idx.Find(packageID)
		if !ok {
			return fmt.Errorf("the repository doesn't offer %s any more", packageID)
		}
		pkg, err := c.Download(context.Background(), idx, p)
		if err != nil {
			return err
		}
		if err := installPackage(db, pkg); err != nil {
			return err
		}

		mu.Lock()
		defer mu.Unlock()
		if repos, err = load(); err != nil {
			return err
		}
		if i, err = find(repos, id); err != nil {
			return nil // removed during the install
		}
		if repos[i].Installed == nil {
			repos[i].Installed = map[string]string{}
		}
		repos[i].Installed[p.ID] = p.Version
		return save(repos)
	})
}
