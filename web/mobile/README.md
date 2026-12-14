# FrankenManager mobile app

An iOS and Android app that manages several FrankenManager instances through their remote access. Same stack as the
dashboard (Vue 3, Nuxt UI, Vite), in a Capacitor 8 shell. The app is in French and English, like the dashboard.

It is a member of the `web/` pnpm workspace: the pages, components and store come from `web/app`
(`@frankenmanager/app`, imported through the `@app` alias), shared with the dashboard embedded in the binary
(`web/embedded`). This package only holds what is specific to the app:

| Path | Role |
|---|---|
| `src/main.ts`, `src/App.vue`, `src/router.ts` | Entry point, root component (toasts, splash screen, Android back button, pairing links), routes |
| `src/components/layout/DashboardLayout.vue` | Dashboard layout on the chosen instance; fills `shell` (`web/app/src/lib/shell.ts`) with its name, address and the way back to the list |
| `src/pages/instances/PairPage.vue` | QR code pairing (the instance list and the sign-in with the password are shared with the dashboard: `web/app/src/pages/instances/InstancesPage.vue`, `InstanceForm.vue`, `web/app/src/lib/instances.ts`) |
| `src/lib/instances.ts` | Storage of the instance list (Capacitor Preferences) and of their tokens (secure store), QR code scan and demo for the shared list |
| `src/lib/secureStore.ts` | Keychain / Keystore access (`SecureStore` plugin of the app) |
| `src/lib/push.ts`, `src/components/settings/PushSettings.vue` | Update notifications (OneSignal): version tags, Settings › Notifications |
| `src/lib/pairing.ts` | Pairing link parsing, QR code scanner, `frankenmanager://` links |
| `src/lib/nativeTabBar.ts`, `src/lib/nativeSegments.ts`, `src/lib/overlays.ts` | Native iOS tab bar and page tabs: the tab bar hides while a modal or the menu is open; the page tabs hide when an overlay reaches them (toast, menu, tall modal) and darken under the backdrop of a modal that leaves them free |
| `src/lib/backSwipe.ts` | Swipe from the left edge to go back to the previous page (iOS) |
| `src/lib/splash.ts`, `src/lib/display.ts` | Splash screen hand-off, automatic text size of the iPad app on a Mac |
| `src/lib/localNetwork.ts` | Private IPv4 network of the phone, for the address placeholder of the add form (`192.168.0.x`) |
| `src/lib/share.ts` | Share sheet of a file (the WebView ignores the downloads of the page): the logs export, and the S3 object downloads, fetched natively into a temporary file first |
| `src/lib/externalLinks.ts` | External links (documentation, S3 objects, sites…) opened in the browser built into the app, not the phone's default browser: on iOS, Safari in a sheet over the app, full screen for GitHub (`InAppBrowserPlugin.swift`); on Android, Custom Tabs (`@capacitor/browser`) |
| `ios/`, `android/` | Native projects, with the app's own plugins (`NativeTabBarPlugin.swift`, `NativeSegmentsPlugin.swift`, `InAppBrowserPlugin.swift`, `BackSwipePlugin.swift`, `SecureStorePlugin.swift`, `SecureStorePlugin.java`, `LocalNetworkPlugin.swift`, `LocalNetworkPlugin.java`, `FileSharePlugin.swift`, `FileSharePlugin.java`) |
| `scripts/` | Version and build number, iOS signing, extra icons |
| `assets/` | Sources of the icons and splash screens, also used for the icons of the dashboard (`pnpm --dir web dashboard:assets`) and of `FrankenManager.app` (`internal/release/icon.go`) |

## Documentation

What the app does and how to use it is in the documentation, not here:

- [Overview](https://docs.frankenmanager.dev/en/mobile/overview/), [installation](https://docs.frankenmanager.dev/en/mobile/install/) and [pairing with a QR code](https://docs.frankenmanager.dev/en/mobile/pairing/)
- [Security](https://docs.frankenmanager.dev/en/mobile/security/): the session tokens (Keychain, Keystore) and the app lock
- [Update notifications](https://docs.frankenmanager.dev/en/mobile/notifications/) and the [demo mode](https://docs.frankenmanager.dev/en/mobile/demo/)
- [Building the app](https://docs.frankenmanager.dev/en/mobile/build/): environment variables, iOS signing, Android builds, versions, icons, the Release workflow

## Build and run

From `web/` (one install and one lockfile for the whole workspace):

```bash
pnpm --dir web install
pnpm --dir web mobile:dev       # in the browser: http://localhost:5174 (the remote access must answer)
pnpm --dir web mobile:build     # web bundle in web/mobile/dist, then type check
pnpm --dir web mobile:ios       # iOS signing, version, build, cap sync ios
pnpm --dir web mobile:android   # version, build, cap sync android
```

Inside `web/mobile`, the same commands are `pnpm dev`, `pnpm build`, `pnpm ios`, `pnpm android`, plus `pnpm sync`
(both platforms), `pnpm assets` (icons and splash screens) and `pnpm deploy` (assets, then iOS and Android).
`pnpm android:install` and `pnpm android:apk` build the debug app without Android Studio (a JDK is needed). Signing and
version settings are personal and never committed: they come from the environment or from `.env.local` (git-ignored),
listed in `.env.example`.

## Demo mode (developer notes)

"Try the demo" adds a **Demo** instance answered by an in-memory fake of the daemon.

- **Seam**: its address uses the reserved `demo:` scheme (`demo://frankenmanager`). `main.ts` registers a client for
  that scheme (`registerClientScheme`, `web/app/src/lib/api.ts`), so `client(inst)` returns the demo client and the
  store (`useFm.ts`) and every page run unchanged. The store opens its streams through `client.stream()`: an
  `EventSource` for a daemon, an in-memory stand-in (`src/demo/stream.ts`) for the demo.
- **Fake daemon** (`src/demo/server.ts`): answers the routes the store calls with fictional data
  (`src/demo/fixtures.ts`), typed from the generated API types. Actions are operations that go from queued to running to
  succeeded, then change the data. Data is English like a daemon's; the interface texts stay in the catalogs.
- **No network, no secrets**: nothing leaves the phone; the demo instance has no token and never touches the secure
  store; destructive actions ask for no password (the demo is treated as a local connection).

### Screenshot builds

`pnpm build:screenshots` (`vite build --mode screenshots`, then `cap sync`) adds a hook for the store screenshots, left
out of the other builds: a link opens a page of the demo, in a language (`lang`) and a theme (`theme`: light or dark),
after tapping buttons by their label. In the iOS Simulator, write it to the app preferences (no confirmation prompt,
unlike `xcrun simctl openurl`); the preferences domain is the app identifier (`IOS_BUNDLE_ID`, otherwise
`dev.frankenmanager.mobile`):

```bash
APP_ID=dev.frankenmanager.mobile   # or your IOS_BUNDLE_ID
xcrun simctl launch <device> $APP_ID -AppleLanguages '(en)' -AppleLocale en_US   # interface language of the series
xcrun simctl spawn <device> defaults write $APP_ID CapacitorStorage.fm-screenshot \
  'frankenmanager://demo/projets?tap=Add%20a%20project&n=1'   # change n to replay the same link
xcrun simctl io <device> screenshot shot.png
```

`pnpm store:screenshots [ios|android|all]` (`scripts/store/screenshots.sh`) takes the whole set: it builds the screenshot
variant, captures the screens in both themes and both languages, cuts each pair along the diagonal (`mix.sh`), renders
the hero image (`hero.mjs`) and removes the alpha channel. Simulators and emulators are created when missing and put back
in their original state (running or stopped) afterwards. `pnpm store:upload` publishes the iOS screenshots to App Store
Connect (`--dry-run` to see what it would do). The details, the output folders and the requirements are in the
[build guide](https://docs.frankenmanager.dev/en/mobile/build/).

## Update notifications (developer notes)

The SDK (OneSignal, `@onesignal/capacitor-plugin`) is built without its location module (unused by the app), whatever
the environment of the build (Xcode or Android Studio opened from the Dock, command line, CI): no
`ONESIGNAL_DISABLE_LOCATION` to export.

- **iOS**: `web/patches/@onesignal__capacitor-plugin@1.2.3.patch` (pnpm, declared in `web/pnpm-workspace.yaml`) makes
  the plugin's `Package.swift` always leave `OneSignalLocation` out, instead of reading the variable from the
  environment of Xcode. On an update of the plugin, the patch is made again (`pnpm patch`); pnpm refuses to install
  if it no longer applies.
- **Android**: the app excludes `com.onesignal:location` itself (`android/app/build.gradle`).

## Git hygiene

Committed: the sources, the native projects (as generated by Capacitor, plus the app's own plugins and settings) and
the icon sources. Ignored: `node_modules/`, `dist/`, the web assets copied into the native projects
(`ios/App/App/public`, `android/app/src/main/assets/public`), Xcode and Gradle build outputs, `.env` / `.env.local`,
the local signing and version files, `android/app/google-services.json`, and signing keys (`*.jks`, `*.keystore`,
`*.p12`, `*.mobileprovision`, `*.p8`).
