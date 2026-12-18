package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/stack"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// isNodeCommand reports whether a command runs in the Node.js image: its
// program, after the variables a command line may set (CI=1 npm test), is one
// of the tools of Node.js.
func isNodeCommand(command []string) bool {
	if len(command) == 1 {
		command = strings.Fields(command[0])
	}
	for _, word := range command {
		if name, _, isVar := strings.Cut(word, "="); isVar && name != "" {
			continue
		}
		return slices.Contains(node.Tools, word)
	}
	return false
}

// projectNodeVersion returns the Node.js version to run the project of cwd
// with, and what asks it ("" for the default version): its .nvmrc or
// .node-version, the app of the projects root it is served by, or its
// package.json, searched below limit.
func (a *app) projectNodeVersion(e *env.Env, s *store.Store, cwd, root, limit string) (version, source string, err error) {
	def := node.ResolveDefault(e.Get("DEFAULT_NODE_VERSION"))
	r, ok := node.FindPin(cwd, limit)
	if !ok {
		if app, err := servingNodeApp(s, cwd, root); err != nil || app.Domain != "" {
			return app.Version, app.Domain, err
		}
		if r, ok = node.FindPackage(cwd, limit); !ok {
			return def, "", nil
		}
	}
	if v, ok := r.Version(def); ok {
		return v, r.File, nil
	}
	fmt.Fprintln(a.errOut, i18n.Tf("No supported Node.js version (%s) satisfies %s: using Node.js %s.",
		strings.Join(node.Supported, ", "), r.File, def))
	return def, "", nil
}

// servingNodeApp returns the Node.js app whose project holds cwd, the deepest
// one, a zero one when there is none.
func servingNodeApp(s *store.Store, cwd, root string) (store.NodeApp, error) {
	var found store.NodeApp
	if root == "" {
		return found, nil
	}
	apps, err := s.NodeApps()
	for _, app := range apps {
		dir := realPath(filepath.Join(root, filepath.FromSlash(app.Directory)))
		if isUnder(cwd, dir) && len(app.Directory) > len(found.Directory) {
			found = app
		}
	}
	return found, err
}

// nodeAppOf returns the Node.js app of a domain or of the target of an alias,
// a zero one when it is none.
func nodeAppOf(s *store.Store, host string) (store.NodeApp, error) {
	if target, ok, err := s.AliasTarget(host); err != nil {
		return store.NodeApp{}, err
	} else if ok {
		host = target
	}
	app, _, err := s.NodeApp(host)
	return app, err
}

// nodeImage returns the image of a Node.js version, built when it is missing
// or outdated, and what its containers need.
func (a *app) nodeImage(ctx context.Context, dir string, e *env.Env, version string) (execImage, error) {
	// Not on the output of the command, which a script may read
	building := func(msg string) { fmt.Fprintln(a.errOut, msg) }
	if err := stack.BuildNodeImage(ctx, a.docker(dir), version, false, building); err != nil {
		return execImage{}, err
	}
	cache, err := node.CacheDir(dir)
	if err != nil {
		return execImage{}, err
	}
	image := execImage{
		name: node.ImageName(version),
		env:  []string{"HOME=" + node.Home},
		// Node.js does not stop on Ctrl-C as the first process of a container
		init:    true,
		volumes: []string{cache + ":" + node.Home},
	}
	if npmrc := node.UserConfig(); npmrc != "" {
		image.volumes = append(image.volumes, npmrc+":"+node.Home+"/.npmrc:ro")
	}
	// The sites of this machine, served with its own authority
	if ca := filepath.Join(e.CertsDir(dir), "rootCA.pem"); isFile(ca) {
		image.volumes = append(image.volumes, ca+":"+node.RootCA+":ro")
		image.env = append(image.env, "NODE_EXTRA_CA_CERTS="+node.RootCA)
	}
	return image, nil
}
