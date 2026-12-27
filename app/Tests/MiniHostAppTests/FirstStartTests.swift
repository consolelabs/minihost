import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

/// Answers at once: the names of the readers are known, and every read fails.
private final class QuickCLI: CommandRunning, @unchecked Sendable {
    private let lock = NSLock(), readers: String
    private var calls: [[String]] = []
    init(readers: String) { self.readers = readers }

    func run(_: String, args: [String], home _: String, timeout _: TimeInterval) -> CommandOutput {
        lock.withLock { calls.append(args) }
        return args.contains("1ns") ? CommandOutput(exitCode: 4, stdout: readers, stderr: "") : CommandOutput(exitCode: 9, stdout: "", stderr: "no")
    }

    func count(_ word: String? = nil) -> Int { lock.withLock { calls.filter { (args: [String]) in word.map(args.contains) ?? true }.count } }
}

/// The first start of this version for a person who has the app already: a home folder as the version before left it.
@MainActor
final class FirstStartTests: XCTestCase {
    private let home = NSTemporaryDirectory() + "old-home-\(UUID().uuidString)", suite = "first-start-\(UUID().uuidString)"
    private var cli = QuickCLI(readers: "")
    private var state: String { home + "/.local/state/minihost-app" }
    private var settings: String { home + "/.config/minihost/config.toml" }
    private let pointer = "manifest_path = \"/noa/minihost.toml\"\n"

    override func setUp() async throws {
        // One failure is with the agent. A dismissed one has no entry any more.
        let notes = #"{"schema_version":1,"entries":[{"job":"mini/user:com.noa.backup","state":"with_agent","state_at":"2026-12-23T06:00:00Z","try":1,"older_packets":[],"first_taken":false,"taken":true,"unsure":false,"mark":{"run_start":"2026-12-23T05:00:00Z"}}]}"#
        for (path, text) in [(state + "/issues.json", notes), (settings, pointer)] {
            try FileManager.default.createDirectory(atPath: (path as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
            try text.write(toFile: path, atomically: true, encoding: .utf8)
        }
        cli = QuickCLI(readers: try String(contentsOf: Samples.folder.appendingPathComponent("things/readers.json"), encoding: .utf8))
        let old = AppPreferences(try XCTUnwrap(UserDefaults(suiteName: suite)))
        (old.showsProblemCount, old.hasNodes, old.readEvery) = (false, true, .quarterHour)
    }

    override func tearDown() async throws {
        UserDefaults(suiteName: suite)?.removePersistentDomain(forName: suite)
        try? FileManager.default.removeItem(atPath: home)
    }

    private func start() throws -> HostStore {
        let cli = cli, client = MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: home, runner: cli)
        let store = HostStore(client: client, preferences: AppPreferences(try XCTUnwrap(UserDefaults(suiteName: suite))), things: ThingsStore(client: client, runner: { (_: CommandStop) in cli }, workspace: NotificationCenter()))
        store.readLogin = { .on }
        store.startAtLaunch()
        return store
    }

    private func wait(_ what: String, _ isTrue: () -> Bool) async throws {
        for _ in 0 ..< 2000 where !isTrue() { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(isTrue(), what)
    }

    func testWhatThePersonSetAndDismissedStays() async throws {
        let store = try start()
        XCTAssertEqual([store.showsProblemCount, store.readEvery == .quarterHour, store.things.readEvery == 900], [false, true, true])
        XCTAssertEqual(try String(contentsOfFile: settings, encoding: .utf8), pointer)
        XCTAssertEqual(store.issues.entries.values.map(\.state), [.withAgent])
        let saved = IssueFile(dir: state).load(holding: nil)
        guard case .entries(let entries) = saved else { return XCTFail("the notes are lost") }
        XCTAssertEqual(entries.map(\.mark.runStart), ["2026-12-23T05:00:00Z"], "the sent one stays, and a dismissed one does not come back")
        XCTAssertNil(store.issuesNote)
        NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: nil)
        try await wait("the login item is only read") { store.loginState == .on }
        // No version ever saved the page or the picked machine.
        XCTAssertEqual(store.selectedSection, .overview)
        XCTAssertEqual(AppSection.named("topology"), .home)
        XCTAssertNil(store.pickedNode)
    }

    func testTheOldReadsGoOnAndTheHomeWaitsForLookAround() async throws {
        let store = try start()
        XCTAssertTrue(store.isBeforeFirstLook, "the first window")
        try await wait("the jobs, the map and the names of the readers") { cli.count("status") > 0 && cli.count("topology") > 0 && cli.count("1ns") == 1 }
        try await wait("the names are known") { !store.things.home.readers.isEmpty }
        try await Task.sleep(nanoseconds: 1_200_000_000)
        XCTAssertEqual(cli.count("--only"), 0, "no reader of the home")
        XCTAssertFalse(FileManager.default.fileExists(atPath: state + "/things.json"))
        store.lookAroundFirst()
        XCTAssertFalse(store.isBeforeFirstLook)
        XCTAssertEqual(store.selectedSection, .home)
        try await wait("the first reader") { cli.count("--only") > 0 }
        try await wait("it is saved") { FileManager.default.fileExists(atPath: state + "/told.json") }
        XCTAssertFalse(try start().isBeforeFirstLook, "the first window comes once")
    }

    func testDamagedNotesAreStillThoseOfAnOldPerson() async throws {
        let notes = state + "/issues.json"
        try "{".write(toFile: notes, atomically: true, encoding: .utf8)
        for turn in ["first", "second"] {
            let before = cli.count("status"), store = try start()
            XCTAssertTrue(store.wasUsedBefore, turn)
            try await wait("the jobs, \(turn) start") { cli.count("status") > before }
            XCTAssertFalse(FileManager.default.fileExists(atPath: notes), "the damaged file is aside")
        }
    }

    func testRefreshReadsTheHomeOnlyAfterLookAround() async throws {
        let store = try start()
        try await wait("the first reads end") { cli.count("status") > 0 && !store.isReadingHome }
        let first = cli.count("status")
        store.readHomeAgain()
        XCTAssertTrue(store.isReadingHome, "the button waits")
        try await wait("the jobs again") { cli.count("status") > first && !store.isReadingHome }
        XCTAssertEqual(cli.count("--only"), 0)
        store.things.tell { $0.hasLookedAround = true }
        store.readHomeAgain()
        XCTAssertFalse(store.things.home.wanted.isEmpty)
        try await wait("a reader of the home") { cli.count("--only") > 0 }
    }

    func testAllJobsBeforeLookAroundOpensJobsAfterIt() throws {
        let store = try start()
        store.selectedSection = .jobs
        store.lookAroundFirst()
        XCTAssertEqual(store.selectedSection, .jobs)
    }

    func testANewPersonIsAskedBeforeAnythingIsRead() async throws {
        try FileManager.default.removeItem(atPath: state)
        let store = try start()
        XCTAssertTrue(store.isBeforeFirstLook && !store.wasUsedBefore)
        try await wait("the names of the readers") { cli.count("1ns") == 1 }
        try await Task.sleep(nanoseconds: 1_200_000_000)
        XCTAssertEqual(cli.count(), 1, "no jobs, no map, no reader")
    }
}
