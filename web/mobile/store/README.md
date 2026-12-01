# App Store listing

Everything App Store Connect asks for the FrankenManager app, in English (`en-US`) and French (`fr-FR`). The `metadata/` folder follows the layout of [fastlane deliver](https://docs.fastlane.tools/actions/deliver/), so a future publishing workflow can upload it as is; until then, copy each file into the matching App Store Connect field.

## Text fields (`metadata/<locale>/`)

| File | App Store Connect field | Limit |
|---|---|---|
| `name.txt` | Name | 30 characters |
| `subtitle.txt` | Subtitle | 30 characters |
| `promotional_text.txt` | Promotional Text (editable without a new version) | 170 characters |
| `description.txt` | Description | 4,000 characters |
| `keywords.txt` | Keywords (comma-separated, no spaces needed) | 100 bytes |
| `support_url.txt` | Support URL | — |
| `marketing_url.txt` | Marketing URL | — |
| `privacy_url.txt` | Privacy Policy URL | — |

Shared: `copyright.txt`, `primary_category.txt` (Developer Tools), `secondary_category.txt` (Utilities).

The privacy policy is [`PRIVACY.md`](PRIVACY.md) (English, then French), linked from `privacy_url.txt` once this folder is on `main`.

## App Privacy

Answer **"Yes, we collect data from this app"**, for the update notifications only (OneSignal SDK, `src/lib/push.ts`). The
data types are those the privacy manifests of the OneSignal frameworks in the app declare (`PrivacyInfo.xcprivacy`,
also in the Privacy Report of an Xcode archive), plus the Device ID:

| Data type | Purpose | Linked to the user | Used for tracking |
|---|---|---|---|
| Identifiers › **User ID** (the `onesignal_id`, a random id: the app never calls `OneSignal.login()`) | App Functionality | No | No |
| Identifiers › **Device ID** (the subscription id and the APNs push token of the installation) | App Functionality | No | No |
| Usage Data › **Product Interaction** (app opens, notifications received and opened) | Analytics | No | No |

The SDK's manifests declare only the User ID; the Device ID is declared too because the subscription id and the push
token belong to the device. Declaring more than the manifests is harmless, declaring less is not.

Not declared: **Purchase History**, listed by the SDK's manifest for in-app purchases, which the app has none of; the
**location** (`OneSignalLocation`), left out of the build. The version tags (`app_version`, `daemon_min`) are numbers
of software versions, not data about the user. Everything else stays between the device and the user's own instances,
which is not "collected" in Apple's sense. The privacy policy (`PRIVACY.md`) says the same.

## Age rating

Every question **None / No** → **4+**. The app has no unrestricted web browser: site links open in Safari.

## Export compliance

The app only uses the encryption built into iOS (HTTPS, Keychain): exempt. `ITSAppUsesNonExemptEncryption` is `false` in `Info.plist`, so App Store Connect does not ask again at each upload.

## App Review

The app needs a FrankenManager instance, and the reviewer has none: the built-in **demo mode** is the way in (guideline
2.1). "Try the demo" on the first screen opens a simulated instance, with fictional projects and services, that runs
entirely on the device: no server to keep up during the review, no account or password to hand over.
`metadata/review_information/notes.txt` walks the reviewer through it.

Contact information (first name, last name, phone, email) is entered in App Store Connect only: it is not stored here.

## Icon

`ios/App/App/Assets.xcassets/AppIcon.appiconset/AppIcon-512@2x.png` (1024 × 1024, no transparency), with its dark and tinted variants. Nothing to upload separately: App Store Connect takes it from the build.

## Screenshots (`screenshots/ios/<locale>/`)

The app runs on iPhone and iPad, so both sets are required, portrait, 1 to 10 per locale. Six per device and
locale: a hero image first (`00_hero`), then five shots taken from the demo mode (fictional data only) in the iOS
Simulator, with the native tab bar and page tabs on iPhone (no notification prompt: the screenshot build leaves the
notifications out). Each shot shows both themes, cut along the diagonal: light
above, dark below. The hero image is not a raw shot: the app icon and a headline over the brand gradient,
, above two devices showing the overview in light and the containers in dark (HTML rendered at the size of
each device).

| Device | Simulator | Size (pixels) | Files |
|---|---|---|---|
| iPhone 6.9" | iPhone 17 Pro Max | 1320 × 2868 | `<lang>_iphone69_0N_*.png` |
| iPhone 6.1" / 6.3" (Dynamic Island) | iPhone 17 Pro | 1206 × 2622 | `<lang>_iphone63_0N_*.png` |
| iPhone Duo (inner, landscape) | iPhone Duo | 2853 × 2007 | `<lang>_iphoneduo_0N_*.png` |
| iPad 13" | iPad Pro 13-inch (M5) | 2064 × 2752 | `<lang>_ipad13_0N_*.png` |

`<lang>` is `en` or `fr`, then `00_hero`, `01_instances`, `02_overview`, `03_containers`, `04_add_project`,
`05_settings`, in `en-US` and `fr-FR` (the list in `scripts/store/screens.sh`). `pnpm store:upload` publishes them
(see "Screenshot builds" in [`../README.md`](../README.md)); the number sets the order. The Android set, the same
screens (9:16, the 10" tablet in 16:9 landscape), is in `screenshots/android/<locale>/`, for the Play Console.
Apple scales the 6.9" set down for the sizes without their own set. Each iPhone Duo image is a montage over the brand
gradient (`scripts/store/duo.mjs`): the device unfolded (inner screen) and, in front, folded (outer screen), at the
inner landscape size; its hero adds the headline. To take them all again: `pnpm store:screenshots` (see "Screenshot
builds" in [`../README.md`](../README.md)); the iPhone Duo is folded or unfolded by hand in DeviceHub (Simulator.app before
Xcode 27) when the script asks for it. Never use a real machine's domains.

## Version

The version comes from the last `mobile-vX.Y.Z` tag (or `APP_VERSION`), the build number from the commit count (`scripts/app-version.mjs`): tag `mobile-v1.0.0` before the first archive.
