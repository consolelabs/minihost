@testable import MiniHostApp
@testable import MiniHostCore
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

    private func record(_ run: String) throws { try "{\"runs\":[\(run)]}".write(toFile: home + "/.local/state/minihost/clean.json", atomically: true, encoding: .utf8) }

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
        try? await Task.sleep(nanoseconds: 150_000_000)
        XCTAssertFalse(store.cleanUp.isOpen, "a late list opens nothing")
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
