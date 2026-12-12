//go:build ELECTRON
// +build ELECTRON

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/BigJk/snd/internal/database"
	"github.com/BigJk/snd/internal/electron"
	"github.com/BigJk/snd/internal/log"
	"github.com/BigJk/snd/internal/printing/preview"
	"github.com/BigJk/snd/internal/rendering"
	"github.com/BigJk/snd/internal/server"
	"github.com/labstack/echo/v4"
)

// Electron version to download on first start. Changing it makes existing installs download the new
// version on their next start (old versions are removed).
var electronVersion = "45.7.0"

var prev preview.Preview

var desktop *electron.Launcher

// This will change the starting routine so that an additional Electron window
// will open with the frontend in it.
func init() {
	startFunc = startElectron
	onAlreadyRunning = func() {
		fmt.Println("ERROR: Sales & Dungeons is already running!")

		// Send GET request to the server to focus the Electron window
		if _, err := http.Get("http://127.0.0.1:7123/api/focusElectron"); err != nil {
			fmt.Println("ERROR: could not focus Electron window:", err)
		}
	}
	serverOptions = append(serverOptions, server.WithPrinter(&prev), server.WithAdditionalRoutes(func(api *echo.Group) {
		api.GET("/focusElectron", func(c echo.Context) error {
			if desktop != nil {
				_ = desktop.Focus()
			}
			return c.NoContent(http.StatusOK)
		})
	}))
}

func startElectron(db database.Database, debug bool) {
	// Writing the preload.js file that is needed for the electron web-view
	if err := os.WriteFile(filepath.Join(sndDataDir, "/preload.js"), []byte(`
// Helper for Sales & Dungeons to let template/generator preview communicate with the main process
const { contextBridge, ipcRenderer } = require("electron");
contextBridge.exposeInMainWorld("api", {
  sendData: (type, data) => {
    ipcRenderer.sendToHost("data", type, JSON.stringify(data));
  },
});`), 0666); err != nil {
		panic(fmt.Errorf("could not write preload.js file: %w", err))
	}

	// Start the S&D Backend in separate go-routine.
	go func() {
		startServer(db, debug)
	}()

	var output io.Writer = io.Discard
	if debug {
		output = os.Stdout
	}

	time.Sleep(time.Millisecond * 500)

	opts := electron.Options{
		Version:    electronVersion,
		Dir:        "./data",
		AppName:    "SND",
		Icon:       firstExisting("./data/icon.png", "./icon.png"),
		IconDarwin: firstExisting("./data/icon.icns", "./icon.icns"),
		URL:        "http://127.0.0.1:7123",
		Width:      1600,
		Height:     920,
		DevTools:   debug,
		Switches:   []string{"--disable-http-cache"},
		Output:     output,
		Logf: func(format string, args ...any) {
			log.Info(fmt.Sprintf(format, args...))
		},
	}

	if isMacAppBundle() {
		// Inside the app bundle we can't write next to the executable.
		opts.Dir = filepath.Join(sndDataDir, "/electron")

		err := os.MkdirAll(opts.Dir, 0o755)
		log.Info("Changed electron provision folder because of app bundle", log.WithValue("path", opts.Dir), log.WithValue("mkdir error", err))

		if electron.NeedsDownload(opts) {
			_ = exec.Command("osascript", "-e", "display dialog \"Thanks for downloading Sales & Dungeons! During the first launch, we're setting things up and downloading dependencies. This may take a few moments. We appreciate your patience!\" buttons {\"OK\"} with title \"Sales & Dungeons First Start\" with icon caution").Run()
		}
	} else {
		_ = os.MkdirAll(opts.Dir, 0o755)
	}

	if electron.NeedsDownload(opts) {
		log.Info("If no window is opening please wait a few seconds for the dependencies to download...")
	}

	var err error
	desktop, err = electron.Start(context.Background(), opts)
	if err != nil {
		panic(err)
	}
	prev.Windows = desktop

	// Wait for interrupt signal to trigger shutdown of application.
	go func() {
		quit := make(chan os.Signal, 1)
		signal.Notify(quit, os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT)
		recvSignal := <-quit

		// Close electron.
		log.Info("interrupt signal received", log.WithValue("signal", recvSignal))
		desktop.Close()
	}()

	// Returns once all windows are closed.
	_ = desktop.Wait()

	log.Info("Shutting down...")

	if err := db.Close(); err != nil {
		_ = log.ErrorUser(err, "could not shutdown database")
	}
	if err := rendering.Shutdown(); err != nil {
		_ = log.ErrorUser(err, "could not shutdown html to image rendering")
	}

	time.Sleep(time.Second * 1)
}

// firstExisting returns the first path that exists, or "" if none does.
func firstExisting(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
