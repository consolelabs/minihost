@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

private struct Stuck: CommandRunning {
    let stop: CommandStop
    func run(_: String, args _: [String], home: String, timeout: TimeInterval) -> CommandOutput {
        SystemProcessRunner(grace: 1800, stop: stop).run("/bin/sh", args: ["-c", "trap '' TERM; i=0; while [ $i -lt 300 ]; do sleep 0.1; i=$((i+1)); done"], home: home, timeout: timeout)
    }
}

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

        store.cleanUp.saw()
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
        store.cleanUp.saw()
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
        store.cleanUp.saw()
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

    /// The rows of the boards: 50 points with two lines, 40 with one, and a line of one point between them. A long reason makes its row higher, also when there is no room.
    func testARowIsAsHighAsItsWords() throws {
        let logos = SignCatalog.empty
        func height(_ row: CleanUpSheet.Row, room: CGFloat) -> CGFloat {
            NSHostingController(rootView: CleanUpRow(row: row, hasBox: true, logos: logos).frame(width: 480)).sizeThatFits(in: CGSize(width: 480, height: room)).height
        }
        func row(_ text: String, by: String = "9 copies") -> CleanUpSheet.Row { .init(id: "x", sign: .job, name: "Test copies of projects", by: by, text: text, value: "4 GB", isPicked: true, paths: ["/a", "/b", "/c"]) }
        let four = "2 are open now, 2 were used lately, 2 have work in git that is saved nowhere else, one has a .env file that nobody can make again, and 2 could not be checked"
        for room in [20, 1000] as [CGFloat] {
            XCTAssertEqual(height(row(""), room: room), 40, accuracy: 1)
            XCTAssertEqual(height(row("The next build takes longer"), room: room), 50, accuracy: 1)
            XCTAssertGreaterThan(height(row(four), room: room), 76, "three lines of reasons")
        }
        XCTAssertEqual(CleanUpRow(row: row("", by: "Xcode"), logos: logos).opens, "Show the 3 folders of Xcode")
        XCTAssertEqual(CleanUpRow(row: row("", by: "3 copies"), logos: logos, isOpen: true).opens, "Hide the 3 folders of Test copies of projects")
    }

    /// The sheet in a window that nobody sees, as macOS holds it: it keeps its size until the content asks for another one.
    private func sheet(_ store: HostStore, room: CGFloat) -> (NSWindow, () -> (sheet: CGFloat, list: CGFloat, rows: CGFloat)) {
        let window = NSWindow(contentViewController: NSHostingController(rootView: CleanUpSheetView(store: store, room: room)))
        func scroll(_ view: NSView) -> NSScrollView? { view as? NSScrollView ?? view.subviews.lazy.compactMap(scroll).first }
        return (window, {
            for _ in 0 ..< 5 { RunLoop.main.run(until: Date() + 0.02); window.layoutIfNeeded() }
            let content = window.contentView!, list = scroll(content)
            return (content.frame.height, list?.frame.height ?? 0, list?.documentView?.frame.height ?? 0)
        })
    }

    /// `count` things that can go, and one that stays with so many reasons.
    private func many(_ count: Int, reasons: Int) throws -> [String: Any] {
        func thing(_ id: String) -> [String: Any] { ["id": id, "name": "Test copies of projects", "by": "job", "copies": true, "next": "The next run of Site check takes longer"] }
        func folder(_ id: String, _ index: Int, _ state: String) -> [String: Any] { ["thing": id, "path": "/Users/noa/\(id)/\(index)", "bytes": 2_000_000_000, "used": 1_797_325_200, "state": state] }
        let stays = (0 ..< 2 * reasons).map { folder("stays", $0, ["open", "git", "env", "unsure"][$0 / 2]) }
        return ["things": (0 ..< count).map { thing("t\($0)") } + [thing("stays")], "folders": (0 ..< count).map { folder("t\($0)", 0, "ready") } + stays]
    }

    /// The smallest window of the app is 620 points high, and the sheet leaves 40 of them.
    func testTheSheetGrowsWithItsContent() throws {
        for room in [580, 1200] as [CGFloat] {
            for (count, reasons) in [(2, 1), (2, 4), (60, 1), (60, 4)] {
                let store = try store(), what = "\(count) rows, \(reasons) reasons, room \(room)", list = try many(count, reasons: reasons)
                func answered(_ state: String? = nil) throws -> CLIClean {
                    var list = list
                    if let state { list["folders"] = (list["folders"] as? [[String: Any]])?.map { $0["state"] as? String == "ready" ? $0.merging(["state": state]) { $1 } : $0 } }
                    return try JSONDecoder().decode(CLIClean.self, from: Data(answer(list.merging(["ended": state != nil]) { $1 }).utf8))
                }
                _ = store.cleanUp.open(.remove)
                let (window, size) = sheet(store, room: room), reading = size()
                XCTAssertLessThan(reading.sheet, 200, what)
                store.cleanUp.listed(.success(try answered()))
                var before = reading.sheet
                for phase in ["list", "working", "result"] {
                    if phase == "working" { XCTAssertNotNil(store.cleanUp.confirm(), "\(what): its rows were seen") }
                    if phase == "result" { store.cleanUp.ended(try answered("removed"), error: nil) }
                    let now = size(), rest = now.sheet - now.list
                    XCTAssertGreaterThanOrEqual(now.list, min(now.rows, 100), "\(what), \(phase): rows can be seen")
                    XCTAssertEqual(now.sheet, min(rest + now.rows, room), accuracy: 1, "\(what), \(phase): as high as its content, up to the window")
                    XCTAssertGreaterThan(rest, 100, "\(what), \(phase): the title and the buttons have their room")
                    XCTAssertGreaterThan(now.rows, CGFloat(count) * 40, "\(what), \(phase): no row is pressed together")
                    if phase == "list" { XCTAssertGreaterThan(now.sheet, before + 100, what) }
                    before = now.sheet
                }
                XCTAssertFalse(window.isVisible)
            }
        }
    }

    /// Without a row on the screen the button does nothing, whatever the reason.
    func testNothingGoesBeforeARowIsSeen() async throws {
        let store = try store()
        _ = store.cleanUp.open(.remove)
        let (_, size) = sheet(store, room: 130)
        store.cleanUp.listed(.success(try JSONDecoder().decode(CLIClean.self, from: Data(answer().utf8))))
        XCTAssertLessThan(size().list, 20, "this window has no room for a row")
        XCTAssertFalse(store.cleanUp.isSeen)
        store.confirmCleanUp()
        XCTAssertEqual(store.cleanUp.phase, .list)
        XCTAssertEqual(cli.count("--apply"), 0)
    }

    /// The sheet of the board is 520 points wide and 649 high with drawn buttons. The ones of macOS are 16 points lower together.
    func testTheListIsAsHighAsItsBoard() throws {
        let store = try XCTUnwrap(StateFixture.all(in: Samples.folder).first { $0.name == "clean-list" }).store()
        XCTAssertEqual(sheet(store, room: 1200).1().sheet, 633, accuracy: 12)
    }

    /// A helper that does not react to Stop, as one that was held with kill -STOP.
    func testQuitDoesNotWaitForAStuckHelper() async throws {
        let store = try store()
        var quits = 0
        (store.quitNow, store.quitLimit) = ({ quits += 1 }, 1)
        store.openCleanUp()
        await until("the list") { self.cli.count("clean") == 1 }
        cli.answer("clean", nth: 0, try answer())
        await store.cleanTask?.value
        store.cleanUp.saw()
        store.cleanRunner = { Stuck(stop: $0) }
        store.confirmCleanUp()
        try await Task.sleep(nanoseconds: 300_000_000)
        store.stopCleanUp()
        try await Task.sleep(nanoseconds: 1_500_000_000)
        XCTAssertEqual(store.cleanUp.phase, .working, "Stop alone gives the folder all its time")
        let start = Date()
        XCTAssertFalse(store.mayQuit())
        try await Task.sleep(nanoseconds: 600_000_000)
        XCTAssertFalse(store.mayQuit())
        XCTAssertEqual(quits, 0)
        await until("the end") { quits == 1 }
        XCTAssertLessThan(Date().timeIntervalSince(start), 10, "it needs 30 seconds by itself")
        XCTAssertNotEqual(store.cleanUp.phase, .working)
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
