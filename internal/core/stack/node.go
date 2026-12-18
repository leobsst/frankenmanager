package stack

import (
	"context"
	"slices"

	"github.com/leobsst/frankenmanager/internal/core/docker"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/node"
	"github.com/leobsst/frankenmanager/internal/core/s3"
	"github.com/leobsst/frankenmanager/internal/core/soketi"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// BuildNodeImage builds the image of a Node.js version, unless an up-to-date
// one exists and force is off. building is told before a build, which takes a
// while.
func BuildNodeImage(ctx context.Context, d *docker.Manager, version string, force bool, building func(msg string)) error {
	dir, hash, err := node.WriteContext(d.Dir, version)
	if err != nil {
		return err
	}
	image := node.ImageName(version)
	if !force && d.IsImageCurrent(ctx, image, hash) {
		return nil
	}
	building(i18n.Tf("Building the Node.js %s image...", version))
	if force {
		return d.RebuildLocalImage(ctx, image, hash, dir)
	}
	_, err = d.BuildLocalImage(ctx, image, hash, dir)
	return err
}

// BuildNodeImages builds the images of the Node.js apps that need it, or all
// of them with force, and prepares what their containers mount.
func BuildNodeImages(ctx context.Context, d *docker.Manager, st *store.Store, force bool) error {
	apps, err := st.NodeApps()
	if err != nil || len(apps) == 0 {
		return err
	}
	var versions []string
	for _, a := range apps {
		versions = append(versions, a.Version)
	}
	slices.Sort(versions)
	building := func(msg string) {
		if d.Log != nil {
			d.Log.Info(msg)
		}
	}
	for _, v := range slices.Compact(versions) {
		if err := BuildNodeImage(ctx, d, v, force, building); err != nil {
			return err
		}
	}
	_, err = node.CacheDir(d.Dir)
	return err
}

// nodeContainers returns the containers of the Node.js apps.
func nodeContainers(st *store.Store) ([]string, error) {
	apps, err := st.NodeApps()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = node.ContainerName(a.Domain)
	}
	return names, nil
}

// Containers returns the containers the configuration and the store describe.
func Containers(e *env.Env, st *store.Store) (docker.Containers, error) {
	active, err := st.ActivePHPVersions()
	if err != nil {
		return docker.Containers{}, err
	}
	nodes, err := nodeContainers(st)
	return docker.Containers{
		PHPVersions: active, DBEngines: e.DBEngines(), Production: e.IsProduction(),
		PHPMyAdmin: e.PHPMyAdminEnabled(), PGAdmin: e.PGAdminEnabled(),
		Redis: e.RedisEnabled(), Websocket: soketi.Enabled(e), S3: s3.Enabled(e),
		Nodes: nodes,
	}, err
}
