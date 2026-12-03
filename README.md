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

## Features

- Multi-site management with custom local domains (`.test`)
- **Multiple PHP versions** (8.2, 8.3, 8.4, 8.5) running simultaneously, per-domain
- Live PHP version switching per domain (`switch-php`)
- Alternate hosts (aliases) that reverse-proxy to an existing domain's site or proxy host's upstream (`add-alias`), with no extra Caddyfile or container
- Proxy hosts that reverse-proxy straight to a raw upstream address (`add-host <domain> <target>`), with no PHP container or per-site Caddyfile
- Static hosts (HTML sites, built front-end apps, single-page apps) served by the reverse proxy itself (`add-host <domain> --static`), with no PHP container
- Automated SSL certificate generation via mkcert
- Optional extra apt/Composer packages in the PHP image, scoped per PHP version
- FrankenPHP with Caddy reverse proxy
- MariaDB, MySQL and/or PostgreSQL databases with health checks
- Configuration stored in SQLite, changed with `frankenmanager configuration set` (with shell completion), applied live when possible
- Optional Redis cache server, turned on and off live (`service enable redis`)
- Optional Soketi WebSocket server (`service enable soketi`), served over TLS at `wss://ws.frankenmanager.test`
- Optional S3 server ([Garage](https://garagehq.deuxfleurs.fr), `service enable s3`), served over TLS at `https://s3.frankenmanager.test` (path style) and `https://<bucket>.s3.frankenmanager.test` (virtual-host style), with buckets, per-bucket access keys and public buckets managed from the CLI, and per-object ACLs (`public-read` objects in private buckets, as on AWS)
- Short `fkm` alias of the command (configurable, `frankenmanager` always works)
- Messages in English or French, following the system language or forced with `CLI_LANGUAGE`
- phpMyAdmin / pgAdmin for database management, served at `https://localhost`
- Automatic `/etc/hosts` management (passwordless after setup)
- Optional LAN DNS server so other devices reach your domains without editing their hosts file
- Production and development configurations
- Brotli + Gzip compression
- Static asset caching
- Security headers (HSTS, X-Frame-Options, etc.)
- WebSocket support (pre-configured, opt-in)
- Cross-platform support (macOS, Linux, Windows)
- A single executable for macOS, Linux and Windows (arm64 and x86_64, plus Linux armv7)

## Installation

### Option 1: Install script (Recommended)

The install script downloads the latest release for your platform, checks it against the published `SHA256SUMS.txt`, and installs it:

```bash
curl -fsSL https://git.frankenmanager.dev/install.sh | bash
```

It installs the bundle (the `frankenmanager` executable, plus `FrankenManager.app` on macOS) in `/usr/local/lib/frankenmanager` and links it as `/usr/local/bin/frankenmanager`, plus the short alias `/usr/local/bin/fkm` (see [CLI alias](#cli-alias)). Set `VERSION=x.y.z` to pin a version. On Apple Silicon, it picks the arm64 build even from a Rosetta shell.

### Option 2: Manual install

Download the archive for your platform from the [Releases](https://git.frankenmanager.dev/releases) page:

| Platform | Architecture | Archive |
|----------|--------------|---------|
| macOS | Apple Silicon | `frankenmanager-macos-arm64.tar.gz` |
| macOS | Intel | `frankenmanager-macos-x86_64.tar.gz` |
| Linux | x86_64 | `frankenmanager-linux-x86_64.tar.gz` |
| Linux | arm64 | `frankenmanager-linux-arm64.tar.gz` |
| Linux | armv7 | `frankenmanager-linux-armv7.tar.gz` |
| Windows | x86_64 | `frankenmanager-windows-x86_64.tar.gz` |
| Windows | arm64 | `frankenmanager-windows-arm64.tar.gz` |

e.g. on macOS (Apple Silicon):

```bash
curl -fsSL https://git.frankenmanager.dev/releases/latest/download/frankenmanager-macos-arm64.tar.gz | tar -xz -C /tmp
sudo mkdir -p /usr/local/lib
sudo mv /tmp/frankenmanager /usr/local/lib/frankenmanager
sudo ln -sfn /usr/local/lib/frankenmanager/frankenmanager /usr/local/bin/frankenmanager
```

On macOS, keep the extracted `frankenmanager/` directory whole: the DNS watcher service runs through the `FrankenManager.app` next to the executable. Elsewhere, the executable alone is enough.

#### Windows

In PowerShell:

```powershell
irm https://git.frankenmanager.dev/install.ps1 | iex
```

It installs `frankenmanager.exe` in `%LOCALAPPDATA%\Programs\FrankenManager` (no Administrator rights needed), adds that directory to your user PATH, and checks the archive against `SHA256SUMS.txt`. Set `$env:VERSION = "x.y.z"` first to pin a version.

To install manually, extract `frankenmanager.exe` from `frankenmanager-windows-x86_64.tar.gz` (or `-arm64`), or download the bare `frankenmanager-windows-x86_64.exe`, into a directory of your PATH.

Either way, run FrankenManager from an Administrator terminal whenever it changes the hosts file.

### Option 3: From Source

Requires [Go](https://go.dev) 1.26 or later:

```bash
git clone https://github.com/leobsst/frankenmanager.git
cd frankenmanager
make build            # bin/frankenmanager
```

## First-Time Setup

After installation, run the setup command to configure passwordless privilege escalation and install dependencies:

```bash
# macOS/Linux
sudo frankenmanager setup --install-mkcert

# Windows (run in Administrator terminal)
frankenmanager setup --install-mkcert
```

This will:
- Configure passwordless `/etc/hosts` modifications (no more sudo prompts)
- Install mkcert for SSL certificate generation

Check the setup status:

```bash
frankenmanager setup --status
```

## Prerequisites

- Docker & Docker Compose v2
- mkcert (installed automatically with `--install-mkcert`)

## Quick Command Reference

| Command | Description |
|---------|-------------|
| `frankenmanager start [domains] [--path <path>] [--php <version>] [--build]` | Start the development server with optional domains |
| `frankenmanager stop` | Stop the development server |
| `frankenmanager restart [options] [--build]` | Restart all or specific containers |
| `frankenmanager status` | Show current server and container status |
| `frankenmanager list` | List all registered domains with their PHP versions |
| `frankenmanager dns-clients [--all] [--json]` | List the devices using the LAN DNS server (connected in the last 5 minutes, or all) |
| `frankenmanager add-host <domains> [--php <version>] [--root <dir>]` | Add new domains while server is running |
| `frankenmanager add-host <domain> <target> [--no-websocket]` | Add domain(s) that reverse-proxy to a raw upstream address (e.g. `127.0.0.1:8006`) |
| `frankenmanager add-host <domains> --static [--root <dir>] [--spa]` | Add static host(s) (HTML, built front-end app) served without PHP |
| `frankenmanager add-alias <target> <aliases>` | Add alternate host(s) that reverse-proxy to an existing domain or proxy host |
| `frankenmanager remove-host <domains>` | Remove domains (or alternate hosts) while server is running |
| `frankenmanager restore-host [domains] --php <version> \| --static` | Restore archived PHP domains or static hosts |
| `frankenmanager switch-php <domain> --php <version>` | Switch the PHP version for a domain (live, no downtime for other domains) |
| `frankenmanager exec <domain\|version> <command>` | Run a command with a PHP version (or the domain's), from the current directory |
| `frankenmanager reset --db \| --caddyfiles` | Reset configuration and/or Caddyfiles (requires stopped server) |
| `frankenmanager setup` | Configure passwordless operation |
| `frankenmanager update` | Update FrankenManager to latest version |
| `frankenmanager restart --dns` | Restart the LAN DNS server (when `DNS_SERVER=true`) |
| `frankenmanager configuration [list\|get\|set\|reset]` | Show or change the configuration (see [Settings](#settings)) |
| `frankenmanager service enable\|disable\|status [dns\|redis\|s3\|soketi]` | Turn an optional service on or off, live |
| `frankenmanager s3 info` | Show the S3 endpoints, the global credentials and the `.env` settings |
| `frankenmanager s3 bucket list\|create\|delete\|empty\|public\|private` | Manage the S3 buckets (see [S3 server (Garage)](#s3-server-garage)) |
| `frankenmanager s3 key list\|create\|show\|delete` | Manage the per-bucket S3 access keys |
| `frankenmanager s3 aws <args>` | Run the AWS CLI against the S3 server, already set up |
| `frankenmanager s3 garage <args>` | Run Garage's own CLI in the S3 container |
| `frankenmanager completion bash\|zsh\|fish\|powershell` | Generate the shell completion script |
| `frankenmanager trust-ca on \| off \| status [--port <port>]` | Share the local mkcert root CA over the LAN so other devices can trust your `.test` domains (off by default) |
| `frankenmanager daemon start\|stop\|status\|run` | Start, stop or check the daemon: dashboard API, LAN DNS server, root CA sharing (see [Daemon](#daemon)) |
| `frankenmanager daemon password` | Set the password of the dashboard, required for its [remote access](#remote-access-to-the-dashboard) |
| `frankenmanager dashboard [--print]` | Open the dashboard in the browser, at https://frankenmanager.test (see [Dashboard](#dashboard)) |
| `frankenmanager --help` | Show help for all commands |

## Usage

### Start the server

```bash
# Start with specific domains (default PHP version: DEFAULT_PHP_VERSION)
frankenmanager start "domain1.test domain2.test" /path/to/projects

# Start with a specific PHP version
frankenmanager start "myapp.test" --php 8.4

# Start with registered domains from database (after first run)
frankenmanager start

# Start with new domains + registered domains (merges both)
frankenmanager start "newdomain.test"

# Force a rebuild of the PHP images
frankenmanager start --build
```

- **domains** (optional): Space-separated list of local domains (quoted)
  - If omitted, uses domains registered in the database from previous runs
  - If omitted on a fresh install (nothing registered yet), the server starts without any PHP container: only the reverse proxy, the databases and their admin UIs run. Add hosts afterwards with `add-host`, e.g. proxy hosts (`add-host "app.test" 127.0.0.1:3000`) that never need PHP
  - If provided, merges with registered domains (adds new ones to existing)
- **--path** (optional): Path to the directory containing your project folders
  - Uses the `DEFAULT_PROJECT_PATH` setting if not specified (by default `~/Sites` on macOS, `~/projects` on Linux, `%USERPROFILE%\Projects` on Windows; the directory must exist)
  - Only required when at least one PHP domain is served
- **--php** (optional): PHP version for the new domains (`8.2`, `8.3`, `8.4`, `8.5`)
  - Defaults to the `DEFAULT_PHP_VERSION` setting (`8.3`)
  - PHP 8.2 is deprecated: it still works, but a warning is shown
- **--build** (optional): Rebuild the PHP images even if they are up to date

PHP images are not rebuilt on every start: an image is only built when it is missing or when one of its inputs changed (`Dockerfile`, entrypoint, `PHP_IMAGE_DISTRO`, `EXTRA_*_PACKAGES`, `INSTALL_PDFTK`, project path). Use `--build` to force a rebuild, e.g. to pull the latest FrankenPHP base image.

### Multi-Domain Setup

FrankenManager allows you to serve multiple PHP/Laravel projects simultaneously, each with its own local domain. The domain name determines which project folder is served.

**How it works:**

1. The domain name (without TLD) maps to a subdirectory under your projects path
2. Each project must have a `public/` directory (Laravel standard)
3. SSL certificates are automatically generated for each domain
4. All domains are added to `/etc/hosts` pointing to `127.0.0.1`

**Example 1: Initial start with domains**

```bash
frankenmanager start "shop.test blog.test api.test" /home/dev/projects
```

This creates the following mapping and saves the domains to the database:

| Domain | Project Path |
|--------|--------------|
| `https://shop.test` | `/home/dev/projects/shop/public/` |
| `https://blog.test` | `/home/dev/projects/blog/public/` |
| `https://api.test` | `/home/dev/projects/api/public/` |

**Example 2: Restart with registered domains**

After stopping the server, you can restart with the same domains without specifying them:

```bash
frankenmanager start
# Uses: shop.test, blog.test, api.test (from database)
```

**Example 3: Add new domains while keeping existing ones**

```bash
frankenmanager start "admin.test"
# Result: shop.test, blog.test, api.test, admin.test (merged)
```

The server automatically:
- Loads registered domains from the database
- Merges with newly provided domains
- Removes duplicates
- Updates the database with the complete list

**Directory structure required:**

```
/home/dev/projects/
├── shop/
│   └── public/
│       └── index.php
├── blog/
│   └── public/
│       └── index.php
└── api/
    └── public/
        └── index.php
```

**What happens on start:**

1. Validates all domain names format (e.g., `myapp.test`)
2. Generates SSL certificates for each domain via mkcert
3. Adds entries to `/etc/hosts` (passwordless if setup was run)
4. Creates Caddyfile configuration for each domain (HTTP-only worker sites; TLS is handled by the reverse proxy)
5. Builds the PHP images that are missing or outdated (all of them with `--build`), then starts the Docker containers
6. Syncs MariaDB password if changed

### Multi-PHP Version Support

FrankenManager can run multiple PHP versions simultaneously, each in its own FrankenPHP container. Every domain is assigned a PHP version; the Caddy reverse proxy routes traffic to the correct container automatically.

**Supported versions:** 8.2 (deprecated), 8.3, 8.4, 8.5

> PHP 8.2 is deprecated and will be removed in a future release. Using it, through `--php 8.2` or `DEFAULT_PHP_VERSION=8.2`, prints a warning.

#### Assign a PHP version when starting

```bash
# Start domains on PHP 8.4
frankenmanager start "api.test shop.test" --php 8.4

# Start another domain on PHP 8.2 (both versions run side-by-side)
frankenmanager start "legacy.test" --php 8.2
```

#### List domains and their PHP versions

```bash
frankenmanager list
```

#### Switch a domain to a different PHP version

The `switch-php` command moves a domain to another PHP version live — only the affected container is restarted, other domains are not interrupted.

```bash
frankenmanager switch-php "myapp.test" --php 8.5
```

What happens:
1. Moves the domain's Caddyfile to the target version directory
2. Starts a new container for the target version (if not already running)
3. Restarts only the impacted containers
4. Stops any container that no longer serves any domain
5. Updates the reverse proxy configuration

#### Run a command with a domain's PHP version

The `exec` command runs a command with a PHP version (and its extensions, `php.ini`, Composer...), in a one-off container of that version's PHP image. The version is given directly (`8.4`) or taken from a domain. It runs from your current directory, wherever it is: the directory is mounted at the same path in the container, along with the projects root. The container uses the host network, like the PHP containers, so databases and other domains are reachable.

Commands always run as the current user, so created files (`vendor/`, caches...) belong to you. On Windows, which has no Unix user IDs, the `UID`/`GID` settings are used (`1000:1000` if unset).

```bash
cd ~/projects/myapp
frankenmanager exec myapp.test php -v
frankenmanager exec myapp.test composer install

# Or a PHP version directly
frankenmanager exec 8.4 php -v
frankenmanager exec 8.2 composer update
frankenmanager exec myapp.test php artisan migrate --force

# Quoted: run through a shell, so pipes and && work
frankenmanager exec myapp.test "php artisan config:clear && php artisan cache:clear"
```

- Everything after the domain is passed to the command as-is (options such as `-v` or `--help` included).
- Alternate hosts (aliases) use their target domain's PHP version; proxy hosts, and aliases of proxy hosts, have none.
- The server doesn't need to be running, but the PHP image of the version must have been built (`start` / `add-host`).
- A TTY is allocated when run from a terminal (e.g. `php artisan tinker`), and `exec` exits with the command's exit code.

#### Add a host to a specific PHP version

```bash
frankenmanager add-host "newapp.test" --php 8.4
```

#### Default PHP version

Run `frankenmanager configuration set DEFAULT_PHP_VERSION 8.4` to change the default for all commands that accept `--php`. Commands resolve the version in this order: `--php` flag → `DEFAULT_PHP_VERSION` setting → `8.3`.

#### Architecture

Each PHP version gets its own container (`frankenphp-8.2`, `frankenphp-8.3`, etc.) listening on a dedicated internal port. A single Caddy reverse proxy container handles TLS and routes each domain to its version container over plain HTTP.

| PHP Version | Container | Internal HTTP Port |
|-------------|-----------|-------------------|
| 8.2 | `frankenphp-8.2` | 8280 |
| 8.3 | `frankenphp-8.3` | 8380 |
| 8.4 | `frankenphp-8.4` | 8480 |
| 8.5 | `frankenphp-8.5` | 8580 |

Per-site Caddyfiles are stored in version-specific subdirectories:

```
~/.frankenmanager/caddy/sites/
├── php-8.2/
│   └── old_Caddyfile
├── php-8.3/
│   ├── shop_Caddyfile
│   └── blog_Caddyfile
├── php-8.4/
│   └── api_Caddyfile
└── archive/            # Caddyfiles of removed hosts (see restore-host)
    ├── php-8.4/        #   PHP domains, by the version they were served with
    └── static/         #   static hosts
```

### Stop the server

```bash
frankenmanager stop
```

### Restart containers

Restart all containers or specific services:

```bash
# Restart all containers
frankenmanager restart

# Restart only the web server / Caddy
frankenmanager restart --caddy

# Restart only the database
frankenmanager restart --database
# or use the short alias
frankenmanager restart --db

# Restart only the Redis cache (when REDIS_ENABLED=true)
frankenmanager restart --cache

# Restart only phpMyAdmin
frankenmanager restart --phpmyadmin
# or use the short alias
frankenmanager restart --pma

# Restart only the LAN DNS server (when DNS_SERVER=true)
frankenmanager restart --dns

# Restart only the Soketi WebSocket server (when SOKETI_ENABLED=true)
frankenmanager restart --soketi

# Restart only the S3 server (when S3_ENABLED=true)
frankenmanager restart --s3

# Restart multiple specific containers
frankenmanager restart --cache --pma

# Restart with forced SSL regeneration (for Caddy)
frankenmanager restart --caddy --force-ssl

# Rebuild the PHP images, recreate their containers, then restart
frankenmanager restart --build
```

**Available container options:**

| Option | Alias | Container | Description |
|--------|-------|-----------|-------------|
| `--caddy` | - | webserver-and-caddy | Web server with Caddy and FrankenPHP |
| `--database` | `--db` | franken_mariadb | MariaDB database server |
| `--cache` | - | franken_redis | Redis cache server (when `REDIS_ENABLED=true`) |
| `--phpmyadmin` | `--pma` | franken_phpmyadmin | phpMyAdmin database UI |
| `--dns` | - | (daemon) | LAN DNS server (when `DNS_SERVER=true`) |
| `--soketi` | `--ws` | franken_soketi | Soketi WebSocket server (when `SOKETI_ENABLED=true`) |
| `--s3` | - | franken_s3, franken_s3_gateway | Garage S3 server and its ACL gateway (when `S3_ENABLED=true`) |

**Notes:**
- When restarting `--caddy`, SSL certificates are regenerated (use `--force-ssl` to force full regeneration)
- When restarting `--database`, the MariaDB password is automatically synced
- When the LAN DNS server is enabled, `restart` (and `restart --dns`) refreshes its records and applies the DNS settings changed since the last start
- Multiple containers can be restarted simultaneously by combining options
- `restart` never rebuilds images unless `--build` is given

### Check status

```bash
frankenmanager status
```

### Dynamic Host Management

You can add, remove, and restore hosts while the server is running without restarting the entire stack.

#### Add a new host

```bash
# Add a single domain (default PHP version)
frankenmanager add-host "newapp.test"

# Add a domain on a specific PHP version
frankenmanager add-host "newapp.test" --php 8.4

# Add multiple domains
frankenmanager add-host "app1.test app2.test"

# Force SSL certificate regeneration
frankenmanager add-host "newapp.test" --force-ssl

# Serve another directory than <domain without TLD>/public
frankenmanager add-host "api.test" --root monorepo/apps/api/public
```

- **--root** (optional): the directory served, relative to the project path. Defaults to `<domain without TLD>/public`. Its first directory — the project (`monorepo` above) — must exist, otherwise the host is not added; the deeper ones are not checked. Applied when the site Caddyfile is created only: an existing one keeps its root (a warning says so)

This will:
1. Validate the domain name(s)
2. Generate SSL certificates
3. Add entries to `/etc/hosts`
4. Generate Caddyfile configuration(s)
5. Restart only the FrankenPHP container (other services remain untouched)

#### Add a proxy host

Give `add-host` a second argument — a raw upstream address — to register a domain that reverse-proxies straight to it instead of getting its own PHP container. This is useful for fronting another local service (e.g. something running directly on the host, or in an unrelated container) with a `.test` domain and HTTPS.

```bash
# Proxy to a bare host:port
frankenmanager add-host "proxy.test" 127.0.0.1:8006

# Proxy with an explicit scheme
frankenmanager add-host "proxy.test" http://127.0.0.1:8006

# Force SSL certificate regeneration
frankenmanager add-host "proxy.test" 127.0.0.1:8006 --force-ssl

# Refuse the WebSocket connections
frankenmanager add-host "proxy.test" 127.0.0.1:8006 --no-websocket
```

WebSocket connections are forwarded to the upstream (Vite's hot reload, Reverb...). With `--no-websocket`, the reverse proxy answers them `403` instead; the dashboard can switch it later (`PUT /api/v1/hosts/<domain>/websocket`).

This will:
1. Validate the domain name(s) and the upstream target
2. Generate SSL certificates
3. Add entries to `/etc/hosts`
4. Add the domain to the reverse proxy Caddyfile (no per-site Caddyfile, no new PHP container)
5. Restart only the reverse proxy

`--php` is ignored when a target is given — proxy hosts have no PHP container of their own. Proxy hosts are shown in their own table in `frankenmanager list`.

#### Add a static host

Give `add-host` the `--static` option to serve a site made of plain files — an HTML site, or the build output of a front-end app (Vite, Angular, React...) — with no PHP container: the reverse proxy serves the files itself, over HTTPS.

```bash
# Serves <project path>/site/
frankenmanager add-host "site.test" --static

# Serves a build directory
frankenmanager add-host "front.test" --static --root front/apps/web/dist

# Single-page app: unknown paths fall back to /index.html (client-side routing)
frankenmanager add-host "front.test" --static --root front/apps/web/dist --spa
```

- **--root** (optional): the directory to serve, relative to the project path (`DEFAULT_PROJECT_PATH` or the `--path` of `start`). Defaults to the domain without its TLD (`site.test` → `site/`). With `--root`, its first directory — the project — must exist; a warning is shown when the full directory does not exist yet: build the app, then browse
- **--spa** (optional): unknown paths serve `/index.html`, which is never cached. Without it, a missing file is a real 404
- **--php** is ignored: a static host has no PHP container

This will:
1. Validate the domain name(s) and the root
2. Generate SSL certificates
3. Add entries to `/etc/hosts`
4. Create the site Caddyfile `~/.frankenmanager/caddy/sites/static/<domain>_Caddyfile`, imported by the reverse proxy's Caddyfile
5. Restart only the reverse proxy. With the first static host, the reverse proxy is recreated to mount the project path (read-only) and the static site files

The site Caddyfile is created only when missing: edit it freely (cache headers, redirects...), then `frankenmanager restart --caddy`. Static hosts are shown in their own table in `frankenmanager list`; `remove-host` archives their Caddyfile to `sites/archive/static/`. They cannot have alternate hosts (`add-alias`): add another static host with the same `--root` instead.

#### Add an alternate host (alias)

`add-alias` attaches one or more extra domains to a host that's already configured with `add-host`/`start`. Unlike `add-host`, it does **not** create a per-site Caddyfile or a new PHP container: the alias gets its own SSL certificate and `/etc/hosts` entry, and is added to the reverse proxy's Caddyfile only, forwarding to the target's existing site: the PHP site of a domain, or the upstream of a proxy host (with the target as `Host` header in both cases).

```bash
# Add a single alternate host for an existing domain
frankenmanager add-alias "myapp.test" "myapp-alt.test"

# Add multiple alternate hosts at once
frankenmanager add-alias "myapp.test" "alt1.test alt2.test"

# Force SSL certificate regeneration
frankenmanager add-alias "myapp.test" "myapp-alt.test" --force-ssl

# Add an alternate host for a proxy host (added with add-host DOMAIN TARGET)
frankenmanager add-alias "proxy.test" "proxy-alt.test"
```

This will:
1. Validate the target domain or proxy host is already configured
2. Generate SSL certificates for the alias domain(s)
3. Add entries to `/etc/hosts`
4. Add the alias to the reverse proxy Caddyfile (no per-site Caddyfile, no new PHP container)
5. Restart only the reverse proxy

An alias always follows its target's PHP version — including if the target is later moved with `switch-php` — or its proxy host's upstream. Aliases are shown alongside registered domains in `frankenmanager list`.

#### Remove a host

```bash
# Remove a single domain
frankenmanager remove-host "oldapp.test"

# Remove multiple domains
frankenmanager remove-host "app1.test app2.test"

# Remove an alternate host (alias) only, leaving the target untouched
frankenmanager remove-host "myapp-alt.test"

# Remove a proxy host
frankenmanager remove-host "proxy.test"
```

This will:
1. Remove entries from `/etc/hosts`
2. Archive the Caddyfile (not deleted) to `caddy/sites/archive/php-<version>/` for a PHP domain, `caddy/sites/archive/static/` for a static host — skipped for aliases and proxy hosts, which have no Caddyfile of their own
3. Restart only the FrankenPHP container

Removing a domain or a proxy host also removes any alternate hosts (aliases) pointing to it, since they'd otherwise be left proxying to a host that no longer exists.

#### Restore an archived host

```bash
# List all archived hosts
frankenmanager restore-host --list

# Restore a PHP domain, served with PHP 8.4
frankenmanager restore-host "myapp.test" --php 8.4

# Restore multiple domains with SSL regeneration
frankenmanager restore-host "app1.test app2.test" --php 8.4 --force-ssl

# Restore a static host
frankenmanager restore-host "front.test" --static
```

Say what you restore: `--php <version>` for PHP domains (any supported version, not necessarily the one they were archived from), `--static` for static hosts (their root and single-page fallback are read back from their Caddyfile). `--list` shows the type of each archive and, for a PHP domain, the version it was served with.

This will:
1. Move the Caddyfile from `archive/php-<version>/` back to `php-<version>/` (`archive/static/` back to `static/` for a static host)
2. Generate SSL certificates
3. Add entries to `/etc/hosts`
4. Restart only the FrankenPHP container (the reverse proxy for a static host)

Caddyfiles archived by releases before 0.11.0 sit at the root of `archive/`: they are no longer listed nor restored. Move one into `archive/php-<version>/` or `archive/static/` to restore it.

### Caddyfile Customization

Each domain gets its own Caddyfile generated from `caddy/Caddyfile.template`. You can edit a site's Caddyfile directly at `~/.frankenmanager/caddy/sites/php-<version>/<domain>_Caddyfile` to customize behavior for that site.

Each static host (`add-host --static`) gets its own Caddyfile at `~/.frankenmanager/caddy/sites/static/<domain>_Caddyfile`, served by the reverse proxy over HTTPS (it keeps its `tls` line). The projects root is mounted read-only in the reverse proxy at the same path as in the PHP containers, so roots are written `/{$CUSTOM_PATH}/<dir>/`.

If the custom template at `caddy/Caddyfile.template` is unreadable, FrankenManager will automatically fall back to its built-in template.

#### WebSocket support

For a ready-to-use Pusher-compatible WebSocket server shared by every app, see [WebSocket server (Soketi)](#websocket-server-soketi). The steps below are for an app that runs its own WebSocket server.

The generated Caddyfile includes commented-out WebSocket configuration. To enable it for a site:

1. Open the site's Caddyfile (`~/.frankenmanager/caddy/sites/php-<version>/<domain>_Caddyfile`)
2. Replace the default compression directive:

```caddyfile
# Switch from blanket compression to websocket-safe compression
# Comment out:
#   encode br gzip
# Uncomment:
#   @notWebsocket {
#     not path /app*
#   }
#   encode @notWebsocket br gzip
```

3. Uncomment the WebSocket reverse proxy block:

```caddyfile
@websocket {
    path /app*
}
handle @websocket {
    reverse_proxy 127.0.0.1:7006
}
```

4. Restart the Caddy container: `frankenmanager restart --caddy`

#### Internal architecture

Worker sites run on plain HTTP internally. TLS termination happens at the reverse proxy layer (Caddy), which forwards requests over HTTP to the FrankenPHP workers. This means:
- Per-site Caddyfiles do **not** include `tls` directives for worker-to-proxy traffic: the `tls` lines of the template are commented out when a site Caddyfile is generated

### Force SSL certificate regeneration

```bash
frankenmanager start "domain.test" /path/to/projects --force-ssl
```

### Share the root CA over your LAN

mkcert's root CA is only trusted on the machine where it was installed. Accessing your `.test` domains from another device on the same network (phone, another computer) shows a certificate warning until that device trusts the same root CA too.

`trust-ca` serves `rootCA.pem` (never the private key) from your host's LAN IP over plain HTTP, so another device can download and install it without needing an MDM/GPO push. It's off by default and only runs while explicitly turned on:

```bash
# Start sharing on the default port (9080)
frankenmanager trust-ca on

# Start sharing on a custom port
frankenmanager trust-ca on --port 9443

# Check whether sharing is currently active
frankenmanager trust-ca status

# Stop sharing
frankenmanager trust-ca off
```

The [daemon](#daemon) serves it: it stops when the daemon does. `trust-ca on` prints a URL such as `http://192.168.1.42:9080/` - open it in a browser on the other device to download `rootCA.pem`, then install it as a trusted root certificate (Keychain Access on macOS, Certificate Manager on Windows; for iOS and Android, see [iOS and Android devices](#ios-and-android-devices)). Turn sharing back off once the other device has installed it.

### WebSocket server (Soketi)

Apps that need WebSockets (e.g. Laravel broadcasting with Echo) can use an optional [Soketi](https://docs.soketi.app) server, compatible with the Pusher protocol. Turn it on:

```bash
frankenmanager service enable soketi
# Optional: the credentials are generated when empty
frankenmanager configuration get SOKETI_DEFAULT_APP_KEY
```

When the server runs, Soketi starts at once (otherwise on the next `start`): the `franken_soketi` container runs and:

- browsers connect to `wss://ws.frankenmanager.test` (port 443): the reverse proxy terminates TLS with a mkcert certificate and forwards the WebSocket traffic to Soketi. The hosts entry (and the LAN DNS record, when `DNS_SERVER=true`) is added for you;
- PHP apps publish events to its HTTP API at `127.0.0.1:6001` (`SOKETI_PORT`), with no TLS.

Every app shares the default app: use its credentials in each project. For a Laravel app (`BROADCAST_CONNECTION=pusher`, or `BROADCAST_DRIVER` before Laravel 11):

```bash
PUSHER_APP_ID=<SOKETI_DEFAULT_APP_ID>
PUSHER_APP_KEY=<SOKETI_DEFAULT_APP_KEY>
PUSHER_APP_SECRET=<SOKETI_DEFAULT_APP_SECRET>
# Server side: PHP -> Soketi
PUSHER_HOST=127.0.0.1
PUSHER_PORT=6001
PUSHER_SCHEME=http
PUSHER_APP_CLUSTER=mt1

# Browser side: Laravel Echo -> reverse proxy
VITE_PUSHER_APP_KEY="${PUSHER_APP_KEY}"
VITE_PUSHER_HOST=ws.frankenmanager.test
VITE_PUSHER_PORT=443
VITE_PUSHER_SCHEME=https
VITE_PUSHER_APP_CLUSTER="${PUSHER_APP_CLUSTER}"
```

Changing a credential (`configuration set SOKETI_DEFAULT_APP_KEY ...`) takes effect on the next `stop`/`start`. `service disable soketi` removes the container, the reverse proxy route and the `ws.frankenmanager.test` host at once.

### S3 server (Garage)

Apps that store files on S3 (e.g. Laravel's `s3` disk) can use an optional [Garage](https://garagehq.deuxfleurs.fr) server, a lightweight S3-compatible object store. Turn it on:

```bash
frankenmanager service enable s3
frankenmanager s3 info          # Endpoints, global credentials and .env settings
```

When the server runs, Garage starts at once (otherwise on the next `start`): the `franken_s3` container runs behind the `franken_s3_gateway` ACL gateway (see [Object visibility](#object-visibility-acl)), and:

- the S3 API is served over TLS at `https://s3.frankenmanager.test` (path style, `https://s3.frankenmanager.test/<bucket>/<key>`) and at `https://<bucket>.s3.frankenmanager.test` (virtual-host style), with one mkcert certificate covering both. The links of the object browser (public URL, presigned link) use the virtual-host style: `https://<bucket>.s3.frankenmanager.test/<key>`. The hosts entries (and the LAN DNS records, when `DNS_SERVER=true`) of `s3.frankenmanager.test` and of every bucket are added for you;
- PHP apps use the same `https://s3.frankenmanager.test`: the PHP containers resolve it and trust the mkcert CA, and the presigned URLs they generate (`temporaryUrl()`) then also work in the browser and on the other devices. The API also answers without TLS at `http://127.0.0.1:3900` (`S3_PORT`), the endpoint to use in production, where the reverse proxy does not serve the S3 host;
- the objects are stored in `<data directory>/s3` (`S3_DIR`, relative to the data directory or absolute).

**Credentials.** A global access key (`S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY`, generated on the first start) is allowed on every bucket and may create new ones. For an app that must only see its own bucket, create a key limited to it:

```bash
frankenmanager s3 key create media                 # read and write, named media/app
frankenmanager s3 key create media --name cdn --read-only
frankenmanager s3 key list [media]                 # every key, or the keys allowed on a bucket
frankenmanager s3 key show <access-key-id>         # its secret again
frankenmanager s3 key delete <access-key-id>
```

**Buckets.**

```bash
frankenmanager s3 bucket create media [--public]
frankenmanager s3 bucket list                      # public or not, objects, size, keys
frankenmanager s3 bucket empty media [--yes]       # delete every object (asks first)
frankenmanager s3 bucket delete media [--force]    # --force empties it first
```

Deleting a bucket also deletes the keys created for it with `s3 key create`. A bucket name has 3 to 63 lowercase letters, digits and hyphens (no dot, so that its virtual-host style host matches the certificate).

#### Object visibility (ACL)

Buckets are private by default. As on AWS, an object of a private bucket is made public by its ACL, the visibility Laravel sets:

```php
Storage::disk('s3')->putFileAs("chat/media/{$chat->id}", $file, $fileName, 'public'); // public-read
Storage::disk('s3')->put('invoices/1.pdf', $pdf);                                    // private (the default)
Storage::disk('s3')->setVisibility('invoices/1.pdf', 'public');
Storage::disk('s3')->getVisibility('invoices/1.pdf');                                // "public"
Storage::disk('s3')->url('invoices/1.pdf');  // https://s3.frankenmanager.test/media/invoices/1.pdf
```

Anyone can then read the public objects at their S3 URL, without credentials; the anonymous reads of a private object get `403 AccessDenied`, as on AWS. Presigned URLs (`temporaryUrl()`) work for every object.

Garage has no ACL of its own: the `franken_s3_gateway` container (built locally from FrankenManager's sources on the first start, a few MB) serves the S3 API in front of it and records the ACLs. Signed requests are forwarded to Garage untouched; once Garage accepted a write, the gateway records the ACL it carried (`x-amz-acl`, `x-amz-grant-read` of `PutObject`, `CopyObject`, `CreateMultipartUpload`). As on AWS, an object written without ACL, overwritten or copied, is private. The gateway answers `GetObjectAcl` and `PutObjectAcl` itself, after checking their signature and the permission of the key (write to change an ACL). The public objects are marker files in `<S3_DIR>/acl/`; `s3 bucket list` counts them.

Garage's own S3 port is not published: every request goes through the gateway. Objects written before the gateway existed are private: make them public again with `setVisibility()`, or with `frankenmanager s3 aws s3api put-object-acl --bucket media --key <key> --acl public-read`. Only the canned ACLs and the grants to everyone (`AllUsers`) matter; the other grants are accepted and ignored. A browser form upload (`PostObject`) does not record its ACL.

**Public buckets.** To serve a whole bucket, a static site for instance, make the bucket public:

```bash
frankenmanager s3 bucket public media     # anyone can read every object, without credentials
frankenmanager s3 bucket private media    # back to per-object visibility (the default)
```

> ⚠️ Every object of a public bucket can be read and downloaded by anyone reaching this machine, even the ones stored as private. To make only some objects public, keep the bucket private and use the ACLs above.

A public bucket is served by Garage's website endpoint, through the gateway: `index.html` answers for the directories.

**Laravel** (`.env`, see `frankenmanager s3 info` for the actual values):

```env
FILESYSTEM_DISK=s3
AWS_ACCESS_KEY_ID=<S3_ACCESS_KEY_ID or a bucket key>
AWS_SECRET_ACCESS_KEY=<its secret>
AWS_DEFAULT_REGION=us-east-1
AWS_BUCKET=media
AWS_ENDPOINT=https://s3.frankenmanager.test
# Storage::url()
AWS_URL=https://s3.frankenmanager.test/media
AWS_USE_PATH_STYLE_ENDPOINT=true
```

**Content type.** Garage, like AWS, returns the `Content-Type` sent with the upload: an object uploaded without one is served as `application/octet-stream` (downloaded instead of displayed). Laravel guesses it from the file extension; with another client, pass it explicitly (`--content-type`, `ContentType`).

**Command line.** `s3 aws` runs the AWS CLI in a one-off container (`amazon/aws-cli`, downloaded on first use), already set up with the endpoint, the region, the global key and path style. The current directory is its working directory, so local paths must be inside it:

```bash
frankenmanager s3 aws s3 ls s3://media --recursive
frankenmanager s3 aws s3 cp ./logo.png s3://media/img/logo.png    # content type guessed from the extension
frankenmanager s3 aws s3 sync ./public/uploads s3://media/uploads
```

`s3 garage` runs Garage's own CLI in its container, for what the `s3` commands do not cover (statistics, quotas, aliases, repairs):

```bash
frankenmanager s3 garage stats
frankenmanager s3 garage bucket set-quotas media --max-size 1GiB
```

`service disable s3` stops the containers and removes the reverse proxy route and the hosts entries at once; the objects stay in `S3_DIR`. Changing a port, the region or a credential takes effect on the next `stop`/`start`.

### LAN DNS server

The `/etc/hosts` entries only exist on your machine: other devices on the network can't resolve your `.test` domains. Instead of editing the hosts file of each device, you can turn on an optional DNS server ([CoreDNS](https://coredns.io), built into FrankenManager):

```bash
frankenmanager service enable dns
```

When the server runs, it starts at once (otherwise on the next `start`). It resolves every registered domain (including alternate and proxy hosts) to your machine's LAN IP, and forwards every other query to `DNS_UPSTREAM`. It listens on every network interface (`0.0.0.0:53`), so it keeps answering when you switch from Wi-Fi to Ethernet. `start` and `status` print the IP to give the other devices, e.g. `192.168.1.42`. When your machine is connected through several interfaces (e.g. Wi-Fi and Ethernet at once), `start` and `status` list every address the server answers on: on the same network, set two of them as primary and secondary DNS servers so that the devices keep resolving if one interface goes down.

Then point the other devices at it, either:
- per device: set `192.168.1.42` as the DNS server in its Wi-Fi/network settings;
- for the whole network: set it as the DNS server handed out by your router (DHCP settings).

Domains added or removed with `add-host`, `add-alias`, `remove-host` or `restore-host` are picked up within a few seconds, without restarting anything.

| Setting | Default | Description |
|---------|---------|-------------|
| `DNS_SERVER` | `false` | Run the LAN DNS server |
| `DNS_IP` | (auto-detected, kept up to date) | IP the domains resolve to. Set it if the detected LAN IP is wrong (several network interfaces, VPN...): it then stays fixed |
| `DNS_LISTEN_IP` | `0.0.0.0` | Address the server listens on. Set it only if port 53 is already taken on some address (e.g. `systemd-resolved` on Linux): use your LAN IP then |
| `DNS_PORT` | `53` | Port the server listens on. Keep `53`: most devices can't use another port |
| `DNS_UPSTREAM` | `1.1.1.1 8.8.8.8` | Space-separated resolvers for every other query. Use your router's or company's DNS if public resolvers are blocked |

**Notes:**
- The server is not a container: it runs in the FrankenManager [daemon](#daemon) on your machine, so that it sees the real address of each device (behind Docker's VM on macOS and Windows, a container only sees the VM). `status` shows whether it runs ("Server") and how many devices are connected; `frankenmanager restart --dns` restarts it. Releases before it ran a `franken_dns` container: `start`, `restart --dns` and `service enable dns` remove it so that it frees port 53.
- The domains follow your machine's LAN IP: the daemon checks it every few seconds and, when it changes (Wi-Fi to Ethernet, new DHCP lease...), updates the records, which the server reloads on its own. Nothing to restart. `status` shows "Follows LAN IP changes"; it is off when `DNS_IP` is set, since the IP is then fixed. Changing a `DNS_*` setting is picked up within a few seconds too.
- It doesn't depend on your terminal: the daemon runs at login and is relaunched if it crashes (see [Daemon](#daemon)); `stop` stops the server, the next `start` serves again. When the server fails (port refused...), the daemon tries again after 5 seconds, then up to every minute, and logs why in `daemon.log` in the FrankenManager directory. Releases before ran it in a process of its own (`dev.frankenmanager.dns-watcher` LaunchAgent, `frankenmanager-dns-watcher.service` systemd unit): the daemon removes it.
- On Linux, port 53 is reserved to root: `sudo frankenmanager setup` lets the FrankenManager binary use it (`setcap cap_net_bind_service`, needs `libcap2-bin` on Debian/Ubuntu or `libcap` on Fedora/Arch); `update` grants it again to the new binary. Without it, the server can't start and its log tells you so. macOS and Windows need nothing.
- On macOS, if the firewall is on, macOS may ask once whether to allow incoming connections for `frankenmanager`: allow them, or the other devices can't reach the server.
- The other devices still reach the DNS server through the IP you gave them: if your machine's IP changes, they lose it too. Reserve a fixed IP for your machine in your router's DHCP settings (one per network interface, e.g. Wi-Fi and Ethernet) to avoid reconfiguring them.
- `DNS_UPSTREAM` defaults to public resolvers rather than your machine's own: if the router hands this server out, your machine may itself resolve through it, and forwarding to its own resolver would loop.
- Anyone on your network can query this server while it runs. It only answers for your registered domains and forwards the rest, so it exposes no more than your web server already does.
- Combine it with [`trust-ca`](#share-the-root-ca-over-your-lan) so the other devices also trust the HTTPS certificates.
- Setting up a phone, tablet or simulator: see [iOS and Android devices](#ios-and-android-devices).

#### Connected devices

The server records every device that queries it, so you can check that a device really uses it:

```bash
frankenmanager dns-clients          # Devices connected in the last 5 minutes
frankenmanager dns-clients --all    # Also the idle ones (kept 30 days)
frankenmanager dns-clients --json   # Machine-readable list
```

Each device shows its IP, its name when your router knows it (DHCP host name), its MAC address when it is on the same network (`*` marks a private address, which phones change per network), when it last queried the server and how many queries it sent. A device is connected when it queried the server in the last 5 minutes: devices re-query often, as the records live 30 seconds. The list is kept in `db.sqlite` (`dns_clients` table); `reset --db` empties it.

### iOS and Android devices

Reaching your domains from a phone, a tablet, a simulator or an emulator takes two things:
1. **The root CA**, so HTTPS works without warnings: turn on [`trust-ca`](#share-the-root-ca-over-your-lan).
2. **DNS**, so the device resolves your domains to your machine: turn on the [LAN DNS server](#lan-dns-server) (physical devices and Android emulator only).

```bash
frankenmanager trust-ca on     # prints the download URL, e.g. http://192.168.1.42:9080/
frankenmanager status          # prints the DNS server IP, e.g. 192.168.1.42
```

The device and your machine must be on the same network, and your firewall must allow incoming traffic on port 53 (DNS), 9080 (`trust-ca`) and 80/443 (web). Turn `trust-ca off` once your devices have installed the CA.

| | Root CA | DNS |
|---|---|---|
| iPhone / iPad | Profile + full trust (below) | Wi-Fi settings or router |
| iOS Simulator | `xcrun simctl keychain` | Nothing: uses your Mac's `/etc/hosts` |
| Android device | Settings > Install a certificate | Wi-Fi settings or router |
| Android Emulator | Settings > Install a certificate | `-dns-server` option |

#### iPhone / iPad

**Root CA**
1. Open the `trust-ca` URL in **Safari** (other browsers can't install profiles) and download `rootCA.pem`. Allow the configuration profile download.
2. Open **Settings > General > VPN & Device Management** (or the "Profile Downloaded" entry at the top of Settings), select the mkcert profile and tap **Install**.
3. Open **Settings > General > About > Certificate Trust Settings** and turn on full trust for the mkcert root certificate. Without this step, the certificate is installed but not trusted.

**DNS**
1. Open **Settings > Wi-Fi**, tap the **(i)** next to the current network, then **Configure DNS**.
2. Choose **Manual**, remove the existing servers and add your machine's IP (e.g. `192.168.1.42`). This setting only applies to that Wi-Fi network: there is no equivalent on cellular data.
3. If domains still don't resolve, turn off **Limit IP Address Tracking** and **iCloud Private Relay** for that network, and check no VPN or DNS profile (e.g. an ad blocker) is active: they bypass the configured DNS server.

#### iOS Simulator

The simulator uses your Mac's network stack, so the `/etc/hosts` entries already apply: no DNS setup needed. Add the root CA to the booted simulator (it is trusted straight away):

```bash
xcrun simctl keychain booted add-root-cert "$(mkcert -CAROOT)/rootCA.pem"
```

Alternatively, drag `rootCA.pem` onto the simulator window, then install and trust it as on a physical device. Repeat for each simulator (and after erasing one).

#### Android device

**Root CA**
1. Open the `trust-ca` URL in the browser and download `rootCA.pem`.
2. Open **Settings > Security & privacy > More security settings > Encryption & credentials > Install a certificate > CA certificate** (the path varies by vendor: search for "CA certificate" in Settings), confirm **Install anyway** and pick the downloaded file.

This installs a *user* CA: Chrome trusts it, but apps don't by default. To test your own app against your domains, allow user CAs in its debug builds with a [network security config](https://developer.android.com/privacy-and-security/security-config):

```xml
<!-- res/xml/network_security_config.xml, referenced by
     android:networkSecurityConfig="@xml/network_security_config" in AndroidManifest.xml -->
<network-security-config>
    <debug-overrides>
        <trust-anchors>
            <certificates src="user" />
        </trust-anchors>
    </debug-overrides>
</network-security-config>
```

Firefox for Android uses its own certificate store: enable **Settings > About Firefox** (tap the logo 5 times) then **Settings > Secret Settings > Use third party CA certificates**.

**DNS**
1. Open **Settings > Network & internet > Private DNS** and set it to **Off**: a Private DNS hostname bypasses the configured DNS server.
2. Open **Settings > Network & internet > Internet**, tap the gear next to the current Wi-Fi network, then **Edit** (pencil icon) **> Advanced options > IP settings > Static**.
3. Keep the IP address, gateway and prefix length the device currently has, and set **DNS 1** to your machine's IP (e.g. `192.168.1.42`).

Since Android only accepts a custom DNS server with a static IP, setting it in your router's DHCP settings is often simpler when several devices are involved.

#### Android Emulator

The emulator doesn't read your machine's `/etc/hosts`: start it with the LAN DNS server as its resolver.

```bash
emulator -avd <avd_name> -dns-server 192.168.1.42
```

List your AVDs with `emulator -list-avds` (the `emulator` binary lives in `$ANDROID_HOME/emulator`). Install the root CA by pushing it to the emulator, then follow the same Settings steps as on a physical device:

```bash
adb push "$(mkcert -CAROOT)/rootCA.pem" /sdcard/Download/
```

The same app limitation applies: use the network security config above for your own app.

### Daemon

The daemon is the FrankenManager process that keeps running in the background. It serves the API of the dashboard, the [LAN DNS server](#lan-dns-server) and the [root CA sharing](#share-the-root-ca-over-your-lan), and runs the actions that change the shared state (database, Caddyfiles, hosts file, Docker) one at a time.

```bash
frankenmanager daemon start    # Start it in the background (or replace one of another version)
frankenmanager daemon status   # Whether it runs, and its version
frankenmanager daemon stop     # Stop it, and remove it from the login items
frankenmanager daemon run      # Run it in the foreground (what the service manager runs)
```

`start` starts it too, and the commands that need it (LAN DNS server, `trust-ca`) start it when it doesn't run. A daemon of another version, e.g. after `update`, is replaced on its own.

- With `DAEMON_AUTOSTART=true` (the default), it is started at login: on macOS by a LaunchAgent (`~/Library/LaunchAgents/dev.frankenmanager.daemon.plist`), listed as "FrankenManager" in System Settings > General > Login Items through the `FrankenManager.app` of the install directory; on Linux by a systemd user unit (`frankenmanager-daemon.service`). Both relaunch it if it crashes. On Windows, the `FrankenManager` value of the `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` key runs `frankenmanager daemon start` at login (no Administrator rights; a console window shows for a moment), and nothing relaunches it: the next command that needs it does. On Linux without a systemd user instance (e.g. WSL), and with `DAEMON_AUTOSTART=false`, it is a plain background process, started again by the next command that needs it.
- The service keeps the `PATH` of the command that installed it, plus the usual tool directories (Homebrew, `/usr/local/bin`): the service manager's own lacks `mkcert` and `docker`.
- `stop` stops the containers and the LAN DNS server, not the daemon: the dashboard can start the server again.
- Its log is `daemon.log` in the FrankenManager directory.
- The commands that change the server (`start`, `stop`, `restart`, `add-host`, `add-alias`, `remove-host`, `restore-host`, `switch-php`, `service`, `configuration set`, the S3 bucket and key changes) run through it, one at a time, and print its progress as they always did. Run at login, it has no terminal to ask for your password: without the passwordless setup of `sudo frankenmanager setup`, these commands run in their own process instead, where `sudo` can ask; the actions of the dashboard that edit the hosts file need that setup.

**API.** The daemon serves one HTTP/JSON API, versioned under `/api/v1` and described in [`api/openapi.yaml`](api/openapi.yaml):
- on the Unix socket `daemon.sock` of the FrankenManager directory, readable by your user only, for the CLI;
- on `http://127.0.0.1:9081` (`DASHBOARD_PORT`), for the dashboard on this machine: every request needs the token of `daemon.token` (`Authorization: Bearer <token>`), and requests whose `Host` or `Origin` is not this local address are refused (DNS rebinding);
- on `https://127.0.0.1:9444` (`DASHBOARD_HTTPS_PORT`), for the dashboard page of this machine (see [Dashboard](#dashboard));
- on `https://<this machine>:9443` (`DASHBOARD_REMOTE_PORT`) when the [remote access](#remote-access-to-the-dashboard) is on.

`GET /api/health` answers the version of the daemon, the major version of the API (`"api": "v1"`) and its `features` (`dashboard`, `update`, `docker`, `pairing`), which an app tests to adapt to an older or newer daemon. It needs no session (the daemon token stays required on `127.0.0.1:9081`) and tells nothing about the settings or the stack.

The actions answer at once with an operation, run in turn; their steps and result stream on `/api/v1/events` (Server-Sent Events), with the state of the containers whenever Docker reports a change, and whether Docker answers when that changes. When Docker is stopped, the API still answers: `/api/v1/status` reports `"docker": false` and the stack stopped, and the dashboard says so instead of losing the daemon. Besides what the CLI does, the API offers what the dashboard needs: the containers one by one, their CPU and memory usage and a live log stream (read from the Docker Engine API, no `docker` process per call), the certificate of one host, the site Caddyfiles (read, check with Caddy, save, back to the template), the Redis cache (stats, keys, flush), the databases and users of MariaDB, MySQL and PostgreSQL, and the objects of the S3 buckets (list, upload, download, public or private, public URL or temporary link).

**Updates.** `GET /api/v1/update` tells the dashboard whether a newer release is out: the installed version, the latest stable release on GitHub and the notes of every release in between. The daemon keeps the answer one hour (a failed lookup, ten minutes) so the dashboards can poll it; `?refresh=true` (the "Vérifier" button) looks up again. When GitHub is out of reach or its rate limit is reached, the previous answer comes back with the error, or `502` when there is none. The dashboard shows the update in its sidebar footer, but does not install it: the binary lives in a system directory that the daemon, run as your user, cannot write. Run `sudo frankenmanager update` (`frankenmanager update` in an Administrator terminal on Windows) on the host; a running server is stopped and started again on the new version.

#### Dashboard

The daemon serves the dashboard, built into the binary. On this machine, open https://frankenmanager.test (or https://fkm.test, after the `CLI_ALIAS`); the browser then stays signed in for up to a year without use, each visit extending it, until the session is revoked. Without a session (first visit, browser data cleared), the page offers to sign in:

- **Allowed from this machine.** Click "Allow from this machine": FrankenManager opens a window on this machine's desktop showing the same 4-digit code as the page, with Deny as the default button; Allow signs the browser in. The window waits 60 seconds, one request at a time, and a denial blocks new requests for 10 seconds. It is a dialog on macOS, a `zenity` dialog or a notification with buttons (`notify-send`) on Linux, a message box on Windows; without a desktop session the option is not offered.
- **With the dashboard password**, when one is set.
- **From the command line**: `frankenmanager dashboard` opens the page with a one-time code (valid 60 s) that signs it in. On macOS, opening `FrankenManager.app` (next to the binary) does the same.

Another local account or a container can send the request, but neither answer the window nor read the code of the command (the daemon's socket is 0600): it can no longer sign in to the dashboard by itself.

- These names are for this machine only: `start` (or `restart`) gives them a certificate, a hosts entry and a route of the reverse proxy, never a record of the LAN DNS server, and the reverse proxy serves the pages only, not the API.
- A name already taken by one of your hosts (a project, proxy, static host or alias called `frankenmanager.test`) stays with it, and its pages cannot sign in the dashboard: use the other name, or change `CLI_ALIAS`.
- The page signs in by calling the daemon at `https://127.0.0.1:9444` (`DASHBOARD_HTTPS_PORT`), which no other device reaches, from these names only (`Origin` and `Host` checked); its session is kept in the browser. With `DASHBOARD_LOCAL_AUTH=true`, it asks for the password instead.
- Before the stack runs, `frankenmanager dashboard` opens `https://127.0.0.1:9444` itself.
- When the daemon stops or restarts (`frankenmanager daemon stop`/`start`, an update), the open page keeps retrying and recovers by itself once it answers, signing in again on this machine if needed: no reload.
- From another device, the dashboard answers at the [remote access](#remote-access-to-the-dashboard), with the password.
- The dashboard speaks French or English: the language of the browser (of the phone in the mobile app) by default, or the one chosen in its Settings page ("Langue du système", Français, English), remembered on each device. Dates, numbers and sizes follow it. The messages written by the daemon itself (operation steps, API errors, setting descriptions) follow its `CLI_LANGUAGE` setting instead, like the CLI.
- The Settings page also sets the text size of the whole interface (Auto, 90 % to 150 %), remembered on each device. Auto keeps the default size, except in the iPad app running on a Mac, which macOS draws at 77 %: it gets 130 %. The size zooms the whole page (CSS `zoom`) on every platform, so the layout always fits the window. Pinching stays possible; double tap and iOS zooming in on a focused field do not zoom, and the fields use the `text-sm` size on phones.
- On a phone, the tabs of a page are a segmented control: native (`UISegmentedControl`) below the header in the iPhone app, drawn in HTML elsewhere. From the tablet up, they stay underlined.
- The logs drop the ANSI colour codes some services write (Garage), which phones drew as empty boxes.
- Forms start empty (examples as placeholders): new projects take `DEFAULT_PHP_VERSION`, the database forms only offer the engines of `DB_ENGINES` and do not create the user by default, and nothing is preselected for the SSL regeneration or the S3 explorer. Every password field can show what was typed.
- The optional services (DNS, Redis, S3, WebSocket) are only turned on and off in Configuration › Optional services; while one is off, its page leaves the menu, the search and its route (Containers › Optional services links to that section).
- The Configuration page is split into sections (submenu), with the search and "Customized only" looking through all of them; `?section=` opens one.
- Once installed (PWA), the sidebar shows the managed machine, which leads to the instance list ("Changer d'instance"): the installed dashboard, like the mobile app, manages other machines too; opened in a browser tab, it manages this machine only (see [Install the dashboard on a phone](#install-the-dashboard-on-a-phone)). The dashboard no longer shows Local / Remote tags.
- The **Machine** page shows the host the daemon runs on (`GET /api/v1/host/system`): system, processor, memory, uptime, the disks of the data and projects directories, the daemon, the Docker engine (its version, CPUs and memory) and the network interfaces.
- From the source, `make web` builds the pages (pnpm) before `make build`; without it, the daemon answers that the dashboard is not part of the build.
- Every icon is part of the build (Lucide, through Nuxt UI): the pages, the installed app and the mobile app never ask a third-party server (such as the Iconify API) for one, offline or not.
- Its TypeScript types of the API (`web/app/src/lib/api.gen.ts`) are generated from `api/openapi.yaml` by `pnpm --dir web gen:api`: run it after changing the spec and commit the result, the CI fails when they differ.
- Its texts live in `web/app/src/locales/fr.json` and `en.json` (vue-i18n, keys by page such as `overview.restart`). `pnpm --dir web i18n:check`, run by the CI, fails when the two files do not have the same keys, a message is empty or invalid, or a key used in the code is missing.

#### Remote access to the dashboard

The dashboard answers on this machine only by default (`DASHBOARD_ACCESS=local`). To reach it from another device:

```bash
frankenmanager daemon password                        # Set the password (asked twice, not shown)
frankenmanager configuration set DASHBOARD_ACCESS lan # Or internet
frankenmanager trust-ca on                            # Then install the root CA on the device
```

- `lan` accepts the local networks only (private addresses, IPv6 ULA, link-local, Tailscale's 100.64.0.0/10); `internet` accepts any address, e.g. through a router port forward or a tunnel.
- The remote access is HTTPS only, on `DASHBOARD_REMOTE_PORT` (9443), with a certificate made with mkcert for this machine (its LAN address, its name, `localhost`), renewed when the address changes; set `DASHBOARD_TLS_CERT` and `DASHBOARD_TLS_KEY` to use your own (a public name, a tunnel's).
- A password is required: without `DASHBOARD_PASSWORD`, the remote access stays off. It is stored hashed (PBKDF2-SHA256), never in clear. On this machine it is optional: `DASHBOARD_LOCAL_AUTH=true` requires it too.
- `DASHBOARD_ALLOWED_IPS` restricts the remote access to some addresses and networks: IPv4, IPv6 and CIDR, comma-separated (`192.168.1.0/24, 2001:db8::/32`).
- A mobile app and the dashboard of another machine reach it too: the origins of a Capacitor app (`capacitor://localhost` on iOS, `https://localhost` on Android), of its dev server (`http://localhost:<port>`) and any HTTPS origin get the CORS headers, the preflight requests included. They sign in with `POST /api/v1/auth/login` and send the answered token as `Authorization: Bearer`; the session cookie never crosses origins (no `Access-Control-Allow-Credentials`, and a cookie sent across origins is ignored), so a page without a session of this machine reaches nothing but the sign-in and the pairing, both under the lockout below. Any other origin is refused.
- **Pairing by QR code.** Rather than typing the password on a phone, open the remote access page of the dashboard and click "Appairer un appareil" (enabled while the remote access is open): the app scans the QR code and gets its own session. The QR code holds `https://frankenmanager.dev/pair#v=1&url=<remote access>&code=<one-time code>&name=<host name>&ca=<fingerprint>` (a link the system only opens with the app of the project, the parameters being in the fragment that no server receives); the app sends the code to `POST /api/v1/auth/pair` with its device name, and pins the root CA by its fingerprint (lowercase hex SHA-256 of the mkcert root CA, left out with `DASHBOARD_TLS_CERT`). A code (`POST /api/v1/auth/pairing`, asked remotely with the password again) holds 128 random bits, is valid 5 minutes and once, and lives in the daemon's memory only, hashed: a restart forgets it. At most 5 are valid at once. A wrong code counts as a wrong password for the lockout below, and pairing respects `DASHBOARD_ALLOWED_IPS`. The paired device is listed with the others and can be signed out the same way.
- Each device signs in with the password and gets a session, valid 30 days after its last use (a year for the dashboard of this machine); the dashboard lists them and can sign any of them out. Changing the password signs every device out. The sign-ins, pairings, failures and refused addresses are logged (the last 1,000).
- The destructive actions (stop the stack or a container, remove a host, reset a Caddyfile, delete buckets, objects, keys, databases or users, flush Redis, change a `DASHBOARD_*` setting) stay available remotely, but ask for the password again.
- Five wrong passwords from an address lock it for 15 minutes.
- The settings apply within 30 seconds, without restarting anything.

#### Install the dashboard on a phone

From the [remote access](#remote-access-to-the-dashboard), the dashboard installs as an app (PWA), with no store: its own icon and window, without the browser's bars. Install the root CA on the phone first (`frankenmanager trust-ca on`, see [iOS and Android devices](#ios-and-android-devices)): the browser installs the app on a trusted certificate only.

- iOS: open `https://<this machine>:9443` in **Safari**, tap **Share**, then **Sur l'écran d'accueil** (Add to Home Screen).
- Android: open it in **Chrome**, then **⋮ > Installer l'application** (Install app), or accept the banner Chrome offers.

Like the mobile app, the installed dashboard manages several machines (opened in a browser tab without being installed, it manages the machine serving it only, without the instance list): "Changer d'instance" (sidebar) opens the instance list, where "Ajouter une instance" signs in to another machine's remote access with its address and dashboard password. That machine must run a FrankenManager that accepts the other dashboards (see [Remote access](#remote-access-to-the-dashboard)), have its remote access open, and its root CA must be trusted on the device. The list shows each machine's state and opens one with a tap. Its menu (also opened with a long press or a right click on the row) edits it (name and tags, kept without the password; address, signing in again with the password) or removes it (closing its session), which a swipe to the left does too; a machine whose session expired asks to sign in again. Tags sort the list: chips above it filter on one of them. The list holds 20 instances at most. The machine serving the dashboard stays first and cannot be removed. The list and the session tokens are kept in this browser, per address of the dashboard. The address field suggests the network of the device (`192.168.0.x`), which the daemon of the dashboard tells from the address the device reaches it with (`GET /api/v1/client/network`; on this machine, its LAN address); the mobile app reads it from the phone. The app opens even when the daemon is stopped or the phone is off the network, showing that the daemon does not answer until it does. Only the pages are kept on the phone (the page and its scripts, styles and icons); the API answers, `/config.json` and any other site are never cached. When the daemon serves a new version (after `update`), the app offers **Recharger** instead of switching in the middle of what you are doing. The pages of this machine (https://frankenmanager.test, `https://127.0.0.1:9444`) install no offline cache: they always load the daemon's current version.

#### Mobile app

An iOS and Android app (Capacitor) manages several instances through their remote access, with the same pages as the dashboard. Pair it by scanning the QR code shown by the dashboard (or sign in with the address and the password); each session token is kept in the iOS Keychain or the Android Keystore. Its Settings page can lock it with Face ID, Touch ID or the fingerprint (the device passcode as fallback): asked at launch and on every return after 30 seconds in the background. It lives in [`web/mobile`](web/mobile/README.md), next to the dashboard in the `web/` pnpm workspace, and is built apart from `make web`: `pnpm --dir web mobile:build`, `mobile:ios` and `mobile:android` prepare the web bundle and the native projects (signing and version come from environment variables, see its README). It is not published to the stores yet.

### Show version

```bash
frankenmanager --version
```

### Show help

```bash
frankenmanager --help
frankenmanager start --help
frankenmanager add-host --help
frankenmanager add-alias --help
frankenmanager remove-host --help
frankenmanager restore-host --help
frankenmanager switch-php --help
frankenmanager list --help
frankenmanager reset --help
frankenmanager setup --help
```

### Show the image build logs

PHP images are built quietly. Add `--verbose`, before or after the command, to follow the `docker build` logs whenever a command builds an image (`start`, `start --build`, `restart --build`, or `add-host` / `restore-host` / `switch-php` on a new PHP version):

```bash
frankenmanager start --build --verbose
```

### Reset configuration and/or Caddyfiles

Reset specific FrankenManager components to their default state. This is useful when you want to start fresh or clean up your configuration.

⚠️ **IMPORTANT**:
- The server must be stopped before running this command
- This action cannot be undone
- You will be prompted for confirmation before proceeding
- **This does NOT affect your MariaDB database data** (your application data is safe)

```bash
# Reset only FrankenManager configuration (domain list)
frankenmanager reset --db

# Reset only custom Caddyfiles
frankenmanager reset --caddyfiles

# Reset both configuration and Caddyfiles
frankenmanager reset --db --caddyfiles
```

**What gets reset:**

| Option | Alias | What it does |
|--------|-------|--------------|
| `--db` | `--database` | Clears the registered domain list in FrankenManager's configuration (`db.sqlite`) |
| `--caddyfiles` | `--caddy` | Deletes every per-site Caddyfile in `caddy/sites/php-<version>/` (the archive is kept) |

**Use cases:**
- Clean up after testing multiple domains
- Remove all custom Caddyfiles before rebuilding configurations
- Reset to a clean state when troubleshooting issues
- Prepare for a fresh start without reinstalling FrankenManager

**Notes**:
- Archived Caddyfiles (in `caddy/sites/archive/`) are not affected by the reset command
- Your MariaDB database data remains untouched - this only resets FrankenManager's own configuration
- If you need to reset MariaDB data, you must manually delete the Docker volume

### Update to latest version

FrankenManager can update itself when new releases are available:

```bash
# Check for updates without installing
frankenmanager update --check

# Update to latest version (requires admin/sudo, see below)
sudo frankenmanager update

# Force reinstall latest version (requires admin/sudo)
sudo frankenmanager update --force
```

**Note**: the binary is installed in a system directory (e.g. `/usr/local/lib`), so `frankenmanager update` and `frankenmanager update --force` need to be run with `sudo` (or as an administrator). `frankenmanager update --check` does not modify anything and does not require elevated privileges.

`update` only downloads over https (redirects to plain http are refused) and installs nothing unless the archive matches its line in the release's `SHA256SUMS.txt`: a missing file, a missing line or a different checksum cancels the update before anything is replaced. When the binary holds a release public key, `SHA256SUMS.txt` must also come with a valid `SHA256SUMS.txt.sig` (Ed25519), which signs the version with the checksums: the files of an older release published again under a newer tag are refused; `--verbose` tells when a build has none and the signature is not checked.

Once the new version is installed, `update` also refreshes the static files of your data directory (`Dockerfile`, `docker/entrypoint.sh`, `caddy/Caddyfile.worker`, `caddy/Caddyfile.template`, `php/php.ini`, `php/php-prod.ini`), as your user even under `sudo`. Generated files (`caddy/Caddyfile`, `docker-compose-generated.yml`, per-site Caddyfiles) and the per-version `php/<version>/php.ini` are left untouched.

When a new version is installed and the server runs, `update` stops it first (`frankenmanager stop`) and starts it again on the new version right after (`frankenmanager start`), both as your user even under `sudo`; a stopped server stays stopped, and nothing is stopped when you are already up to date. If the install fails, the server is started again on the version still installed.

On Linux, `update` also gives the new binary the permission to use port 53 for the [LAN DNS server](#lan-dns-server), which replacing the file drops; if it can't, it tells you to run `sudo frankenmanager setup`.

`update` also installs the [CLI alias](#cli-alias) when missing (releases before it had none).

On Windows, run `frankenmanager update` from an Administrator terminal: the running `frankenmanager.exe` is moved aside and removed by the next update.

FrankenManager also notifies you when a new version is available. This check never slows a command down: the latest release found on GitHub is cached for 6 hours (in `update_check.json` in the data directory) and refreshed in the background, so a new release is announced from the next command on.

## Configuration

### Data Directory

FrankenManager stores all configuration files, certificates, and generated data in a dedicated directory:

| Platform | Location |
|----------|----------|
| macOS/Linux | `~/.frankenmanager/` |
| Windows | `%LOCALAPPDATA%\frankenmanager\` |

You can override this location with the `FRANKENMANAGER_DATA_DIR` environment variable.

**Directory structure:**

```
~/.frankenmanager/
├── db.sqlite               # Configuration (including the database passwords) and server state (domains)
├── .db_password_history_*  # Previous database root passwords (used to sync password changes)
├── docker-compose-generated.yml  # Docker Compose configuration (regenerated on start)
├── Dockerfile              # Custom FrankenPHP image
├── caddy/
│   ├── Caddyfile           # Main Caddy configuration
│   ├── Caddyfile.template  # Per-site template
│   ├── sites/
│   │   ├── php-<version>/  # Site configs of the domains served by that PHP version
│   │   ├── static/         # Site configs of the static hosts (served by the reverse proxy)
│   │   └── archive/        # Archived site configs (from remove-host): php-<version>/ and static/
│   ├── certs/              # SSL certificates
│   ├── data/               # Caddy data
│   ├── config/             # Caddy config
│   └── log/                # Access and error logs
├── dns/                    # LAN DNS server config and records (when DNS_SERVER=true)
├── phpmyadmin/             # Generated phpMyAdmin config (multi-server auto-login)
├── garage/                 # Generated Garage and AWS CLI configs, gateway build context (when S3_ENABLED=true)
├── s3/                     # S3 metadata, objects and ACLs (S3_DIR, when S3_ENABLED=true)
├── php/
│   ├── php.ini             # PHP configuration
│   └── php-prod.ini        # Production overrides
└── database/               # MariaDB data
```

Check your data directory location:

```bash
frankenmanager setup --status
```

### Server State Database

FrankenManager uses a SQLite database (`db.sqlite`) to store server state and domain configurations. This provides:

- **Real-time status checking**: Server status reflects actual Docker container states
- **Reliable state management**: ACID-compliant database transactions
- **Timestamps**: Track when domains were added and when status changed
- **Data integrity**: Unique constraints prevent duplicate domains
- **Future-proof**: Easy schema evolution for new features

**Database Schema:**

```sql
-- Server state table
CREATE TABLE server_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    status TEXT NOT NULL DEFAULT 'stopped',
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Domains table
CREATE TABLE domains (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    domain TEXT NOT NULL UNIQUE,
    php_version TEXT NOT NULL DEFAULT '8.3',
    added_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Aliases table (alternate hosts added via `add-alias`)
CREATE TABLE aliases (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    alias_domain TEXT NOT NULL UNIQUE,
    target_domain TEXT NOT NULL,
    added_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Proxies table (raw upstream proxy hosts added via `add-host <domain> <target>`)
CREATE TABLE proxies (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    domain TEXT NOT NULL UNIQUE,
    target TEXT NOT NULL,
    added_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Static hosts table (added via `add-host <domain> --static`), root relative to the project path
CREATE TABLE static_hosts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    domain TEXT NOT NULL UNIQUE,
    root TEXT NOT NULL,
    spa INTEGER NOT NULL DEFAULT 0,
    added_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);
```

### Settings

The configuration lives in the `configuration` table of `db.sqlite`: only the values you change are stored, the others use their default. Show and change it with the `configuration` command (alias `config`):

```bash
frankenmanager configuration                         # Every setting, its value, its source and how a change applies
frankenmanager configuration get DEFAULT_PHP_VERSION # The value alone, for scripts
frankenmanager configuration set DEFAULT_PHP_VERSION 8.4
frankenmanager configuration set REDIS_ENABLED true  # Starts Redis at once when the server runs
frankenmanager configuration reset WEB_HTTPS_PORT    # Back to the default
frankenmanager configuration --show-secrets          # Show the passwords in clear
```

Names are case-insensitive and values are checked (`true`/`false`, ports, PHP versions, IPs...). Depending on the setting, a change applies:

| Applies | Settings | What happens |
|---------|----------|--------------|
| live | `REDIS_ENABLED`, `DNS_SERVER`, `SOKETI_ENABLED`, `S3_ENABLED` | The service starts or stops at once (same as `service enable\|disable`) |
| immediate | `CLI_ALIAS` | The alias is replaced at once |
| next command | `CLI_LANGUAGE`, `DEFAULT_PHP_VERSION`, `DEFAULT_PROJECT_PATH` | Read by the next command |
| `restart --dns` | `DNS_IP`, `DNS_LISTEN_IP`, `DNS_PORT`, `DNS_UPSTREAM` | Refreshes the LAN DNS server |
| `restart --database` | `MARIADB_ROOT_PASSWORD`, `MYSQL_ROOT_PASSWORD` | Syncs the root passwords |
| `restart --build` | `PHP_IMAGE_DISTRO`, `INSTALL_PDFTK`, `EXTRA_*_PACKAGES*`, `WWWGROUP` | Rebuilds the PHP images |
| stop/start | everything else (ports, versions, `DB_ENGINES`, `APP_ENV`...) | The containers must be recreated |

When the server runs, `configuration set` tells which command applies the change; nothing is restarted behind your back.

**Shell completion.** `configuration set` completes the setting names (with their description) and their accepted values. Install the completion once, then again after changing the alias:

```bash
echo 'source <(frankenmanager completion zsh)' >> ~/.zshrc    # zsh (after compinit)
echo 'source <(frankenmanager completion bash)' >> ~/.bashrc  # bash (needs bash-completion)
frankenmanager completion fish > ~/.config/fish/completions/frankenmanager.fish
frankenmanager completion powershell >> $PROFILE
```

| Setting | Default | Description |
|---------|---------|-------------|
| `CLI_ALIAS` | `fkm` | Short alias of the command, see [CLI alias](#cli-alias) (empty: none) |
| `CLI_LANGUAGE` | `auto` | Language of the messages: `auto`, `en` or `fr`, see [Language](#language) |
| `DASHBOARD_PORT` | `9081` | Port of the dashboard API, on 127.0.0.1, see [Daemon](#daemon) |
| `DASHBOARD_HTTPS_PORT` | `9444` | HTTPS port of the dashboard on 127.0.0.1, behind https://frankenmanager.test, see [Dashboard](#dashboard) |
| `DAEMON_AUTOSTART` | `true` | Run the daemon at login through the OS service manager; `false`: started on demand only |
| `DASHBOARD_ACCESS` | `local` | Who reaches the dashboard: `local` (this machine), `lan` (also the local networks) or `internet` (any address), see [Remote access](#remote-access-to-the-dashboard) |
| `DASHBOARD_REMOTE_PORT` | `9443` | HTTPS port of the remote access |
| `DASHBOARD_PASSWORD` | | Password of the dashboard, stored hashed; required for the remote access (set it with `frankenmanager daemon password`) |
| `DASHBOARD_ALLOWED_IPS` | | Addresses allowed remotely (IPv4, IPv6, CIDR, comma-separated); empty allows every address the mode allows |
| `DASHBOARD_LOCAL_AUTH` | `false` | Require the password on this machine too |
| `DASHBOARD_TLS_CERT` / `DASHBOARD_TLS_KEY` | | Certificate of the remote access (PEM files); generated with mkcert when empty |
| `DASHBOARD_PAIR_HOST` | `frankenmanager.dev` | Domain of the pairing QR code link (`https://<domain>/pair#…`). It must be the domain the mobile app was built for (`PAIR_HOST`, see [web/mobile](web/mobile/README.md)) |
| `APP_ENV` | `dev` | `dev` for local development (always the case on a workstation), `prod`/`production` only to run FrankenManager on a public/cloud server, see [Production Mode](#production-mode) |
| `DEFAULT_PHP_VERSION` | `8.3` | Default PHP version for new domains (`8.2` (deprecated), `8.3`, `8.4`, `8.5`) |
| `UID` | (current user) | System user ID for file ownership |
| `GID` | (current group) | System group ID for file ownership |
| `DEFAULT_PROJECT_PATH` | `~/Sites` (macOS), `~/projects` (Linux), `%USERPROFILE%\Projects` (Windows) | Projects root used when `start` has no `--path`; it is not created automatically |
| `CADDY_DIR` | `./caddy` | Caddy files directory, certificates in its `certs/` (relative to the data directory, or absolute) |
| `DATABASE_DIR` | `./database` | Database data directory |
| `MARIADB_ROOT_PASSWORD` | (auto-generated) | MariaDB root password |
| `EXPOSE_SERVICES` | `false` | Expose services to the network (not just localhost) |
| `DB_PORT` | `3306` | MariaDB port |
| `PMA_PORT` | `8080` | phpMyAdmin port |
| `DB_ENGINES` | `mariadb` | Database engines to run, comma-separated: `mariadb`, `mysql`, `postgresql` |
| `MYSQL_ROOT_PASSWORD` | (auto-generated) | MySQL root password |
| `MYSQL_PORT` | `3307` | MySQL port |
| `POSTGRES_PASSWORD` | (auto-generated) | PostgreSQL password (also the pgAdmin password) |
| `POSTGRES_PORT` | `5432` | PostgreSQL port |
| `PGADMIN_PORT` | `8081` | pgAdmin port |
| `REDIS_ENABLED` | `false` | Run the Redis cache container |
| `REDIS_PORT` | `6379` | Redis port |
| `REDIS_PASSWORD` | (empty) | Redis password (`requirepass`); never generated. Without it Redis has no authentication and stays on `127.0.0.1`, even with `EXPOSE_SERVICES=true` |
| `SOKETI_ENABLED` | `false` | Run the Soketi WebSocket server (see [WebSocket server (Soketi)](#websocket-server-soketi)) |
| `SOKETI_PORT` | `6001` | Soketi port the PHP apps reach (browsers use `wss://ws.frankenmanager.test`) |
| `SOKETI_DEFAULT_APP_ID` | (auto-generated) | Soketi default app ID |
| `SOKETI_DEFAULT_APP_KEY` | (auto-generated) | Soketi default app key |
| `SOKETI_DEFAULT_APP_SECRET` | (auto-generated) | Soketi default app secret |
| `S3_ENABLED` | `false` | Run the Garage S3 server (see [S3 server (Garage)](#s3-server-garage)) |
| `S3_DIR` | `./s3` | S3 objects directory (relative to the data directory, or absolute) |
| `S3_PORT` | `3900` | S3 API port the PHP apps reach, served by the ACL gateway (browsers use `https://s3.frankenmanager.test`) |
| `S3_WEB_PORT` | `3902` | Port of Garage's website endpoint behind the gateway, in production (on `127.0.0.1`) |
| `S3_GARAGE_PORT` | `3904` | Port of Garage's S3 API behind the gateway, in production (on `127.0.0.1`) |
| `S3_ADMIN_PORT` | `3903` | Port of Garage's admin API, always on `127.0.0.1` |
| `S3_REGION` | `us-east-1` | S3 region |
| `S3_ACCESS_KEY_ID` | (auto-generated) | Global access key ID (`GK` + 24 hex digits), allowed on every bucket |
| `S3_SECRET_ACCESS_KEY` | (auto-generated) | Global secret access key (64 hex digits) |
| `S3_ADMIN_TOKEN` | (auto-generated) | Garage admin API token |
| `S3_RPC_SECRET` | (auto-generated) | Garage internal RPC secret (64 hex digits) |
| `WEB_HTTP_PORT` | `80` | Web server HTTP port |
| `WEB_HTTPS_PORT` | `443` | Web server HTTPS port |
| `DNS_SERVER` | `false` | Run the LAN DNS server (see [LAN DNS server](#lan-dns-server)) |
| `DNS_IP` | (auto-detected) | IP the LAN DNS server resolves domains to |
| `DNS_LISTEN_IP` | (every interface) | Address the LAN DNS server listens on |
| `DNS_PORT` | `53` | LAN DNS server port |
| `DNS_UPSTREAM` | `1.1.1.1 8.8.8.8` | Resolvers the LAN DNS server forwards other queries to |
| `MYSQL_MAX_ALLOWED_PACKET` | `512M` | MariaDB max packet size |
| `PHP_IMAGE_DISTRO` | `alpine` | Base distribution of the PHP images: `alpine` (smaller) or `trixie` (Debian, glibc) |
| `INSTALL_PDFTK` | `false` | Install `pdftk` in the PHP image (adds a Java runtime, ~200 MB) |
| `EXTRA_APK_PACKAGES` | (empty) | Extra Linux (apk) packages to install in the PHP image when `PHP_IMAGE_DISTRO=alpine`, space-separated, for every PHP version |
| `EXTRA_APK_PACKAGES_<version>` | (empty) | Extra apk packages for one PHP version only (e.g. `EXTRA_APK_PACKAGES_84`), merged with `EXTRA_APK_PACKAGES` |
| `EXTRA_APT_PACKAGES` | (empty) | Extra Linux (apt) packages to install in the PHP image when `PHP_IMAGE_DISTRO=trixie`, space-separated, for every PHP version |
| `EXTRA_APT_PACKAGES_<version>` | (empty) | Extra apt packages for one PHP version only (e.g. `EXTRA_APT_PACKAGES_84`), merged with `EXTRA_APT_PACKAGES` |
| `EXTRA_COMPOSER_PACKAGES` | (empty) | Extra global Composer packages to install in the PHP image, space-separated, for every PHP version |
| `EXTRA_COMPOSER_PACKAGES_<version>` | (empty) | Extra global Composer packages for one PHP version only (e.g. `EXTRA_COMPOSER_PACKAGES_84`), merged with `EXTRA_COMPOSER_PACKAGES` |

`EXPOSE_SERVICES=true` exposes Redis only when `REDIS_PASSWORD` is set: Redis is shared by every project (sessions, cache, queues) and has no authentication without it, so it otherwise stays on `127.0.0.1`. To reach it from the network, run `frankenmanager configuration set REDIS_PASSWORD <password>` (or set it in the dashboard: Redis › Server, which can generate one, or Configuration › Redis) then `stop`/`start`: Redis then requires that password (also on `127.0.0.1`), so set it in your apps too (e.g. `REDIS_PASSWORD` in a Laravel `.env`). The dashboard uses it on its own.

### Base Image (Alpine / Trixie)

The PHP images are built on Alpine by default, which keeps them around half the size of the Debian ones. Run `frankenmanager configuration set PHP_IMAGE_DISTRO trixie` to build on Debian Trixie instead, e.g. if a project relies on glibc-specific behavior (`iconv` transliteration, locales...).

`pdftk` is not installed by default since it needs a Java runtime (~200 MB). Run `frankenmanager configuration set INSTALL_PDFTK true` to add it, on either distribution.

### Extra Packages (apk / apt / Composer)

The custom FrankenPHP image can install additional Linux and global Composer packages on top of the built-in ones, configured with `frankenmanager configuration set`. Linux packages are read from `EXTRA_APK_PACKAGES` on Alpine and from `EXTRA_APT_PACKAGES` on Trixie, as package names differ. `<version>` is the PHP version without the dot (`82`, `83`, `84`, `85`).

```bash
# Applies to every PHP version
frankenmanager configuration set EXTRA_APK_PACKAGES "htop vim"
frankenmanager configuration set EXTRA_COMPOSER_PACKAGES deployer/deployer

# Applies to PHP 8.4 only, merged with the settings above
frankenmanager configuration set EXTRA_APK_PACKAGES_84 redis
frankenmanager configuration set EXTRA_COMPOSER_PACKAGES_84 laravel/installer
```

Composer packages are installed with `composer global require`, so their binaries are available on the container's `PATH`.

Changes take effect on the next image build: images whose build options changed are rebuilt automatically on the next `frankenmanager start` (or `add-host`/`restore-host`/`switch-php` when they start a new version container). Use `frankenmanager restart --build` to apply them without stopping the server.

### CLI alias

`fkm` is a short alias of `frankenmanager`: `fkm start`, `fkm config set ...`. `frankenmanager` always stays available. The install script creates it next to the command (`/usr/local/bin/fkm`, a symlink; `fkm.cmd` on Windows), as do `setup` and `update` when it is missing.

```bash
frankenmanager configuration set CLI_ALIAS fk   # Replaces fkm by fk
frankenmanager configuration set CLI_ALIAS ""   # No alias
frankenmanager configuration reset CLI_ALIAS    # Back to fkm
```

An existing file of that name that is not a FrankenManager alias is never replaced: the command warns instead. When the directory is not writable, it prints the command to create the alias by hand (e.g. `sudo ln -s frankenmanager /usr/local/bin/fkm`). If another `fkm` comes first in your `PATH`, the command warns that `fkm` runs the other program. The default is `fkm` rather than `fm`, which macOS already ships as `/usr/bin/fm`.

### Language

The messages, the help and the errors are in English or French. By default (`auto`) FrankenManager follows the system language: `LC_ALL`, `LC_MESSAGES` or `LANG`, otherwise the macOS or Windows display language; any language other than French gives English.

```bash
frankenmanager configuration set CLI_LANGUAGE fr     # Always French
frankenmanager configuration set CLI_LANGUAGE en     # Always English
frankenmanager configuration reset CLI_LANGUAGE      # Back to the system language
FRANKENMANAGER_LANG=en frankenmanager status         # This command only, e.g. in a script
```

`FRANKENMANAGER_LANG` wins over the setting: scripts that read the output can set it to `en`. The command names, options, setting names and exit codes are the same in every language.

### Databases

Enable one or more engines with `DB_ENGINES` (e.g. `DB_ENGINES=mariadb,mysql,postgresql`). Their root passwords are generated on the first start and stored in the configuration (`db.sqlite` of the data directory):

| Engine | User | Password setting |
|--------|------|------------------|
| MariaDB | `root` | `MARIADB_ROOT_PASSWORD` |
| MySQL | `root` | `MYSQL_ROOT_PASSWORD` |
| PostgreSQL | `POSTGRES_USER` (`postgres`) | `POSTGRES_PASSWORD` |

```bash
frankenmanager configuration get MARIADB_ROOT_PASSWORD
```

Changing a password (`configuration set MARIADB_ROOT_PASSWORD ...`) is applied to the running database on the next `start` or `restart --db` (MariaDB/MySQL).

**Admin UIs (dev only).** They are started automatically depending on the enabled engines, and one of them is served at `https://localhost` (unless `localhost` is registered as a host):

- **phpMyAdmin** runs as soon as MariaDB or MySQL is enabled, on `PMA_PORT` (`8080`) and at `https://localhost`. A single phpMyAdmin connects to every enabled MariaDB/MySQL server, already logged in as `root`: when both are enabled, switch between them with phpMyAdmin's server selector (MariaDB is the default).
- **pgAdmin** runs as soon as PostgreSQL is enabled, on `PGADMIN_PORT` (`8081`). It is served at `https://localhost` when PostgreSQL is the only engine; otherwise `https://localhost` stays on phpMyAdmin. It runs in server mode: log in with `PGADMIN_EMAIL` (`admin@admin.com`) and `POSTGRES_PASSWORD`, then register the server once (host `franken_postgresql`, user `POSTGRES_USER`). pgAdmin has no volume: its account and registration are made again whenever its container is recreated. Desktop mode, which signs in without asking, would give every connection saved in pgAdmin to whoever reaches its port.
- The dashboard links to that admin UI: `https://localhost` on this machine; from another device through the remote access, `http://<address of this machine>:<PMA_PORT or PGADMIN_PORT>`, only with `EXPOSE_SERVICES=true`, as the admin UIs have no name of their own behind the reverse proxy and their ports are otherwise bound to `127.0.0.1` (no link then). The mobile app never shows that link: the admin UIs are meant for a computer.

### Production Mode

`APP_ENV` is only meant for running FrankenManager on a public/cloud server. It plays no part in local development: leave it on `dev` (the default) on a workstation, whatever the environment of the apps you serve. Production mode drops what local development relies on (mkcert certificates per domain, phpMyAdmin/pgAdmin, published ports).

On such a server, run `frankenmanager configuration set APP_ENV prod` (then `stop`/`start`) to enable:

- Production Docker Compose configuration (host networking, containers run as `UID`:`GID`)
- MariaDB, MySQL, PostgreSQL, Redis and the S3 gateway listen on their configured port (`DB_PORT`, `MYSQL_PORT`, `POSTGRES_PORT`, `REDIS_PORT`, `S3_PORT`) and, like in development, on `127.0.0.1` only unless `EXPOSE_SERVICES=true` (then on every interface: protect them with a firewall; Redis only once `REDIS_PASSWORD` is set)
- No phpMyAdmin/pgAdmin, nothing served at `https://localhost`
- PHP OPCache enabled
- `expose_php` disabled
- Output buffering (4096 bytes)
- Let's Encrypt certificates from `/etc/letsencrypt` (instead of mkcert)

## Architecture

### Source Code Structure

```
frankenmanager/
├── cmd/
│   ├── frankenmanager/         The CLI
│   ├── frankenmanager-agent/   Executable of FrankenManager.app (macOS)
│   ├── i18ncheck/              Checks the translations against the code
│   ├── release/                Builds the release archives
│   └── s3gateway/              S3 ACL gateway in front of Garage (built in its own image)
├── internal/
│   ├── cli/                    Commands (cobra), on top of the core services
│   ├── client/                 Client of the daemon (Unix socket)
│   ├── core/                   The services: everything the commands and the daemon rely on
│   │   ├── caddyfile/          Caddyfile generation
│   │   ├── caserver/           Root CA sharing (trust-ca)
│   │   ├── compose/            docker-compose-generated.yml
│   │   ├── dns/                LAN DNS server (CoreDNS) config
│   │   ├── dnsclients/         Devices of the LAN DNS server
│   │   ├── access/             Remote access rules: password hash, allowed addresses
│   │   ├── background/         Background services (LaunchAgent, systemd unit, detached)
│   │   ├── buckets/            S3 buckets, keys and objects
│   │   ├── databases/          Databases and users of MariaDB, MySQL, PostgreSQL
│   │   ├── domains/            Hosts: PHP, proxy, static, aliases
│   │   ├── dnswatcher/         LAN DNS server (in the daemon)
│   │   ├── events/             Events reported by the services (steps, messages)
│   │   ├── embeddns/           Embedded CoreDNS
│   │   ├── docker/             docker CLI wrapper, image builds
│   │   ├── alias/              CLI alias (fkm) next to the command
│   │   ├── env/                Configuration: settings registry
│   │   ├── hosts/              Hosts file management
│   │   ├── mkcert/             mkcert install and CA
│   │   ├── password/           Database password sync
│   │   ├── phpversions/        PHP versions and port assignments
│   │   ├── privilege/          Passwordless hosts helper (sudoers)
│   │   ├── resources/          Data directory and embedded resources
│   │   ├── s3/                 Garage S3 server (config, admin API, objects)
│   │   ├── redis/              Redis cache (RESP client)
│   │   ├── settings/           Settings list and changes
│   │   ├── soketi/             Soketi WebSocket server
│   │   ├── ssl/                Site certificates
│   │   ├── stack/              Stack: start, stop, restart, optional services
│   │   ├── store/              SQLite state (db.sqlite)
│   │   ├── updater/            Self-update
│   │   └── validate/           Input validation
│   ├── daemon/                 Daemon: HTTP API, operation queue, event stream, remote access
│   ├── i18n/                   Translations: language selection, locales/<lang>/*.json
│   ├── platform/               OS-specific code (paths, elevation, processes)
│   ├── release/                Release archives and checksums
│   ├── sigv4/                  AWS Signature Version 4 (S3 client and gateway)
│   └── ui/                     Log lines and tables
├── api/openapi.yaml            Contract of the daemon API
├── assets.go                   Embeds the resources below into the executable
├── Dockerfile                  Custom FrankenPHP image
├── caddy/                      Caddy configuration
├── php/                        PHP configuration
├── install.sh                  Installer (macOS, Linux)
└── install.ps1                 Installer (Windows)
```

## Services

| Service | Container | Default Port | Description |
|---------|-----------|--------------|-------------|
| Caddy (reverse proxy) | `franken-proxy` | 80, 443 | TLS termination and routing |
| FrankenPHP 8.2 | `frankenphp-8.2` | 8280 (internal) | PHP 8.2 worker |
| FrankenPHP 8.3 | `frankenphp-8.3` | 8380 (internal) | PHP 8.3 worker |
| FrankenPHP 8.4 | `frankenphp-8.4` | 8480 (internal) | PHP 8.4 worker |
| FrankenPHP 8.5 | `frankenphp-8.5` | 8580 (internal) | PHP 8.5 worker |
| MariaDB | `franken_mariadb` | 3306 | Database |
| MySQL (optional) | `franken_mysql` | 3307 | Database, when `DB_ENGINES` includes `mysql` |
| PostgreSQL (optional) | `franken_postgresql` | 5432 | Database, when `DB_ENGINES` includes `postgresql` |
| Redis (optional) | `franken_redis` | 6379 | Cache, when `REDIS_ENABLED=true` |
| Soketi (optional) | `franken_soketi` | 6001 | WebSocket server, when `SOKETI_ENABLED=true`, served at `wss://ws.frankenmanager.test` |
| Garage (optional) | `franken_s3` | 3903 | S3 server (admin API published), when `S3_ENABLED=true` |
| S3 ACL gateway (optional) | `franken_s3_gateway` | 3900 | S3 API with per-object ACLs in front of Garage, when `S3_ENABLED=true`, served at `https://s3.frankenmanager.test` |
| phpMyAdmin | `franken_phpmyadmin` | 8080 | Database UI for MariaDB and MySQL (dev only), also served at `https://localhost` (see [Databases](#databases)) |
| pgAdmin (optional) | `franken_pgadmin` | 8081 | Database UI for PostgreSQL (dev only), served at `https://localhost` when PostgreSQL is the only engine |

Only containers for PHP versions that have at least one domain are started: with no PHP domain at all, no FrankenPHP container runs.

All ports are configurable with `frankenmanager configuration set`. See [Settings](#settings) for details.

## Development

Requires [Go](https://go.dev) 1.26 or later.

### Build

```bash
make build        # bin/frankenmanager, for this machine
make build-all    # the 7 release targets in bin/
```

### Run tests

```bash
make test
```

The tests never reach the network, Docker or your real data directory: external programs, GitHub and the hosts file are faked.

### Linting

```bash
make lint     # golangci-lint, the version of the CI (fetched by go run)
make hooks    # once per clone: lint the changed Go code before each commit
```

### Translations

The English text in the code is the message ID: it goes through `internal/i18n` (`i18n.T`, `i18n.Tf`, `i18n.Tn`, `i18n.Errorf`...), and its translations live in `internal/i18n/locales/<lang>/*.json` (English text → translation). A message without translation shows in English.

```bash
make i18n     # every message translated, no stale translation, same printf verbs
```

The CI and the pre-commit hook run it. To add a language, add a `locales/<lang>/` directory: it becomes a value of `CLI_LANGUAGE`.

### Release archives

```bash
go run ./cmd/release all -version 1.2.0    # dist/assets: archives, bare executables, SHA256SUMS.txt
```

### Releasing

Releases are published by the `Release` workflow, run manually from the GitHub Actions UI (*Actions → Release → Run workflow*) or with `gh workflow run release.yml -f version=1.2.0`. Pushing a tag does not publish anything.

- Only repository admins can run it: the workflow stops right away for anyone else.
- The release and its `v<version>` tag are created in the name of the admin who runs it, with their own token taken from the `RELEASE_TOKENS` secret, a JSON object mapping GitHub logins to fine-grained personal access tokens (this repository only, *Contents: Read and write*): `{"alice": "github_pat_..."}`.
- `version`: `X.Y.Z`, or `X.Y.Z-suffix` for a pre-release (e.g. `1.2.0-rc.1`).
- Release signing: with the `RELEASE_SIGNING_KEY` secret (a PKCS#8 PEM Ed25519 private key, `openssl genpkey -algorithm ed25519 -out release-signing.pem`) in the `release` environment, `SHA256SUMS.txt` is signed, with the version, into `SHA256SUMS.txt.sig` (`go run ./cmd/release sign -version X.Y.Z`). `frankenmanager update` checks that signature once `releasePublicKey` (`internal/core/updater/updater.go`) holds the public key, `openssl pkey -in release-signing.pem -pubout -outform DER | tail -c 32 | base64`; from then on a release without the secret fails. See the top of `release.yml`.
- `changelog` (optional): Markdown inserted as the release notes' *What's Changed* section. GitHub only offers single-line text inputs, so this suits short notes: type `\n` for line breaks in the UI field, or pass a file from the CLI, which keeps real line breaks: `gh workflow run release.yml -f version=1.2.0 -f changelog="$(cat notes.md)"`. When empty, the version's section of `CHANGELOG.md` is used.
- `draft` (optional): creates the release as a draft, with its binaries attached. Open it from the *Releases* page, write the notes in GitHub's Markdown editor (with preview), then click *Publish release*. The `v<version>` tag is only created at that point.
- Once published (not a pre-release), the `Notify` workflow sends a push notification to the mobile apps that have at least one instance on an older daemon (OneSignal: the `ONESIGNAL_APP_ID` variable and the `ONESIGNAL_API_KEY` secret; without them it sends nothing). A new version of the mobile app is announced from the same workflow, run by hand once it is live in the stores. See `web/mobile/README.md` › *Update notifications*.

### Project domain

`git.frankenmanager.dev` only redirects to the GitHub repository: the installers, the update checks and the published links go through it, so moving the repository only changes these redirects (302, query string kept), in this order:

| Path | Redirects to |
|---|---|
| `/install.sh`, `/install.ps1` | `https://raw.githubusercontent.com/<owner>/<repo>/refs/heads/main/<file>` |
| `/api/*` | `https://api.github.com/repos/<owner>/<repo>/*` (releases: `frankenmanager update`, the dashboard) |
| `/*` | `https://github.com/<owner>/<repo>/*` (repository, issues, release downloads) |

When the domain does not answer, the installers and the updater ask GitHub directly (`REPO` in the installers, `updater.Repos`).

## Platform Support

| Feature | macOS | Linux | Windows |
|---------|-------|-------|---------|
| Pre-built binary | arm64 + x86_64 | x86_64 + arm64 + armv7 | x86_64 + arm64 |
| Passwordless hosts | sudoers helper | sudoers helper | Admin required |
| mkcert auto-install | Homebrew | Direct download | Chocolatey/Scoop |
| Self-update | yes | yes | yes (Administrator terminal) |

## Troubleshooting

### "The server is already running"

Stop it first:

```bash
frankenmanager stop
```

### Admin password prompt (after setup)

If you still get password prompts after running `sudo frankenmanager setup`:

```bash
# Check setup status
frankenmanager setup --status

# Re-run setup if needed
sudo frankenmanager setup
```

### SSL certificate issues

Force regeneration:

```bash
frankenmanager start "domain.test" /path --force-ssl
```

**`cURL error 60: unable to get local issuer certificate` from PHP on the host (macOS)** while browsers accept the site: Homebrew's PHP and curl read Homebrew's CA bundle, not the keychain. `setup` adds the CA to that bundle on its own; if it could not, run `brew upgrade ca-certificates` (or `brew postinstall ca-certificates` when it is up to date). Inside the containers the CA is trusted on startup: restart them after a new CA.

### Certificate errors from another device on the network

This is expected: mkcert's root CA is only trusted on the machine that installed it. Use `frankenmanager trust-ca on` to serve the root CA over your LAN so the other device can download and trust it - see [Share the root CA over your LAN](#share-the-root-ca-over-your-lan).

### Another device can't resolve the domains

The domains are only in your machine's `/etc/hosts`. Turn on the [LAN DNS server](#lan-dns-server) and set it as that device's DNS server (see [iOS and Android devices](#ios-and-android-devices) for phones and emulators). If it still fails, check that `frankenmanager status` shows the LAN DNS server running (otherwise read `daemon.log`), that `frankenmanager dns-clients` lists the device (if not, its queries don't reach your machine) and that your firewall allows incoming traffic on port 53 (UDP and TCP). If your machine's IP changed (new network, Wi-Fi to Ethernet), the records follow it on their own, but update the DNS server set on the device. If `status` shows "Server: not running", run `frankenmanager restart --dns`.

### mkcert not found

Install it automatically:

```bash
sudo frankenmanager setup --install-mkcert
```

Or manually:

```bash
# macOS
brew install mkcert

# Linux (see https://github.com/FiloSottile/mkcert)

# Windows
choco install mkcert
```

### Container health check failures

Check container logs:

```bash
docker logs webserver-and-caddy
docker logs franken_mariadb
```

### Windows: "Access Denied" for hosts file

Run your terminal as Administrator, or configure hosts file permissions:

1. Right-click on `C:\Windows\System32\drivers\etc\hosts`
2. Go to Properties -> Security -> Edit
3. Add your user with "Modify" permission

## Log Rotation

### PHP Error Logs

PHP errors are logged to `~/.frankenmanager/caddy/log/php/php_errors.log`. To set up automatic rotation on the host:

```bash
sudo cp config/logrotate-php /etc/logrotate.d/frankenmanager-php
sudo sed -i "s|INSTALL_PATH|$HOME/.frankenmanager|g" /etc/logrotate.d/frankenmanager-php
```

### Caddy Access Logs

Caddy logs are automatically rotated (10MB per file, 5 backups, 30 days retention).

### Container Logs

Docker keeps the logs of each container in 3 files of 10 MB at most (`json-file` driver), applied when the containers are created (`stop` then `start` for existing ones). The dashboard reads them from Docker: FrankenManager keeps no copy of its own.

## Uninstall

To completely remove FrankenManager:

```bash
# Stop running containers
frankenmanager stop

# Remove privilege configuration
sudo frankenmanager setup --remove

# Remove the binary (if installed via binary)
sudo rm -rf /usr/local/bin/frankenmanager /usr/local/bin/fkm /usr/local/lib/frankenmanager

# Remove data directory
rm -rf ~/.frankenmanager

# Or on Windows:
# rmdir /s %LOCALAPPDATA%\frankenmanager
```

## License

Distributed under the MIT License. See [LICENSE](LICENSE) for details.

FrankenManager is built with third-party open source Go modules (CoreDNS, Cobra, SQLite...). Each release archive holds, next to the executable, a `THIRD_PARTY_NOTICES.txt` with their licenses and notices.
