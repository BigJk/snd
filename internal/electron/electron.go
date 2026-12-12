// Package electron runs the Sales & Dungeons desktop shell.
//
// It downloads (and verifies) the requested Electron release on first start, writes a small
// embedded main-process script next to it and launches Electron with it. The Go side controls
// Electron through newline-delimited JSON over a local TCP connection: open windows, focus the
// main window and quit. See app/main.js for the Electron side.
//
// This replaces go-astilectron, which is no longer maintained and offered far more than S&D uses.
package electron

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed app/main.js app/package.json app/electron-remote-*.tgz
var appFiles embed.FS

// Options configures the desktop shell.
type Options struct {
	// Version is the Electron version to use, e.g. "45.7.0".
	Version string
	// Dir is the base directory. Electron and the app files are stored in Dir/vendor.
	Dir string
	// AppName is shown in window titles, the macOS dock and menu bar.
	AppName string
	// Icon is a PNG used as window icon on Linux and Windows.
	Icon string
	// IconDarwin is an .icns file used as app icon on macOS.
	IconDarwin string
	// URL is loaded in the main window.
	URL string
	// Width and Height of the main window.
	Width, Height int
	// DevTools opens the developer tools of the main window.
	DevTools bool
	// Switches are Chromium command line switches, e.g. "--disable-http-cache".
	Switches []string
	// Output receives Electron's stdout/stderr. Defaults to io.Discard.
	Output io.Writer
	// Logf receives progress messages. Optional.
	Logf func(format string, args ...any)
}

func (o Options) vendorDir() string {
	return filepath.Join(o.Dir, "vendor")
}

// NeedsDownload reports whether Start will have to download Electron first.
func NeedsDownload(o Options) bool {
	asset, err := assetName(o.Version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(o.vendorDir(), strings.TrimSuffix(asset, ".zip"), completeMarker))
	return err != nil
}

// Launcher is a running Electron instance.
type Launcher struct {
	cmd  *exec.Cmd
	conn net.Conn

	writeMu sync.Mutex
	done    chan struct{}
	waitErr error
}

type message struct {
	Type    string `json:"type"`
	Token   string `json:"token,omitempty"`
	Message string `json:"message,omitempty"`
	URL     string `json:"url,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

// config is passed to app/main.js.
type config struct {
	AppName    string     `json:"appName"`
	Icon       string     `json:"icon,omitempty"`
	DevTools   bool       `json:"devTools"`
	Switches   []string   `json:"switches"`
	MainWindow mainWindow `json:"mainWindow"`
}

type mainWindow struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Start provisions Electron if needed, launches it and waits until the main window is created.
func Start(ctx context.Context, o Options) (*Launcher, error) {
	if o.Output == nil {
		o.Output = io.Discard
	}
	logf := o.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}

	electronDir, err := provisionElectron(ctx, o, runtime.GOOS, runtime.GOARCH, logf)
	if err != nil {
		return nil, fmt.Errorf("provisioning electron: %w", err)
	}

	appDir := filepath.Join(o.vendorDir(), "app")
	if err := writeAppFiles(appDir); err != nil {
		return nil, fmt.Errorf("writing electron app files: %w", err)
	}

	return launch(ctx, executablePath(electronDir, runtime.GOOS, o.AppName), []string{appDir}, o, logf)
}

// launch starts the Electron executable and performs the handshake.
func launch(ctx context.Context, executable string, args []string, o Options, logf func(string, ...any)) (*Launcher, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()

	token, err := randomToken()
	if err != nil {
		return nil, err
	}

	cfg, err := json.Marshal(config{
		AppName:  o.AppName,
		Icon:     absOrEmpty(o.Icon),
		DevTools: o.DevTools,
		Switches: o.Switches,
		MainWindow: mainWindow{
			URL:    o.URL,
			Width:  o.Width,
			Height: o.Height,
		},
	})
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(executable, args...)
	cmd.Stdout = o.Output
	cmd.Stderr = o.Output
	cmd.Env = append(os.Environ(),
		"SND_ELECTRON_PORT="+strconv.Itoa(ln.Addr().(*net.TCPAddr).Port),
		"SND_ELECTRON_TOKEN="+token,
		"SND_ELECTRON_CONFIG="+string(cfg),
	)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting electron: %w", err)
	}

	l := &Launcher{cmd: cmd, done: make(chan struct{})}
	go func() {
		l.waitErr = cmd.Wait()
		close(l.done)
	}()

	if err := l.handshake(ctx, ln, token, logf); err != nil {
		_ = cmd.Process.Kill()
		<-l.done
		return nil, err
	}
	return l, nil
}

// handshake accepts Electron's connection, checks the token and waits for the main window.
func (l *Launcher) handshake(ctx context.Context, ln net.Listener, token string, logf func(string, ...any)) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	type accepted struct {
		conn net.Conn
		err  error
	}
	acc := make(chan accepted, 1)
	go func() {
		conn, err := ln.Accept()
		acc <- accepted{conn, err}
	}()

	select {
	case a := <-acc:
		if a.err != nil {
			return a.err
		}
		l.conn = a.conn
	case <-l.done:
		return fmt.Errorf("electron exited before connecting: %v", l.waitErr)
	case <-ctx.Done():
		return errors.New("timed out waiting for electron to connect")
	}

	ready := make(chan error, 1)
	go l.readLoop(token, ready, logf)

	select {
	case err := <-ready:
		return err
	case <-l.done:
		return fmt.Errorf("electron exited during startup: %v", l.waitErr)
	case <-ctx.Done():
		_ = l.conn.Close()
		return errors.New("timed out waiting for electron to become ready")
	}
}

func (l *Launcher) readLoop(token string, ready chan<- error, logf func(string, ...any)) {
	scanner := bufio.NewScanner(l.conn)
	authenticated := false
	signal := func(err error) {
		if ready != nil {
			ready <- err
			ready = nil
		}
	}
	for scanner.Scan() {
		var msg message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			logf("electron: invalid message: %v", err)
			continue
		}
		if !authenticated {
			if msg.Type != "hello" || msg.Token != token {
				signal(errors.New("electron connection failed authentication"))
				_ = l.conn.Close()
				return
			}
			authenticated = true
			continue
		}
		switch msg.Type {
		case "ready":
			signal(nil)
		case "error":
			logf("electron: %s", msg.Message)
		}
	}
	signal(errors.New("electron connection closed during startup"))
}

func (l *Launcher) send(msg message) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	_, err = l.conn.Write(append(b, '\n'))
	return err
}

// OpenWindow opens an additional window, e.g. for a print preview. url may be a data: URL.
func (l *Launcher) OpenWindow(url string, width, height int) error {
	return l.send(message{Type: "openWindow", URL: url, Width: width, Height: height})
}

// Focus restores and focuses the main window.
func (l *Launcher) Focus() error {
	return l.send(message{Type: "focus"})
}

// Wait blocks until Electron exits, e.g. because the user closed all windows.
func (l *Launcher) Wait() error {
	<-l.done
	return l.waitErr
}

// Close asks Electron to quit and kills it if it doesn't within a few seconds.
func (l *Launcher) Close() {
	_ = l.send(message{Type: "quit"})
	select {
	case <-l.done:
	case <-time.After(5 * time.Second):
		_ = l.cmd.Process.Kill()
		<-l.done
	}
	_ = l.conn.Close()
}

// writeAppFiles writes main.js, package.json and the @electron/remote package into dir.
// It runs on every start so the files always match the binary.
func writeAppFiles(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"main.js", "package.json"} {
		b, err := appFiles.ReadFile("app/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
	}

	tgzs, err := appFiles.ReadDir("app")
	if err != nil {
		return err
	}
	for _, e := range tgzs {
		if !strings.HasPrefix(e.Name(), "electron-remote-") {
			continue
		}
		b, err := appFiles.ReadFile("app/" + e.Name())
		if err != nil {
			return err
		}
		remoteDir := filepath.Join(dir, "node_modules", "@electron", "remote")
		if err := os.RemoveAll(remoteDir); err != nil {
			return err
		}
		return extractNpmTarball(b, remoteDir)
	}
	return errors.New("embedded @electron/remote package missing")
}

// extractNpmTarball unpacks an npm package tarball (files are prefixed with "package/") into dst.
func extractNpmTarball(tgz []byte, dst string) error {
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(h.Name)
		rel, ok := strings.CutPrefix(name, "package/")
		if !ok || rel == "" || strings.HasPrefix(rel, "../") {
			return fmt.Errorf("unexpected file in npm tarball: %s", h.Name)
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
	}
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func absOrEmpty(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
