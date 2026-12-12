package electron

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAssetName(t *testing.T) {
	cases := map[[2]string]string{
		{"darwin", "arm64"}:  "electron-v45.7.0-darwin-arm64.zip",
		{"darwin", "amd64"}:  "electron-v45.7.0-darwin-x64.zip",
		{"linux", "amd64"}:   "electron-v45.7.0-linux-x64.zip",
		{"windows", "amd64"}: "electron-v45.7.0-win32-x64.zip",
		{"windows", "arm64"}: "electron-v45.7.0-win32-arm64.zip",
	}
	for in, want := range cases {
		got, err := assetName("45.7.0", in[0], in[1])
		if err != nil || got != want {
			t.Errorf("assetName(%v) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range [][2]string{{"linux", "386"}, {"linux", "arm"}, {"freebsd", "amd64"}} {
		if _, err := assetName("45.7.0", in[0], in[1]); err == nil {
			t.Errorf("assetName(%v) should fail", in)
		}
	}
}

func TestExecutablePath(t *testing.T) {
	if got := executablePath("d", "darwin", "SND"); got != filepath.Join("d", "SND.app", "Contents", "MacOS", "SND") {
		t.Error(got)
	}
	if got := executablePath("d", "windows", "SND"); got != filepath.Join("d", "electron.exe") {
		t.Error(got)
	}
	if got := executablePath("d", "linux", "SND"); got != filepath.Join("d", "electron") {
		t.Error(got)
	}
}

func TestExpectedChecksum(t *testing.T) {
	shasums := []byte("aaaa *electron-v1.0.0-linux-x64.zip\nBBBB *electron-v1.0.0-darwin-arm64.zip\n")
	if got, err := expectedChecksum(shasums, "electron-v1.0.0-darwin-arm64.zip"); err != nil || got != "bbbb" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := expectedChecksum(shasums, "electron-v1.0.0-win32-x64.zip"); err == nil {
		t.Error("expected error for missing asset")
	}
}

type zipEntry struct {
	name, body string
	mode       os.FileMode
}

func writeZip(t *testing.T, entries []zipEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		fw, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUnzip(t *testing.T) {
	src := writeZip(t, []zipEntry{
		{name: "App.framework/Versions/A/lib", body: "binary", mode: 0o755},
		{name: "App.framework/Versions/Current", body: "A", mode: os.ModeSymlink | 0o777},
		{name: "App.framework/lib", body: "Versions/Current/lib", mode: os.ModeSymlink | 0o777},
		{name: "readme.txt", body: "hi", mode: 0o644},
	})
	dst := filepath.Join(t.TempDir(), "out")
	if err := unzip(src, dst); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(dst, "App.framework", "lib"))
	if err != nil || string(b) != "binary" {
		t.Fatalf("reading through symlinks: %q, %v", b, err)
	}
	if link, err := os.Readlink(filepath.Join(dst, "App.framework", "Versions", "Current")); err != nil || link != "A" {
		t.Errorf("symlink not preserved: %q, %v", link, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dst, "App.framework", "Versions", "A", "lib"))
		if err != nil || info.Mode().Perm()&0o100 == 0 {
			t.Errorf("executable bit lost: %v, %v", info.Mode(), err)
		}
	}
}

func TestUnzipRejectsEscapes(t *testing.T) {
	for name, entries := range map[string][]zipEntry{
		"path":     {{name: "../evil", body: "x", mode: 0o644}},
		"symlink":  {{name: "link", body: "../../etc", mode: os.ModeSymlink | 0o777}},
		"absolute": {{name: "link", body: "/etc/passwd", mode: os.ModeSymlink | 0o777}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := unzip(writeZip(t, entries), filepath.Join(t.TempDir(), "out")); err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestDownloadVerifiesChecksum(t *testing.T) {
	payload := []byte("pretend this is electron")
	sum := sha256.Sum256(payload)
	good := hex.EncodeToString(sum[:])

	for name, shasum := range map[string]string{"ok": good, "mismatch": strings.Repeat("0", 64)} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1.0.0/SHASUMS256.txt":
					fmt.Fprintf(w, "%s *electron-v1.0.0-linux-x64.zip\n", shasum)
				case "/v1.0.0/electron-v1.0.0-linux-x64.zip":
					_, _ = w.Write(payload)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			defer func(old string) { releaseBaseURL = old }(releaseBaseURL)
			releaseBaseURL = srv.URL

			err := download(context.Background(), "1.0.0", "electron-v1.0.0-linux-x64.zip", filepath.Join(t.TempDir(), "e.zip"), t.Logf)
			if name == "ok" && err != nil {
				t.Fatal(err)
			}
			if name == "mismatch" && (err == nil || !strings.Contains(err.Error(), "checksum mismatch")) {
				t.Fatalf("expected checksum mismatch, got %v", err)
			}
		})
	}
}

// slowServer serves a valid release whose zip body arrives in two parts with a pause in between.
func slowServer(t *testing.T, pause time.Duration) *httptest.Server {
	payload := []byte("pretend this is electron")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0.0/SHASUMS256.txt":
			fmt.Fprintf(w, "%s *electron-v1.0.0-linux-x64.zip\n", hex.EncodeToString(sum[:]))
		case "/v1.0.0/electron-v1.0.0-linux-x64.zip":
			_, _ = w.Write(payload[:5])
			w.(http.Flusher).Flush()
			select {
			case <-time.After(pause):
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write(payload[5:])
		}
	}))
	t.Cleanup(srv.Close)
	defer func(old string) { t.Cleanup(func() { releaseBaseURL = old }) }(releaseBaseURL)
	releaseBaseURL = srv.URL
	return srv
}

func TestDownloadIgnoresDefaultClientTimeout(t *testing.T) {
	// The server package sets a 2s global timeout on http.DefaultClient.
	defer func(old time.Duration) { http.DefaultClient.Timeout = old }(http.DefaultClient.Timeout)
	http.DefaultClient.Timeout = 50 * time.Millisecond

	slowServer(t, 300*time.Millisecond)
	if err := download(context.Background(), "1.0.0", "electron-v1.0.0-linux-x64.zip", filepath.Join(t.TempDir(), "e.zip"), t.Logf); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadAbortsWhenStalled(t *testing.T) {
	defer func(old time.Duration) { stallTimeout = old }(stallTimeout)
	stallTimeout = 200 * time.Millisecond

	slowServer(t, 10*time.Second)
	start := time.Now()
	err := download(context.Background(), "1.0.0", "electron-v1.0.0-linux-x64.zip", filepath.Join(t.TempDir(), "e.zip"), t.Logf)
	if err == nil || !strings.Contains(err.Error(), "no data received") {
		t.Fatalf("expected stall error, got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("stall detection took %s", time.Since(start))
	}
}

func TestFinishDarwin(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Electron.app", "Contents")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(app, "Info.plist"), "<key>CFBundleName</key><string>Electron</string>")
	write(filepath.Join(app, "MacOS", "Electron"), "bin")
	write(filepath.Join(app, "Resources", "electron.icns"), "default icon")
	for _, h := range darwinHelpers {
		write(filepath.Join(app, "Frameworks", h+".app", "Contents", "Info.plist"), "<string>"+h+"</string>")
		write(filepath.Join(app, "Frameworks", h+".app", "Contents", "MacOS", h), "bin")
	}
	icon := filepath.Join(dir, "icon.icns")
	write(icon, "custom icon")

	if err := finishDarwin(dir, "SND", icon); err != nil {
		t.Fatal(err)
	}

	contents := filepath.Join(dir, "SND.app", "Contents")
	expect := map[string]string{
		filepath.Join(contents, "Info.plist"):                 "<key>CFBundleName</key><string>SND</string>",
		filepath.Join(contents, "MacOS", "SND"):               "bin",
		filepath.Join(contents, "Resources", "electron.icns"): "custom icon",
		filepath.Join(contents, "Frameworks", "SND Helper (Renderer).app", "Contents", "MacOS", "SND Helper (Renderer)"): "bin",
		filepath.Join(contents, "Frameworks", "SND Helper (GPU).app", "Contents", "Info.plist"):                          "<string>SND Helper (GPU)</string>",
	}
	for path, want := range expect {
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Errorf("%s: got %q, %v; want %q", path, b, err, want)
		}
	}
	if got := executablePath(dir, "darwin", "SND"); !fileExists(got) {
		t.Errorf("executable %s missing", got)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestRemoveStale(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"astilectron", "astilectron-v0.0.1.zip", "status.json", "electron-darwin-arm64", "electron-darwin-arm64-v21.0.0.zip", // astilectron leftovers
		"electron-v44.0.0-darwin-arm64",         // older version of ours
		"electron-v45.7.0-darwin-arm64",         // current
		"electron-v44.0.0-linux-x64",            // other platform, keep
		"app",                                   // our app files, keep
		"electron-v45.7.0-darwin-arm64.staging", // in-progress staging dir is cleaned by provisioning itself
	}
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	removeStale(dir, "electron-v45.7.0-darwin-arm64", "darwin", "arm64", func(string, ...any) {})

	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := "app,electron-v44.0.0-linux-x64,electron-v45.7.0-darwin-arm64,electron-v45.7.0-darwin-arm64.staging"
	if got := strings.Join(left, ","); got != want {
		t.Errorf("left %s, want %s", got, want)
	}
}

// The embedded @electron/remote tarball must be the exact npm release. Update both together:
// `npm pack @electron/remote@<version>` and `npm view @electron/remote@<version> dist.integrity`.
const remoteIntegrity = "sha512-5NMDIu9VYoikv5isuGHnuB6Hm3IKWasEvbDxgPYs8yrCICxLiOaucocFz9tYQEokyrqZce6avBFXj0SXuowSiw=="

func TestWriteAppFiles(t *testing.T) {
	b, err := appFiles.ReadFile("app/electron-remote-2.1.4.tgz")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha512.Sum512(b)
	if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); got != remoteIntegrity {
		t.Fatalf("embedded @electron/remote integrity %s, want %s", got, remoteIntegrity)
	}

	dir := t.TempDir()
	if err := writeAppFiles(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"main.js", "package.json",
		"node_modules/@electron/remote/package.json",
		"node_modules/@electron/remote/main/index.js",
		"node_modules/@electron/remote/renderer/index.js",
		"node_modules/@electron/remote/dist/src/main/server.js",
	} {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(p))) {
			t.Errorf("%s missing", p)
		}
	}
}

// TestHelperProcess acts as a fake Electron for TestLaunch. It speaks the same protocol as app/main.js.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("SND_FAKE_ELECTRON") == "" {
		t.Skip("helper process")
	}
	port, _ := strconv.Atoi(os.Getenv("SND_ELECTRON_PORT"))
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		os.Exit(2)
	}
	token := os.Getenv("SND_ELECTRON_TOKEN")
	if os.Getenv("SND_FAKE_ELECTRON") == "badtoken" {
		token = "wrong"
	}
	fmt.Fprintf(conn, `{"type":"hello","token":%q}`+"\n", token)

	var cfg config
	_ = json.Unmarshal([]byte(os.Getenv("SND_ELECTRON_CONFIG")), &cfg)
	fmt.Fprintln(conn, `{"type":"ready"}`)

	log, _ := os.Create(os.Getenv("SND_FAKE_LOG"))
	fmt.Fprintf(log, "config %s %dx%d\n", cfg.MainWindow.URL, cfg.MainWindow.Width, cfg.MainWindow.Height)
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		var msg message
		_ = json.Unmarshal(scanner.Bytes(), &msg)
		fmt.Fprintf(log, "%s %s %d %d\n", msg.Type, msg.URL, msg.Width, msg.Height)
		if msg.Type == "quit" {
			_ = log.Close()
			os.Exit(0)
		}
	}
	os.Exit(3)
}

func TestLaunch(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "fake.log")
	t.Setenv("SND_FAKE_ELECTRON", "1")
	t.Setenv("SND_FAKE_LOG", logPath)

	o := Options{URL: "http://127.0.0.1:7123", Width: 1600, Height: 920, Output: io.Discard}
	l, err := launch(context.Background(), os.Args[0], []string{"-test.run=^TestHelperProcess$"}, o, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.OpenWindow("data:image/png;base64,AAAA", 300, 200); err != nil {
		t.Fatal(err)
	}
	if err := l.Focus(); err != nil {
		t.Fatal(err)
	}

	closed := make(chan struct{})
	go func() { l.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return")
	}
	if err := l.Wait(); err != nil {
		t.Fatalf("fake electron exited with %v", err)
	}

	b, _ := os.ReadFile(logPath)
	want := "config http://127.0.0.1:7123 1600x920\nopenWindow data:image/png;base64,AAAA 300 200\nfocus  0 0\nquit  0 0\n"
	if string(b) != want {
		t.Errorf("fake electron saw:\n%s\nwant:\n%s", b, want)
	}
}

func TestLaunchRejectsBadToken(t *testing.T) {
	t.Setenv("SND_FAKE_ELECTRON", "badtoken")
	t.Setenv("SND_FAKE_LOG", filepath.Join(t.TempDir(), "fake.log"))
	_, err := launch(context.Background(), os.Args[0], []string{"-test.run=^TestHelperProcess$"}, Options{Output: io.Discard}, t.Logf)
	if err == nil || !strings.Contains(err.Error(), "authentication") {
		t.Fatalf("expected authentication error, got %v", err)
	}
}
