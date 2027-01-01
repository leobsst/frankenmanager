# Changelog

All notable changes to FrankenManager will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Security

- `rimraf` 6.1.7, with `glob` 15.0.21 and `minimatch` 11.0.33, fixes GHSA-hp5p-9wvv-f553, GHSA-c2rc-mfgr-7g6v, GHSA-ph72-6qx5-m2gq, GHSA-w4g8-mp59-hhc3, GHSA-69rp-mmxg-f33g, GHSA-x3pc-7mcg-p4r2, GHSA-p9q2-3w37-w9wr, GHSA-2mvf-44v5-7m6v and GHSA-49wm-jrhm-7jr8 in the tool building the mobile app
- `js-yaml` 4.3.3 fixes GHSA-2xrw-5p2q-h55j in the tool generating the API types of the dashboard and the mobile app

## [1.8.1] - 2026-12-30

### Security

- `tar` 8.2.3 fixes GHSA-qxp6-2fh7-hvwj, GHSA-q6pp-gp3x-fc7h, GHSA-5vw7-xqq4-x9hg, GHSA-2h56-6pjq-xv8m, GHSA-hjrx-998g-jwmr, GHSA-9pfw-68pj-348w, GHSA-q375-c72j-q2hj, GHSA-h4px-73qx-fmc4 and GHSA-9524-3r95-jqrp in the tool building the mobile app

## [1.8.0] - 2026-12-24

### Added

- The Secrets page of the dashboard and of the mobile app lists the secrets of every project, without their values, stores a new one or a value for a clone only, shows and copies a value, replaces it and deletes a secret. On the remote access, the password is asked again to show, store or delete one. The API has `GET` and `POST /api/v1/secrets`, `POST /api/v1/secrets/reveal` and `POST /api/v1/secrets/delete`, and the `secrets` event

### Security

- `domutils` 4.1.2 fixes GHSA-42h4-gpjh-8xhf, GHSA-67qx-9g9r-35qr, GHSA-5pwf-qwq7-cwxj, GHSA-f3vc-4w2g-4762 and GHSA-pvqx-4ghw-x6gp in the tool generating the icons of the mobile app

## [1.7.0] - 2026-12-19

### Added

- Node.js apps (Nuxt, Next.js, Vite, Express...) are served as hosts, next to the PHP projects: `add-host app.test --node`, or from the dashboard. Each one runs in a container of its own, built from the official Node.js image and restarted by Docker when the app stops, and the reverse proxy serves it over HTTPS on its domain, with its certificate, DNS record, aliases and routes like any host. The Node.js version is read from the project (`.nvmrc`, `.node-version`, Volta, `engines`), otherwise `DEFAULT_NODE_VERSION` (24); the command is the `dev` script of `package.json`, otherwise `start`, unless `--command` gives one. The dependencies are installed on the first start
- `set-node` changes the version, command, directory or port of a Node.js app; `list`, `status`, the containers and the logs show the apps, and the API has `PUT /api/v1/hosts/{name}/node`. The dashboard and the mobile app create and edit them
- A project can be cloned to run several branches at once: `clone add blog.test feature-x` creates a Git worktree next to the project, on a branch of its own, served at `blog-feature-x.test` like its source (PHP domain, Node.js app or static host), the history and the remotes staying those of a single repository. The `.env` files Git does not track, `auth.json` and `.npmrc` are copied; in `.env` and `.env.local`, the host, the database and the cache prefixes of a Laravel project become those of the clone, comments, order and quotes kept. A new empty database is created for it, with access for the user of the project (`--same-database` keeps the one of the source), and its dependencies are installed with Composer and the package manager of the project (`--no-install` skips them). `--branch`, `--from` and `--host` choose its branch, its starting point and its host. A creation that fails leaves nothing behind
- `clone list` lists the clones, and `clone remove` removes one, its host and its directory: it refuses while there are changes not committed or commits in no branch, and keeps the branch, and the database without `--drop-database`
- `secrets` keeps the secrets of the projects, encrypted in `db.sqlite`, and writes their `.env` files: `set` (asking for the value, or reading it from the standard input), `show`, `list`, `remove`, `pull` and `import`. A project has a template, `.env.fkm`, that names its secrets (`APP_KEY=fkm://blog/APP_KEY`) instead of holding them and can be committed; the secrets of the project `shared` are for those several projects use. `secrets pull` shows what changes before writing `.env`, and writes nothing when a secret is missing or when Git tracks the file. `secrets import` takes the secrets of an existing `.env` and writes its template, warning when one of them is still in it
- A clone has the secrets of its source: its `.env` is written from `.env.fkm` when the project has one (copied as before, with a warning, when a secret is missing), and `secrets pull` keeps its own domain, database and cache prefixes, also for the clone of a clone. `secrets set --clone` and `secrets remove --clone` handle a value only this clone uses, removed with the clone; `secrets import` is refused in a clone
- `exec` without a version or a domain runs with the PHP or Node.js version of the project of the current directory. For PHP: `.php-version`, the version of the domain serving the project, `composer.lock`, otherwise `composer.json`, then `DEFAULT_PHP_VERSION`. For Node.js: `.nvmrc` or `.node-version`, the version of the app served from there, `package.json`, then `DEFAULT_NODE_VERSION`
- `node`, `npm`, `npx`, `corepack`, `pnpm`, `pnpx`, `yarn` and `yarnpkg` run with `exec` in the Node.js image, built on the first use, with caches shared between runs and the root certificate of the local CA; with `node@VERSION` or the domain of a Node.js app, any command does
- The "updates available" notice of the dashboard installs the release: `POST /api/v1/update` runs the update as an administrator, the password being asked on the machine of the daemon (a window on macOS, `pkexec` on Linux), and reports its progress through `update` events. A remote device only sees the notice and is told to update from the machine
- `DASHBOARD_ENABLED=false` runs FrankenManager from the CLI alone: the daemon only answers on its socket, opens no port for the dashboard, serves no dashboard name and refuses the remote access. Turned back on from the CLI, the daemon opens its ports again without restarting
- `encryption` shows what is encrypted and where the key is (`status`), exports and imports the key for another machine (`export-key`, `import-key`), puts the passwords back in clear before installing an earlier release (`decrypt`, then `encrypt`), and forgets the passwords that cannot be decrypted when the key is lost (`reset`)

### Changed

- The version given to `exec` is written `php@8.4` or `node@22`; the bare form (`exec 8.4 ...`) is refused with a message pointing to `php@8.4`
- The history of the database passwords is an encrypted table of `db.sqlite`, the last 10 passwords of each server, instead of the `.db_password_history` files
- The daemon selects its language again regularly and when `CLI_LANGUAGE` changes
- Android: the release build of the mobile app is minified and shrunk, and keeps only the ARM native libraries (about 12 MB less)

### Fixed

- A daemon started at login stayed in English: it reads the system language by its absolute path

### Security

- The passwords and secrets of the configuration kept in `db.sqlite` are encrypted with AES-256-GCM, with a key kept in the keychain of the session, or in a file of the user where there is none: a copy or a backup of the file no longer gives them away. An existing database is encrypted at the first command, then compacted so that nothing is left in clear in its unused pages. The key of the push notifications is encrypted too
- A password that cannot be decrypted stops the command, rather than being taken for one not set yet and replaced by a new one

## [1.6.0] - 2026-12-14

### Added

- Scheduled tasks: commands the daemon runs on its machine, as its user, at the times of a cron expression (five fields, or `@hourly`, `@daily`…), in the time zone of the machine. They belong to no project and need neither Docker nor the stack, only the daemon, which starts at login. A task has a working directory (the home directory by default), an optional time limit, and an optional catch-up: a single run as soon as possible when runs were missed (machine asleep or off). It never runs twice at once, can be turned off, run now and stopped
- The last 50 runs of each task are kept with their cause, result, exit code and the end of their output, which is also in the logs of the dashboard, one source per task, and in `cron/logs/` of the data directory (rotated at 5 MB)
- The tasks are managed from a Scheduled tasks page in the dashboard and the mobile app, with the next runs shown while the schedule is chosen, with `cron list|add|remove|enable|disable|run|stop|logs` from the command line, and with `/api/v1/cron` in the API. The event stream announces each change with a `cron` event, and `GET /api/v1/logs` takes `cron-<id>` as a source
- Creating, changing or deleting a task from the remote access asks for the dashboard password again
- `GET /api/v1/dns` gives the IPs the domains resolve to (`records`) and the LAN IPs of the host (`addresses`)
- macOS: `FrankenManager.app`, the app of the background services, has the FrankenManager logo as its icon, instead of the generic one

### Changed

- Without `DNS_IP`, the LAN DNS server resolves the domains to every LAN IP of the host (Wi-Fi, Ethernet, VPN...) rather than to the one of its default route only, and follows them all. Each device gets the IP of the host on its own network, so that the devices of every network reach the domains at the same time. `DNS_IP` still pins a single IP

### Fixed

- The DNS page of the dashboard lists the real addresses of the host for the domains, instead of an example one, and keeps the one chosen when it refreshes
- The DNS settings saved from the dashboard apply at once: they waited for the next restart of the DNS server
- The Local network tab of the DNS page shows the interfaces and addresses of the host, instead of example ones

## [1.5.0] - 2026-12-10

### Added

- S3 bucket policies, in the JSON format of AWS, for the anonymous requests: `Effect` Allow or Deny, `Principal` `"*"`, `Action` and `Resource` with the `*` and `?` wildcards. An Allow of `s3:GetObject` makes the objects it names public, one of `s3:ListBucket` lets anyone list the bucket, and a Deny refuses the request whatever the ACLs, even in a public bucket. The signed requests stay the ones of the access keys. `Condition`, `NotPrincipal`, `NotAction`, `NotResource` and the other principals are refused rather than ignored, so that a policy never opens more than it says. The S3 gateway answers `GetBucketPolicy`, `PutBucketPolicy` and `DeleteBucketPolicy` (owner permission on the bucket), so that the AWS CLI, Terraform and the SDKs manage them too; a policy is kept beside the ACLs of its bucket and deleted with it
- `s3 bucket policy show|set|delete` manages the policy of a bucket from the command line (`set <bucket> -` reads the standard input), and `s3 bucket list` tells which buckets have one
- The policy of a bucket is edited in the dashboard and the mobile app, from the menu of the bucket or its Policy badge: as a list of rules (effect, actions, resources, with common rules to start from: a public folder, a public listing, a folder always private) or as JSON. A policy the list cannot show opens as JSON
- A folder of a bucket can be made public: a rule of the bucket policy lets anyone read its objects, the ones of its subfolders and the ones stored there later included, and is removed by making it private again. The ACL of every object already under a folder can also be set at once, public-read or private. Both are in the menu of the folder in the object explorer, whose badges tell what makes a folder or an object public: a rule of its own, the bucket policy, the ACL of the object or a public bucket
- The API has `GET` and `PUT /api/v1/s3/buckets/{bucket}/policy` and `POST /api/v1/s3/buckets/{bucket}/folders/public`; `POST /api/v1/s3/buckets/{bucket}/objects/public` takes a `prefix` instead of `keys` for every object of a folder. A bucket tells whether it has a policy (`policy`), an object what makes it public (`public_via`: `bucket`, `policy` or `acl`), and a page of objects the folders the policy makes public (`public_folders`)
- Workers for the PHP projects: long-running commands (queue consumers, schedulers...) that supervisord runs in the PHP container of their domain, as the user of the container. A project has as many workers as it needs, each with its command, its working directory (the folder of the project by default, relative to the projects root), its number of processes, and whether it starts with its container and starts again when it exits (both on by default). Creating, changing or deleting a worker applies at once to the running container, a changed worker restarts, and a worker follows its domain to another PHP version; removing a domain removes its workers. Each worker is started, stopped and restarted on its own, and tells the state of its processes
- `PHP_WORKERS=true` turns the workers on (off by default): the PHP images get supervisord on the next `restart --build`. Off, the workers can be configured but do not run
- The workers are managed from a Workers tab of the Projects page, in the dashboard and the mobile app, with `worker list|add|remove|start|stop|restart` from the command line, and with `/api/v1/workers` in the API
- The output of the workers is in the logs of the dashboard, one source per worker, and in `caddy/log/workers/` (rotated at 10 MB)
- The mail server keeps a log of its activity in `MAIL_DIR/mail.log` (rotated at 5 MB): SMTP connections and logins, messages kept with their sender, recipients and size, IMAP logins, errors. It is in the logs of the dashboard too, which follow it while the stack is stopped. `GET /api/v1/logs` takes `mail` and `worker-<id>` as sources besides the containers

### Changed

- The visibility of an object in the dashboard and its link (`GET /api/v1/s3/buckets/{bucket}/object/link`) follow the bucket policy: an object denied by it is private, one allowed by it gets its public URL

### Security

- `css-what` 8.1.0 fixes GHSA-2xp8-p559-r942, GHSA-9j36-46c5-8qff and GHSA-4x64-245j-54h4 in the tool generating the icons of the mobile app

## [1.4.0] - 2026-12-10

### Added

- An IMAP server beside the local mail server, optional and off by default: `MAIL_IMAP_ENABLED=true`, only with `MAIL_ENABLED`, at `smtp.frankenmanager.test:MAIL_IMAP_PORT` (`1143`), on `MAIL_LISTEN_IP`. A mail client (Thunderbird, Apple Mail…) signs in as a local address or one of its aliases, with any password, STARTTLS offered with the certificate of the host. It finds three folders: `INBOX` (the messages sent to the address), `Sent` (the ones it sent) and `Trash`, always empty, where a message moved is deleted. The read state and the deletions are shared with the dashboard both ways, and an IDLE client hears of a new message within 2 seconds. The folders follow the addresses: they cannot be created, renamed or deleted, the copy of a sent message a client files in `Sent` is not kept twice, and the flags other than `\Seen` last until the daemon restarts. Its settings apply live, and the SMTP and IMAP servers start again together when one stops
- `GET /api/v1/mail` tells whether the IMAP server is on (`imap`) and its port (`imap_port`); the Integration tab of the Mail page shows it in the server settings, with the settings of a mail client to copy when it runs
- A message can be read in a dialog covering almost the whole screen, from the button beside its subject
- The HTML of a message opens in a page of its own: a browser tab, or the browser built into the mobile app (`GET /api/v1/mail/messages/{id}/html`, `remote=false` to block the remote content). The page runs no script and reaches nothing of the API (CSP sandbox) and sends no `Referer`

### Changed

- The preview widths of an HTML message (desktop, tablet, phone) are offered from a tablet up; a phone shows the message at its own width
- The refresh button of the message list spins while it reads the list again
- The folder and the search of the message list take the first line, the filters and the order the second one
- The Mail page no longer has a card for the address of the SMTP server, which was always cut short; it stays in the Integration tab

### Fixed

- In the mobile app, a tap on the button of an open popover (the settings menu of the sidebar, the filters of the message list) closed it then opened it again: it now closes it

## [1.3.0] - 2026-12-08

### Added

- phpMyAdmin and pgAdmin are optional services: `frankenmanager service enable|disable phpmyadmin|pgadmin`, or their switch in the Optional services of the dashboard Configuration (`PMA_ENABLED`, `PGADMIN_ENABLED`). Both stay on by default, and each one still only runs in development with its engine in `DB_ENGINES` (MariaDB or MySQL for phpMyAdmin, PostgreSQL for pgAdmin). The change applies live: the container, its certificate, its hosts entry and its route start or stop. The result of `PUT /api/v1/services/{name}` tells with `idle` that an enabled admin UI does not run for want of its engine
- `GET /api/v1/databases` gives the link of each admin UI in `admin_urls` (`phpmyadmin`, `pgadmin`): the dashboard opens the one of the engine of each database
- A local mail server, optional and off by default: `frankenmanager service enable mail` (`MAIL_ENABLED`). The daemon serves it itself, with no container: an SMTP server at `smtp.frankenmanager.test:1025` (also `127.0.0.1:1025`) that keeps every message it receives, whatever its recipients, and relays none. Any user and password are accepted, STARTTLS is offered with the certificate of its host. The host gets a certificate, a hosts entry and, with the LAN DNS server, a record. The server runs with the daemon, also while the stack is stopped. Its settings apply live: `MAIL_SMTP_PORT`, `MAIL_LISTEN_IP` (`127.0.0.1`), `MAIL_MAX_SIZE` (largest message in MB, attachments included, 25 by default) and `MAIL_DIR` (one `.eml` file per message, indexed in `mail.sqlite`)
- The Mail page of the dashboard and the mobile app: addresses with their aliases (a whole domain with `*@domain.test`), each with its inbox and sent messages, the messages sent to no address apart. The messages are filtered (text, sender, recipient, dates, read or not, attachments) and sorted (date, sender, recipient, subject, size); a message shows its HTML in a sandboxed frame at the width of a desktop, a tablet or a phone (remote content can be blocked), its text, its source, its headers, its envelope and its attachments. Messages can be written with text, HTML and attachments, answered, sent again, marked read or unread, downloaded as `.eml` and deleted, one by one, by selection or a whole folder. An Integration tab gives the configuration of Laravel, Symfony, WordPress, PHPMailer, Node.js, Python and curl
- The API has `/api/v1/mail` and its routes: the server, the addresses (`mailboxes`), the messages (list, reader, source, attachments, read state, deletion), sending and sending again. The event stream announces each change with a `mail` event

### Changed

- phpMyAdmin is served at `https://phpmyadmin.frankenmanager.test` and pgAdmin at `https://pgadmin.frankenmanager.test`, both at once when MariaDB or MySQL and PostgreSQL run. Like the dashboard names, each gets a certificate and a hosts entry on this machine, never a record of the LAN DNS server, and only loopback clients reach them. `start` and `service enable` show their address
- FrankenManager no longer serves `localhost`: no route forwards it to an admin UI any more, and no certificate is made for it. The `localhost` entries of the hosts file are left as they are. A host, alias or restored host named `localhost` is refused; one registered by an earlier release is still served until removed
- `admin_url` of `GET /api/v1/databases` is deprecated: it is the first of `admin_urls`

## [1.2.0] - 2026-12-08

### Added

- The daemon looks up the releases every hour and announces a new one, once, to the browsers subscribed with Web Push (VAPID, through the push service of each browser). A subscription goes with the session that made it. The API has `GET /api/v1/push`, `POST /api/v1/push/subscribe` and `POST /api/v1/push/unsubscribe`, and the `push` feature of `GET /api/health` tells that a daemon sends them
- The installed dashboard (PWA) shows these notifications, a tap opening the dashboard. After the first sign-in on the remote access, a toast offers them once; Settings keeps a toggle, like the mobile app
- Hosts can be served with a certificate of your own instead of the mkcert one: `frankenmanager certificate set <host> --cert <file> --key <file>`, or "Provide a certificate" on the SSL certificates page of the dashboard and the mobile app. The certificate is given by the path of its files on the machine, read again on every start and restart so that a renewed certificate is picked up, or uploaded (`--copy` from the command line), stored once. It must match its private key, cover the host and not be expired; mkcert never makes the certificate of that host again, `--force-ssl` included. `certificate reset <host>` goes back to mkcert, `certificate` lists them. It works before the first start, which is when a production server needs its certificates. A removed host forgets its certificate
- The API has `PUT` and `DELETE /api/v1/hosts/{name}/certificate`, `GET /api/v1/certificates` and `PUT /api/v1/access/certificate`
- The certificate of the remote access can be uploaded from the Remote access page, next to the fields naming its files: it is stored in the data directory, readable by the user only, and `DASHBOARD_TLS_CERT` and `DASHBOARD_TLS_KEY` point to it. From the remote access, it asks for the password again

### Changed

- The release workflow can release the iOS and the Android apps independently (`ios`, `android`, `core+ios`, `core+android`, besides `mobile` and `core+mobile`). With both, the Android tag and release are only made once the iOS app is uploaded, so that a failed iOS build leaves the mobile version free for another run; a lightweight `mobile-vX.Y.Z` tag already made by a release is accepted, to release the other platform later from the same commit
- The first start after the update gives back to the user, on Linux with Docker Engine, the state and the logs the reverse proxy wrote as root in `caddy/data`, `caddy/config` and `caddy/log`

### Security

- The reverse proxy no longer runs with the default privileges of a root container. In development it runs as the user of `UID`/`GID`, with every capability dropped but the one binding ports 80 and 443. In production it stays root, the only reader of `/etc/letsencrypt`, with that capability and the one reading the files of the user, and `no-new-privileges`. Its configuration, the certificates and `/etc/letsencrypt` are mounted read-only

## [1.1.0] - 2026-12-07

### Added

- The remote access listens on every network interface of the machine, like the LAN DNS server, instead of answering well on its main address only. Its certificate covers the address of each interface and is made again, and served at once, when one changes
- The addresses of the remote access are listed (`remote_urls` of `GET /api/v1/host`) on the Remote access page, and the pairing dialog picks the one of the network the phone is on (`url` of `POST /api/v1/auth/pairing`, `urls` in its answer)
- A toast tells of a new release when an instance is opened (dashboard and mobile app), at most once every 4 hours per instance and per device, and no longer once the daemon is updated
- The settings menu of the sidebar: the dashboard settings, the documentation, the GitHub repository and the daemon version, with a dot on its button when a release is out
- Design system of the dashboard: the styles are split by concern (`assets/styles/`), the roles that the pages repeat are utilities (`fm-card-title`, `fm-caption`, `fm-hint`, `fm-inset`, opaque tinted surfaces…), and the defaults of the cards, the field help and the alerts live in the theme of Nuxt UI

### Changed

- The sidebar keeps the block of the instance when it is collapsed (its icon takes the colour of the state of the daemon, and still leads to the instance list); the state is a dot in the block, with no label, and the "Switch instance" button and the status line at the foot are gone
- From the remote access (the mobile app, the dashboard installed on another instance), the daemon refuses with a `409` the changes that would cut the device off: back to `DASHBOARD_ACCESS=local`, `lan` from an address outside the local networks, an empty `DASHBOARD_PASSWORD`, another `DASHBOARD_REMOTE_PORT`, or a `DASHBOARD_ALLOWED_IPS` that leaves the device out. The page greys out the "This machine" option and the port
- The Christmas and winter theme is now called Winter
- The buttons follow the size of their content instead of a fixed width

### Fixed

- The instance list showed the instances as locked after the authentication of the mobile app until the next refresh: a refresh asked while another one runs now follows it, and the sessions are marked as read once the list holds their tokens
- The tinted cards and banners no longer let what a theme draws behind the pages (the snowflakes) show through them

### Security

- `vue-i18n` 11.4.25 (with `@intlify/core-base` and `@intlify/shared`) fixes GHSA-9qc3-h48f-7h96 and GHSA-786j-gfwp-vhm5, and `minimatch` 11.0.10 fixes GHSA-3924-r96c-gp9w

## [1.0.2] - 2026-12-05

### Added

- Themes, picked in Settings › Themes: **Automatic** (the theme of the moment, by date; the default), **No theme**, or one theme. A theme dresses the dashboard and the mobile app with colours for the light and the dark mode, logos, CSS, decorations and an end of page. A theme picked by hand that is no longer offered (out of its dates) goes back to Automatic, in the saved preferences too
- Import of a theme of colours (a JSON file, 12 at most, kept on the device) to dress the dashboard in the colours of a team. Only colours are read, each one checked (`#RRGGBB`): a file never carries CSS or code. A model can be downloaded from the settings
- The Christmas and winter theme, every December (the device's date): tiny snowflakes drifting down behind the pages, snow with drips on the main buttons, a candy-cane line under the header, a festive green, a drift of snow at the end of the pages (not in the settings), Santa-hat logos for the CLI and the servers, and for the app a forest of pines with the toolbox in the snow, by day and by night
- The icon of the home screen follows the theme in the mobile app (iOS alternate icon, Android launcher alias), for the saved choice only; iOS tells the owner each time the icon changes
- Integration examples for several technologies (Laravel, Symfony, PHP, Node.js, Python, the command line) on the Redis, databases (per engine) and WebSocket pages, beside the ones of S3, with the secrets hidden until shown
- A click on a bucket opens its objects in the explorer, as Browse in its menu does

### Fixed

- The instance list asks every instance again as soon as the sessions are unlocked, instead of keeping them as unreachable until a refresh; while they are not read, the rows show Locked, and a click on one authenticates first
- The databases page gives the address the projects really use, `127.0.0.1` on the published port of the engine, instead of the name of its container, which their host network does not resolve

## [1.0.1] - 2026-12-04

### Fixed

- The mobile app asks for the authentication only once when its lock is on: the same one unlocks the app and reads the session tokens. When the tokens still cannot be read, the instance list shows a button to authenticate again, instead of forcing a new pairing
- The CLI and servers logos show only at the top of the sidebar and of the instance list; the navigation, the instance block and the other pages keep their icons

### Changed

- The documentation moves to [docs.frankenmanager.dev](https://docs.frankenmanager.dev), in English and French; the `README` files keep the presentation, the installation and the development commands, and point to it

## [1.0.0] - 2026-02-10

### Added

#### Core Features
- Multi-site PHP development environment management using Docker and FrankenPHP
- Automatic HTTPS with locally-trusted certificates via mkcert
- Passwordless `/etc/hosts` management (after initial setup)
- Cross-platform support for macOS (arm64/x86_64), Linux (x86_64/arm64/armv7), and Windows (x86_64/arm64)
- A single executable per platform, with nothing else to install: commands start instantly

#### Commands
- `start` - Start the development server with optional domains and project path
  - Automatic domain registration in SQLite database
  - Merge registered domains with newly provided domains
  - Support for `--force-ssl` flag to regenerate certificates
- `stop` - Stop all running containers
  - The containers are really removed: `docker compose down` gets the variables of the compose file, which compose needs to read it once a static host is mounted; a failure is reported
- `restart` - Restart all or specific containers (caddy, database, cache, phpmyadmin, soketi, s3) and the LAN DNS server (dns)
  - Support for individual service restart with `--caddy`, `--db`, `--cache`, `--pma`, `--dns`, `--soketi`, `--s3` flags
  - `--force-ssl` option for certificate regeneration during restart
- `status` - Display current server and container status with real-time Docker state
- `add-host` - Add new domains dynamically without full server restart
  - Multiple domain support
  - Optional `--force-ssl` flag
  - Automatic Caddyfile generation and container restart
  - Optional raw upstream target (e.g. `add-host domain.test 127.0.0.1:8006`) registers the domain(s) as proxy host(s) that reverse-proxy straight to that address instead of getting a PHP container of their own — `--php` is ignored in this mode
  - Dedicated SSL certificate and `/etc/hosts` entry per proxy host
  - Proxy hosts forward the WebSocket connections; `--no-websocket` refuses them (403)
  - Shown in their own table in `frankenmanager list`
  - `--root` sets the directory served, relative to the project path (default `<domain without TLD>/public`); its first directory (the project) must exist
  - `--static` registers the domain(s) as static hosts (HTML site, built front-end app) served by the reverse proxy itself, with no PHP container: `--root` sets the directory served, relative to the project path (default: the domain without its TLD), and `--spa` falls back to `/index.html` for client-side routing
  - Editable site Caddyfile per static host in `caddy/sites/static/`, archived to `sites/archive/static/` by `remove-host`; static hosts are listed in their own table by `frankenmanager list`
- `add-alias` - Add alternate host(s) that reverse-proxy to an already-configured domain or proxy host
  - No per-site Caddyfile or new PHP container: only the reverse proxy's Caddyfile is updated
  - Dedicated SSL certificate and `/etc/hosts` entry per alias
  - Follows the target domain's PHP version automatically, including after `switch-php`
  - An alias of a proxy host forwards to the same upstream, with the target as `Host` header, and follows upstream changes
  - Shown alongside registered domains in `frankenmanager list`
  - Multiple alias support and optional `--force-ssl` flag
- `remove-host` - Remove domains and archive their Caddyfiles
  - Multiple domain support
  - Caddyfiles moved to archive directory (not deleted): `archive/php-<version>/` for a PHP domain, `archive/static/` for a static host
  - Automatic `/etc/hosts` cleanup
  - Also removes alternate hosts (aliases) that target a removed domain or proxy host
  - Can remove an alternate host (alias) directly by name, leaving its target untouched
  - Can remove a proxy host directly by name
- `restore-host` - Restore archived domains and static hosts
  - `--php <version>` restores PHP domains with that version, `--static` restores static hosts with the root and fallback of their Caddyfile: one of them is required
  - `--list` option to view all archived hosts, with their type and the PHP version they were served with
  - Multiple domain support
  - Optional `--force-ssl` flag
- `reset` - Reset configuration and/or Caddyfiles to default state
  - `--db`/`--database` flag to clear domain registry
  - `--caddyfiles`/`--caddy` flag to delete custom Caddyfiles
  - Safety checks requiring stopped server
  - Confirmation prompt before execution
- `setup` - Configure passwordless operation and install dependencies
  - `--install-mkcert` option for automatic mkcert installation
  - `--status` option to check setup configuration
  - `--remove` option to uninstall privilege configuration
  - Sudoers file management for Linux/macOS
  - Linux: lets the binary use port 53 for the LAN DNS server (`setcap cap_net_bind_service`), revoked by `--remove`, reported by `--status`
- `update` - Self-update functionality
  - `--check` option to check for updates without installing
  - `--force` option to force reinstall latest version
  - Automatic update notifications on command execution
  - A final release is newer than its pre-releases (`1.2.0` replaces `1.2.0-rc.1`); pre-releases are never offered to the stable installs
  - Refreshes the static files of the data directory right after installing the new version (as the real user under `sudo`)
  - Works on Windows too, from an Administrator terminal: the running `.exe` is moved aside and removed by the next update
  - Stops a running server before installing and starts it again on the new version (as the real user under `sudo`); a stopped server stays stopped, a failed install restarts the previous version
  - Linux: grants port 53 again to the new binary, or tells to rerun `sudo frankenmanager setup`
- `trust-ca` - Share the local mkcert root CA over the LAN (off by default)
- `dashboard [--print]` - Open the dashboard, served by the daemon from the binary, at https://frankenmanager.test and https://<CLI_ALIAS>.test: names of this machine only (certificate, hosts entry and reverse proxy route, no LAN DNS record, no API through the proxy), the page signing in without the password at the daemon's HTTPS listener on 127.0.0.1 (`DASHBOARD_HTTPS_PORT`, 9444), which no other device reaches; `DASHBOARD_LOCAL_AUTH=true` asks for the password there too
- `daemon start|stop|status|run` - The daemon behind the dashboard: one HTTP/JSON API (`api/openapi.yaml`) on a Unix socket for the CLI and on `127.0.0.1:DASHBOARD_PORT` for the dashboard (token of `daemon.token`, `Host` and `Origin` checked against DNS rebinding)
  - Actions run one at a time as operations, followed on an event stream (Server-Sent Events)
  - Serves the LAN DNS server and the root CA sharing in its own process
  - The commands that change the server run through it and print its progress; without the passwordless setup, they run in their own process, where `sudo` can ask for the password
  - For the dashboard: containers of the stack with their state (also pushed on the event stream when Docker reports a change), start/stop/restart of one container, CPU and memory usage, a live log stream of the containers, and the renewal of one host's certificate; stats, logs and container states come from the Docker Engine API (no `docker` process per call), the `docker` command staying the fallback
  - Site Caddyfiles: read, check with the Caddy of the container serving them (`adapt`), save, back to the template
  - Redis cache: stats, keys (SCAN), delete keys, flush, straight on its port
  - Databases and users of MariaDB, MySQL and PostgreSQL: list, create, delete (the passwords and queries never on a command line)
  - The link to phpMyAdmin or pgAdmin (`admin_url` of `GET /api/v1/databases`) is one the caller can open: `https://localhost` on this machine; through the remote access, the admin port at the address the device reached this machine at, only with `EXPOSE_SERVICES=true` (the ports are otherwise bound to `127.0.0.1`, and the admin UIs have no name behind the reverse proxy), none otherwise, instead of a `https://localhost` pointing at the phone itself
  - S3 objects: list one folder deep, upload, download, public or private, public URL (path style or virtual-host style) or temporary presigned link
  - Redis: an optional `REDIS_PASSWORD` (set or generated from the dashboard or `configuration set`), without which Redis stays on `127.0.0.1` even with `EXPOSE_SERVICES=true`
  - Every answer of the API carries `Cache-Control: no-store`
  - Proxy hosts: allow or refuse the WebSocket connections
  - Tells whether Docker answers: `docker` in `GET /api/v1/status` (checked within a few seconds, the stack then reported stopped, no error) and a `docker` message on the event stream when Docker stops or comes back; the container states are read within a bounded time, so a stopped or stuck Docker no longer looks like a daemon gone
  - The dashboard warns when Docker is unreachable (overview and containers) and disables the container actions until it is back, without a reload; when the daemon stops or restarts (`daemon stop`/`start`, an update), it retries with backoff and reopens its streams, and on this machine signs in again by itself if the session was lost
  - The dashboard rebuilds the PHP images (`restart --caddy --build`: images of the active PHP versions rebuilt, their containers recreated, the other services left running)
  - Tells whether a newer release is out: `GET /api/v1/update`, with the notes of every newer release (GitHub release bodies, Markdown); cached one hour (a failure, ten minutes), `?refresh=true` looks up again; GitHub out of reach or rate limited answers `502` with the reason, or the previous answer with its `error`; a successful lookup also refreshes the cache of the CLI's update notice
  - The dashboard shows it in the sidebar footer (installed version, then the newer one available) and in an update window: installed and latest versions, the notes in between, a check button, and the install command (`sudo frankenmanager update`) to run in a terminal of the host, the daemon having no administrator rights
  - The API is versioned under `/api/v1` (`/api/health` and `/api/daemon/stop` stay unversioned); `GET /api/health` also tells the API major (`api: "v1"`) and the `features` of the daemon (`dashboard`, `update`, `docker`, `pairing`), so that an installed app adapts to daemons of other versions
  - Remote access (`DASHBOARD_ACCESS=lan` or `internet`): HTTPS on `DASHBOARD_REMOTE_PORT`, with a mkcert certificate or `DASHBOARD_TLS_CERT`/`DASHBOARD_TLS_KEY`; requires `DASHBOARD_PASSWORD` (stored hashed, set with `daemon password`), optionally restricted to `DASHBOARD_ALLOWED_IPS` (IPv4, IPv6, CIDR); revocable sessions per device, a connection log, the destructive actions confirmed by the password again, an address locked after five wrong passwords; `DASHBOARD_LOCAL_AUTH=true` requires the password on the host too
  - A mobile app calls the remote access across origins: the origins of a Capacitor app (`capacitor://localhost`, `https://localhost`) and of its dev server (`http://localhost:<port>`) get the CORS headers, preflights and refusals included, and sign in with a Bearer token, the session cookie never crossing origins
  - Pairs a device by QR code: the remote access page of the dashboard ("Appairer un appareil", while the remote access is open, the password asked again) shows a QR code holding an `https://<DASHBOARD_PAIR_HOST>/pair#v=1&…` link (`frankenmanager.dev` by default): the address, the host name, a one-time code and the fingerprint of the mkcert root CA, all in the fragment that no server receives. The system opens it with the app of the project only (Android App Links, iOS Universal Links), where a custom URL scheme can be claimed by any app. The app exchanges the code at `POST /api/v1/auth/pair` for a revocable session, without typing the password. The codes (`POST /api/v1/auth/pairing`) hold 128 random bits, last 5 minutes, work once and stay hashed in the daemon's memory; wrong codes count toward the lockout of the wrong passwords, and the connection log records `paired`
  - The dashboard installs as an app (PWA) from the remote access, with no store ("Sur l'écran d'accueil" on iOS, "Installer l'application" on Android), one per instance: web app manifest and icons, and a service worker that keeps the pages (never the API nor `/config.json`) so that the app opens without the daemon and says it does not answer; a new version is offered with a "Recharger" button instead of being switched mid-session. The pages of this machine register no service worker; `sw.js`, the manifest, the assets and the icons answer `404` when missing instead of the page
  - Every icon of the dashboard and of the mobile app is bundled at build time, the shared pages (`web/app`) and the icons named in `.ts` files (navigation, toasts) included, and the Iconify runtime is cut off from its online API: no request leaves for `api.iconify.design`, and the icons show offline, in the installed app and on networks without Internet access
  - The mobile app (`web/mobile`, Capacitor 8, iOS and Android) is a member of the `web/` pnpm workspace and mounts the pages, components and store of the dashboard (`web/app`); it manages several instances, with a native Liquid Glass tab bar on iPhone; built apart from `make web` (`pnpm --dir web mobile:build`, `mobile:ios`, `mobile:android`), signing and version from environment variables, never committed
  - Its session tokens are kept in the iOS Keychain (this device only) and the Android Keystore (AES-GCM, out of backups), the instance list alone staying in the app preferences. With the app lock on (Face ID, Touch ID, the fingerprint or the device passcode, asked at launch and after 30 seconds in the background), the tokens are tied to it: they are readable only after the owner authenticates (a Keychain access control on iOS; on Android 11 and later an RSA key of the Keystore that needs a strong biometric or the screen lock, the lock staying visual below that, which Settings says). The instance list loads without tokens until the app is unlocked, and a request without a token never marks an instance as expired
  - Pairing by QR code: the app scans the pairing link of the dashboard, or the system camera opens it (verified App Links on Android, Universal Links on iOS: the domain is `PAIR_HOST` at build time, `frankenmanager.dev` by default, and must be the daemon's `DASHBOARD_PAIR_HOST`). It shows the host name, address and root CA fingerprint, then exchanges the one-time code for a session (`POST /api/v1/auth/pair`); links other than version 1 or with a non-HTTPS address are refused
  - A demo mode lets anyone try the app without an instance, App Review included: "Try the demo" on the instance list adds a Demo instance (badge, removable, never a token) answered by an in-memory fake of the daemon API behind the `demo:` address scheme, so the store and every page run unchanged; fictional projects, containers, services, logs and devices, actions run as operations that progress then change the data, live stats and log stream, no password asked, nothing sent over the network. The App Store screenshots (iPhone 6.9", iPad 13", English and French) are taken from it in the iOS Simulator, through a screenshot-only build (`build:screenshots`)
  - The dashboard and the mobile app are in French and English: the browser's or phone's language by default, or the one chosen in Settings (system, Français, English), remembered per device; dates, numbers, sizes and the Nuxt UI texts follow it, and `<html lang>` too. The messages written by the daemon (operation steps, API errors) keep following `CLI_LANGUAGE`
  - The catalogs (`web/app/src/locales/fr.json`, `en.json`, vue-i18n) are checked by `pnpm --dir web i18n:check`, run by the CI: same keys on both sides, no empty or invalid message, every key used in the code defined
  - The iOS app's camera and local network permission texts are localized (English base, French)
  - Several instances from one place: the mobile app and the installed dashboard (PWA) manage several machines, each with its own session; the instance list shows their state, with tags, an edit menu, swipe actions, a confirmation before removal and skeletons while one is unreachable; the daemon accepts other dashboards across origins and tells the client's network (`GET /api/v1/client/network`) so the app can suggest the phone's network and ask for local network access
  - The **Machine** page (`GET /api/v1/host/system`): system, processor, memory, uptime, the disks of the data and projects directories, the daemon, the Docker engine and the network interfaces; the Settings page sets the text size of the whole interface (Auto, 90 % to 150 %), remembered on each device
  - Native behavior in the mobile app: native tab bar and segmented page tabs on iPhone, edge-to-edge Android bars, links opened in the app, S3 downloads shared through the share sheet with a progress, a cancel button and a cache clearing; the database admin UIs are never offered on a phone
  - A push notification (OneSignal) tells a phone that a daemon release is out for one of its instances, and that a new app version is available; one tap opens the instance list, the store page or, for the Android APK, its release (`Notify` workflow, only to the devices concerned)
  - Runs with the PATH of the command that installs it, plus the usual tool directories (Homebrew, `/usr/local/bin`): the service manager's own lacks `mkcert` and `docker`
  - Run at login by the OS service manager (LaunchAgent `dev.frankenmanager.daemon`, systemd user unit `frankenmanager-daemon.service`, the `HKCU\...\Run` key on Windows) unless `DAEMON_AUTOSTART=false`; `start` installs it, `daemon stop` removes it; a daemon of another version is replaced
  - `on`/`off`/`status` actions, optional `--port` (default `9080`)
  - Serves only the public root certificate, never its private key
  - Lets other devices on the network trust locally-issued `.test` domains without an MDM/GPO push
- `exec` - Run a command with a domain's PHP version (e.g. `exec myapp.test php artisan migrate`)
  - Uses the domain's PHP image and `php.ini`; alternate hosts follow their target domain
  - A PHP version can be given instead of a domain (e.g. `exec 8.4 php -v`)
  - Runs from the current directory, wherever it is (mounted at the same path in a one-off container)
  - Always runs as the current user (the `UID`/`GID` settings, or `1000:1000`, on Windows)
  - Quoted or unquoted command: a single quoted argument goes through a shell (pipes, `&&`)
  - Interactive TTY when run from a terminal, exits with the command's exit code
- `configuration` (alias `config`) - Show and change the settings: `list`, `get`, `set`, `reset`
  - Values validated (booleans, ports, PHP versions, IPs, database engines...), names case-insensitive
  - Each setting tells how a change applies: live, next command, `restart --dns`/`--database`/`--build`, or stop/start; nothing is restarted behind your back
  - `--show-secrets` to show the passwords, masked by default
- `service` - Turn an optional service on or off live: `enable`/`disable`/`status` `dns`, `redis` or `soketi`
  - On a running server, only that service starts or stops, with its certificate, hosts entry, reverse proxy route, DNS records and LAN DNS server process; otherwise it applies on the next start
  - Also triggered by `configuration set` on `REDIS_ENABLED`, `DNS_SERVER` and `SOKETI_ENABLED`
- `dns-clients` - List the devices using the LAN DNS server: IP, name from the router (DHCP host name), MAC address, last query and number of queries
  - Connected devices (a query in the last 5 minutes) by default, `--all` adds the idle ones (kept 30 days), `--json` for a machine-readable list
  - Kept in the `dns_clients` table of `db.sqlite`, emptied by `reset --db`; `status` shows how many devices are connected
- `completion` - Shell completion script for bash, zsh, fish and PowerShell, completing the setting names (with their description) and values of `configuration set`, for the command and its alias
- Short CLI alias `fkm` (`CLI_ALIAS` setting, empty for none): `frankenmanager` always stays available
  - A symlink next to the command (`fkm.cmd` on Windows), installed by the install scripts, `setup` and `update`, replaced at once when `CLI_ALIAS` changes
  - Never replaces a file of that name that is not a FrankenManager alias; warns when another `fkm` comes first in `PATH`; the default is `fkm` rather than `fm`, which macOS already ships as `/usr/bin/fm`

#### Services
- **FrankenPHP** (webserver-and-caddy) - PHP 8.3 with Caddy web server
  - Brotli and Gzip compression
  - Static asset caching
  - Security headers (HSTS, X-Frame-Options, CSP, etc.)
- **MariaDB** (franken_mariadb) - Database server with health checks
  - Automatic password sync between containers
  - Configurable max packet size (default 512M)
- **Redis** (franken_redis) - Cache server
- **Soketi** (franken_soketi) - Optional Pusher-compatible WebSocket server (`service enable soketi`)
  - Served over TLS by the reverse proxy at `wss://ws.frankenmanager.test` (certificate, hosts entry and LAN DNS record handled automatically)
  - Default app configured through `SOKETI_DEFAULT_APP_ID`, `SOKETI_DEFAULT_APP_KEY` and `SOKETI_DEFAULT_APP_SECRET` (generated on start when empty)
  - Reachable by the PHP apps at `127.0.0.1:SOKETI_PORT` (default `6001`), restartable with `restart --soketi`
- **Garage** (franken_s3) - Optional S3 server (`service enable s3`)
  - Served over TLS by the reverse proxy at `https://s3.frankenmanager.test` (path style) and `https://<bucket>.s3.frankenmanager.test` (virtual-host style), one mkcert certificate covering both; hosts entries and LAN DNS records of every bucket handled automatically
  - Objects stored in `<data directory>/s3` by default, configurable with `S3_DIR`
  - Global access key (`S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY`, generated on start when empty) allowed on every bucket
  - `s3 bucket list|create|delete|empty|public|private` and `s3 key list|create|show|delete` (keys limited to one bucket, read-write or read-only), `s3 info` for the endpoints and the Laravel `.env` settings
  - Per-object ACLs as on AWS: the `franken_s3_gateway` container (built locally, standard library only) serves the S3 API in front of Garage, records the `public-read` objects of the private buckets (`x-amz-acl`, `PutObjectAcl`) and answers their anonymous reads; `GetObjectAcl`/`PutObjectAcl` answered with the signature and the key permission checked
  - Public buckets: every object readable without credentials at its S3 URL (website endpoint, through the gateway)
  - Reached by the PHP apps at `https://s3.frankenmanager.test` too (or `127.0.0.1:S3_PORT`, default `3900`, in production), restartable with `restart --s3`
  - `s3 aws` runs a preconfigured AWS CLI (current directory as working directory), `s3 garage` runs Garage's own CLI
- **MySQL** (franken_mysql) and **PostgreSQL** (franken_postgresql) - Optional database servers beside MariaDB (`DB_ENGINES=mariadb,mysql,postgresql`), each on its own port, root passwords generated on the first start
- **phpMyAdmin** (franken_phpmyadmin) - Web-based database management UI for MariaDB and MySQL, logged in as `root` on every enabled server (dev only)
- **pgAdmin** (franken_pgadmin) - Database UI for PostgreSQL (dev only), in server mode: log in with `PGADMIN_EMAIL` and `POSTGRES_PASSWORD`, then register the server once
- **CoreDNS** (built in) - Optional LAN DNS server (`service enable dns`), so other devices on the network reach the `.test` domains without editing their hosts file
  - Embedded in FrankenManager and run by its background process rather than a container, so that it sees the real address of each device (behind Docker's VM on macOS and Windows, a container only sees the VM)
  - Records every device querying it (see `dns-clients`)
  - Resolves every registered domain, alternate host, proxy host, the Soketi host and the S3 hosts to this machine's LAN IP (or `DNS_IP`); every other query is forwarded to `DNS_UPSTREAM`
  - Listens on every network interface by default (`0.0.0.0:53`), `DNS_LISTEN_IP` and `DNS_PORT` to pin it
  - Records kept in sync on every domain change (add, remove, restore, alias, proxy host) without restarting the server, with a short TTL (30 s); `DNS_*` setting changes are picked up on their own
  - Follows LAN IP changes (e.g. Wi-Fi to Ethernet) while the server runs, unless `DNS_IP` is set
    - The server process runs whenever `DNS_SERVER=true`, as a LaunchAgent on macOS and a systemd user unit on Linux: independent of the terminal, back after a reboot or login, relaunched if it crashes (detached background process elsewhere)
    - macOS: shown as "FrankenManager" in Login Items, through a minimal `FrankenManager.app` shipped in the bundle, instead of the name on the signing certificate
  - `start` and `status` list every LAN address the server answers on (e.g. Wi-Fi and Ethernet at once), to set as primary and secondary DNS servers on the other devices
  - `restart --dns` refreshes the records and restarts the server process

#### Custom Docker Image
- Composer bundled in the custom FrankenPHP image
- Alpine-based image by default, roughly half the size of the Debian one; `PHP_IMAGE_DISTRO=trixie` switches back to Debian Trixie
- Optional `pdftk` (with its Java runtime) via `INSTALL_PDFTK=true`, on both distributions
- Optional extra Linux packages via `EXTRA_APK_PACKAGES` (Alpine) or `EXTRA_APT_PACKAGES` (Trixie), installed on top of the built-in ones
- Optional extra global Composer packages via `EXTRA_COMPOSER_PACKAGES`, installed with `composer global require`
- All scoped per PHP version with `EXTRA_APK_PACKAGES_<version>` / `EXTRA_APT_PACKAGES_<version>` / `EXTRA_COMPOSER_PACKAGES_<version>` (e.g. `EXTRA_APT_PACKAGES_84`), merged with the version-agnostic ones
- Applied on the next image build (`frankenmanager start`, or when a new PHP version container is created)

#### Configuration Management
- SQLite database for server state and domain management
  - Real-time status checking
  - ACID-compliant transactions
  - Timestamp tracking for domains and status changes
  - Dedicated `aliases` table for alternate hosts
  - Dedicated `proxies` table for raw upstream proxy hosts
- Settings stored in SQLite (`configuration` table of `db.sqlite`), with sensible defaults kept in the code: only the changed values are stored
  - Every value is checked against the accepted ones (fixed lists, ports, IPs...) by `configuration set`; a value edited by hand in `db.sqlite` that does not pass falls back to its default
  - Auto-generated database root passwords and Soketi credentials
  - UID/GID of the current user by default, for file ownership
  - Configurable ports for all services
  - Environment mode (`dev`/`prod`)
  - Network exposure control
- Dedicated data directory structure
  - macOS/Linux: `~/.frankenmanager/`
  - Windows: `%LOCALAPPDATA%\frankenmanager\`
  - Override via `FRANKENMANAGER_DATA_DIR` environment variable

#### SSL/TLS Management
- Automatic SSL certificate generation via mkcert
- Certificate storage in dedicated certs directory
- Force SSL regeneration option across all commands
- Per-domain certificate management
- The local mkcert root CA is trusted inside PHP containers too, not just the host browser - outgoing PHP/curl calls to other local domains (e.g. cross-project API calls) validate correctly
- Share the root CA over the LAN via `trust-ca` so other devices can trust it without manual per-device setup

#### Caddyfile Management
- Template-based Caddyfile generation
  - Static assets (`/css/*`, `/js/*`, `/images/*`, `/fonts/*`, `/favicon.ico`) are cached for a year through a `@static` path matcher; pages get no `Cache-Control` header, so changes show up on reload
- Per-site configuration files
- Three-tier directory structure:
  - `php-<version>/` - Site configurations of the domains served by that PHP version
  - `static/` - Site configurations of the static hosts, served by the reverse proxy
  - `archive/` - Archived configurations from removed hosts: `archive/php-<version>/` and `archive/static/`
- Automatic Caddy reload on configuration changes
- Alternate host (alias) support in the reverse proxy Caddyfile: dedicated TLS block per alias, proxied to its target domain's site with no separate per-site Caddyfile
- Proxy host support in the reverse proxy Caddyfile: dedicated TLS block per proxy host, forwarding straight to a raw upstream address with no separate per-site Caddyfile
- Static host support: the reverse proxy imports each static host's site Caddyfile and mounts the project path read-only to serve its files, compressed with zstd and gzip (the reverse proxy's standard Caddy image has no Brotli encoder: a `br` encoding left in an existing static site Caddyfile is removed on `start`, as Caddy would refuse to start)

#### Developer Experience
- Color-coded console output and tables, plain when the output is not a terminal
- Detailed error messages and troubleshooting hints
- Comprehensive help system for all commands
- Messages, help and errors in English or French: the system language by default (`LC_ALL`, `LC_MESSAGES`, `LANG`, then the macOS or Windows display language), forced with the `CLI_LANGUAGE` setting (`auto`, `en`, `fr`) or, for one command, the `FRANKENMANAGER_LANG` environment variable
  - `make i18n` (`cmd/i18ncheck`, run by the CI and the pre-commit hook) checks that every message is translated, that no translation is stale and that both sides use the same printf verbs
- `--verbose` global option: shows the `docker build` logs whenever a command builds a PHP image
- Input validation for domain names and paths
- Platform-specific path handling

#### Production Features
- Production mode support (`APP_ENV=prod`)
  - Host networking configuration
  - MariaDB, MySQL, PostgreSQL, Redis and the S3 gateway listen on their configured port (`DB_PORT`, `MYSQL_PORT`, `POSTGRES_PORT`, `REDIS_PORT`, `S3_PORT`), on `127.0.0.1` unless `EXPOSE_SERVICES=true`: MariaDB and MySQL can run side by side
  - PHP OPCache enabled
  - `expose_php` disabled
  - Output buffering (4096 bytes)
  - Let's Encrypt certificate support

#### Logging
- Caddy access logs with automatic rotation (10MB per file, 5 backups, 30 days retention)
- PHP error logs in `caddy/log/php/php_errors.log`
- Logrotate configuration for host-level log management
- Container-specific logs accessible via Docker, bounded to 3 files of 10 MB per container (`json-file` driver)

#### Distribution
- Release archives for 7 targets (`frankenmanager-<platform>.tar.gz`), each holding a `frankenmanager/` directory with the executable (plus `FrankenManager.app` on macOS), bare executables, and `SHA256SUMS.txt`
- Every release bundle carries the project `LICENSE` and a `THIRD_PARTY_NOTICES.txt` gathering the license, `NOTICE` and `PATENTS` files of the Go modules compiled into it for that platform, plus the Go license; the release fails when a module has no license file
- macOS executables and app signed with a Developer ID and notarized
- `install.ps1` for Windows: installs `frankenmanager.exe` in `%LOCALAPPDATA%\Programs\FrankenManager` without Administrator rights, adds it to the user `PATH`, and checks the archive against `SHA256SUMS.txt`
- `install.sh` for macOS and Linux: installs in `/usr/local/lib/frankenmanager` with a `/usr/local/bin/frankenmanager` link and the `/usr/local/bin/fkm` alias, picks the arm64 build on Apple Silicon even from a Rosetta shell, and checks the archive against `SHA256SUMS.txt`
- The mobile app has its own releases (`mobile-vX.Y.Z`, same workflow): the iOS app goes to TestFlight, the Android app is a signed APK in a GitHub pre-release (never the latest release, which the installers and `update` read), after checking that its certificate is the one declared for the App Links
- Releases are published by an administrator in their own name, from the `release` environment, as drafts completed with their assets before publication (compatible with immutable releases)
- Version checking and display
- Static resource templates (Dockerfile, Caddyfile templates, base php.ini) embedded in the executable and automatically resynced on update when the installed version changes, leaving generated/live files (Caddyfile, docker-compose-generated.yml, per-domain site configs) untouched

#### Security
- The PHP containers run unprivileged in development: as the user of `UID`/`GID`, every capability dropped except the one binding ports 80/443, `no-new-privileges`, and a healthcheck on their internal port; the mkcert root CA is trusted by PHP and curl without root
- The Caddy admin API is closed, the database admin UIs stay on `127.0.0.1` unless `EXPOSE_SERVICES=true`, and pgAdmin asks for a login
- The LAN DNS server answers local clients only
- The dashboard signs in on this machine with a confirmation window showing a code, or a one-time code from the command line, never on the strength of request headers; the password is stored hashed (PBKDF2-SHA256), the files holding secrets are private to the user, and the destructive actions ask for the password again remotely
- Site code can never make the daemon write through a link it planted; only web links are opened; S3 object keys, hosts and ACL writes are checked; the privileged hosts helper matches names literally
- Release archives are signed: `SHA256SUMS.txt` is signed (Ed25519) with its version into `SHA256SUMS.txt.sig`, and `frankenmanager update` verifies it, then the archive against the checksums, before installing; macOS executables are signed with a Developer ID and notarized

### Technical Details
- Written in Go, built without cgo: every target cross-compiles from one machine
- `cobra` for the CLI, `lipgloss` for the terminal output
- Docker driven through the `docker` CLI
- SQLite for state management (pure Go driver)

### Documentation
- Comprehensive README with quick start guide
- Command reference table
- Multi-domain setup examples
- Architecture and directory structure documentation
- Troubleshooting guide
- Platform-specific installation instructions

[1.8.1]: https://git.frankenmanager.dev/releases/tag/v1.8.1
[1.8.0]: https://git.frankenmanager.dev/releases/tag/v1.8.0
[1.7.0]: https://git.frankenmanager.dev/releases/tag/v1.7.0
[1.6.0]: https://git.frankenmanager.dev/releases/tag/v1.6.0
[1.5.0]: https://git.frankenmanager.dev/releases/tag/v1.5.0
[1.4.0]: https://git.frankenmanager.dev/releases/tag/v1.4.0
[1.3.0]: https://git.frankenmanager.dev/releases/tag/v1.3.0
[1.2.0]: https://git.frankenmanager.dev/releases/tag/v1.2.0
[1.1.0]: https://git.frankenmanager.dev/releases/tag/v1.1.0
[1.0.2]: https://git.frankenmanager.dev/releases/tag/v1.0.2
[1.0.1]: https://git.frankenmanager.dev/releases/tag/v1.0.1
[1.0.0]: https://github.com/leobsst/frankenmanager/releases/tag/v1.0.0
