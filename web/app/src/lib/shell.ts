import { markRaw, reactive, type Component } from 'vue'

/**
 * What the application mounting the dashboard provides to it: the name and address of the managed instance and the
 * page used to switch between instances (the mobile app and the embedded dashboard both manage several).
 */
export const shell = reactive({
  /** Displayed instance name; empty: the machine name, read from the API. */
  name: '',
  /** Displayed instance address; empty: its address on the local network, read from the API. */
  address: '',
  /** Route of the instance list, null if there is only one. */
  switchTo: null as string | null,
  /** Image of the application's icon, shown as the logo (header, menu); null: the terminal icon. */
  logo: null as string | null,
  /**
   * Interface scale of the `auto` text size. 1 everywhere, except where the app knows the system shrinks it: the iPad
   * app running on a Mac (macOS draws it at 77 %).
   */
  autoScale: 1,
  /**
   * Puts the icon of the application on the home screen of the device (the mobile app: a native alternate icon); null: the
   * usual one. Asked by the active theme (`appIcon`). Absent: there is no such icon (the dashboard in a browser).
   */
  setAppIcon: null as ((name: string | null) => Promise<void>) | null,
  /** Settings card of the application itself (the mobile app: the Face ID lock), shown in Settings. */
  settingsCard: null as Component | null,
  /** Native tabs of the pages on a phone (the iPhone app: a segmented control below the header); null: drawn in HTML. */
  pageTabs: null as PageTabsHost | null,
  /**
   * Saves a text file through the application (the mobile app, whose WebView ignores downloads: the share sheet of the
   * system). Resolves true once done, false when cancelled, null when the system does not tell. Null: a browser
   * download.
   */
  saveText: null as ((name: string, text: string) => Promise<boolean | null>) | null,
  /**
   * Saves the file at `url` (an S3 object streamed by the daemon) through the application: the mobile app downloads
   * it and opens the share sheet of the system. Resolves like saveText. Null: the browser opens the download.
   */
  saveUrl: null as ((name: string, url: string, opts?: SaveOptions) => Promise<boolean | null>) | null,
  /**
   * The link to the database admin interface (phpMyAdmin, pgAdmin) when the daemon gives one. False in the mobile
   * app: those interfaces are meant for a computer.
   */
  dbAdmin: true,
})

/** A tab of a page: its label and the value it selects. */
export interface PageTab {
  label: string
  value: string
}

/**
 * Native page tabs. A page shows its tabs under its own `owner` key, and they follow its selection when it shows them
 * again; `hide` only removes them if they are still the ones of that owner (the next page may already have shown its
 * own).
 */
/** Following a download of saveUrl: its progress, and its cancellation. */
export interface SaveOptions {
  /** Bytes received and expected (0: unknown); `done` once downloaded, before the share sheet. */
  onProgress?: (received: number, total: number, done: boolean) => void
  /** Aborted: the download stops, saveUrl rejects. */
  signal?: AbortSignal
}

export interface PageTabsHost {
  show(owner: object, items: PageTab[], selected: string, onSelect: (value: string) => void): void
  hide(owner: object): void
}

/** Registers the application's settings card (not made reactive: a component). */
export function setSettingsCard(card: Component | null) {
  shell.settingsCard = card && markRaw(card)
}
