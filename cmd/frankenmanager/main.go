// Command frankenmanager manages a FrankenPHP development environment in
// Docker.
package main

import (
	"os"

	"github.com/leobsst/frankenmanager/internal/cli"
	"github.com/leobsst/frankenmanager/internal/core/vault"
)

func main() {
	// Here only: nothing else (tests) may reach the keychain of the user
	vault.Use(vault.System())
	os.Exit(cli.Execute(os.Args[1:], os.Stdout, os.Stderr))
}
