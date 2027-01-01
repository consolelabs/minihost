#if !SHIPPED // a tool for the pictures of the real window, not in the app that people install, see build.sh
import AppKit
import MiniHostCore
import SwiftUI

/// The window of an app at work: with its colours, not the gray ones of a window behind another. The tool takes the keyboard from nobody for that.
private final class FrontWindow: NSWindow {
    override var isKeyWindow: Bool { true }
    override var isMainWindow: Bool { true }
    // macOS asks these before it draws the title bar and the sidebar.
    @objc(_hasActiveAppearance) func hasActiveLook() -> Bool { true }
    @objc(_hasActiveAppearanceIgnoringKeyFocus) func hasActiveLookWithoutKeys() -> Bool { true }
    @objc(_hasKeyAppearance) func hasKeyLook() -> Bool { true }
    @objc(_hasMainAppearance) func hasMainLook() -> Bool { true }
}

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
            let store = try state.store(), size = state.isSettings ? SettingsWindow.size : CGSize(width: 1060, height: 720)
            let host = NSHostingController(rootView: name == "first" ? AnyView(FirstWindow(look: {}, isAgain: true)) : state.isSettings ? AnyView(SettingsWindow(store: store)) : state.isMenu ? AnyView(MenuPanel(store: store, things: store.things, apps: store.apps)) : AnyView(MainWindowView(store: store)))
            if #available(macOS 14, *) { host.sceneBridgingOptions = .all }
            let window = FrontWindow(contentViewController: host)
            window.styleMask = [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView]
            window.toolbarStyle = state.isSettings ? .unified : .unifiedCompact
            window.setContentSize(state.isMenu ? host.view.fittingSize : size)
            window.setFrameOrigin(NSPoint(x: -4000, y: 0))
            window.orderFrontRegardless()
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 1.2))
            // After the window is there, as a press does it. Twice brings the names back.
            for _ in CommandLine.arguments.filter({ $0 == "--icons" }) {
                SidebarSize.shared.turn(isKept: false)
                RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.8))
            }
            // A window that no scene of SwiftUI made does not get the title of a page that has a toolbar.
            if window.title == "Untitled" { window.title = state.isSettings ? store.settingsPane.title : store.selectedSection == .machines ? store.machines.machine(store.machineID)?.name ?? "Machine" : store.selectedSection == .home ? AppSection.network.title : store.selectedSection.title }
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.2))
            guard let shot = onScreen(window) else { throw CLIError("macOS gave no picture of the window") }
            let picture = NSBitmapImageRep(cgImage: shot)
            try picture.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: out))
            print("captured \(out) \(picture.pixelsWide)x\(picture.pixelsHigh) \(window.title)")
            exit(0)
        } catch {
            FileHandle.standardError.write(Data("WindowCapture error: \(error)\n".utf8))
            exit(1)
        }
    }

    /// What the screen shows, with the glass of the sidebar and of the buttons. A view that draws itself leaves those out.
    /// An app may look at its own windows without a permission. The SDK hides this call since macOS 15, and ScreenCaptureKit asks for one.
    private static func onScreen(_ window: NSWindow) -> CGImage? {
        typealias Shot = @convention(c) (CGRect, UInt32, UInt32, UInt32) -> Unmanaged<CGImage>?
        guard let call = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else { return nil }
        // 8: only this window. 1 and 8: without its shadow, and as sharp as the screen.
        return unsafeBitCast(call, to: Shot.self)(.null, 8, UInt32(window.windowNumber), 1 | 8)?.takeRetainedValue()
    }
}
#endif
