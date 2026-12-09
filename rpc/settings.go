package rpc

import (
	"slices"

	"github.com/BigJk/snd"
	"github.com/BigJk/snd/database"
	"github.com/BigJk/snd/rpc/bind"
	"github.com/labstack/echo/v4"
)

func RegisterSettings(route *echo.Group, db database.Database) {
	bind.MustBind(route, "/getSettings", db.GetSettings)
	bind.MustBind(route, "/saveSettings", func(settings snd.Settings) error {
		old, err := db.GetSettings()
		if err := db.SaveSettings(settings); err != nil {
			return err
		}
		// The public package lists are cached for 30 minutes. Clear the cache when lists were added
		// or removed, so the workshop shows them right away.
		if err != nil || !slices.Equal(old.PackageRepos, settings.PackageRepos) {
			rpcCache.Flush()
		}
		return nil
	})
}
