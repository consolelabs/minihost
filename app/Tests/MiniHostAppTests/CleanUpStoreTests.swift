@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

/// What Clean Up asks the command line tool, and when.
@MainActor
final class CleanUpStoreTests: XCTestCase {
    private let cli = HeldCLI()
    private var home = "", stops: [CommandStop] = []

    override func setUp() async throws {
        home = NSTemporaryDirectory() + "mh-clean-\(UUID().uuidString)"
        try FileManager.default.createDirectory(atPath: home + "/.local/state/minihost", withIntermediateDirectories: true)
    }

    override func tearDown() async throws {
        cli.releaseAll()
        try FileManager.default.removeItem(atPath: home)
    }

    private func store(_ way: CleanUpWay = .remove) throws -> HostStore {
        let name = "mh-test-\(UUID().uuidString)"
        addTeardownBlock { UserDefaults.standard.removePersistentDomain(forName: name) }
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: "/x.toml", home: home, runner: cli), preferences: AppPreferences(try XCTUnwrap(UserDefaults(suiteName: name))))
        store.cleanRunner = { [cli] stop in MainActor.assumeIsolated { self.stops.append(stop) }; return cli }
        store.setCleanUpWay(way)
        return store
    }

    private func answer(_ changes: [String: Any] = [:]) throws -> String {
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: Samples.folder.appendingPathComponent("clean.json"))) as? [String: Any])
        all.merge(changes) { $1 }
        return String(decoding: try JSONSerialization.data(withJSONObject: all), as: UTF8.self)
    }

    private func record(_ run: String) throws { try "{\"schema_version\":1,\"runs\":[\(run)]}".write(toFile: home + "/.local/state/minihost/clean.json", atomically: true, encoding: .utf8) }

    private func until(_ what: String, _ done: () -> Bool) async {
        for _ in 0 ..< 2000 where !done() { try? await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(done(), "waited 20 seconds for: \(what)")
    }

    func testNothingIsRemovedWithoutAPress() async throws {
        let store = try store()
        store.confirmCleanUp()
        store.openCleanUp()
        store.openCleanUp()
        await until("the list") { self.cli.count("clean") == 1 }
        store.confirmCleanUp()
        cli.answer("clean", nth: 0, try answer())
        await until("the sheet") { store.cleanUp.phase == .list }
        XCTAssertEqual([cli.count("clean"), cli.count("--apply"), cli.count("--to-trash")], [1, 0, 0])

        store.cleanUp.toggle("Build files@Xcode")
        store.confirmCleanUp()
        store.confirmCleanUp()
        await until("the run") { self.cli.count("--apply") == 1 }
        XCTAssertEqual(cli.count("--plan-id", "K7Q2M4X9T1BC", "--only", "mine:~/site-check/copies", "JavaScript packages@npm", "--config", "/x.toml"), 1)
        XCTAssertEqual([cli.count("Build files@Xcode"), cli.count("--to-trash")], [0, 0])

        try record(answer(["free_after": 1]))
        await until("the record is read while it runs") { store.cleanUp.answer?.after == 1 }
        store.closeCleanUp()
        XCTAssertEqual(store.cleanUp.phase, .working, "it stays open to the end")
        store.stopCleanUp()
        XCTAssertEqual(stops.map(\.wasPulled), [false, true])
        try record(answer(["free_after": 2, "ended": true]))
        cli.answer("--apply", nth: 0, exit: 4, "")
        await until("the end") { store.cleanUp.phase == .done }
        XCTAssertEqual(store.cleanUp.answer?.after, 2)
        XCTAssertEqual(cli.count("--apply"), 1)
    }

    func testAListForTheTrashStaysOne() async throws {
        let store = try store(.trash)
        store.openCleanUp()
        await until("the list") { self.cli.count("clean", "--to-trash") == 1 }
        cli.answer("clean", nth: 0, try answer())
        await until("the sheet") { store.cleanUp.phase == .list }
        store.setCleanUpWay(.remove)
        store.confirmCleanUp()
        await until("the run") { self.cli.count("--apply", "--to-trash") == 1 }
        cli.answer("--apply", nth: 0, exit: 3, "")
        await until("the end") { store.cleanUp.phase != .working }
        XCTAssertEqual(store.cleanUp.phase, .failed("The command gave no reason."), "no run in the record, so nothing was changed")
    }

    func testCancelEndsTheCheck() async throws {
        let store = try store()
        store.openCleanUp()
        await until("the list") { self.cli.count("clean") == 1 }
        store.closeCleanUp()
        XCTAssertEqual(stops.map(\.wasPulled), [true])
        cli.answer("clean", nth: 0, try answer())
        await store.cleanTask?.value
        XCTAssertFalse(store.cleanUp.isOpen, "a late list opens nothing")
    }

    /// Cmd-Q and Quit in the menu bar.
    func testQuitWaitsForTheFolderOnItsWayOut() async throws {
        let store = try store()
        var quits = 0
        store.quitNow = { quits += 1 }
        XCTAssertTrue(store.mayQuit())
        store.openCleanUp()
        await until("the list") { self.cli.count("clean") == 1 }
        XCTAssertTrue(store.mayQuit(), "a check changes nothing, and it ends with the app")
        cli.answer("clean", nth: 0, try answer())
        await store.cleanTask?.value
        store.confirmCleanUp()
        await until("the run") { self.cli.count("--apply") == 1 }
        XCTAssertFalse(store.mayQuit())
        XCTAssertFalse(store.mayQuit(), "a second press does not kill it")
        XCTAssertEqual([stops.last?.wasPulled, store.cleanUp.isQuitting], [true, true])
        XCTAssertEqual(quits, 0)
        cli.answer("--apply", nth: 0, exit: 4, "")
        await until("the end") { quits == 1 }
        XCTAssertTrue(store.mayQuit())
    }

    /// macOS asks nobody to quit while a sheet is open, unless its window allows it. The window here is never shown.
    func testTheSheetLetsTheAppQuit() throws {
        let store = try XCTUnwrap(StateFixture.all(in: Samples.folder).first { $0.name == "clean-working" }).store()
        let window = NSWindow(contentViewController: NSHostingController(rootView: CleanUpSheetView(store: store)))
        window.layoutIfNeeded()
        XCTAssertFalse(window.preventsApplicationTerminationWhenModal)
        XCTAssertFalse(window.isVisible)
    }

    /// The rows of the boards: 55 points with two lines, 44 with one. A long reason makes its row higher, also when there is no room.
    func testARowIsAsHighAsItsWords() throws {
        let logos = SignCatalog.empty
        func height(_ row: CleanUpSheet.Row, room: CGFloat) -> CGFloat {
            NSHostingController(rootView: CleanUpRow(row: row, hasBox: true, logos: logos).frame(width: 480)).sizeThatFits(in: CGSize(width: 480, height: room)).height
        }
        func row(_ text: String, by: String = "9 copies") -> CleanUpSheet.Row { .init(id: "x", sign: .job, name: "Test copies of projects", by: by, text: text, value: "4 GB", isPicked: true, paths: ["/a", "/b", "/c"]) }
        let four = "2 are open now, 2 were used lately, 2 have work in git that is saved nowhere else, one has a .env file that nobody can make again, and 2 could not be checked"
        for room in [20, 1000] as [CGFloat] {
            XCTAssertEqual(height(row(""), room: room), 44, accuracy: 2)
            XCTAssertEqual(height(row("The next build takes longer"), room: room), 55, accuracy: 2)
            XCTAssertGreaterThan(height(row(four), room: room), 80, "three lines of reasons")
        }
        XCTAssertEqual(CleanUpRow(row: row("", by: "Xcode"), logos: logos).opens, "Show the 3 folders of Xcode")
        XCTAssertEqual(CleanUpRow(row: row("", by: "3 copies"), logos: logos, isOpen: true).opens, "Hide the 3 folders of Test copies of projects")
    }

    /// The whole list with long reasons: no part is pressed together.
    func testALongListKeepsItsHeight() throws {
        let store = try StateFixture.all(in: Samples.folder).first { $0.name == "clean-list" }?.store()
        let view = CleanUpSheetView(store: try XCTUnwrap(store))
        let host = NSHostingController(rootView: view), all = host.sizeThatFits(in: CGSize(width: 520, height: 10_000)).height
        XCTAssertEqual(all, 700, accuracy: 60, "the board has 705")
        XCTAssertLessThan(host.sizeThatFits(in: CGSize(width: 520, height: 10_000)).height, CleanUpSheetView.room + 320)
    }

    func testTheWayIsKept() throws {
        let name = "mh-test-\(UUID().uuidString)", defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        addTeardownBlock { UserDefaults.standard.removePersistentDomain(forName: name) }
        XCTAssertEqual(HostStore(preferences: AppPreferences(defaults)).cleanUpWay, .remove)
        HostStore(preferences: AppPreferences(defaults)).setCleanUpWay(.trash)
        XCTAssertEqual(HostStore(preferences: AppPreferences(defaults)).cleanUpWay, .trash)
        for unknown in ["later", 7] as [Any] {
            defaults.set(unknown, forKey: "cleanUpWay")
            XCTAssertEqual(HostStore(preferences: AppPreferences(defaults)).cleanUpWay, .trash)
        }
    }

    /// Each state is what the app can reach, so its picture shows no sheet that nobody can see.
    func testEveryDrawnStateOpens() throws {
        let states = try StateFixture.all(in: Samples.folder).filter { $0.name.hasPrefix("clean-") }
        XCTAssertEqual(states.count, 8)
        for state in states { XCTAssertEqual(try state.store().cleanUp.isOpen, state.name != "clean-nothing", state.name) }
    }
}
