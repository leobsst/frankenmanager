// Command release builds the release assets into a directory:
//
//	go run ./cmd/release all -version 1.2.3 [-out dist] [-targets darwin/arm64,linux/amd64]
//
// It runs from the root of the repository, where it reads the logo.
//
// all is stage then pack then checksums. CI runs them apart to sign and
// notarize the macOS stage in between:
//
//	stage      build each bundle into <out>/stage/<goos>-<goarch>/frankenmanager,
//	           with the LICENSE and THIRD_PARTY_NOTICES.txt
//	pack       archive the staged bundles into <out>/assets, with the bare executables
//	checksums  write <out>/assets/SHA256SUMS.txt
//
// sign writes FILE.sig, the base64 Ed25519 signature of the version and
// FILE (updater.SignedRelease), with the PKCS#8 PEM private key in
// RELEASE_SIGNING_KEY (CI: the release.yml secret):
//
//	go run ./cmd/release sign -version 1.2.3 release-assets/SHA256SUMS.txt
//
// Without the key, it signs nothing, which only fails once the updater
// holds a release public key: its updates would refuse the release.
//
// The archive timestamps come from SOURCE_DATE_EPOCH when set (CI: the
// commit time), otherwise now.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/updater"
	"github.com/leobsst/frankenmanager/internal/release"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: release all|stage|pack|checksums [-version V] [-out DIR] [-targets LIST], or release sign -version V FILE")
	}
	if args[0] == "sign" {
		return sign(args[1:])
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	version := fs.String("version", "", "version to stamp, e.g. 1.2.3 (a leading v is ignored)")
	out := fs.String("out", "dist", "output directory")
	list := fs.String("targets", "", "comma-separated goos/goarch (default: all 7)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	targets := release.Targets
	if *list != "" {
		targets = nil
		for _, s := range strings.Split(*list, ",") {
			t, err := release.ParseTarget(strings.TrimSpace(s))
			if err != nil {
				return err
			}
			targets = append(targets, t)
		}
	}
	v := strings.TrimPrefix(*version, "v")
	needVersion := args[0] == "all" || args[0] == "stage"
	if needVersion && v == "" {
		return errors.New("-version is required")
	}
	mtime, err := sourceDate()
	if err != nil {
		return err
	}

	ctx := context.Background()
	stage := func() error {
		icon, err := release.AppIcon(release.IconSource)
		if err != nil {
			return err
		}
		for _, t := range targets {
			bundle, err := release.Stage(ctx, release.GoBuild, release.GoNotices, icon, t, v, *out)
			if err != nil {
				return err
			}
			fmt.Println("staged", bundle)
		}
		return nil
	}
	pack := func() error {
		for _, t := range targets {
			if err := release.Pack(release.StagedBundle(*out, t), t, *out, mtime); err != nil {
				return err
			}
			fmt.Println("packed", filepath.Join(*out, "assets", t.Archive()))
		}
		return nil
	}
	checksums := func() error { return release.Checksums(filepath.Join(*out, "assets")) }

	switch args[0] {
	case "stage":
		return stage()
	case "pack":
		return pack()
	case "checksums":
		return checksums()
	case "all":
		for _, step := range []func() error{stage, pack, checksums} {
			if err := step(); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// sign signs the file FILE, the checksums of release -version, with
// RELEASE_SIGNING_KEY.
func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	ver := fs.String("version", "", "the version released, without the v (X.Y.Z)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	args = fs.Args()
	if len(args) != 1 || *ver == "" {
		return errors.New("usage: release sign -version X.Y.Z FILE (key in RELEASE_SIGNING_KEY)")
	}
	key := os.Getenv("RELEASE_SIGNING_KEY")
	if key == "" {
		if updater.ReleasePublicKey() != "" {
			return errors.New("RELEASE_SIGNING_KEY is not set, but the updater has a release public key: " +
				"it would refuse an unsigned release")
		}
		fmt.Printf("RELEASE_SIGNING_KEY is not set: %s is not signed\n", args[0])
		return nil
	}
	pub, err := release.Sign(args[0], *ver, []byte(key), updater.ReleasePublicKey())
	if err != nil {
		return err
	}
	fmt.Printf("signed %s.sig (public key %s)\n", args[0], pub)
	if updater.ReleasePublicKey() == "" {
		fmt.Println("the updater has no release public key yet: set releasePublicKey to it to have updates check the signature")
	}
	return nil
}

func sourceDate() (time.Time, error) {
	s := os.Getenv("SOURCE_DATE_EPOCH")
	if s == "" {
		return time.Now().UTC().Truncate(time.Second), nil
	}
	sec, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("SOURCE_DATE_EPOCH: %w", err)
	}
	return time.Unix(sec, 0).UTC(), nil
}
