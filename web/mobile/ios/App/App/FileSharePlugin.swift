import Capacitor
import UIKit
import WebKit

/// Share sheet of a file (src/lib/share.ts): the WebView ignores the downloads of the page, so the logs export and the
/// S3 object downloads are written to the temporary directory and handed to the system share sheet (Files, AirDrop,
/// Mail…). Those files are the cache of the app: deleted at launch (shares of an earlier run are over) and once
/// older than `keep` (when the next one is written), and with the web view's caches by `clearCache` (Settings).
@objc(FileSharePlugin)
public class FileSharePlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "FileSharePlugin"
    public let jsName = "FileShare"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "shareText", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "shareUrl", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "cancelDownload", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "cacheSize", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "clearCache", returnType: CAPPluginReturnPromise),
    ]

    /// A shared file is left this long to the app it went to (it may still be reading it), then deleted.
    private static let keep: TimeInterval = 10 * 60
    /// Downloads without any cache, on disk or in memory: an S3 object is only written to the shared file.
    private static let session = URLSession(configuration: .ephemeral)

    /// Downloads in progress by id (shareUrl), and the observation of their progress: on the main queue.
    private var tasks: [String: URLSessionDownloadTask] = [:]
    private var observations: [String: NSKeyValueObservation] = [:]

    private var sharedDir: URL {
        FileManager.default.temporaryDirectory.appendingPathComponent("shared", isDirectory: true)
    }

    public override func load() {
        try? FileManager.default.removeItem(at: sharedDir)
    }

    /// Resolves `{ bytes }`: the shared files and the caches directory of the app (where the web view keeps its own).
    @objc func cacheSize(_ call: CAPPluginCall) {
        DispatchQueue.global(qos: .userInitiated).async {
            let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first
            let bytes = [self.sharedDir, caches].compactMap { $0 }.reduce(0) { $0 + Self.size($1) }
            call.resolve(["bytes": bytes])
        }
    }

    /// Size of the files under `dir`.
    private static func size(_ dir: URL) -> Int {
        guard let files = FileManager.default.enumerator(at: dir, includingPropertiesForKeys: [.totalFileAllocatedSizeKey]) else { return 0 }
        var total = 0
        for case let file as URL in files {
            total += (try? file.resourceValues(forKeys: [.totalFileAllocatedSizeKey]).totalFileAllocatedSize) ?? 0
        }
        return total
    }

    /// Deletes the shared files and the caches of the web view (HTTP, memory, fetch): its storage (the preferences of
    /// the page) and the instances stay.
    @objc func clearCache(_ call: CAPPluginCall) {
        try? FileManager.default.removeItem(at: sharedDir)
        URLCache.shared.removeAllCachedResponses()
        let types: Set<String> = [WKWebsiteDataTypeDiskCache, WKWebsiteDataTypeMemoryCache, WKWebsiteDataTypeFetchCache,
                                  WKWebsiteDataTypeOfflineWebApplicationCache]
        DispatchQueue.main.async {
            WKWebsiteDataStore.default().removeData(ofTypes: types, modifiedSince: .distantPast) {
                call.resolve()
            }
        }
    }

    /// Writes `text` as the file `name` and shows the share sheet. Resolves `{ completed }`: false when cancelled.
    @objc func shareText(_ call: CAPPluginCall) {
        let text = call.getString("text") ?? ""
        do {
            let file = try sharedFile(call.getString("name") ?? "file.txt")
            try text.write(to: file, atomically: true, encoding: .utf8)
            present(file, call)
        } catch {
            call.reject(error.localizedDescription)
        }
    }

    /// Downloads `url` (an S3 object streamed by the daemon, its token in the query) as the file `name`, then shows
    /// the share sheet. Resolves like shareText; rejects when the download fails or the daemon refuses it, with the
    /// code CANCELLED when cancelled (cancelDownload). With an `id`, `downloadProgress` events tell the bytes received
    /// and expected (0: unknown), at most four times a second, and once more with `done` before the share sheet.
    @objc func shareUrl(_ call: CAPPluginCall) {
        guard let raw = call.getString("url"), let url = URL(string: raw), ["https", "http"].contains(url.scheme ?? "") else {
            call.reject("Invalid URL.")
            return
        }
        let name = call.getString("name") ?? url.lastPathComponent
        let id = call.getString("id")
        let task = Self.session.downloadTask(with: url) { tmp, response, error in
            if let id {
                DispatchQueue.main.async {
                    self.tasks[id] = nil
                    self.observations[id] = nil
                }
            }
            if let error {
                if (error as NSError).code == NSURLErrorCancelled { call.reject("Download cancelled.", "CANCELLED") }
                else { call.reject(error.localizedDescription) }
                return
            }
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            guard let tmp, (200..<300).contains(status) else {
                call.reject("HTTP \(status)")
                return
            }
            do {
                let file = try self.sharedFile(name)
                try? FileManager.default.removeItem(at: file)
                // The downloaded file is deleted once this handler returns: moved before.
                try FileManager.default.moveItem(at: tmp, to: file)
                if let id {
                    let size = (try? file.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
                    self.notifyListeners("downloadProgress", data: ["id": id, "received": size, "total": size, "done": true])
                }
                self.present(file, call)
            } catch {
                call.reject(error.localizedDescription)
            }
        }
        DispatchQueue.main.async {
            if let id {
                self.tasks[id] = task
                var last = Date.distantPast
                self.observations[id] = task.progress.observe(\.fractionCompleted) { [weak self, weak task] _, _ in
                    guard let self, let task else { return }
                    DispatchQueue.main.async {
                        let now = Date()
                        guard now.timeIntervalSince(last) >= 0.25 else { return }
                        last = now
                        self.notifyListeners("downloadProgress", data: [
                            "id": id, "received": task.countOfBytesReceived, "total": max(task.countOfBytesExpectedToReceive, 0),
                        ])
                    }
                }
            }
            task.resume()
        }
    }

    /// Cancels the download `id`: its shareUrl rejects with the code CANCELLED, nothing is kept.
    @objc func cancelDownload(_ call: CAPPluginCall) {
        let id = call.getString("id") ?? ""
        DispatchQueue.main.async {
            self.tasks[id]?.cancel()
            call.resolve()
        }
    }

    /// The file `name` in the shared temporary directory (the file name only: no directory taken from the page). The
    /// files shared more than `keep` ago go first.
    private func sharedFile(_ name: String) throws -> URL {
        let dir = sharedDir
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let old = Date().addingTimeInterval(-Self.keep)
        for file in (try? FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: [.contentModificationDateKey])) ?? [] {
            if let date = try? file.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate, date < old {
                try? FileManager.default.removeItem(at: file)
            }
        }
        // "." and ".." would name the shared directory or its parent (removed before the move): never taken
        let base = URL(fileURLWithPath: name).lastPathComponent
        return dir.appendingPathComponent(base.isEmpty || base == "." || base == ".." || base == "/" ? "file" : base)
    }

    private func present(_ file: URL, _ call: CAPPluginCall) {
        DispatchQueue.main.async {
            guard var presenter = self.bridge?.viewController else {
                call.reject("App view not found.")
                return
            }
            while let presented = presenter.presentedViewController { presenter = presented }
            let sheet = UIActivityViewController(activityItems: [file], applicationActivities: nil)
            sheet.completionWithItemsHandler = { _, completed, _, error in
                if let error { call.reject(error.localizedDescription) } else { call.resolve(["completed": completed]) }
            }
            // iPad (and the iPad app on a Mac): a popover, which needs an anchor; centred, without an arrow.
            if let popover = sheet.popoverPresentationController {
                popover.sourceView = presenter.view
                popover.sourceRect = CGRect(x: presenter.view.bounds.midX, y: presenter.view.bounds.midY, width: 0, height: 0)
                popover.permittedArrowDirections = []
            }
            presenter.present(sheet, animated: true)
        }
    }
}
