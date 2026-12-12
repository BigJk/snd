package rpc

import (
	"errors"
	"fmt"
	"time"

	"github.com/BigJk/snd/database"
	"github.com/BigJk/snd/git"
	"github.com/BigJk/snd/rpc/bind"
	"github.com/BigJk/snd/secrets"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/labstack/echo/v4"
)

// This is the official repository for snd packages.
const officialRepo = "https://raw.githubusercontent.com/BigJk/snd-package-repo/v2/packages.json"

// gitError explains authentication errors. Private repositories need a credential in the package sources.
func gitError(url string, auth transport.AuthMethod, err error) error {
	if !errors.Is(err, transport.ErrAuthenticationRequired) && !errors.Is(err, transport.ErrAuthorizationFailed) {
		return err
	}
	if auth == nil {
		return fmt.Errorf("%s requires a credential, add it as a git repository in the package sources", url)
	}
	return fmt.Errorf("%s rejected the credential", url)
}

// RegisterGit registers the RPCs for git package repositories. Private repositories use the credential
// of the matching git repository in the package sources, which is kept in store.
func RegisterGit(route *echo.Group, db database.Database, store secrets.Store) {
	bind.MustBind(route, "/getPublicPackages", func() ([]git.PublicList, error) {
		set, err := db.GetSettings()
		if err != nil {
			return nil, err
		}

		packageRepos := append([]string{officialRepo}, set.PackageRepos...)

		var publics []git.PublicList
		for i := range packageRepos {
			if pub, err := git.GetPackages(packageRepos[i]); err == nil {
				publics = append(publics, pub)
			}
		}

		return publics, nil
	}, cacheRpcFunction(time.Minute*30))

	bind.MustBind(route, "/getRepo", func(url string) (git.Repo, error) {
		auth, err := gitAuth(db, store, url)
		if err != nil {
			return git.Repo{}, err
		}
		repo, err := git.GetRepo(url, auth)
		return repo, gitError(url, auth, err)
	}, cacheRpcFunction(time.Minute*30))

	bind.MustBind(route, "/getPackages", func(url string, tag map[string]interface{}) ([]git.Package, error) {
		commitTime, _ := time.Parse(time.RFC3339, tag["date"].(string))

		auth, err := gitAuth(db, store, url)
		if err != nil {
			return nil, err
		}
		packages, err := git.Repo{
			URL:  url,
			Auth: auth,
		}.Fetch(git.Tag{
			Hash: tag["hash"].(string),
			Name: tag["name"].(string),
			Date: commitTime,
		})
		if err != nil {
			return nil, gitError(url, auth, err)
		}

		for i := range packages {
			packages[i].Entries = nil
		}

		return packages, nil
	}, cacheRpcFunction(time.Minute*30))

	bind.MustBind(route, "/importPackage", func(url string, tag map[string]interface{}, id string) error {
		commitTime, _ := time.Parse(time.RFC3339, tag["date"].(string))

		auth, err := gitAuth(db, store, url)
		if err != nil {
			return err
		}
		packages, err := git.Repo{
			URL:  url,
			Auth: auth,
		}.Fetch(git.Tag{
			Hash: tag["hash"].(string),
			Name: tag["name"].(string),
			Date: commitTime,
		})
		if err != nil {
			return gitError(url, auth, err)
		}

		for i := range packages {
			if packageID(packages[i]) == id {
				return installPackage(db, packages[i])
			}
		}

		return fmt.Errorf("package %s not found in version %s", id, tag["name"])
	})
}

// packageID returns the id of the template, data source or generator a package contains.
func packageID(pkg git.Package) string {
	switch {
	case pkg.Template != nil:
		return pkg.Template.ID()
	case pkg.DataSource != nil:
		return pkg.DataSource.ID()
	case pkg.Generator != nil:
		return pkg.Generator.ID()
	}
	return ""
}
