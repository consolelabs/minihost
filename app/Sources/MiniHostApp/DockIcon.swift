import AppKit
import MiniHostCore
import SwiftUI

/// Mini Host stands in the Dock and in the app switcher while one of its windows is open, and only in the menu bar when all are closed.
/// It follows the windows themselves, because macOS can bring a window back without any of the ways that open it.
@MainActor
final class DockIcon {
    static let shared = DockIcon()

    /// A test keeps what it would do. The test program itself never goes to the Dock.
    var setPolicy: (NSApplication.ActivationPolicy) -> Void = { NSApp.setActivationPolicy($0) }
    var setBadge: (String?) -> Void = { NSApp.dockTile.badgeLabel = $0 }

    private(set) var isShown = false
    /// The choice of the person. `apply` follows it at the start and after a change.
    private(set) var when = DockWhen.window
    /// The main window. Settings and About are followed too, and never stand here.
    private(set) weak var window: NSWindow?
    /// The number of the menu bar. Nil for none.
    var badge: String? { didSet { if badge != oldValue { setBadge(badge) } } }
    private var observers: [ObjectIdentifier: [NSObjectProtocol]] = [:]
    /// The windows that are open now.
    private var open: Set<ObjectIdentifier> = []

    deinit { observers.values.joined().forEach(NotificationCenter.default.removeObserver) }

    func follow(_ window: NSWindow, isMain: Bool = true) {
        if isMain { self.window = window }
        let id = ObjectIdentifier(window)
        guard observers[id] == nil else { return }
        func on(_ name: NSNotification.Name, _ act: @escaping @MainActor (DockIcon) -> Void) -> NSObjectProtocol {
            NotificationCenter.default.addObserver(forName: name, object: window, queue: nil) { [weak self] _ in
                MainActor.assumeIsolated { if let self { act(self) } }
            }
        }
        // A window that macOS brings back behind another app never gets the keys, but it is on the screen.
        observers[id] = [
            on(NSWindow.didBecomeKeyNotification) { $0.appears(id) },
            on(NSWindow.didChangeOcclusionStateNotification) { [weak window] icon in if window?.isVisible == true { icon.appears(id) } },
            // Minimise and Hide do not send this one, so the icon stays then.
            on(NSWindow.willCloseNotification) { $0.closes(id) },
        ]
        if window.isVisible { appears(id) }
    }

    /// Before the app opens a window. macOS gives the menus beside the apple to an app that is in the Dock when it comes to the front, not to one that goes there after.
    func opens() {
        if let window, window.isMiniaturized { window.deminiaturize(nil) }
        show()
    }

    func follow(_ when: DockWhen) {
        self.when = when
        if when == .always || when == .window && !open.isEmpty { show() } else { hide() }
    }

    private func appears(_ id: ObjectIdentifier) {
        open.insert(id)
        show()
    }

    private func show() {
        guard !isShown, when != .never else { return }
        isShown = true
        setPolicy(.regular)
        setBadge(badge)
        // SwiftUI keeps an empty Help, and there is no help to open.
        NSApp?.mainMenu?.items.first { $0.submenu === NSApp.helpMenu || $0.title == "Help" }?.isHidden = true
    }

    private func closes(_ id: ObjectIdentifier) {
        open.remove(id)
        if open.isEmpty, when != .always { hide() }
    }

    private func hide() {
        guard isShown else { return }
        isShown = false
        setPolicy(.accessory)
    }
}
