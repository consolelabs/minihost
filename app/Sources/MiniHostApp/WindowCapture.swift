#if !SHIPPED // a tool for the pictures of the real window, not in the app that people install, see build.sh
import AppKit
import MiniHostCore
import SwiftUI

/// `--capture-window <state> <out.png> <fixtures>`: the window as macOS draws it, with its own sidebar, buttons and forms, over made-up data. The drawn pictures cannot show those.
/// The window opens outside of the screen, and nothing of the home of the person is read.
@MainActor
enum WindowCapture {
    static func run(state name: String, out: String, fixtures: String, isDark: Bool) -> Never {
        do {
            guard let state = try StateFixture.all(in: URL(fileURLWithPath: fixtures)).first(where: { $0.name == name }) else { throw CLIError("no state \(name)") }
            let app = NSApplication.shared
            app.setActivationPolicy(.accessory)
            app.appearance = NSAppearance(named: isDark ? .darkAqua : .aqua)
            Look.shared.draw(state.style)
            let store = try state.store(), size = state.isSettings ? CGSize(width: 760, height: 560) : CGSize(width: 1060, height: 720)
            let host = NSHostingController(rootView: state.isSettings ? AnyView(SettingsWindow(store: store)) : state.isMenu ? AnyView(MenuPanel(store: store, things: store.things, apps: store.apps)) : AnyView(MainWindowView(store: store)))
            if #available(macOS 14, *) { host.sceneBridgingOptions = .all }
            let window = NSWindow(contentViewController: host)
            window.styleMask = [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView]
            window.toolbarStyle = .unified
            window.setContentSize(state.isMenu ? host.view.fittingSize : size)
            window.setFrameOrigin(NSPoint(x: -4000, y: 0))
            window.orderFrontRegardless()
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 1.2))
            // A window that no scene of SwiftUI made does not get the title of a page that has a toolbar.
            if window.title == "Untitled" { window.title = store.selectedSection == .machines ? "Machine" : store.selectedSection.title }
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.2))
            guard let frame = window.contentView?.superview, let picture = frame.bitmapImageRepForCachingDisplay(in: frame.bounds) else { throw CLIError("no picture") }
            frame.cacheDisplay(in: frame.bounds, to: picture)
            try picture.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: out))
            print("captured \(out) \(picture.pixelsWide)x\(picture.pixelsHigh) \(window.title)")
            exit(0)
        } catch {
            FileHandle.standardError.write(Data("WindowCapture error: \(error)\n".utf8))
            exit(1)
        }
    }
}
#endif
