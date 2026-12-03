# frankenmanager.dev

The files the domain must serve for the mobile app to be the only one that opens the pairing links
(`https://frankenmanager.dev/pair#v=1&url=…&code=…`), verified by the system:

| File | Served at | For |
|------|-----------|-----|
| `.well-known/assetlinks.json` | `/.well-known/assetlinks.json` | Android App Links: the packages `dev.frankenmanager.frankenmanager` (the release build) and `dev.frankenmanager.mobile` (the default of the sources), with the SHA-256 of the signing certificate |
| `.well-known/apple-app-site-association` | `/.well-known/apple-app-site-association` | iOS Universal Links: the apps `68GU4R5D5E.dev.frankenmanager.frankenmanager` and `68GU4R5D5E.dev.frankenmanager.mobile` |
| `_headers` | (not served) | Cloudflare Pages: `application/json` on the two files above, and the headers of the page |
| `pair/index.html` | `/pair` | what a browser shows when the app is not installed: no script, no request, the fragment is never read |

Requirements of the platforms:

- Served over HTTPS on the domain itself (`frankenmanager.dev`, not a redirect to another host), answering `200` without any redirect.
- `apple-app-site-association` has no extension and is served as `application/json`; `assetlinks.json` as `application/json` too.
- `/pair` answers the page above for the path `/pair` (so `pair/index.html` with a server that serves the index of a directory).
- If the signing certificate of the Android app changes (new keystore), add its fingerprint to `assetlinks.json` before shipping the build (keep the old one while both are in use).

The apps read these files themselves: Android when the app is installed, iOS through Apple's CDN (a change can take a while to show). To check:

```
curl -sI https://frankenmanager.dev/.well-known/assetlinks.json
curl -s  https://frankenmanager.dev/.well-known/apple-app-site-association
```

## Publishing on Cloudflare (Workers static assets)

The Cloudflare project is built from this repository with the root directory `/site`, no build command and the deploy
command `npx wrangler deploy`, which reads `wrangler.jsonc` (the `name` must be the one of the project in the
dashboard). `.assetsignore` keeps the config and this file out of what is served; `_headers` is applied, not served.

1. Workers & Pages › the project › Settings › Domains & Routes: `frankenmanager.dev` must be a custom domain of it.
2. Check that no rule of the zone redirects `frankenmanager.dev` (Redirect Rules; “Always Use HTTPS” is fine, a
   redirect to `www` or to another host is not), then run the two `curl` commands above.
