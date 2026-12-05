import Capacitor
import UIKit

/// The icon of the application on the home screen (src/lib/appIcon.ts), for a theme that has one: the alternate icons of the
/// asset catalog (`AppIconChristmas.appiconset`, listed in ASSETCATALOG_COMPILER_ALTERNATE_APPICON_NAMES). A theme's `appIcon`
/// is the name without the `AppIcon` prefix, in lower case (`christmas`); none: the usual icon. iOS tells the owner each
/// time the icon changes, so the web side only asks when it is not the one in use.
@objc(AppIconPlugin)
public class AppIconPlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "AppIconPlugin"
    public let jsName = "AppIcon"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "get", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "set", returnType: CAPPluginReturnPromise),
    ]

    private static let prefix = "AppIcon"

    /// `christmas` -> `AppIconChristmas`.
    private func catalogName(_ name: String) -> String {
        AppIconPlugin.prefix + name.prefix(1).uppercased() + name.dropFirst()
    }

    /// `AppIconChristmas` -> `christmas`.
    private func themeName(_ catalog: String) -> String {
        let rest = catalog.dropFirst(AppIconPlugin.prefix.count)
        return rest.prefix(1).lowercased() + rest.dropFirst()
    }

    /// Resolves `{ name }`, the icon in use, absent for the usual one.
    @objc func get(_ call: CAPPluginCall) {
        DispatchQueue.main.async {
            var result: [String: Any] = [:]
            if let current = UIApplication.shared.alternateIconName {
                result["name"] = self.themeName(current)
            }
            call.resolve(result)
        }
    }

    /// Puts the icon named `name` (the usual one without it); rejects with `unsupported` or `failed`.
    @objc func set(_ call: CAPPluginCall) {
        let name = call.getString("name").map(catalogName)
        DispatchQueue.main.async {
            let app = UIApplication.shared
            guard app.supportsAlternateIcons else {
                call.reject("Alternate icons are not supported.", "unsupported")
                return
            }
            if app.alternateIconName == name {
                call.resolve()
                return
            }
            app.setAlternateIconName(name) { error in
                if let error = error {
                    call.reject(error.localizedDescription, "failed")
                } else {
                    call.resolve()
                }
            }
        }
    }
}
