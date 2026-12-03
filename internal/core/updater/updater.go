// Package updater checks GitHub for new releases and installs them.
//
// A release archive (frankenmanager-<os>-<arch>.tar.gz, the names earlier
// releases used) holds a frankenmanager/ directory with the executable and,
// on macOS, FrankenManager.app. Each of its entries replaces its counterpart
// in the install directory (/usr/local/lib/frankenmanager) by renaming: the
// old one is moved aside, put back if anything fails, then removed. Renaming
// entries rather than the whole directory works on Windows too (a running
// .exe can be renamed, not its directory), and never swaps a directory the
// binary merely happens to live in.
package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
	"github.com/leobsst/frankenmanager/internal/version"
)

const (
	// Site is the project domain, asked first. Its redirects point at the
	// GitHub repository (/api/* to https://api.github.com/repos/<repo>/*),
	// so that moving the repository again only changes them, not the
	// releases already installed.
	Site = "https://git.frankenmanager.dev"
	// Repo is the GitHub repository of the releases, asked directly when
	// Site does not answer.
	Repo = "leobsst/frankenmanager"
	// APIURL is the endpoint of the latest release, through Site.
	APIURL = Site + "/api/releases/latest"
	// latestPath is APIURL in the GitHub API of a repository.
	latestPath = "/releases/latest"
	// gitHubAPI prefixes a repository in the GitHub API.
	gitHubAPI = "https://api.github.com/repos/"

	// BundleName is the directory inside release archives, and the name of
	// the executable inside it.
	BundleName = "frankenmanager"
	// ChecksumsName is the release asset listing the SHA-256 of every other
	// asset ("<hex>  <name>" lines, sha256sum's format); SignatureName is
	// the base64 Ed25519 signature of SignedRelease: the version, then the
	// exact bytes of ChecksumsName.
	ChecksumsName = "SHA256SUMS.txt"
	SignatureName = ChecksumsName + ".sig"

	// CacheFile caches the last GitHub lookup in the data directory. A
	// successful lookup is kept CacheTTL; while it is stale, a failed one
	// is retried at most once per RetryDelay.
	CacheFile  = "update_check.json"
	CacheTTL   = 6 * time.Hour
	RetryDelay = 10 * time.Minute

	// RefreshCommand is the hidden command refreshing the cache, spawned
	// detached at startup.
	RefreshCommand = "_refresh-update-cache"
	// SyncResourcesCommand is the hidden command the newly installed binary
	// runs at the end of `update` to resync the data directory's static
	// files; SyncResourcesNothingToDo is its exit code when there is no
	// data directory yet. The previous updater, still running when an
	// existing installation updates to this version, runs the new binary with
	// them: the name and exit code must not change.
	SyncResourcesCommand     = "_sync-resources-internal"
	SyncResourcesTimeout     = 60 * time.Second
	SyncResourcesNothingToDo = 3
	// ServerRunningCommand is the hidden command telling whether the
	// server runs (exit 0) or not (exit 1), run as the real user by
	// Update to stop and restart it around the install.
	ServerRunningCommand = "_server-running-internal"

	apiTimeout      = 10 * time.Second
	downloadTimeout = 10 * time.Minute
	userAgent       = "FrankenManager"
	// maxChecksumsSize and maxSignatureSize bound the small assets read in
	// memory: a few lines, a base64 signature of 64 bytes.
	maxChecksumsSize = 1 << 16
	maxSignatureSize = 1 << 10
	// maxRedirects is the limit of http.Client's default redirect policy,
	// which httpsOnly replaces.
	maxRedirects = 10
	// stagingName is the directory, inside the install directory (same
	// filesystem, so the swap is a rename), where the archive is extracted.
	stagingName = ".frankenmanager-update"
	oldSuffix   = ".old"
)

// Logger receives the messages of the update.
type Logger interface {
	Info(msg string)
	Success(msg string)
	Warning(msg string)
	Error(msg string)
}

// releasePublicKey is the base64 of the raw 32-byte Ed25519 public key
// whose private half signs SHA256SUMS.txt in CI (release.yml, secret
// RELEASE_SIGNING_KEY). Set: `update` refuses a release whose
// SHA256SUMS.txt.sig is missing or does not verify. Empty: the checksums
// are still required, but their signature is not checked.
//
// To set it, generate the key pair once, keep the private key out of the
// repository (it only goes into the RELEASE_SIGNING_KEY secret of the
// "release" environment), and paste the output of the second command here:
//
//	openssl genpkey -algorithm ed25519 -out release-signing.pem
//	openssl pkey -in release-signing.pem -pubout -outform DER | tail -c 32 | base64
//
// Add the secret first: `go run ./cmd/release sign` fails a release whose
// updater holds a key without the matching secret. The release holding the
// key is installed by updaters without one; it checks the releases after.
const releasePublicKey = "X+2pDitKuLtMLzhVZtjxFv/8KICKCgWXJcZmgsDZHYY="

// SignedRelease is what SignatureName signs: a line naming the version
// (without its "v"), then the exact bytes of the checksums. The version ties
// the checksums, hence the archives, to the tag they were built for: the
// signed assets of an older release cannot be offered again as a newer one.
func SignedRelease(version string, sums []byte) []byte {
	head := "FrankenManager release " + strings.TrimLeft(version, "v") + "\n"
	return append([]byte(head), sums...)
}

// ReleasePublicKey is releasePublicKey, for the release tooling
// (cmd/release sign checks the secret against it).
func ReleasePublicKey() string { return releasePublicKey }

// Release is a GitHub release, as cached in CacheFile.
type Release struct {
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
	Name        string `json:"name"`
	// ChecksumsURL and SignatureURL are the release's ChecksumsName and
	// SignatureName assets, empty when it has none. Not cached: Update
	// always looks the release up again.
	ChecksumsURL string `json:"-"`
	SignatureURL string `json:"-"`
}

// Updater checks for and installs releases. Every field is replaceable in
// tests: none of them touches the network or spawns anything by itself.
type Updater struct {
	Version       string // running version, version.Version
	GOOS, GOARCH  string
	ARM64Hardware bool   // Apple Silicon, even under Rosetta
	DataDir       string // holds CacheFile
	Exe           string // real path of the running executable
	Client        *http.Client
	APIURL        string
	// ReleasesURL lists the releases with their notes (Changelog)
	ReleasesURL string
	// Repos are the GitHub repositories asked directly, in order, when
	// APIURL or ReleasesURL does not answer; none: no fallback
	Repos []string
	Log   Logger
	Now   func() time.Time
	// PublicKey verifies the signature of the release checksums
	// (releasePublicKey); empty: not checked
	PublicKey string
	// Verbose logs that the signature is not checked, when PublicKey is
	// empty (--verbose)
	Verbose bool
	// Spawn starts exe with args, detached (the cache refresh).
	Spawn func(exe string, args ...string) error
	// RunSync runs exe's SyncResourcesCommand and returns its exit code.
	RunSync func(ctx context.Context, exe string) (int, error)
	// ServerRunning, StopServer and StartServer check, stop and start the
	// server with exe, as the real user: the server is stopped before the
	// install and started again after, only when it ran. Nil skips them.
	ServerRunning func(ctx context.Context, exe string) bool
	StopServer    func(ctx context.Context, exe string) error
	StartServer   func(ctx context.Context, exe string) error
	// DaemonRunning reports whether the dashboard daemon answers; nil: no
	// daemon is restarted (the CLI sets it, the updater cannot reach it)
	DaemonRunning func(ctx context.Context) bool
	// StartDaemon runs `exe daemon start`, which replaces a daemon of an
	// older version
	StartDaemon func(ctx context.Context, exe string) error
	// GrantBindPort lets the new binary bind port 53 (Linux, setcap); nil
	// when not needed.
	GrantBindPort func(ctx context.Context, exe string) error
}

// New returns an Updater for the running binary.
func New(dataDir string, log Logger) *Updater {
	exe, _ := platform.Executable()
	return &Updater{
		Version:       version.Version,
		GOOS:          runtime.GOOS,
		GOARCH:        runtime.GOARCH,
		ARM64Hardware: platform.ARM64Hardware(),
		DataDir:       dataDir,
		Exe:           exe,
		Client:        &http.Client{CheckRedirect: httpsOnly},
		PublicKey:     releasePublicKey,
		APIURL:        APIURL,
		ReleasesURL:   ReleasesURL,
		Repos:         []string{Repo},
		Log:           log,
		Now:           time.Now,
		Spawn:         spawn,
		RunSync:       runSync,
		ServerRunning: serverRunning,
		StopServer:    func(ctx context.Context, exe string) error { return runServer(ctx, exe, "stop") },
		StartServer:   func(ctx context.Context, exe string) error { return runServer(ctx, exe, "start") },
		StartDaemon:   startDaemon,
	}
}

// ArchiveName is the release archive for a platform. The names of the
// platforms earlier releases supported are kept, otherwise the previous
// updater would not find the new release. A Mac with Apple Silicon gets
// arm64 even when an amd64 binary runs under Rosetta.
func ArchiveName(goos, goarch string, arm64Hardware bool) (string, error) {
	var name string
	switch {
	case goos == "darwin" && (goarch == "arm64" || arm64Hardware):
		name = "macos-arm64"
	case goos == "darwin" && goarch == "amd64":
		name = "macos-x86_64"
	case goos == "linux" && goarch == "amd64":
		name = "linux-x86_64"
	case goos == "linux" && goarch == "arm64":
		name = "linux-arm64"
	case goos == "linux" && goarch == "arm":
		name = "linux-armv7"
	case goos == "windows" && goarch == "amd64":
		name = "windows-x86_64"
	case goos == "windows" && goarch == "arm64":
		name = "windows-arm64"
	default:
		return "", i18n.Errorf("Unsupported platform: %s-%s", goos, goarch)
	}
	return BundleName + "-" + name + ".tar.gz", nil
}

// releaseRe matches the version formats earlier releases compare (1.2.3,
// v1.2, 1.2.4rc1, 1.2.4.dev5, 1.2.4.post1, 1.2.4+local...), the release
// segment captured.
var releaseRe = regexp.MustCompile(`(?i)^\s*v?(?:\d+!)?(\d+(?:\.\d+)*)` +
	`(?:[-_.]?(?:a|b|c|rc|alpha|beta|pre|preview)[-_.]?\d*)?` +
	`(?:-\d+|[-_.]?(?:post|rev|r)[-_.]?\d*)?` +
	`(?:[-_.]?dev[-_.]?\d*)?` +
	`(?:\+[a-z0-9]+(?:[-_.][a-z0-9]+)*)?\s*$`)

// releaseTuple is the major.minor.micro part of a version: pre-release and
// dev suffixes are ignored, so a dev build compares on the release it builds
// towards, as earlier releases compare them.
func releaseTuple(v string) ([]int, bool) {
	m := releaseRe.FindStringSubmatch(v)
	if m == nil {
		return nil, false
	}
	parts := strings.Split(m[1], ".")
	out := make([]int, 0, 3)
	for _, p := range parts[:min(3, len(parts))] {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// Newer reports whether version latest is newer than current. Unparsable
// versions are never newer. Release segments compare element by element,
// a shorter one first when it is a prefix: 1.2 < 1.2.0, as in earlier
// releases.
//
// For the same release segment, the final release is newer than its
// pre-releases (1.2.4 > 1.2.4-rc.1): someone testing a pre-release gets the
// final one. Development suffixes still compare as their release.
func Newer(latest, current string) bool {
	l, ok1 := releaseTuple(latest)
	c, ok2 := releaseTuple(current)
	if !ok1 || !ok2 {
		return false
	}
	if d := slices.Compare(l, c); d != 0 {
		return d > 0
	}
	return isPreRelease(current) && !isPreRelease(latest)
}

// preReleaseRe matches a version with a pre-release marker after its
// release segment (1.2.4a, 2.0.0rc1, 0.10.0-rc.1, 1.2.4-beta).
var preReleaseRe = regexp.MustCompile(`(?i)^\s*v?(?:\d+!)?\d+(?:\.\d+)*[-_.]?(?:alpha|beta|preview|pre|rc|a|b|c)(?:[-_.]?\d*)`)

// isPreRelease reports whether v is a pre-release (a valid version with a
// pre-release marker).
func isPreRelease(v string) bool {
	return releaseRe.MatchString(v) && preReleaseRe.MatchString(v)
}

// isRelease reports whether the running binary is a release build. A build
// without a version (go build, "dev") neither notifies nor updates itself.
func (u *Updater) isRelease() bool {
	_, ok := releaseTuple(u.Version)
	return ok
}

// newerThanRunning reports whether r is newer than the running version.
// A development build always surfaces the latest release.
func (u *Updater) newerThanRunning(r Release) bool {
	return !u.isRelease() || Newer(r.Version, u.Version)
}

// httpError formats a non-2xx response as its reason phrase (e.g. "Not
// Found"), the status line when the code has none.
func httpError(res *http.Response) string {
	if text := http.StatusText(res.StatusCode); text != "" {
		return text
	}
	return res.Status
}

// Fetch returns the latest release and its archive for this platform.
func (u *Updater) Fetch(ctx context.Context) (Release, error) {
	archive, err := ArchiveName(u.GOOS, u.GOARCH, u.ARM64Hardware)
	if err != nil {
		return Release{}, err
	}
	data, err := lookup[struct {
		TagName *string `json:"tag_name"`
		Name    string  `json:"name"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}](ctx, u.client(), u.urls(u.APIURL, latestPath))
	if err != nil {
		return Release{}, err
	}
	if data.TagName == nil {
		return Release{}, i18n.NewError("Unexpected release format from GitHub (missing 'tag_name').")
	}
	r := Release{Version: strings.TrimLeft(*data.TagName, "v"), Name: data.Name}
	for _, a := range data.Assets {
		switch a.Name {
		case archive:
			r.DownloadURL = a.URL
		case ChecksumsName:
			r.ChecksumsURL = a.URL
		case SignatureName:
			r.SignatureURL = a.URL
		}
	}
	if r.DownloadURL == "" {
		return Release{}, i18n.Errorf("The latest release (%s) has no build for this platform (%s).", r.Version, archive)
	}
	return r, nil
}

// cache is CacheFile. Times are Unix seconds as floats, the format earlier
// releases write and read in the same file.
type cache struct {
	CheckedAt   float64  `json:"checked_at,omitempty"`
	AttemptedAt float64  `json:"attempted_at,omitempty"`
	Latest      *Release `json:"latest,omitempty"`
}

func (u *Updater) cachePath() string { return filepath.Join(u.DataDir, CacheFile) }

func (u *Updater) readCache() cache {
	var c cache
	data, err := os.ReadFile(u.cachePath())
	if err != nil || json.Unmarshal(data, &c) != nil {
		return cache{}
	}
	return c
}

// writeCache writes the cache atomically: a concurrent reader never sees
// half a file. Under sudo, it may be the first write to the data
// directory: both stay the real user's. Errors are ignored.
func (u *Updater) writeCache(c cache) {
	data, err := json.Marshal(c)
	if err != nil {
		return
	}
	p := u.cachePath()
	tmp := fmt.Sprintf("%s.%d.tmp", p, os.Getpid())
	if platform.MakeUserDir(u.DataDir) != nil {
		return
	}
	if os.WriteFile(tmp, data, 0o644) != nil || os.Rename(tmp, p) != nil {
		_ = os.Remove(tmp)
		return
	}
	platform.ChownToSudoUser(p)
}

func (u *Updater) now() float64 { return float64(u.Now().UnixNano()) / 1e9 }

// Refresh fetches the latest release and caches it on success
// (RefreshCommand).
func (u *Updater) Refresh(ctx context.Context) (Release, error) {
	r, err := u.Fetch(ctx)
	if err != nil {
		return Release{}, err
	}
	c := u.readCache()
	c.CheckedAt, c.Latest = u.now(), &r
	u.writeCache(c)
	return r, nil
}

// Check refreshes the cache and returns the latest release when it is
// newer than the running version, nil otherwise (`update --check`).
func (u *Updater) Check(ctx context.Context) (*Release, error) {
	r, err := u.Refresh(ctx)
	if err != nil || !u.newerThanRunning(r) {
		return nil, err
	}
	return &r, nil
}

// Notify announces a newer release known from the cache, before each
// command. It never touches the network: a stale cache is refreshed by a
// detached RefreshCommand, whose result the next command shows. Errors are
// ignored.
func (u *Updater) Notify() {
	if !u.isRelease() {
		return
	}
	c := u.readCache()
	now := u.now()
	if now-c.CheckedAt >= CacheTTL.Seconds() && now-c.AttemptedAt >= RetryDelay.Seconds() {
		c.AttemptedAt = now
		u.writeCache(c)
		if u.Exe != "" {
			_ = u.Spawn(u.Exe, "--no-update-check", RefreshCommand)
		}
	}
	if c.Latest != nil && u.newerThanRunning(*c.Latest) {
		u.Log.Warning(i18n.Tf("A new version is available: %s (current: %s)", c.Latest.Version, u.Version))
		if u.GOOS == "windows" {
			u.Log.Info(i18n.T("Run 'frankenmanager update' in an administrator terminal to update."))
		} else {
			u.Log.Info(i18n.T("Run 'sudo frankenmanager update' to update."))
		}
	}
}

// Update installs the latest release (or reinstalls it, with force), then
// has the new binary resync the static files. It returns false on failure.
func (u *Updater) Update(ctx context.Context, force bool) bool {
	if !u.isRelease() {
		u.Log.Warning(i18n.T("Self-update is only available for pre-compiled binaries."))
		u.Log.Info(i18n.T("Download the latest binary from GitHub releases."))
		return false
	}

	u.Log.Info(i18n.T("Checking for updates..."))
	latest, err := u.Refresh(ctx)
	if err != nil {
		u.Log.Error(err.Error())
		return false
	}
	u.Log.Info(i18n.Tf("Current version: %s", u.Version))
	u.Log.Info(i18n.Tf("Latest version:  %s", latest.Version))
	if !force && !Newer(latest.Version, u.Version) {
		u.Log.Success(i18n.T("Already on the latest version!"))
		return true
	}

	u.Log.Info(i18n.Tf("Updating to version %s...", latest.Version))
	if u.Exe == "" {
		u.Log.Error(i18n.T("Update failed: cannot locate the running executable."))
		return false
	}
	dir := filepath.Dir(u.Exe)
	// Before stopping anything: an update without the rights would only
	// stop the server
	if err := writable(dir); err != nil {
		u.Log.Error(i18n.T("Permission denied. Try running with sudo/administrator privileges."))
		return false
	}
	wasRunning := u.ServerRunning != nil && u.ServerRunning(ctx, u.Exe)
	// The daemon keeps serving the old version (dashboard, mobile app)
	// until it is replaced: it is restarted on the new one after the install
	daemonWasRunning := u.DaemonRunning != nil && u.DaemonRunning(ctx)
	if wasRunning {
		u.Log.Info(i18n.T("Stopping the server for the update..."))
		if err := u.StopServer(ctx, u.Exe); err != nil {
			u.Log.Error(i18n.Tf("Could not stop the server, update cancelled: %v", err))
			return false
		}
	}
	if err := u.install(ctx, latest, dir); err != nil {
		if !errors.Is(err, errDownload) {
			if errors.Is(err, fs.ErrPermission) {
				u.Log.Error(i18n.T("Permission denied. Try running with sudo/administrator privileges."))
			} else {
				u.Log.Error(i18n.Tf("Update failed: %v", err))
			}
		}
		if wasRunning {
			// Back on the version still installed
			u.startServer(ctx, u.Exe)
		}
		return false
	}

	u.Log.Success(i18n.Tf("Successfully updated to version %s!", latest.Version))
	exe := filepath.Join(dir, u.exeName())
	u.syncResources(ctx, exe)
	if u.GrantBindPort != nil {
		if err := u.GrantBindPort(ctx, exe); err != nil {
			u.Log.Warning(i18n.Tf("Run `sudo frankenmanager setup` so the LAN DNS server can use port 53: %s", err.Error()))
		}
	}
	if wasRunning {
		u.startServer(ctx, exe)
	}
	// After the server: its start may already have replaced the daemon
	if daemonWasRunning {
		u.restartDaemon(ctx, exe)
	}
	if !wasRunning {
		u.Log.Info(i18n.T("Please restart FrankenManager to use the new version."))
	}
	return true
}

// restartDaemon puts the dashboard daemon on the new binary, a failure
// being only a warning: the update itself is done.
func (u *Updater) restartDaemon(ctx context.Context, exe string) {
	if u.StartDaemon == nil {
		return
	}
	u.Log.Info(i18n.T("Restarting the dashboard daemon..."))
	if err := u.StartDaemon(ctx, exe); err != nil {
		u.Log.Warning(i18n.Tf("Could not restart the dashboard daemon (%v): run `frankenmanager daemon start`.", err))
		return
	}
	u.Log.Success(i18n.T("Dashboard daemon restarted."))
}

// startServer starts the server with exe after an update, a failure being
// only a warning: the update itself is done or reverted.
func (u *Updater) startServer(ctx context.Context, exe string) {
	u.Log.Info(i18n.T("Restarting the server..."))
	if err := u.StartServer(ctx, exe); err != nil {
		u.Log.Warning(i18n.Tf("Could not restart the server (%v): run `frankenmanager start`.", err))
		return
	}
	u.Log.Success(i18n.T("Server restarted."))
}

// writable reports whether files can be created in dir.
func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".frankenmanager-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

func (u *Updater) exeName() string {
	if u.GOOS == "windows" {
		return BundleName + ".exe"
	}
	return BundleName
}

// errDownload marks a download failure, already reported.
var errDownload = errors.New("download failed")

// install downloads the archive of r in a staging directory inside dir,
// checks it against the release checksums, extracts it, then swaps every
// entry of the bundle into dir. Nothing in dir changes before the archive
// is verified.
func (u *Updater) install(ctx context.Context, r Release, dir string) error {
	name, err := ArchiveName(u.GOOS, u.GOARCH, u.ARM64Hardware)
	if err != nil {
		return err
	}
	// Before the archive: an unverifiable release is not even downloaded
	want, err := u.expectedChecksum(ctx, r, name)
	if err != nil {
		return err
	}

	staging := filepath.Join(dir, stagingName)
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	if err := os.Mkdir(staging, 0o755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()

	archive := filepath.Join(staging, "release.tar.gz")
	got, ok := u.download(ctx, r.DownloadURL, archive)
	if !ok {
		return errDownload
	}
	if !bytes.Equal(got, want) {
		return i18n.Errorf("Checksum mismatch for %s: the download is corrupted or was tampered with. Nothing was installed.", name)
	}
	bundle, err := ExtractBundle(archive, filepath.Join(staging, "extracted"), u.exeName())
	if err != nil {
		return err
	}
	return swap(bundle, dir)
}

// expectedChecksum returns the SHA-256 the release checksums give the
// asset name. With a PublicKey, the checksums are only trusted once their
// signature verifies for r.Version, the version the release lookup
// announced. A missing file, signature or line is an error: the
// archive is never installed unverified.
func (u *Updater) expectedChecksum(ctx context.Context, r Release, name string) ([]byte, error) {
	if r.ChecksumsURL == "" {
		return nil, i18n.Errorf("The release %s publishes no %s: its archive cannot be verified, update cancelled.", r.Version, ChecksumsName)
	}
	sums, err := u.fetchSmall(ctx, r.ChecksumsURL, maxChecksumsSize)
	if err != nil {
		return nil, i18n.Errorf("Could not download %s: %v", ChecksumsName, err)
	}
	if u.PublicKey == "" {
		if u.Verbose {
			u.Log.Warning(i18n.Tf("This build has no release public key: the signature of %s is not checked.", ChecksumsName))
		}
	} else {
		if r.SignatureURL == "" {
			return nil, i18n.Errorf("The release %s is not signed (no %s): update cancelled.", r.Version, SignatureName)
		}
		sig, err := u.fetchSmall(ctx, r.SignatureURL, maxSignatureSize)
		if err != nil {
			return nil, i18n.Errorf("Could not download %s: %v", SignatureName, err)
		}
		if err := verifySignature(u.PublicKey, SignedRelease(r.Version, sums), sig); err != nil {
			return nil, err
		}
	}
	sum, ok := checksumOf(sums, name)
	if !ok {
		return nil, i18n.Errorf("%s has no checksum for %s: update cancelled.", ChecksumsName, name)
	}
	return sum, nil
}

// verifySignature checks sig, the base64 Ed25519 signature of signed
// (SignedRelease), with publicKey, the base64 of a raw 32-byte Ed25519
// public key.
func verifySignature(publicKey string, signed, sig []byte) error {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return i18n.NewError("The release public key of this build is invalid: update cancelled.")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(raw) != ed25519.SignatureSize || !ed25519.Verify(pub, signed, raw) {
		return i18n.Errorf("Invalid signature of %s: the release was not signed by FrankenManager, update cancelled.", ChecksumsName)
	}
	return nil
}

// checksumOf returns the SHA-256 of name in sums, sha256sum's output
// ("<hex>  <name>", or "<hex> *<name>" in binary mode).
func checksumOf(sums []byte, name string) ([]byte, bool) {
	for line := range strings.Lines(string(sums)) {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		sum, err := hex.DecodeString(fields[0])
		if err != nil || len(sum) != sha256.Size {
			return nil, false
		}
		return sum, true
	}
	return nil, false
}

// ExtractBundle unpacks a release archive into dest and returns its bundle
// directory, which must hold the executable exeName ("frankenmanager", or
// "frankenmanager.exe" on Windows).
func ExtractBundle(archive, dest, exeName string) (string, error) {
	if err := extract(archive, dest); err != nil {
		return "", err
	}
	bundle := filepath.Join(dest, BundleName)
	if info, err := os.Stat(filepath.Join(bundle, exeName)); err != nil || !info.Mode().IsRegular() {
		return "", i18n.Errorf("Release archive does not contain %s/%s", BundleName, exeName)
	}
	return bundle, nil
}

// download saves rawURL to dest and returns its SHA-256, logging a
// failure as "Download failed: ...".
func (u *Updater) download(ctx context.Context, rawURL, dest string) ([]byte, bool) {
	u.Log.Info(i18n.Tf("Downloading from %s...", rawURL))
	h := sha256.New()
	err := func() error {
		f, err := os.Create(dest)
		if err != nil {
			return err
		}
		err = u.get(ctx, rawURL, io.MultiWriter(f, h), -1)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}()
	if err != nil {
		u.Log.Error(i18n.Tf("Download failed: %v", err))
		return nil, false
	}
	return h.Sum(nil), true
}

// fetchSmall returns the body of rawURL, refused beyond limit bytes.
func (u *Updater) fetchSmall(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	var buf bytes.Buffer
	if err := u.get(ctx, rawURL, &buf, limit); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// get copies the body of rawURL, an https URL, into w, within
// downloadTimeout; more than limit bytes is an error (no limit when
// negative).
func (u *Updater) get(ctx context.Context, rawURL string, w io.Writer, limit int64) error {
	if err := requireHTTPS(rawURL); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := u.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return i18n.Errorf("HTTP Error %d: %s", res.StatusCode, httpError(res))
	}
	if limit < 0 {
		_, err = io.Copy(w, res.Body)
		return err
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if err == nil && n > limit {
		err = i18n.Errorf("%s is larger than %d bytes", rawURL, limit)
	}
	return err
}

// requireHTTPS refuses any URL but https: a release is never downloaded
// in clear, where anyone on the path could replace it.
func requireHTTPS(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return i18n.Errorf("refusing %s: release downloads must use https", rawURL)
	}
	return nil
}

// httpsOnly is the redirect policy of every request of the updater:
// http.Client's default one (at most maxRedirects), and never to anything
// but https.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return i18n.Errorf("stopped after %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "https" {
		return i18n.Errorf("refusing the redirect to %s: release downloads must use https", req.URL.Redacted())
	}
	return nil
}

// client is u.Client (http.DefaultClient when nil) with httpsOnly added
// to its own redirect policy: an injected client cannot drop it.
func (u *Updater) client() *http.Client {
	base := u.Client
	if base == nil {
		base = http.DefaultClient
	}
	c := *base
	own := base.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := httpsOnly(req, via); err != nil {
			return err
		}
		if own != nil {
			return own(req, via)
		}
		return nil
	}
	return &c
}

// extract unpacks a .tar.gz into dest. Everything stays inside dest
// (os.Root): absolute paths, "..", and links pointing outside are refused.
// Modes lose group/other write and setuid.
func extract(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dest, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return i18n.Errorf("unsafe path in release archive: %s", hdr.Name)
		}
		if dir := path.Dir(name); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			perm := fs.FileMode(hdr.Mode).Perm()&^0o022 | 0o600
			out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			if path.IsAbs(hdr.Linkname) || !filepath.IsLocal(filepath.FromSlash(path.Join(path.Dir(name), hdr.Linkname))) {
				return i18n.Errorf("unsafe link in release archive: %s -> %s", hdr.Name, hdr.Linkname)
			}
			if err := root.Symlink(hdr.Linkname, name); err != nil {
				return err
			}
		default:
			return i18n.Errorf("unsupported entry in release archive: %s", hdr.Name)
		}
	}
}

// swap moves every entry of bundle into dir. Each replaced entry is first
// renamed <name>.old; on failure, everything is put back. The .old entries
// are then removed: on Windows the running .exe cannot be, it is removed
// by the next update.
func swap(bundle, dir string) error {
	entries, err := os.ReadDir(bundle)
	if err != nil {
		return err
	}
	type moved struct{ target, old string }
	var done []moved
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = os.RemoveAll(done[i].target)
			if done[i].old != "" {
				_ = os.Rename(done[i].old, done[i].target)
			}
		}
	}
	for _, e := range entries {
		target := filepath.Join(dir, e.Name())
		old := target + oldSuffix
		_ = os.RemoveAll(old) // left by a previous update (Windows)
		m := moved{target: target}
		if _, err := os.Lstat(target); err == nil {
			if err := os.Rename(target, old); err != nil {
				rollback()
				return err
			}
			m.old = old
		}
		if err := os.Rename(filepath.Join(bundle, e.Name()), target); err != nil {
			if m.old != "" {
				_ = os.Rename(m.old, target)
			}
			rollback()
			return err
		}
		done = append(done, m)
	}
	for _, m := range done {
		if m.old != "" {
			_ = os.RemoveAll(m.old)
		}
	}
	return nil
}

// syncResources has the new binary rewrite the static files right away:
// this one does not know which templates the new version ships. It runs
// as the real user under sudo. On failure, the next command does it.
func (u *Updater) syncResources(ctx context.Context, exe string) {
	if _, err := os.Stat(exe); err != nil {
		u.Log.Warning(i18n.T("Static files will be updated on the next command."))
		return
	}
	ctx, cancel := context.WithTimeout(ctx, SyncResourcesTimeout)
	defer cancel()
	code, err := u.RunSync(ctx, exe)
	switch {
	case err == nil && code == SyncResourcesNothingToDo:
	case err != nil || code != 0:
		u.Log.Warning(i18n.T("Could not update the static files now: they will be on the next command."))
	default:
		u.Log.Info(i18n.T("Static files (Dockerfile, compose and Caddy templates, php.ini) updated."))
	}
}

// syncCommand is exe's SyncResourcesCommand, as the real user under sudo,
// output discarded.
func syncCommand(ctx context.Context, exe string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, "--no-update-check", SyncResourcesCommand)
	platform.AsRealUser(cmd)
	return cmd
}

// serverRunning runs exe's ServerRunningCommand as the real user: exit 0
// when the server runs.
func serverRunning(ctx context.Context, exe string) bool {
	cmd := exec.CommandContext(ctx, exe, "--no-update-check", ServerRunningCommand)
	platform.AsRealUser(cmd)
	return cmd.Run() == nil
}

// runServer runs `exe stop` or `exe start` as the real user, its output on
// the terminal.
func runServer(ctx context.Context, exe, command string) error {
	cmd := exec.CommandContext(ctx, exe, "--no-update-check", command)
	platform.AsRealUser(cmd)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// startDaemon runs `exe daemon start` as the real user (never a daemon of
// root under sudo); its output is only shown when it fails.
func startDaemon(ctx context.Context, exe string) error {
	cmd := exec.CommandContext(ctx, exe, "--no-update-check", "daemon", "start")
	platform.AsRealUser(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}

// runSync runs syncCommand and returns its exit code.
func runSync(ctx context.Context, exe string) (int, error) {
	err := syncCommand(ctx, exe).Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && ctx.Err() == nil {
		return exitErr.ExitCode(), nil
	}
	return 0, err
}

// spawn starts exe detached, without stdio: it outlives this command.
func spawn(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	platform.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
