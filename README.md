<h1>
  <img src="web/mobile/assets/icon-foreground.png" alt="logo" height="100" align="absmiddle" />
  FrankenManager
</h1>

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![PHP](https://img.shields.io/badge/PHP-8.2%20|%208.3%20|%208.4%20|%208.5-777BB4?style=flat-square&logo=php&logoColor=white)](https://php.net)
[![Docker](https://img.shields.io/badge/Docker-Required-2496ED?style=flat-square&logo=docker&logoColor=white)](https://docker.com)
[![FrankenPHP](https://img.shields.io/badge/FrankenPHP-Caddy-00ADD8?style=flat-square&logo=go&logoColor=white)](https://frankenphp.dev)
[![License](https://img.shields.io/badge/License-MIT-green?style=flat-square)](LICENSE)
[![Platform](https://img.shields.io/badge/Platform-macOS%20|%20Linux%20|%20Windows-lightgrey?style=flat-square)]()

✨ A powerful CLI tool for managing local PHP development environments using Docker containers with [FrankenPHP](https://frankenphp.dev) (Caddy + PHP 8.2 / 8.3 / 8.4 / 8.5).

**FrankenManager** simplifies the process of running multiple PHP projects locally with:
- Automatic HTTPS with locally-trusted certificates
- No manual `/etc/hosts` editing (passwordless after setup)
- One command to start/stop your entire development stack
- Multiple PHP versions running side-by-side, switchable per domain
- A single executable, nothing else to install

**Documentation:** [English](https://docs.frankenmanager.dev/en/) · [Français](https://docs.frankenmanager.dev/) · [Releases](https://git.frankenmanager.dev/releases) · [Changelog](CHANGELOG.md) · [Issues](https://git.frankenmanager.dev/issues)

## Features

- Multi-site management with custom local domains (`.test`) and **several PHP versions at once** (8.2, 8.3, 8.4, 8.5), switchable per domain
- PHP hosts, **Node.js apps**, **static hosts**, **proxy hosts** and **aliases**, from one command each
- **Clones** of a project: several branches served at once from one Git repository, each with its own domain, `.env` and database
- **Secrets** of the projects, encrypted on your machine, and their `.env` files written from a template you can commit
- **Passwords encrypted** in the configuration, with a key kept in the keychain of your session
- Trusted HTTPS for every domain (mkcert, or a certificate of your own), including inside the PHP containers
- MariaDB, MySQL and PostgreSQL, with phpMyAdmin and pgAdmin at `https://phpmyadmin.frankenmanager.test` and `https://pgadmin.frankenmanager.test` (on by default, each one can be turned off); optional Redis, Soketi (WebSocket), an S3 server ([Garage](https://garagehq.deuxfleurs.fr)) and a local mail server (SMTP) that keeps every message for the dashboard to show, and optionally reads it in a mail client over IMAP, without Docker
- An optional LAN DNS server, so phones and other machines reach your domains without editing their hosts file
- A web **dashboard** (installable as an app), a secure **remote access**, and an **iOS and Android app** that manages several machines
- **Scheduled tasks**: commands of the machine run on a cron schedule by the daemon, with their history and output, without Docker
- Settings stored in SQLite and applied live when possible, a short `fkm` alias, messages in English or French
- A single executable for macOS, Linux and Windows (arm64 and x86_64, plus Linux armv7), with signed releases

## Install

macOS and Linux:

```bash
curl -fsSL https://git.frankenmanager.dev/install.sh | bash
sudo frankenmanager setup --install-mkcert
```

Windows, in PowerShell (the setup needs an Administrator terminal):

```powershell
irm https://git.frankenmanager.dev/install.ps1 | iex
frankenmanager setup --install-mkcert
```

Then start a project and open the dashboard:

```bash
frankenmanager start "myapp.test"
frankenmanager dashboard
```

FrankenManager needs [Docker](https://www.docker.com). Manual download, verification of the archives and building from source are in the [installation guide](https://docs.frankenmanager.dev/en/getting-started/installation/).

## Documentation

Everything else is in the documentation, in English and French:

| | |
|---|---|
| [Getting started](https://docs.frankenmanager.dev/en/getting-started/introduction/) | Requirements, installation, first setup, a first project |
| [Guides](https://docs.frankenmanager.dev/en/guides/projects/) | Projects, PHP versions, hosts, Caddy, HTTPS, LAN DNS, databases, Redis, WebSocket, S3, updates |
| [Dashboard](https://docs.frankenmanager.dev/en/dashboard/overview/) | The daemon, the web dashboard, the remote access, the HTTP API |
| [Mobile app](https://docs.frankenmanager.dev/en/mobile/overview/) | Installing and pairing the iOS and Android app, security, notifications |
| [Reference](https://docs.frankenmanager.dev/en/reference/cli/) | Every command and setting, the data directory, the services |
| [Troubleshooting](https://docs.frankenmanager.dev/en/troubleshooting/common/) | Common problems and the logs |

## Platform support

| Feature | macOS | Linux | Windows |
|---------|-------|-------|---------|
| Pre-built binary | arm64 + x86_64 | x86_64 + arm64 + armv7 | x86_64 + arm64 |
| Passwordless hosts | sudoers helper | sudoers helper | Admin required |
| mkcert auto-install | Homebrew | Direct download | Chocolatey/Scoop |
| Self-update | yes | yes | yes (Administrator terminal) |

## Development

Requires [Go](https://go.dev) 1.26 or later (and [pnpm](https://pnpm.io) for the dashboard and the mobile app, in `web/`).

```bash
make build        # bin/frankenmanager, for this machine
make build-all    # the 7 release targets in bin/
make test         # never reaches the network, Docker or your real data directory
make lint         # golangci-lint, the version of the CI
make hooks        # once per clone: lint the changed Go code before each commit
make i18n         # every CLI message translated, no stale translation
make web          # builds the embedded dashboard (pnpm), before make build
```

| Path | Content |
|---|---|
| `cmd/`, `internal/` | The Go code: CLI, daemon, compose generation, Caddy, DNS, updater |
| `api/openapi.yaml` | The contract of the daemon's HTTP API |
| `web/app` | The pages and components shared by the dashboard and the mobile app (Vue, Nuxt UI) |
| `web/embedded` | The dashboard built into the binary |
| `web/mobile` | The iOS and Android app (Capacitor), see its [README](web/mobile/README.md) |
| `docker/`, `caddy/`, `php/`, `config/` | Images, Caddy templates and PHP configuration |

How to build, test, translate and release is detailed in the [contributing guide](https://docs.frankenmanager.dev/en/contributing/building/). Releases are published by the `Release` workflow, run by a repository administrator.

## License

Distributed under the MIT License. See [LICENSE](LICENSE) for details.

FrankenManager is built with third-party open source Go modules (CoreDNS, Cobra, SQLite...). Each release archive holds, next to the executable, a `THIRD_PARTY_NOTICES.txt` with their licenses and notices.
