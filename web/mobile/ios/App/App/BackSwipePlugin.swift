import Capacitor
import UIKit
import WebKit

/// Swipe from the left edge of the screen to go back to the previous page, the page following the finger as in Safari
/// (back-forward gesture of the web view). The pages of the app are entries of the web view's history (vue-router), so
/// the gesture goes back through them. src/lib/backSwipe.ts turns it on, and off where going back would leave something
/// behind (a modal, the menu or the lock screen open) or reach the instance list.
///
/// During the swipe the page under the finger is a snapshot: the native bars (tab bar, page tabs) hide at once, and
/// come back as the page asks once the swipe is over.
@objc(BackSwipePlugin)
public class BackSwipePlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "BackSwipePlugin"
    public let jsName = "BackSwipe"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "setEnabled", returnType: CAPPluginReturnPromise),
    ]

    /// Swipe gestures of the web view already followed.
    private var followed = Set<ObjectIdentifier>()
    /// The bars coming back after a swipe, cancelled by the next one.
    private var reveal: DispatchWorkItem?

    @objc func setEnabled(_ call: CAPPluginCall) {
        let enabled = call.getBool("enabled") ?? false
        DispatchQueue.main.async {
            if let webView = self.bridge?.webView {
                webView.allowsBackForwardNavigationGestures = enabled
                // The web view adds its edge swipe gestures when they are allowed.
                if enabled { self.follow(webView) }
            }
            call.resolve()
        }
    }

    private func follow(_ webView: WKWebView) {
        for gesture in webView.gestureRecognizers ?? [] where gesture is UIScreenEdgePanGestureRecognizer {
            guard followed.insert(ObjectIdentifier(gesture)).inserted else { continue }
            gesture.addTarget(self, action: #selector(swiped(_:)))
        }
    }

    @objc private func swiped(_ gesture: UIGestureRecognizer) {
        switch gesture.state {
        case .began:
            reveal?.cancel()
            setBarsHidden(true)
        case .ended, .cancelled, .failed:
            // After the end of the page's own animation (back to where it was, or on to the previous page).
            let work = DispatchWorkItem { [weak self] in self?.setBarsHidden(false) }
            reveal = work
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.35, execute: work)
        default:
            break
        }
    }

    private func setBarsHidden(_ hidden: Bool) {
        (bridge?.plugin(withName: "NativeTabBar") as? NativeTabBarPlugin)?.setSwiping(hidden)
        (bridge?.plugin(withName: "NativeSegments") as? NativeSegmentsPlugin)?.setSwiping(hidden)
    }
}
