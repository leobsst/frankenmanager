import Capacitor
import UIKit

/// Share sheet of a file (src/lib/share.ts): the WebView ignores the downloads of the page, so the logs export and the
/// S3 object downloads are written to the temporary directory and handed to the system share sheet (Files, AirDrop,
/// Mail…).
@objc(FileSharePlugin)
public class FileSharePlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "FileSharePlugin"
    public let jsName = "FileShare"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "shareText", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "shareUrl", returnType: CAPPluginReturnPromise),
    ]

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
    /// the share sheet. Resolves like shareText; rejects when the download fails or the daemon refuses it.
    @objc func shareUrl(_ call: CAPPluginCall) {
        guard let raw = call.getString("url"), let url = URL(string: raw), ["https", "http"].contains(url.scheme ?? "") else {
            call.reject("Invalid URL.")
            return
        }
        let name = call.getString("name") ?? url.lastPathComponent
        URLSession.shared.downloadTask(with: url) { tmp, response, error in
            if let error {
                call.reject(error.localizedDescription)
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
                self.present(file, call)
            } catch {
                call.reject(error.localizedDescription)
            }
        }.resume()
    }

    /// The file `name` in the shared temporary directory (the file name only: no directory taken from the page).
    private func sharedFile(_ name: String) throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("shared", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let base = URL(fileURLWithPath: name).lastPathComponent
        return dir.appendingPathComponent(base.isEmpty ? "file" : base)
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
