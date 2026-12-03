import Capacitor
import Foundation
import LocalAuthentication
import Security

/// Secret storage in the iOS Keychain, for the session tokens of the instances (src/lib/secureStore.ts).
///
/// Each value is a generic password item of the app's own service, readable once the device has been unlocked after a
/// restart, and never synced to iCloud nor restored on another device (`ThisDeviceOnly`): a session token stays on
/// the phone that opened the session.
///
/// Bound to the lock of the app (`protect`): the items are then written with an access control that asks the owner
/// (biometry or device passcode, `.userPresence`) to read them, and only while a passcode is set on the device
/// (`WhenPasscodeSetThisDeviceOnly`: removing the passcode deletes them). Writing needs nothing, so that a new session
/// can be stored at any time. The reads use the context of the last authentication (AuthSession), so that unlocking the
/// app is the only prompt; without it they fail with the code `authRequired` rather than ask on their own. Adding a face
/// or a fingerprint does not invalidate them (`.userPresence`, not `.biometryCurrentSet`).
@objc(SecureStorePlugin)
public class SecureStorePlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "SecureStorePlugin"
    public let jsName = "SecureStore"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "get", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "set", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "remove", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "status", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "protect", returnType: CAPPluginReturnPromise),
    ]

    private static let protectedDefault = "fm.secure-store.protected"

    /// The items are bound to the lock of the app.
    private var isProtected: Bool {
        get { UserDefaults.standard.bool(forKey: SecureStorePlugin.protectedDefault) }
        set { UserDefaults.standard.set(newValue, forKey: SecureStorePlugin.protectedDefault) }
    }

    /// The context the reads of protected items use: the one of the last authentication, otherwise one that never asks.
    private func readContext() -> LAContext {
        if let context = AuthSession.shared.context { return context }
        let context = LAContext()
        context.interactionNotAllowed = true
        return context
    }

    /// The keychain statuses that mean "the owner has to authenticate first".
    private func needsAuthentication(_ status: OSStatus) -> Bool {
        status == errSecInteractionNotAllowed || status == errSecAuthFailed || status == errSecUserCanceled
    }

    private func newAccessControl() -> SecAccessControl? {
        SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly, .userPresence, nil)
    }

    /// Writes `data` under `key`, replacing a previous item; protected by the owner's authentication when asked.
    private func write(_ key: String, _ data: Data, protected: Bool) -> OSStatus {
        if protected {
            guard let access = newAccessControl() else { return errSecParam }
            _ = SecItemDelete(query(key) as CFDictionary)
            var add = query(key)
            add[kSecValueData as String] = data
            add[kSecAttrAccessControl as String] = access
            return SecItemAdd(add as CFDictionary, nil)
        }
        let attributes: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        // Never asks the owner: a protected item cannot be updated without it, it is replaced below.
        let silent = LAContext()
        silent.interactionNotAllowed = true
        var update = query(key)
        update[kSecUseAuthenticationContext as String] = silent
        var status = SecItemUpdate(update as CFDictionary, attributes as CFDictionary)
        if status == errSecItemNotFound || needsAuthentication(status) {
            _ = SecItemDelete(query(key) as CFDictionary)
            status = SecItemAdd(query(key).merging(attributes) { _, new in new } as CFDictionary, nil)
        }
        return status
    }

    private var service: String {
        (Bundle.main.bundleIdentifier ?? "frankenmanager") + ".secure-store"
    }

    private func query(_ key: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: key,
        ]
    }

    /// Resolves `{ value }`, null when the key is not stored.
    @objc func get(_ call: CAPPluginCall) {
        guard let key = call.getString("key"), !key.isEmpty else {
            call.reject("Missing key.")
            return
        }
        var q = query(key)
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        q[kSecUseAuthenticationContext as String] = readContext()
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if needsAuthentication(status) {
            call.reject("The owner has to authenticate first.", "authRequired")
            return
        }
        switch status {
        case errSecSuccess:
            guard let data = item as? Data, let value = String(data: data, encoding: .utf8) else {
                call.reject("Unreadable Keychain item.")
                return
            }
            call.resolve(["value": value])
        case errSecItemNotFound:
            call.resolve(["value": NSNull()])
        default:
            call.reject("Keychain read failed (\(status)).")
        }
    }

    /// Stores `value` under `key`, replacing a previous value.
    @objc func set(_ call: CAPPluginCall) {
        guard let key = call.getString("key"), !key.isEmpty, let value = call.getString("value") else {
            call.reject("Missing key or value.")
            return
        }
        let status = write(key, Data(value.utf8), protected: isProtected)
        if status == errSecSuccess {
            call.resolve()
        } else {
            call.reject("Keychain write failed (\(status)).")
        }
    }

    /// Resolves `{ bound, canBind }`: whether the items are bound to the lock of the app, and whether this device can
    /// (a passcode is set).
    @objc func status(_ call: CAPPluginCall) {
        let canBind = LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil)
        call.resolve(["bound": isProtected, "canBind": canBind])
    }

    /// Binds the items to the lock of the app (`on`), or frees them again: every item is written again with, or
    /// without, the authentication of the owner. Freeing them reads them, so it needs the owner to have authenticated
    /// (rejects with `authRequired` otherwise). Resolves `{ bound }`.
    @objc func protect(_ call: CAPPluginCall) {
        let on = call.getBool("on") ?? false
        if on == isProtected {
            call.resolve(["bound": isProtected])
            return
        }
        if on && !LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) {
            call.reject("No passcode is set on this device.", "unavailable")
            return
        }
        let q: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecReturnAttributes as String: true,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitAll,
            kSecUseAuthenticationContext as String: readContext(),
        ]
        var found: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &found)
        if needsAuthentication(status) {
            call.reject("The owner has to authenticate first.", "authRequired")
            return
        }
        var items: [(String, Data)] = []
        if status == errSecSuccess, let rows = found as? [[String: Any]] {
            for row in rows {
                if let account = row[kSecAttrAccount as String] as? String, let data = row[kSecValueData as String] as? Data {
                    items.append((account, data))
                }
            }
        } else if status != errSecItemNotFound {
            call.reject("Keychain read failed (\(status)).")
            return
        }
        for (account, data) in items {
            let written = write(account, data, protected: on)
            if written != errSecSuccess {
                call.reject("Keychain write failed (\(written)).")
                return
            }
        }
        isProtected = on
        call.resolve(["bound": on])
    }

    /// Deletes `key`; no error when it is not stored.
    @objc func remove(_ call: CAPPluginCall) {
        guard let key = call.getString("key"), !key.isEmpty else {
            call.reject("Missing key.")
            return
        }
        let status = SecItemDelete(query(key) as CFDictionary)
        if status == errSecSuccess || status == errSecItemNotFound {
            call.resolve()
        } else {
            call.reject("Keychain delete failed (\(status)).")
        }
    }
}
