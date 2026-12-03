// Package safefile reads and writes files in a directory that someone else
// may write to as well, such as the Caddy directories the PHP containers
// mount read-write (certs, sites/php-<v>): site code can plant symbolic
// links there. Every access goes through an os.Root opened on the file's
// directory, so it cannot leave it, and never goes through a symbolic link:
// a write replaces the link itself, a read refuses it.
package safefile

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrNotRegular is returned when reading anything but a regular file.
var ErrNotRegular = errors.New("not a regular file")

// split returns the directory and the name of path, refusing a path
// without a file name.
func split(path string) (dir, name string, err error) {
	dir, name = filepath.Split(filepath.Clean(path))
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		return "", "", &fs.PathError{Op: "safefile", Path: path, Err: fs.ErrInvalid}
	}
	if dir == "" {
		dir = "."
	}
	return dir, name, nil
}

// WriteFile writes data to path with perm (before umask, as os.WriteFile),
// without following a symbolic link at path and without leaving its
// directory: data goes to a random temporary name in that directory first,
// then is renamed over path, which replaces whatever path was, a planted
// symbolic link included. A directory at path makes it fail.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	dir, name, err := split(path)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	tmp := "." + name + ".tmp-" + rand.Text()
	// O_EXCL: never opens an existing file, nor follows a symbolic link
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// ReadFile reads path, a regular file of its directory: a symbolic link or
// any other kind of file returns ErrNotRegular.
func ReadFile(path string) ([]byte, error) {
	dir, name, err := split(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	if info, err := root.Lstat(name); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: path, Err: ErrNotRegular}
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	// Swapped for something else since: still within the directory
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: path, Err: ErrNotRegular}
	}
	return io.ReadAll(f)
}
