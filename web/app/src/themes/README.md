# Themes

Colours, logos, decorations and CSS that dress the dashboard and the mobile app, chosen in Settings › Themes: built-in
themes (Christmas and winter today, Halloween or Easter tomorrow), and the themes the owner imports (the colours of a team).
Each built-in theme has its own folder; the engine and the settings know none of them by name.

| File | Role |
|---|---|
| `registry.ts` | The only list of the built-in themes (`THEMES`) |
| `types.ts` | What a theme is (`Theme`) |
| `engine.ts` | The theme that is on, availability by date, colours and logos for the colour mode in use, the `data-app-theme` attribute of `<html>`, the icon of the home screen |
| `custom.ts` | Themes imported by the owner: the JSON file, its validation, its storage |
| `ThemeHost.vue` | Draws the decorations component of the active theme (mounted in the `App.vue` of both applications) |
| `ThemesCard.vue` | Settings: the theme selector, the import of a theme |
| `christmas/` | The Christmas and winter theme (every December) |

## The choice

The preference `appTheme` is `auto` (default), `none` or a theme id:

- **Automatic**: the theme of the moment comes on its own, that is a built-in theme with `availability` dates that include
  today (Christmas in December), and nothing the rest of the year. The colours the owner chose in Settings win over its
  palette.
- **No theme** (`none`): the standard look, whatever the date.
- **A theme**: the one picked; its palette replaces the owner's colours. A built-in theme with dates is only offered in
  its dates; one without dates is always offered (and never comes on its own). A theme picked by hand that is no longer
  offered (out of its dates, or an imported theme that was removed) goes back to **Automatic**, in the saved preferences too:
  the selector and the device do not keep a theme that is out of date.

## What a theme can change (all optional)

- `palette`: `primary`, `accent`, `tint` as `#RRGGBB`, for both colour modes or `{ light, dark }`. What is not given stays
  the default one.
- `logos`: images replacing the logos `cli` (top of the sidebar), `servers` (instance list) and `app` (the application, in
  the sign-in screens), for both colour modes or `{ light, dark }`. Christmas dresses `cli` and `servers` with a Santa hat, and
  gives `app` a forest of pines with the toolbox in the snow, a day and a night version. `node web/app/src/themes/christmas/logos/source/build.mjs`
  draws it again and writes every file made from it (the web logos, the iOS and Android icons).
- `decorations`: a Vue component drawn over or behind the whole application (it must let every click through; Christmas's
  `Flakes.vue` is a layer at `z-index: -1`: tiny snowflakes that fall behind the pages and stop with "reduce animations").
- CSS: the `theme.css` of the folder, hung on `html[data-app-theme='<id>']` (and `html.dark[data-app-theme='<id>']`). It can
  decorate anything: Christmas puts a line under the header and thick snow with drips on the main buttons (`snow/`, three
  pieces so that it follows the width of the button).
- `pageEnd`: a component drawn at the end of the content of the dashboard pages, in the page flow (`except`: the route names that
  do without, the settings). Christmas piles the snow that fell there (`Drift.vue`); the instance list and the settings of the app
  are outside the dashboard layout, so they never have it.
- `appIcon`: the icon of the application on the home screen of the device (mobile app, see below).
- `messages.fr` and `messages.en`: name and description, merged into the translations by the engine (no key to add to the
  locale files). `icon` (an `i-lucide-…` written in full) is shown in the selector.

## Adding a built-in theme

1. Create `themes/<id>/` with an `index.ts` that exports a `Theme` as its default (copy `christmas/index.ts`), and what it needs:
   a `theme.css`, logos, a decorations component.
2. Import it in `registry.ts` and add it to `THEMES`.

## Removing a theme

Delete its folder and its line (and import) in `registry.ts`. Nothing else refers to it: an unknown id in the preferences of a
device falls back to the default look. If it has an `appIcon`, also remove its native icon (below). To remove the whole system,
also delete this folder, `<ThemeHost />` of the two `App.vue`, `<ThemesCard />` of the settings, the calls of `themedLogo`,
`themedColors` and `setThemeChoice` (`BrandIcon.vue`, `usePrefs.ts`, the sign-in screens of `web/embedded`), `appTheme` of the
preferences, `shell.setAppIcon` and the `themes` texts of the locale files.

## Themes imported by the owner

Settings › Themes › Import a theme takes a JSON file of colours, kept on that device (12 at most), listed under "Your
themes" in the selector. Only colours are read, each checked (`#RRGGBB`): a file never carries CSS or code. "Download a model"
gives a file to start from:

```json
{
  "name": "My team",
  "palette": {
    "light": { "primary": "#0b7285", "accent": "#f59f00" },
    "dark": { "primary": "#3bc9db", "accent": "#ffd43b" }
  }
}
```

`palette` may also hold the colours directly (`{ "primary": "#0b7285" }`), for both colour modes. The same name replaces the
theme of that name.

## The icon of the home screen (mobile app)

A theme with an `appIcon` (`christmas`) changes the icon of the application on the home screen while it is on, for the saved
choice only (not for what is previewed in the settings: iOS tells the owner each time the icon changes). Native, one icon per
name:

- **iOS**: `ios/App/App/Assets.xcassets/AppIcon<Name>.appiconset` (`AppIconChristmas`), listed in
  `ASSETCATALOG_COMPILER_ALTERNATE_APPICON_NAMES` of the project; `AppIconPlugin.swift`.
- **Android**: a launcher alias per icon in `AndroidManifest.xml` (`IconChristmas`, disabled until it is asked for) and its
  `mipmap` icons (`ic_launcher_christmas*`); `AppIconPlugin.java`, whose `ICONS` list names them.

Adding or removing an icon means touching those places. In a browser, or without a native icon of that name, nothing changes.
