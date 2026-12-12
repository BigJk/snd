package rpc

import (
	"fmt"
	"time"

	"github.com/BigJk/snd/internal/database"
	"github.com/BigJk/snd/internal/git"
	"github.com/BigJk/snd/internal/rpc/bind"
	"github.com/labstack/echo/v4"
)

// This is the official repository for snd packages.
const officialRepo = "https://raw.githubusercontent.com/BigJk/snd-package-repo/v2/packages.json"

func RegisterGit(route *echo.Group, db database.Database) {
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

	bind.MustBind(route, "/getRepo", git.GetRepo, cacheRpcFunction(time.Minute*30))

	bind.MustBind(route, "/getPackages", func(url string, tag map[string]interface{}) ([]git.Package, error) {
		commitTime, _ := time.Parse(time.RFC3339, tag["date"].(string))

		packages, err := git.Repo{
			URL: url,
		}.Fetch(git.Tag{
			Hash: tag["hash"].(string),
			Name: tag["name"].(string),
			Date: commitTime,
		})
		if err != nil {
			return nil, err
		}

		for i := range packages {
			packages[i].Entries = nil
		}

		return packages, nil
	}, cacheRpcFunction(time.Minute*30))

	bind.MustBind(route, "/importPackage", func(url string, tag map[string]interface{}, id string) error {
		commitTime, _ := time.Parse(time.RFC3339, tag["date"].(string))

		packages, err := git.Repo{
			URL: url,
		}.Fetch(git.Tag{
			Hash: tag["hash"].(string),
			Name: tag["name"].(string),
			Date: commitTime,
		})
		if err != nil {
			return err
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
