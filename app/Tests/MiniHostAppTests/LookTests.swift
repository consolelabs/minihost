import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

@MainActor
final class LookTests: XCTestCase {
    private let suite = "look-\(UUID().uuidString)"
    private func preferences() throws -> AppPreferences { AppPreferences(try XCTUnwrap(UserDefaults(suiteName: suite))) }

    override func tearDown() async throws {
        UserDefaults(suiteName: suite)?.removePersistentDomain(forName: suite)
        MHTheme.isGlass = false
    }

    func testTheChoiceStaysAndClassicIsTheFirst() throws {
        let look = Look(try preferences(), isReduced: false)
        XCTAssertEqual([look.brightness.rawValue, look.style.rawValue], ["auto", "classic"])
        look.set(.glass)
        XCTAssertTrue(look.isGlass && MHTheme.isGlass)
        XCTAssertTrue(Look(try preferences(), isReduced: false).isGlass)
    }

    func testReduceTransparencyIsStronger() throws {
        let look = Look(try preferences(), isReduced: true)
        look.set(.glass)
        XCTAssertFalse(look.isGlass || MHTheme.isGlass)
        look.follow(isReduced: false)
        XCTAssertTrue(look.isGlass && MHTheme.isGlass, "the choice was kept")
    }

    func testThePanelAndTheDockKeepWhatIsSet() throws {
        let store = HostStore(preferences: try preferences())
        XCTAssertEqual([store.panelOff.count, store.showsLoad ? 1 : 0], [0, 0])
        store.setPanel(.hardest, isOn: false)
        store.setShowsLoad(true)
        let next = HostStore(preferences: try preferences())
        XCTAssertEqual(next.panelOff, [.hardest])
        XCTAssertTrue(next.showsLoad)
        XCTAssertEqual(next.dockWhen, .window)
    }

    /// Every pane fits the window that has one size, and the panel is as wide as the board.
    func testTheWindowsHaveTheirSize() throws {
        let state = try XCTUnwrap(StateFixture.all(in: Samples.folder).first { $0.name == "page-overview" }), store = try state.store()
        for pane in SettingsPane.allCases {
            store.settingsPane = pane
            XCTAssertEqual(NSHostingController(rootView: SettingsWindow(store: store, agent: AgentStore())).sizeThatFits(in: NSSize(width: 2000, height: 2000)), NSSize(width: 760, height: 560), pane.title)
        }
        let panel = NSHostingController(rootView: MenuPanel(store: store, things: store.things, apps: store.apps)).sizeThatFits(in: NSSize(width: 2000, height: 2000))
        XCTAssertEqual(panel.width, 330)
        XCTAssertLessThan(panel.height, 700)
    }

    /// The first screen can be seen again, and that forgets nothing.
    func testTheFirstScreenAgainChangesNothing() throws {
        let state = try XCTUnwrap(StateFixture.all(in: Samples.folder).first { $0.name == "page-overview" }), store = try state.store(), told = store.things.told, section = store.selectedSection
        XCTAssertFalse(store.showsFirstAgain)
        store.showFirstAgain()
        XCTAssertTrue(store.showsFirstAgain && store.wantsWindow)
        XCTAssertFalse(store.isBeforeFirstLook)
        XCTAssertFalse(store.isOpen(section), "no page is marked in the menu while the first screen covers it")
        store.showsFirstAgain = false
        XCTAssertEqual(store.things.told, told)
        XCTAssertEqual(store.selectedSection, section)
    }
}
