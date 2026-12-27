import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

@MainActor
final class StateFixtureTests: XCTestCase {
    func testEveryStateOpens() throws {
        let states = try StateFixture.all(in: Samples.folder)
        XCTAssertGreaterThan(states.count, 100)
        for state in states {
            XCTAssertNoThrow(try state.store(), state.name)
            XCTAssertEqual(try state.copyPicture() != nil, state.name.hasPrefix("copy-"), state.name)
            XCTAssertEqual(try state.agentPicture() != nil, state.name.hasPrefix("agent-"), state.name)
            let scene = try state.scene()
            XCTAssertEqual(scene != nil, state.isWide, state.name)
            if let scene { XCTAssertEqual(try state.store().fixedNow, JobRunFormatting.parseDate(state.raw["now"] as? String ?? scene.now), state.name) }
        }
    }

    /// The pictures of the private networks and of the places show what their files say.
    func testTheStatesOfNetworksAndPlacesDrawThem() throws {
        let states = try StateFixture.all(in: Samples.folder).filter { $0.name.hasPrefix("home-nets") || $0.name.hasPrefix("home-places") }
        XCTAssertEqual(states.count, 17)
        for state in states {
            let store = try state.store(), things = store.things, words = try XCTUnwrap(state.raw["home"] as? [String: Any])
            let page = HomePage(things.home, told: things.told, map: store.topology, mapTrack: store.tracks[.topology], look: things.homeLook, now: store.now)
            XCTAssertEqual([page.mode.rawValue, page.title], [words["mode"] as? String ?? "Connections", words["placed"] == nil ? "Home" : "All places"], state.name)
            XCTAssertEqual(page.modes.last, .networks, state.name)
        }
    }

    func testALogIsNeverStarted() {
        let text = NSWorkspace.shared.urlForApplication(toOpen: .plainText)
        for name in ["run.command", "run.sh", "run.app", "run", "RUN.LOG"] {
            let app = HostStore.logApp(URL(fileURLWithPath: "/none/\(name)"))
            XCTAssertNotEqual(app.lastPathComponent, "Terminal.app", name)
            if name != "RUN.LOG", let text { XCTAssertEqual(app, text, name) }
        }
    }

    /// On a Mac without settings no way leads to a change, whatever a view shows.
    func testAMacWithoutSettingsIsOnlyLookedAt() throws {
        for state in try StateFixture.all(in: Samples.folder) where state.raw["noSettings"] != nil {
            let store = try state.store()
            XCTAssertTrue(store.onlyLooks, state.name)
            store.openApplyConfirmSheet()
            store.openRollbackConfirmSheet()
            XCTAssertFalse(store.applyFlow.isOpen || store.rollbackFlow.isOpen, state.name)
            for row in store.status?.groups.flatMap(\.rows) ?? [] {
                store.requestRun(for: row)
                XCTAssertNil(store.pendingJobRun)
                XCTAssertNotEqual(store.issueCard(row)?.buttons.contains(.runAgain), true)
            }
        }
        XCTAssertEqual(try StateFixture.all(in: Samples.folder).first { $0.name == "no-settings-silent" }?.store().reads.cover(for: .overview), .silent)
    }

    /// Only the scan of the home (`found`) reads the name. Before the first look around, and when that scan failed or was held back, the side says the model.
    func testTheSidebarOfEveryWindowSaysOneName() throws {
        for state in try StateFixture.all(in: Samples.folder) where !state.isMenu && !["first", "scan"].contains(state.raw["things"] as? String) && (state.raw["failed"] as? [String: String])?["found"] == nil {
            XCTAssertEqual(try state.store().things.home.macName, "Studio mini", state.name)
        }
    }
}
