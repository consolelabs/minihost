import AppKit
import MiniHostCore
import SwiftUI

/// Started at login or in the background the app has no window, and it has to read all the same.
/// Who opens the app gets the window, also while the app runs.
final class MiniHostLaunch: NSObject, NSApplicationDelegate {
    @MainActor static let store = HostStore(things: ThingsStore())

    func applicationDidFinishLaunching(_: Notification) {
        Self.store.startAtLaunch()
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
    @Environment(\.openWindow) private var openWindow

    init() {
        NSApplication.shared.setActivationPolicy(.accessory)
    }

    var body: some Scene {
        MenuBarExtra {
            WideMenu(store: store, things: store.things) { (section: AppSection) in show(section) } show: { (row: AttentionRow) in
                show(row.section)
                store.show(row)
            }
        } label: {
            // The icon is there from the start, so it is the one view that can open the window.
            WideMenuIcon(store: store, things: store.things)
                .onChange(of: store.wantsWindow, initial: true) {
                    guard store.wantsWindow else { return }
                    store.wantsWindow = false
                    DockIcon.shared.opens()
                    openWindow(id: "main")
                    NSApp.activate(ignoringOtherApps: true)
                }
        }
        .menuBarExtraStyle(.menu)

        Window("Mini Host", id: "main") {
            WideWindow(store: store, things: store.things)
                .frame(minWidth: 920, idealWidth: 1060, minHeight: 620, idealHeight: 720)
        }
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width: 1060, height: 720)
        .commands { WindowMenus(store: store) }
    }

    @MainActor private func show(_ section: AppSection) {
        // The menu bar is about every node.
        store.pickNode(nil)
        store.selectedSection = section
        DockIcon.shared.opens()
        openWindow(id: "main")
        NSApp.activate(ignoringOtherApps: true)
    }
}

@main
enum MiniHostEntry {
    @MainActor static func main() {
        _ = OwnWork.started
        let args = CommandLine.arguments
        #if !SHIPPED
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
