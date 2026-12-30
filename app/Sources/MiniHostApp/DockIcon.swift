import AppKit
import SwiftUI

/// Mini Host stands in the Dock and in the app switcher while its window is open, and only in the menu bar when it is closed.
/// It follows the window itself, because macOS can bring a window back without any of the ways that open it.
@MainActor
final class DockIcon {
    static let shared = DockIcon()

    /// A test keeps what it would do. The test program itself never goes to the Dock.
    var setPolicy: (NSApplication.ActivationPolicy) -> Void = { NSApp.setActivationPolicy($0) }
    var setBadge: (String?) -> Void = { NSApp.dockTile.badgeLabel = $0 }

    private(set) var isShown = false
    private(set) weak var window: NSWindow?
    /// The number of the menu bar. Nil for none.
    var badge: String? { didSet { if badge != oldValue { setBadge(badge) } } }
    private var observers: [NSObjectProtocol] = []

    deinit { observers.forEach(NotificationCenter.default.removeObserver) }

    func follow(_ window: NSWindow) {
        guard window !== self.window else { return }
        observers.forEach(NotificationCenter.default.removeObserver)
        self.window = window
        func on(_ name: NSNotification.Name, _ act: @escaping @MainActor (DockIcon) -> Void) -> NSObjectProtocol {
            NotificationCenter.default.addObserver(forName: name, object: window, queue: nil) { [weak self] _ in
                MainActor.assumeIsolated { if let self { act(self) } }
            }
        }
        // A window that macOS brings back behind another app never gets the keys, but it is on the screen.
        observers = [
            on(NSWindow.didBecomeKeyNotification) { $0.appears() },
            on(NSWindow.didChangeOcclusionStateNotification) { if $0.window?.isVisible == true { $0.appears() } },
            // Minimise and Hide do not send this one, so the icon stays then.
            on(NSWindow.willCloseNotification) { $0.closes() },
        ]
        if window.isVisible { appears() }
    }

    /// Before the app opens its window. macOS gives the menus beside the apple to an app that is in the Dock when it comes to the front, not to one that goes there after.
    func opens() {
        if let window, window.isMiniaturized { window.deminiaturize(nil) }
        appears()
    }

    private func appears() {
        guard !isShown else { return }
        isShown = true
        setPolicy(.regular)
        setBadge(badge)
        // SwiftUI keeps an empty Help, and there is no help to open.
        NSApp?.mainMenu?.items.first { $0.submenu === NSApp.helpMenu || $0.title == "Help" }?.isHidden = true
    }

    private func closes() {
        guard isShown else { return }
        isShown = false
        setPolicy(.accessory)
    }
}
