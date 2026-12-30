import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

/// The window tells the icon what happens by the notes that AppKit sends, so the tests send the same ones.
@MainActor
final class DockIconTests: XCTestCase {
    private var asked: [NSApplication.ActivationPolicy] = []
    private var badges: [String?] = []

    private func icon() -> DockIcon {
        let icon = DockIcon()
        icon.setPolicy = { [unowned self] in asked.append($0) }
        icon.setBadge = { [unowned self] in badges.append($0) }
        return icon
    }

    private func window() -> NSWindow {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 300, height: 200), styleMask: [.titled, .closable, .miniaturizable], backing: .buffered, defer: true)
        window.isReleasedWhenClosed = false
        return window
    }

    private func send(_ name: NSNotification.Name, _ window: NSWindow) { NotificationCenter.default.post(name: name, object: window) }

    func testItIsInTheDockFromOpenToClose() {
        let icon = icon(), window = window()
        icon.follow(window)
        XCTAssertFalse(icon.isShown, "a window that was made is not on the screen yet")
        send(NSWindow.didBecomeKeyNotification, window)
        XCTAssertTrue(icon.isShown, "open")
        send(NSWindow.didMiniaturizeNotification, window)
        send(NSWindow.didChangeOcclusionStateNotification, window)
        XCTAssertTrue(icon.isShown, "minimised")
        send(NSWindow.didBecomeKeyNotification, window)
        window.close()
        XCTAssertFalse(icon.isShown, "closed")
        send(NSWindow.didChangeOcclusionStateNotification, window)
        XCTAssertFalse(icon.isShown, "the note that comes after the close")
        send(NSWindow.didBecomeKeyNotification, window)
        XCTAssertTrue(icon.isShown, "opened again")
        XCTAssertEqual(asked, [.regular, .accessory, .regular])
    }

    /// The menus beside the apple depend on this order: first the Dock, then the window.
    func testItIsInTheDockBeforeTheWindowOpens() {
        let icon = icon(), window = window()
        icon.opens()
        XCTAssertEqual(asked, [.regular])
        icon.follow(window)
        send(NSWindow.didBecomeKeyNotification, window)
        XCTAssertEqual(asked, [.regular])
        window.close()
        XCTAssertEqual(asked, [.regular, .accessory])
    }

    /// The first window and the page of a copy file each set up the one window.
    func testTheSameWindowIsFollowedOnce() {
        let icon = icon(), window = window()
        icon.follow(window)
        icon.follow(window)
        send(NSWindow.didBecomeKeyNotification, window)
        XCTAssertEqual(asked, [.regular])
    }

    /// Settings and About stand in the Dock as the main window does, and the last one takes the icon away.
    func testTheIconStaysUntilTheLastWindowCloses() {
        let icon = icon(), main = window(), settings = window()
        icon.follow(main)
        icon.follow(settings, isMain: false)
        send(NSWindow.didBecomeKeyNotification, main)
        send(NSWindow.didBecomeKeyNotification, settings)
        main.close()
        XCTAssertTrue(icon.isShown, "Settings is still open")
        settings.close()
        XCTAssertFalse(icon.isShown)
        XCTAssertTrue(icon.window === main, "the menu Close asks the main window")
        XCTAssertEqual(asked, [.regular, .accessory])
    }

    func testAPersonChoosesWhenItIsInTheDock() {
        let icon = icon(), window = window()
        icon.follow(window)
        icon.follow(.always)
        send(NSWindow.didBecomeKeyNotification, window)
        window.close()
        XCTAssertTrue(icon.isShown, "always")
        icon.follow(.never)
        icon.opens()
        send(NSWindow.didBecomeKeyNotification, window)
        XCTAssertFalse(icon.isShown, "never")
        icon.follow(.window)
        XCTAssertTrue(icon.isShown, "the window is open")
        XCTAssertEqual(asked, [.regular, .accessory, .regular])
    }

    func testTheNumberIsTheOneOfTheMenuBar() throws {
        let icon = icon(), window = window()
        icon.follow(window)
        icon.badge = "3"
        send(NSWindow.didBecomeKeyNotification, window)
        icon.badge = nil
        XCTAssertEqual(badges, ["3", "3", nil])

        let states = try StateFixture.all(in: Samples.folder).filter { !$0.isWide && !$0.isMenu }
        var numbers = Set<String?>()
        for state in states {
            let store = try state.store()
            XCTAssertEqual(store.shownNumber, store.showsProblemCount && store.attention.count > 0 ? "\(store.attention.count)" : nil, state.name)
            numbers.insert(store.shownNumber)
        }
        XCTAssertTrue(numbers.contains(nil) && numbers.count > 2, "\(numbers)")
    }

    func testRefreshOfTheMenuIsTheOneOfThePage() {
        let store = HostStore(previewStatus: nil), copy = CopyStore()
        store.things.draw(ThingsHome(), ThingsTold(hasLookedAround: true)) // `tell` would save it
        XCTAssertFalse(store.isBeforeFirstLook)
        for section in AppSection.pages + [.nearby] {
            store.sidebarRow = section == .nearby ? .nearby : .page(section)
            XCTAssertEqual(AppSection.pages.filter(store.isOpen), section == .nearby ? [] : [section])
            XCTAssertNotNil(store.pageRefresh(copy), section.title)
        }
        store.things.readDevices()
        XCTAssertEqual(store.pageRefresh(copy)?.isOff, true, "the devices are read, not the home")
        store.openMachine("machine:nobody")
        XCTAssertEqual(store.sidebarRow, .machine("machine:nobody"))
        XCTAssertNotNil(store.pageRefresh(copy))
        store.openRoutes()
        XCTAssertNotNil(store.pageRefresh(copy))
        store.applyFlow.open(canRun: true)
        XCTAssertFalse(store.canTurnPages, "the page stays under a sheet")
    }

    func testBeforeTheFirstLookThereAreNoPages() {
        let store = HostStore(previewStatus: nil)
        XCTAssertTrue(store.isBeforeFirstLook)
        XCTAssertFalse(store.canTurnPages)
        XCTAssertNil(store.pageRefresh(CopyStore()))
        XCTAssertFalse(AppSection.pages.contains(where: store.isOpen))
    }
}
