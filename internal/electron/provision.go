package electron

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// releaseBaseURL is where Electron publishes its release assets. Variable so tests can point it at a local server.
var releaseBaseURL = "https://github.com/electron/electron/releases/download"

// platform maps Go's GOOS/GOARCH to the names Electron uses in its release asset names.
func platform(goos, goarch string) (string, string, error) {
	var eos, arch string
	switch goos {
	case "darwin", "linux":
		eos = goos
	case "windows":
		eos = "win32"
	default:
		return "", "", fmt.Errorf("electron is not available for %s", goos)
	}
	switch goarch {
	case "amd64":
		arch = "x64"
	case "arm64":
		arch = "arm64"
	default:
		return "", "", fmt.Errorf("electron is not available for %s/%s", goos, goarch)
	}
	return eos, arch, nil
}

// assetName returns the release asset name, e.g. "electron-v45.7.0-darwin-arm64.zip".
func assetName(version, goos, goarch string) (string, error) {
	eos, arch, err := platform(goos, goarch)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("electron-v%s-%s-%s.zip", version, eos, arch), nil
}

// executablePath returns the path of the Electron executable inside an unpacked distribution.
func executablePath(dir, goos, appName string) string {
	switch goos {
	case "darwin":
		name := darwinBundleName(appName)
		return filepath.Join(dir, name+".app", "Contents", "MacOS", name)
	case "windows":
		return filepath.Join(dir, "electron.exe")
	default:
		return filepath.Join(dir, "electron")
	}
}

func darwinBundleName(appName string) string {
	if appName == "" {
		return "Electron"
	}
	return appName
}

// expectedChecksum looks up the SHA-256 of asset in the contents of a SHASUMS256.txt file.
func expectedChecksum(shasums []byte, asset string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(shasums))
	for scanner.Scan() {
		// Format: "<hex sha256> *<file name>"
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s in SHASUMS256.txt", asset)
}

// httpClient is our own client: the server package sets a short global http.DefaultClient timeout,
// which a ~100 MB download can't meet. Stalls are caught by stallTimeout instead.
var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	},
}

// stallTimeout aborts a download if no data arrived for this long.
var stallTimeout = 60 * time.Second

func httpGet(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return res, nil
}

// download fetches the Electron zip for the given version into dst and verifies it against
// the SHASUMS256.txt published with the release.
func download(ctx context.Context, version, asset, dst string, logf func(string, ...any)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	base := fmt.Sprintf("%s/v%s/", releaseBaseURL, version)

	res, err := httpGet(ctx, base+"SHASUMS256.txt")
	if err != nil {
		return fmt.Errorf("downloading checksums: %w", err)
	}
	shasums, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		return fmt.Errorf("downloading checksums: %w", err)
	}
	want, err := expectedChecksum(shasums, asset)
	if err != nil {
		return err
	}

	res, err = httpGet(ctx, base+asset)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", asset, err)
	}
	defer res.Body.Close()

	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	hash := sha256.New()
	body := &progressReader{r: res.Body, total: res.ContentLength, logf: logf, lastRead: time.Now()}
	stop := body.watch(cancel)
	_, err = io.Copy(io.MultiWriter(f, hash), body)
	stop()
	if err != nil {
		_ = f.Close()
		if body.stalled.Load() {
			err = fmt.Errorf("no data received for %s", stallTimeout)
		}
		return fmt.Errorf("downloading %s: %w", asset, err)
	}
	if err := f.Close(); err != nil {
		return err
	}

	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset, got, want)
	}
	return nil
}

// progressReader logs download progress every 10% and detects stalled downloads.
type progressReader struct {
	r        io.Reader
	total    int64
	read     int64
	logf     func(string, ...any)
	lastPct  int64
	mu       sync.Mutex
	lastRead time.Time
	stalled  atomic.Bool
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.mu.Lock()
		p.lastRead = time.Now()
		p.mu.Unlock()
		p.read += int64(n)
		if p.total > 0 {
			if pct := p.read * 100 / p.total; pct/10 > p.lastPct/10 {
				p.lastPct = pct
				p.logf("downloading Electron: %d%% of %d MB", pct, p.total>>20)
			}
		}
	}
	return n, err
}

// watch cancels the download if no data arrives for stallTimeout. The returned func stops watching.
func (p *progressReader) watch(cancel context.CancelFunc) func() {
	timeout := stallTimeout
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(timeout / 10)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				p.mu.Lock()
				idle := time.Since(p.lastRead)
				p.mu.Unlock()
				if idle > timeout {
					p.stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

var darwinPlistAppName = regexp.MustCompile(`<string>Electron`)

// darwinHelpers are the helper apps inside Electron.app/Contents/Frameworks.
var darwinHelpers = []string{"Electron Helper", "Electron Helper (Renderer)", "Electron Helper (Plugin)", "Electron Helper (GPU)"}

// finishDarwin brands the unpacked Electron.app: custom icon, app name in the Info.plist files
// and renamed bundle, executable and helper apps (so the dock and menu bar show the app name).
// This mirrors what go-astilectron did.
func finishDarwin(dir, appName, iconPath string) error {
	app := filepath.Join(dir, "Electron.app")

	if iconPath != "" {
		icon, err := os.ReadFile(iconPath)
		if err != nil {
			return fmt.Errorf("reading icon: %w", err)
		}
		// Replaces Electron's default icon.
		if err := os.WriteFile(filepath.Join(app, "Contents", "Resources", "electron.icns"), icon, 0o644); err != nil {
			return fmt.Errorf("writing icon: %w", err)
		}
	}

	if appName == "" {
		return nil
	}

	plists := []string{filepath.Join(app, "Contents", "Info.plist")}
	for _, helper := range darwinHelpers {
		plists = append(plists, filepath.Join(app, "Contents", "Frameworks", helper+".app", "Contents", "Info.plist"))
	}
	for _, plist := range plists {
		b, err := os.ReadFile(plist)
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := os.WriteFile(plist, darwinPlistAppName.ReplaceAll(b, []byte("<string>"+appName)), 0o644); err != nil {
			return err
		}
	}

	// Rename inner parts first, then the bundle itself.
	frameworks := filepath.Join(app, "Contents", "Frameworks")
	for _, helper := range darwinHelpers {
		renamed := strings.Replace(helper, "Electron", appName, 1)
		helperApp := filepath.Join(frameworks, helper+".app")
		if _, err := os.Stat(helperApp); os.IsNotExist(err) {
			continue
		}
		if err := os.Rename(filepath.Join(helperApp, "Contents", "MacOS", helper), filepath.Join(helperApp, "Contents", "MacOS", renamed)); err != nil {
			return err
		}
		if err := os.Rename(helperApp, filepath.Join(frameworks, renamed+".app")); err != nil {
			return err
		}
	}
	if err := os.Rename(filepath.Join(app, "Contents", "MacOS", "Electron"), filepath.Join(app, "Contents", "MacOS", appName)); err != nil {
		return err
	}
	return os.Rename(app, filepath.Join(dir, appName+".app"))
}

// completeMarker is written last into a provisioned Electron directory.
const completeMarker = ".snd-complete"

// provisionElectron makes sure the requested Electron version is unpacked in vendorDir and returns its directory.
func provisionElectron(ctx context.Context, o Options, goos, goarch string, logf func(string, ...any)) (string, error) {
	asset, err := assetName(o.Version, goos, goarch)
	if err != nil {
		return "", err
	}
	target := filepath.Join(o.vendorDir(), strings.TrimSuffix(asset, ".zip"))

	if _, err := os.Stat(filepath.Join(target, completeMarker)); err == nil {
		return target, nil
	}

	if err := os.MkdirAll(o.vendorDir(), 0o755); err != nil {
		return "", err
	}

	logf("downloading Electron v%s (first start or update, this may take a while)", o.Version)

	zipPath := filepath.Join(o.vendorDir(), asset+".download")
	defer os.Remove(zipPath)
	if err := download(ctx, o.Version, asset, zipPath, logf); err != nil {
		return "", err
	}

	// Unpack into a staging directory so an interrupted start never leaves a half-provisioned target.
	staging := target + ".staging"
	_ = os.RemoveAll(staging)
	defer os.RemoveAll(staging)
	if err := unzip(zipPath, staging); err != nil {
		return "", fmt.Errorf("unpacking %s: %w", asset, err)
	}
	if goos == "darwin" {
		if err := finishDarwin(staging, o.AppName, o.IconDarwin); err != nil {
			return "", fmt.Errorf("preparing Electron.app: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(staging, completeMarker), []byte(o.Version), 0o644); err != nil {
		return "", err
	}

	_ = os.RemoveAll(target)
	if err := os.Rename(staging, target); err != nil {
		return "", err
	}

	removeStale(o.vendorDir(), filepath.Base(target), goos, goarch, logf)
	logf("Electron v%s ready", o.Version)
	return target, nil
}

// removeStale deletes Electron versions we no longer use and leftovers of the previous
// go-astilectron based setup, which shared the same vendor directory.
func removeStale(vendorDir, keep, goos, goarch string, logf func(string, ...any)) {
	entries, err := os.ReadDir(vendorDir)
	if err != nil {
		return
	}
	eos, arch, _ := platform(goos, goarch)
	plat := regexp.QuoteMeta(eos + "-" + arch)
	stale := []*regexp.Regexp{
		// Leftovers of the go-astilectron setup.
		regexp.MustCompile(`^status\.json$`),
		regexp.MustCompile(`^astilectron(-v[^/]*\.zip)?$`),
		regexp.MustCompile(`^electron-` + plat + `(-v[^/]*\.zip)?$`),
		// Older versions provisioned by us.
		regexp.MustCompile(`^electron-v[0-9][^/]*-` + plat + `$`),
	}
	for _, e := range entries {
		name := e.Name()
		if name == keep || !matchesAny(stale, name) {
			continue
		}
		if err := removeAll(filepath.Join(vendorDir, name)); err != nil {
			logf("could not remove old Electron files %s: %v", name, err)
		} else {
			logf("removed old Electron files %s", name)
		}
	}
}

func matchesAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

var removeAll = os.RemoveAll
