import Capacitor
import SafariServices
import UIKit

/// External links (src/lib/externalLinks.ts) in Safari inside the app (SFSafariViewController): in a sheet over the app
/// by default, the app showing behind it, closed with its button or by swiping it down; full screen (`fullscreen`) for
/// GitHub, read at length. @capacitor/browser only offers full screen and a popover, which iOS shows full screen on an
/// iPhone. Android keeps @capacitor/browser (Custom Tabs).
@objc(InAppBrowserPlugin)
public class InAppBrowserPlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "InAppBrowserPlugin"
    public let jsName = "InAppBrowser"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "open", returnType: CAPPluginReturnPromise),
    ]

    /// Opens `url` (http or https), in a sheet or `fullscreen`. Resolves once it is shown.
    @objc func open(_ call: CAPPluginCall) {
        guard let address = call.getString("url"), let url = URL(string: address),
              let scheme = url.scheme?.lowercased(), ["http", "https"].contains(scheme) else {
            call.reject("Invalid URL.")
            return
        }
        let fullscreen = call.getBool("fullscreen") ?? false
        DispatchQueue.main.async {
            guard var top = self.bridge?.viewController else {
                call.reject("App view not found.")
                return
            }
            while let presented = top.presentedViewController { top = presented }
            // Link tapped twice: the first page stays.
            if top is SFSafariViewController { call.resolve(); return }
            let safari = SFSafariViewController(url: url)
            safari.modalPresentationStyle = fullscreen ? .fullScreen : .pageSheet
            top.present(safari, animated: true) { call.resolve() }
        }
    }
}
