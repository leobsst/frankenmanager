// Package stack holds the compose helpers shared by the server commands.
package stack

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	assets "github.com/leobsst/frankenmanager"
	"github.com/leobsst/frankenmanager/internal/core/caddyfile"
	"github.com/leobsst/frankenmanager/internal/core/compose"
	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/s3"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/platform"
)

// ProjectPath returns the projects root the server was started with,
// DEFAULT_PROJECT_PATH for servers started before it was stored, "" when
// unknown.
func ProjectPath(e *env.Env, s *store.Store) (string, error) {
	path, _, err := s.Setting(store.SettingProjectPath)
	if err != nil {
		return "", err
	}
	if path == "" {
		path = e.Get("DEFAULT_PROJECT_PATH")
	}
	return path, nil
}

// ComposeOptions returns what the compose file describes, from the
// configuration, but the Node.js apps (see GenerateCompose). staticSites
// mounts the static hosts in the reverse proxy.
func ComposeOptions(e *env.Env, phpVersions []string, staticSites bool) compose.Options {
	return compose.Options{
		StaticSites: staticSites,
		PHPVersions: phpVersions,
		Production:  e.IsProduction(),
		DBEngines:   e.DBEngines(),
		PHPMyAdmin:  e.PHPMyAdminEnabled(),
		PGAdmin:     e.PGAdminEnabled(),
		Redis:       e.RedisEnabled(),
		Websocket:   e.SoketiEnabled(),
		S3:          e.S3Enabled(),
		Workers:     e.WorkersEnabled(),
	}
}

// GenerateCompose rewrites the compose file from the configuration and the
// Node.js apps of the store. The static hosts are mounted when their site
// files exist.
func GenerateCompose(dataDir string, e *env.Env, st *store.Store, phpVersions []string) error {
	if e.S3Enabled() {
		dir := e.ResolveDir(s3.DirKey, s3.DefaultDir, dataDir)
		if err := s3.WriteConfig(dataDir, dir, e, e.IsProduction()); err != nil {
			return err
		}
	}
	apps, err := st.NodeApps()
	if err != nil {
		return err
	}
	o := ComposeOptions(e, phpVersions, caddyfile.HasStaticSites(e.ResolveDir("CADDY_DIR", "./caddy", dataDir)))
	if len(apps) > 0 {
		o.NodeApps, o.NPMConfig = apps, node.UserConfig()
		_, err := os.Stat(filepath.Join(e.CertsDir(dataDir), "rootCA.pem"))
		o.RootCA = err == nil
	}
	_, err = compose.Write(dataDir, o)
	return err
}

// ComposeDown stops the stack, with the variables of the compose file (the
// projects root the server runs with).
func ComposeDown(ctx context.Context, d *docker.Manager, e *env.Env, s *store.Store) error {
	customPath, err := ProjectPath(e, s)
	if err != nil {
		return err
	}
	vars, err := e.ComposeEnvVars(d.Dir, customPath, e.DBEngines())
	if err != nil {
		// A setting down does not need is missing (a password...): the
		// projects root is the variable compose cannot read the file
		// without, the others only warn
		vars = map[string]string{"CUSTOM_PATH": customPath, "UID": e.Get("UID"), "GID": e.Get("GID")}
	}
	return d.ComposeDown(ctx, vars)
}

// ComposeUp regenerates the compose file and brings the whole stack up to
// date, customPath being the projects root mounted in the PHP containers and
// those of the Node.js apps.
func ComposeUp(ctx context.Context, d *docker.Manager, e *env.Env, st *store.Store, phpVersions []string,
	customPath string) error {
	if err := GenerateCompose(d.Dir, e, st, phpVersions); err != nil {
		return err
	}
	vars, err := e.ComposeEnvVars(d.Dir, customPath, e.DBEngines())
	if err != nil {
		return err
	}
	if e.S3Enabled() {
		if err := BuildS3Gateway(ctx, d); err != nil {
			return err
		}
	}
	if err := BuildNodeImages(ctx, d, st, false); err != nil {
		return err
	}
	if err := OwnProxyFiles(ctx, d, e); err != nil {
		return err
	}
	return d.ComposeUp(ctx, vars)
}

// proxyDirs are the directories of the Caddy directory the reverse proxy
// writes to: its state and the logs.
var proxyDirs = []string{"data", "config", "log"}

// goos is runtime.GOOS, replaced in tests.
var goos = runtime.GOOS

// OwnProxyFiles gives back to the user what the reverse proxy wrote as root
// in the Caddy directory, before it ran as the user: its state and its
// logs, which it could no longer write. Only Docker Engine on Linux leaves
// such files (Docker Desktop and rootless Docker map them to the user), and
// only development runs the proxy as the user. It costs a walk of three
// small directories, and a container only when there is something to fix.
func OwnProxyFiles(ctx context.Context, d *docker.Manager, e *env.Env) error {
	uid, err := strconv.Atoi(e.Get("UID"))
	if goos != "linux" || e.IsProduction() || err != nil || uid == 0 {
		return nil
	}
	caddyDir := e.ResolveDir("CADDY_DIR", "./caddy", d.Dir)
	var dirs []string
	for _, name := range proxyDirs {
		if dir := filepath.Join(caddyDir, name); ownedByAnother(dir, uid) {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	if d.Log != nil {
		d.Log.Info(i18n.T("Giving the files of the reverse proxy back to the user..."))
	}
	owner := e.Get("UID") + ":" + e.Get("GID")
	if err := d.OwnFiles(ctx, compose.ProxyImage, owner, dirs...); err != nil {
		return i18n.Errorf("The reverse proxy now runs as the user and cannot write files that belong to root (%v). "+
			"Fix it with: sudo chown -R %s %s", err, owner, strings.Join(dirs, " "))
	}
	return nil
}

// ownedByAnother reports whether dir holds a file that does not belong to
// uid, or that the user cannot even list. A missing directory holds none.
func ownedByAnother(dir string, uid int) bool {
	found := false
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			found = !errors.Is(err, fs.ErrNotExist)
			return fs.SkipAll
		}
		info, err := entry.Info()
		if err != nil {
			return nil // removed meanwhile
		}
		if owner, ok := platform.OwnerUID(info); ok && owner != uid {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// BuildS3Gateway writes the build context of the S3 ACL gateway and builds
// its image when its sources changed.
func BuildS3Gateway(ctx context.Context, d *docker.Manager) error {
	dir, hash, err := s3.WriteGatewayContext(assets.GatewayFS, d.Dir)
	if err != nil {
		return err
	}
	if d.IsImageCurrent(ctx, s3.GatewayImage, hash) {
		return nil
	}
	if d.Log != nil {
		d.Log.Info(i18n.T("Building the S3 ACL gateway image..."))
	}
	_, err = d.BuildLocalImage(ctx, s3.GatewayImage, hash, dir)
	return err
}

// BuildImage builds the image of a PHP version with the configured build
// options, unless an up-to-date one exists and force is off. It reports
// whether it built.
func BuildImage(ctx context.Context, d *docker.Manager, e *env.Env, log Logger,
	customPath, phpVersion string, force bool) (bool, error) {
	distro, err := e.ImageDistro()
	if err != nil {
		return false, err
	}
	packages, warning, err := e.ExtraSystemPackages(phpVersion)
	if err != nil {
		return false, err
	}
	if warning != "" {
		log.Warning(warning)
	}
	return d.BuildImage(ctx, docker.Build{
		CustomPath:            customPath,
		PHPVersion:            phpVersion,
		WWWGroup:              e.Get("WWWGROUP"),
		ExtraSystemPackages:   packages,
		ExtraComposerPackages: e.ExtraPackages(phpVersion, "COMPOSER"),
		Distro:                distro,
		InstallPdftk:          e.PdftkEnabled(),
		InstallSupervisor:     e.WorkersEnabled(),
		Force:                 force,
	})
}

// BuildImages builds the images of phpVersions that need it, in version
// order: missing, built from other inputs, or force.
func BuildImages(ctx context.Context, d *docker.Manager, e *env.Env, log Logger,
	customPath string, phpVersions []string, force bool) error {
	for _, v := range slices.Sorted(slices.Values(phpVersions)) {
		if _, err := BuildImage(ctx, d, e, log, customPath, v, force); err != nil {
			return err
		}
	}
	return nil
}

// Logger receives the warnings.
type Logger interface {
	Warning(msg string)
}
