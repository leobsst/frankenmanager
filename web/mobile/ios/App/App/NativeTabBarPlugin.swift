import Capacitor
import UIKit

/// Native tab bar laid over the web view, at the bottom. The dashboard (Vue) gives it its tabs and follows the taps
/// through the `tabSelected` event. On Android and in the browser, the bar stays in HTML.
///
/// - iOS 26 and later: the tab bar of a UITabBarController (Liquid Glass). A tab marked `separate` (Settings) stands
///   apart, in its own glass button at the end of the bar: the prominent tab from iOS 27 on, a UISearchTab that opens
///   no search field on iOS 26. The controller lies over the whole page, and only its bar takes the touches.
/// - Before iOS 26: a classic UITabBar (blurred look), every tab in it.
@objc(NativeTabBarPlugin)
public class NativeTabBarPlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "NativeTabBarPlugin"
    public let jsName = "NativeTabBar"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "show", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "select", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setHidden", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "remove", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setAppearance", returnType: CAPPluginReturnPromise),
    ]

    private var host: TabHost?
    /// Colours of the active and of the other tabs, and look (light, dark or system) of the page, kept for a
    /// recreated bar.
    private var tint: UIColor?
    private var normal: UIColor?
    private var theme = "system"
    /// Hidden as asked by the page (setHidden), and during a back swipe (BackSwipePlugin): hidden if either is.
    private var hiddenByPage = false
    private var swiping = false
    /// Last space covered sent to the page.
    private var lastInsets = UIEdgeInsets.zero

    /// Shows the bar with `items` ([{ id, title, icon, separate? }], icon: name of an SF Symbol) and the `selected`
    /// tab. Resolves what it covers of the web view: `height` at the bottom (home indicator area included), `left` and
    /// `right` when iOS stands it upright against a side (iOS 27, the folded iPhone Duo). The same values come again
    /// in an `insetsChanged` event each time they change (folded, unfolded, rotated).
    @objc func show(_ call: CAPPluginCall) {
        let items = (call.getArray("items", JSObject.self) ?? []).compactMap { item -> TabItem? in
            guard let id = item["id"] as? String else { return nil }
            return TabItem(id: id, title: item["title"] as? String ?? "", icon: item["icon"] as? String ?? "circle",
                           separate: item["separate"] as? Bool ?? false)
        }
        let selected = call.getString("selected")
        DispatchQueue.main.async {
            // iPhone only, folded or unfolded (iPhone Duo): the iPad keeps the sidebar of the dashboard, and the page
            // its HTML bar when the plugin refuses.
            guard UIDevice.current.userInterfaceIdiom == .phone else {
                call.reject("The native tab bar is for the iPhone.")
                return
            }
            // The instance list: its single tab as a glass bubble alone, where the tab set apart sits in the
            // dashboard (a tab bar of a single tab draws it centred, with its title). Liquid Glass only.
            let bubble = call.getBool("bubble") ?? false
            if bubble, #unavailable(iOS 26.0) {
                call.reject("Liquid Glass only.")
                return
            }
            guard let controller = self.bridge?.viewController, let view = controller.view else {
                call.reject("App view not found.")
                return
            }
            // A bar and a bubble are different hosts: one replaces the other.
            if let current = self.host, current.isBubble != bubble {
                current.remove()
                self.host = nil
            }
            let host = self.host ?? self.makeHost(in: controller, bubble: bubble)
            host.apply(tint: self.tint, normal: self.normal, style: self.style)
            host.setItems(items)
            host.select(selected)
            self.hiddenByPage = false
            host.view.isHidden = self.swiping
            host.view.alpha = self.swiping ? 0 : 1
            view.layoutIfNeeded()
            let insets = host.insets(in: view)
            self.lastInsets = insets
            call.resolve(Self.json(insets))
        }
    }

    /// Highlights the `id` tab; without `id` (page outside the tabs), none before iOS 26, the last one from iOS 26 on.
    @objc func select(_ call: CAPPluginCall) {
        let id = call.getString("id")
        DispatchQueue.main.async {
            self.host?.select(id)
            call.resolve()
        }
    }

    /// Hides the bar (modal, side menu open) at once, or shows it again with a fade. Hiding is not animated: the
    /// overlay opening in the page already animates in while the call crosses the bridge, a fade-out on top of that
    /// left the bar visible over it for a moment.
    @objc func setHidden(_ call: CAPPluginCall) {
        let hidden = call.getBool("hidden") ?? true
        DispatchQueue.main.async {
            self.hiddenByPage = hidden
            if let host = self.host { NativeTabBarPlugin.setHidden(host.view, hidden || self.swiping) }
            call.resolve()
        }
    }

    /// A back swipe started (hidden at once: the page under the finger is a snapshot, the bar would float over it) or
    /// ended (back as the page asks, with a fade). Called by BackSwipePlugin, on the main thread.
    func setSwiping(_ swiping: Bool) {
        self.swiping = swiping
        if let host { Self.setHidden(host.view, hiddenByPage || swiping) }
    }

    /// Hides `view` at once (a running fade-in stopped), or shows it again with a fade. Shared with NativeSegmentsPlugin.
    static func setHidden(_ view: UIView, _ hidden: Bool) {
        if hidden {
            view.layer.removeAllAnimations()
            view.alpha = 0
            view.isHidden = true
            return
        }
        guard view.isHidden || view.alpha < 1 else { return }
        if view.isHidden { view.alpha = 0 }
        view.isHidden = false
        UIView.animate(withDuration: 0.2, delay: 0, options: [.beginFromCurrentState, .allowUserInteraction],
                       animations: { view.alpha = 1 })
    }

    /// Removes the bar (back to the instance list).
    @objc func remove(_ call: CAPPluginCall) {
        DispatchQueue.main.async {
            self.host?.remove()
            self.host = nil
            call.resolve()
        }
    }

    /// Colours of the BottomNav it replaces, as the page shows them (#RRGGBB, read by src/lib/nativeTabBar.ts after
    /// each change): `tint` for the active tab (--ui-primary), `normal` for the others (--ui-text-muted), and the
    /// `theme` of the page (light or dark; system to follow iOS). Called again on every change of the page's theme or
    /// colours, the system appearance included.
    @objc func setAppearance(_ call: CAPPluginCall) {
        let tint = call.getString("tint").flatMap(Self.color(hex:))
        let normal = call.getString("normal").flatMap(Self.color(hex:))
        let theme = call.getString("theme") ?? "system"
        DispatchQueue.main.async {
            self.tint = tint
            self.normal = normal
            self.theme = theme
            self.host?.apply(tint: tint, normal: normal, style: self.style)
            call.resolve()
        }
    }

    private static func json(_ insets: UIEdgeInsets) -> [String: Any] {
        ["height": insets.bottom, "left": insets.left, "right": insets.right]
    }

    /// The bar was laid out again: the page is told when the space it covers changed.
    private func layoutChanged() {
        guard let host, let view = bridge?.viewController?.view else { return }
        let insets = host.insets(in: view)
        guard insets != lastInsets else { return }
        lastInsets = insets
        notifyListeners("insetsChanged", data: Self.json(insets))
    }

    private var style: UIUserInterfaceStyle {
        theme == "dark" ? .dark : theme == "light" ? .light : .unspecified
    }

    private static func color(hex: String) -> UIColor? {
        let digits = hex.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: "#", with: "")
        guard digits.count == 6, let value = UInt32(digits, radix: 16) else { return nil }
        return UIColor(red: CGFloat((value >> 16) & 0xFF) / 255, green: CGFloat((value >> 8) & 0xFF) / 255,
                       blue: CGFloat(value & 0xFF) / 255, alpha: 1)
    }

    private func makeHost(in controller: UIViewController, bubble: Bool) -> TabHost {
        let onSelect: (String) -> Void = { [weak self] id in self?.notifyListeners("tabSelected", data: ["id": id]) }
        let host: TabHost
        if #available(iOS 26.0, *), bubble {
            host = GlassBubbleHost(in: controller.view, onSelect: onSelect)
        } else if #available(iOS 26.0, *) {
            host = GlassTabHost(in: controller, onSelect: onSelect, onLayout: { [weak self] in self?.layoutChanged() })
        } else {
            host = ClassicTabHost(in: controller.view, onSelect: onSelect)
        }
        self.host = host
        return host
    }
}

/// A tab given by the page.
private struct TabItem {
    let id: String
    let title: String
    /// SF Symbol.
    let icon: String
    /// Stands apart from the others (iOS 26 and later).
    let separate: Bool

    var image: UIImage? { UIImage(systemName: icon) ?? UIImage(systemName: "circle") }
}

/// What the plugin drives: the classic bar, or the tab bar controller of iOS 26.
private protocol TabHost: AnyObject {
    /// The view that hides and fades.
    var view: UIView { get }
    func setItems(_ items: [TabItem])
    func select(_ id: String?)
    func apply(tint: UIColor?, normal: UIColor?, style: UIUserInterfaceStyle)
    /// What the bar covers of `view`: its bottom (home indicator area included), or a side when it stands upright.
    func insets(in view: UIView) -> UIEdgeInsets
    func remove()
    /// The single glass bubble of the instance list (GlassBubbleHost), not a bar.
    var isBubble: Bool { get }
}

extension TabHost {
    var isBubble: Bool { false }
}

/// iOS 26 and later, the instance list: its single tab (Réglages) as a Liquid Glass button alone, of the size and at
/// the place of the tab set apart in the dashboard's bar (62 pt, 21 pt from the right and bottom edges), tinted while
/// its page is shown.
@available(iOS 26.0, *)
private final class GlassBubbleHost: NSObject, TabHost {
    private static let size: CGFloat = 62
    private static let margin: CGFloat = 21
    private let button = UIButton(configuration: .glass())
    private let onSelect: (String) -> Void
    private var item: TabItem?
    private var selected = false
    private var tint: UIColor?

    var view: UIView { button }
    var isBubble: Bool { true }

    init(in view: UIView, onSelect: @escaping (String) -> Void) {
        self.onSelect = onSelect
        super.init()
        button.translatesAutoresizingMaskIntoConstraints = false
        button.addAction(UIAction { [weak self] _ in
            guard let self, let id = self.item?.id else { return }
            self.onSelect(id)
        }, for: .primaryActionTriggered)
        view.addSubview(button)
        NSLayoutConstraint.activate([
            button.widthAnchor.constraint(equalToConstant: Self.size),
            button.heightAnchor.constraint(equalToConstant: Self.size),
            button.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -Self.margin),
            button.bottomAnchor.constraint(equalTo: view.bottomAnchor, constant: -Self.margin),
        ])
    }

    func setItems(_ items: [TabItem]) {
        item = items.first
        button.accessibilityLabel = item?.title
        update()
    }

    func select(_ id: String?) {
        selected = id != nil && id == item?.id
        update()
    }

    func apply(tint: UIColor?, normal: UIColor?, style: UIUserInterfaceStyle) {
        button.overrideUserInterfaceStyle = style
        self.tint = tint
        update()
    }

    private func update() {
        var config = button.configuration ?? .glass()
        let color = selected ? (tint ?? .tintColor) : UIColor.label
        // In its colour: a glass button keeps its symbols in the label colour, whatever its tint.
        config.image = item.flatMap { UIImage(systemName: $0.icon, withConfiguration: UIImage.SymbolConfiguration(pointSize: 19, weight: .medium)) }?
            .withTintColor(color, renderingMode: .alwaysOriginal)
        config.cornerStyle = .capsule
        button.configuration = config
        button.accessibilityTraits = selected ? [.button, .selected] : .button
    }

    func insets(in view: UIView) -> UIEdgeInsets {
        view.layoutIfNeeded()
        let frame = button.convert(button.bounds, to: view)
        return UIEdgeInsets(top: 0, left: 0, bottom: max(0, view.bounds.maxY - frame.minY), right: 0)
    }

    func remove() {
        button.removeFromSuperview()
    }
}

/// Before iOS 26: a UITabBar pinned to the bottom of the page.
private final class ClassicTabHost: NSObject, TabHost, UITabBarDelegate {
    private let bar = UITabBar()
    private let onSelect: (String) -> Void
    /// Tab ids, in order (the tag of a UITabBarItem is its index).
    private var ids: [String] = []

    var view: UIView { bar }

    init(in view: UIView, onSelect: @escaping (String) -> Void) {
        self.onSelect = onSelect
        super.init()
        bar.delegate = self
        bar.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(bar)
        // Pinned to the bottom of the view: UIKit adds the height of the home indicator area to it.
        NSLayoutConstraint.activate([
            bar.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            bar.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            bar.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    func setItems(_ items: [TabItem]) {
        ids = items.map(\.id)
        bar.items = items.enumerated().map { UITabBarItem(title: $1.title, image: $1.image, tag: $0) }
    }

    func select(_ id: String?) {
        bar.selectedItem = id.flatMap { ids.firstIndex(of: $0) }.flatMap { bar.items?[$0] }
    }

    func apply(tint: UIColor?, normal: UIColor?, style: UIUserInterfaceStyle) {
        bar.overrideUserInterfaceStyle = style
        bar.tintColor = tint
        bar.unselectedItemTintColor = normal
    }

    func insets(in view: UIView) -> UIEdgeInsets {
        UIEdgeInsets(top: 0, left: 0, bottom: view.bounds.height - bar.frame.minY, right: 0)
    }

    func remove() {
        bar.removeFromSuperview()
    }

    func tabBar(_ tabBar: UITabBar, didSelect item: UITabBarItem) {
        guard ids.indices.contains(item.tag) else { return }
        onSelect(ids[item.tag])
    }
}

/// iOS 26 and later: a UITabBarController over the page, child of the app's controller, whose tabs open empty pages
/// (the page is the web view underneath). The `separate` tab stands apart in its own glass button: from iOS 27 on, as
/// the prominent tab (`prominentTabIdentifier`); on iOS 26, where only search can stand apart, as a UISearchTab that
/// opens no search field.
@available(iOS 26.0, *)
private final class GlassTabHost: NSObject, TabHost, UITabBarControllerDelegate {
    private let container = TouchThroughView()
    private let controller = LayoutTabBarController()
    private let onSelect: (String) -> Void
    /// Page id of each tab.
    private var ids: [ObjectIdentifier: String] = [:]
    private var tabs: [String: UITab] = [:]

    var view: UIView { container }

    init(in parent: UIViewController, onSelect: @escaping (String) -> Void, onLayout: @escaping () -> Void) {
        self.onSelect = onSelect
        super.init()
        controller.delegate = self
        controller.onLayout = onLayout
        controller.view.backgroundColor = .clear

        container.frame = parent.view.bounds
        container.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        container.bar = controller.tabBar
        parent.addChild(controller)
        controller.view.frame = container.bounds
        controller.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        container.addSubview(controller.view)
        parent.view.addSubview(container)
        controller.didMove(toParent: parent)
    }

    func setItems(_ items: [TabItem]) {
        ids = [:]
        tabs = [:]
        let separate = items.first(where: \.separate)
        // iOS 27 and later: any tab can be the prominent one. iOS 26: only a search tab is, placed last.
        // prominentTabIdentifier comes with the iOS 27 SDK (Swift 6.4, Xcode 27): an older SDK
        // builds the iOS 26 layout everywhere.
        var prominentAPI = false
        #if compiler(>=6.4)
        if #available(iOS 27.0, *) { prominentAPI = true }
        #endif
        let ordered = prominentAPI ? items : items.filter { !$0.separate } + (separate.map { [$0] } ?? [])
        let list: [UITab] = ordered.map { item in
            let tab: UITab
            if item.separate && !prominentAPI {
                let search = UISearchTab { _ in EmptyPageController() }
                // A plain tab: no search field opens when it is selected.
                search.automaticallyActivatesSearch = false
                search.title = item.title
                search.image = item.image
                tab = search
            } else {
                tab = UITab(title: item.title, image: item.image, identifier: item.id) { _ in EmptyPageController() }
            }
            ids[ObjectIdentifier(tab)] = item.id
            tabs[item.id] = tab
            return tab
        }
        controller.setTabs(list, animated: false)
        #if compiler(>=6.4)
        if #available(iOS 27.0, *) { controller.prominentTabIdentifier = separate?.id }
        #endif
    }

    func select(_ id: String?) {
        if let tab = id.flatMap({ tabs[$0] }) { controller.selectedTab = tab }
    }

    func apply(tint: UIColor?, normal: UIColor?, style: UIUserInterfaceStyle) {
        container.overrideUserInterfaceStyle = style
        controller.overrideUserInterfaceStyle = style
        controller.tabBar.tintColor = tint
        controller.tabBar.unselectedItemTintColor = normal
    }

    /// Lying at the bottom, the bar covers its height; upright (taller than wide), the side it stands against.
    func insets(in view: UIView) -> UIEdgeInsets {
        let bar = controller.tabBar
        let frame = bar.convert(bar.bounds, to: view)
        guard frame.height > frame.width else {
            return UIEdgeInsets(top: 0, left: 0, bottom: max(0, view.bounds.maxY - frame.minY), right: 0)
        }
        return frame.midX > view.bounds.midX
            ? UIEdgeInsets(top: 0, left: 0, bottom: 0, right: max(0, view.bounds.maxX - frame.minX))
            : UIEdgeInsets(top: 0, left: max(0, frame.maxX - view.bounds.minX), bottom: 0, right: 0)
    }

    func remove() {
        controller.willMove(toParent: nil)
        container.removeFromSuperview()
        controller.view.removeFromSuperview()
        controller.removeFromParent()
    }

    func tabBarController(_ tabBarController: UITabBarController, didSelectTab selectedTab: UITab, previousTab: UITab?) {
        guard let id = ids[ObjectIdentifier(selectedTab)] else { return }
        onSelect(id)
    }
}

/// Tab bar controller telling each new layout (folded, unfolded, rotated: the bar may move to a side).
@available(iOS 26.0, *)
private final class LayoutTabBarController: UITabBarController {
    var onLayout: (() -> Void)?

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        onLayout?()
    }
}

/// Lies over the whole page but only takes the touches on the bar (its frame, both of its glass parts included, at the
/// bottom or upright against a side): the page underneath gets the others.
private final class TouchThroughView: UIView {
    weak var bar: UIView?

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        guard let bar, !bar.isHidden, let hit = super.hitTest(point, with: event) else { return nil }
        return bar.convert(bar.bounds, to: self).contains(point) ? hit : nil
    }
}

/// Page of a tab: empty and transparent, the web view shows through.
private final class EmptyPageController: UIViewController {
    override func loadView() {
        view = UIView()
        view.backgroundColor = .clear
    }
}
