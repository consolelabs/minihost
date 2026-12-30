import AppKit
import MiniHostCore
import SwiftUI

/// Started at login or in the background the app has no window, and it has to read all the same.
/// Who opens the app gets the window, also while the app runs.
final class MiniHostLaunch: NSObject, NSApplicationDelegate {
    @MainActor static let store = HostStore(things: ThingsStore())

    func applicationDidFinishLaunching(_: Notification) {
        Self.store.startAtLaunch()
        DockIcon.shared.follow(Self.store.dockWhen)
        if OnlyLooks.opensWindow(atLogin: Self.isLoginStart, arguments: CommandLine.arguments) { Self.store.wantsWindow = true }
    }

    func applicationShouldHandleReopen(_: NSApplication, hasVisibleWindows _: Bool) -> Bool {
        Self.store.wantsWindow = true
        return false
    }

    /// It goes on reading in the menu bar.
    func applicationShouldTerminateAfterLastWindowClosed(_: NSApplication) -> Bool { false }

    /// Cmd-Q and Quit in the menu bar. A folder that Clean Up has on its way out goes first.
    func applicationShouldTerminate(_: NSApplication) -> NSApplication.TerminateReply { Self.store.mayQuit() ? .terminateNow : .terminateLater }

    /// macOS says it in the event that opens the app.
    private static var isLoginStart: Bool {
        let event = NSAppleEventManager.shared().currentAppleEvent
        return event?.eventID == AEEventID(kAEOpenApplication) && event?.paramDescriptor(forKeyword: AEKeyword(keyAEPropData))?.enumCodeValue == OSType(keyAELaunchedAsLogInItem)
    }
}

struct MiniHostMenuBarApp: App {
    @NSApplicationDelegateAdaptor(MiniHostLaunch.self) private var launch
    @StateObject private var store = MiniHostLaunch.store

    init() {
        NSApplication.shared.setActivationPolicy(.accessory)
        Look.shared.apply()
    }

    var body: some Scene {
        MenuBarExtra {
            MenuPanel(store: store, things: store.things, apps: store.apps)
        } label: {
            // The icon is there from the start, so it is the one view that can open a window.
            WideMenuIcon(store: store, things: store.things).modifier(WindowOpener(store: store))
        }
        .menuBarExtraStyle(.window)

        Window("Mini Host", id: "main") {
            WideWindow(store: store, things: store.things)
                .frame(minWidth: 820, idealWidth: 1100, minHeight: 560, idealHeight: 740)
        }
        .windowToolbarStyle(.unified)
        .defaultSize(width: 1100, height: 740)
        .commands { WindowMenus(store: store) }

        Settings { SettingsWindow(store: store).background(WindowFinder(isMain: false)) }

        Window("About Mini Host", id: "about") { AboutView(store: store).background(WindowFinder(isMain: false)) }
            .windowResizability(.contentSize)
    }
}

/// Opens the windows that somebody asked for, from a page, from the menu bar or from the Dock.
private struct WindowOpener: ViewModifier {
    @ObservedObject var store: HostStore
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings

    func body(content: Content) -> some View {
        content
            .onChange(of: store.wantsWindow, initial: true) {
                guard store.wantsWindow else { return }
                store.wantsWindow = false
                show { openWindow(id: "main") }
            }
            .onChange(of: store.wantsSettings) {
                guard let pane = store.wantsSettings else { return }
                (store.wantsSettings, store.settingsPane) = (nil, pane)
                show { openSettings() }
            }
            .onChange(of: store.wantsAbout) {
                guard store.wantsAbout else { return }
                store.wantsAbout = false
                show { openWindow(id: "about") }
            }
    }

    private func show(_ open: () -> Void) {
        DockIcon.shared.opens()
        open()
        NSApp.activate(ignoringOtherApps: true)
    }
}

@main
enum MiniHostEntry {
    @MainActor static func main() {
        _ = OwnWork.started
        let args = CommandLine.arguments
        #if !SHIPPED
        if let idx = args.firstIndex(of: "--capture-window"), idx + 3 < args.count { WindowCapture.run(state: args[idx + 1], out: args[idx + 2], fixtures: args[idx + 3], isDark: args.contains("--dark")) }
        if let idx = args.firstIndex(of: "--render-screenshots"), idx + 1 < args.count {
            let outDir = args[idx + 1]
            let fixtureDir: String
            if let fIdx = args.firstIndex(of: "--fixture-dir"), fIdx + 1 < args.count {
                fixtureDir = args[fIdx + 1]
            } else {
                fixtureDir = "app/Tests/MiniHostCoreTests/Fixtures"
            }
            Foundation.exit(OffscreenSnapshotRenderer.runStates(outDir: outDir, fixtureDir: fixtureDir))
        }
        #endif
        if let idx = args.firstIndex(of: LoginItem.flag) { Foundation.exit(LoginItem.answer(args.dropFirst(idx + 1).first)) }
        AppPreferences.takeOver(from: Bundle.main.object(forInfoDictionaryKey: "MHOldAppID") as? String, to: Bundle.main.bundleIdentifier)
        MiniHostMenuBarApp.main()
    }
}
