package rpc

import (
	"testing"

	"github.com/BigJk/snd/database/memory"
	"github.com/labstack/echo/v4"
)

func TestSaveSettingsClearsCachedPackageLists(t *testing.T) {
	db := memory.New()
	e := echo.New()
	RegisterSettings(e.Group("/api"), db)
	rpc := rpcClient{t: t, e: e}

	save := func(lists ...string) bool {
		rpcCache.Set("cached", []byte("[]"), 0)
		settings, _ := db.GetSettings()
		settings.PackageRepos = lists
		rpc.mustCall(nil, "saveSettings", settings)
		_, cached := rpcCache.Get("cached")
		return !cached
	}

	if !save("https://example.com/a.json") {
		t.Error("adding a list must clear the cache")
	}
	if save("https://example.com/a.json") {
		t.Error("saving other settings must keep the cache")
	}
	if !save() {
		t.Error("removing a list must clear the cache")
	}
}
