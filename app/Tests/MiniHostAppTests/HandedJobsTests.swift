import Foundation
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

final class HandedJobsTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_797_901_320)

    private func job(_ name: String, exit: Int? = 1, running: Bool = false, stage: Bool = false, run: String = "2026-12-22T00:34:00Z") -> CLIJobRow {
        CLIJobRow(
            id: name, name: name, domain: "gui/501", isStage: stage, isRoot: false, running: running, lastExitCode: exit, lastExitText: exit.map(String.init) ?? "unloaded",
            logPath: nil, canKickstart: !stage, packaging: "direct", state: running ? "running" : (exit == nil ? "waiting" : (exit == 0 ? "ok" : "failed")),
            lastRuns: [CLIJobRunRecord(start: run, source: "test")]
        )
    }

    // MARK: - through the store

    @MainActor
    private func store(_ cli: HeldCLI, _ row: CLIJobRow) throws -> (HostStore, String) {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("mh-store-\(UUID().uuidString)").path
        try FileManager.default.createDirectory(atPath: "\(home)/steps", withIntermediateDirectories: true)
        setenv("ORCA_CLI_COMMAND", "/bin/ls", 1)
        addTeardownBlock {
            unsetenv("ORCA_CLI_COMMAND")
            cli.releaseAll()
            try? FileManager.default.removeItem(atPath: home)
        }
        return (HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: home, runner: cli), previewStatus: snapshot([row])), home)
    }

    private func snapshot(_ rows: [CLIJobRow], errors: [String] = [], passes: [String] = ["a"]) -> CLIStatusSnapshot {
        CLIStatusSnapshot(
            schemaVersion: 1, checkedAt: "2026-12-22T00:50:00Z", host: "mini", status: "green", coreCount: 14,
            metrics: CLISystemMetrics(load1: 1, load5: 1, load15: 1, swapUsedMB: 0, swapTotalMB: 1), checks: CLIChecksResult(passes: passes, failures: []), disks: [], tailnet: [],
            groups: [CLISystemGroup(id: "g", title: "g", rows: rows)], pendingScripts: [], errors: errors
        )
    }

    @MainActor
    private func until(_ what: String, _ done: () -> Bool) async {
        for _ in 0 ..< 2000 {
            if done() { return }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("waited 20 seconds for: \(what)")
    }

    @MainActor
    func testTheErrorOfAnOlderClickDoesNotShow() async throws {
        let cli = HeldCLI()
        let (store, home) = try store(cli, job("com.noa.a"))
        XCTAssertEqual(store.pendingDir, "\(home)/.local/state/minihost-app/minihost-root")
        store.cliVersion = CLIVersionReport(schemaVersion: 2, version: "x", pendingDir: "\(home)/steps")
        let script = "\(home)/steps/x-apply.sh"
        try "true".write(toFile: script, atomically: true, encoding: .utf8)
        store.openPasswordScript(script)
        await until("the first click") { cli.count("-e") == 1 }
        store.openPasswordScript(script)
        await until("the second click") { cli.count("-e") == 2 }
        cli.answer("-e", nth: 1, "")
        cli.answer("-e", nth: 0, exit: 1, "")
        try await Task.sleep(nanoseconds: 150_000_000)
        XCTAssertNil(store.terminalNotices[script])
        store.openPasswordScript(script)
        await until("the third click") { cli.count("-e") == 3 }
        cli.answer("-e", nth: 2, exit: 1, "")
        await until("its error") { store.terminalNotices[script] != nil }
    }

    @MainActor
    func testShowInJobsOpensOnTheFailedJobs() throws {
        let store = HostStore(previewStatus: snapshot([job("com.noa.a"), job("com.noa.b", exit: 0)]))
        XCTAssertEqual(JobsView(store: store).filter, .all)
        store.selectedJobID = "com.noa.b"
        store.showFailedJobs()
        XCTAssertEqual(store.selectedSection, .jobs)
        XCTAssertNil(store.selectedJobID)
        XCTAssertEqual(JobsView(store: store).filter, .failed)
    }

    // MARK: - healthy

    func testNoCheckReadIsNotHealthy() {
        let ok = job("com.noa.a", exit: 0)
        let unread = MenuPresentation.build(status: snapshot([ok], passes: []))
        XCTAssertFalse(unread.hasAlert)
        XCTAssertEqual(unread.notKnownText, "host checks not read")
        XCTAssertEqual(unread.statusHeadline, "The host checks were not read")
        XCTAssertNotEqual(unread.statusSymbol, "checkmark.circle")
        XCTAssertNil(MenuPresentation.build(status: snapshot([ok])).notKnownText)
        XCTAssertEqual(MenuPresentation.build(status: snapshot([ok, job("com.noa.b", exit: nil)], passes: [])).notKnownText, "1 job not known, host checks not read")
    }

    // MARK: - Terminal

    func testABlockedTerminalSaysWhatToAllow() {
        let blocked = TerminalNotice.of(CLIError("34:51: execution error: Mini Host is niet gemachtigd. (-1743)"))
        XCTAssertTrue(blocked.needsPermission, "the number counts, not the language")
        XCTAssertEqual(blocked.lead, "macOS blocked Mini Host from opening Terminal.")
        XCTAssertEqual(blocked.text, "The script did not run. Allow it in Privacy settings.")
        let gone = TerminalNotice.of(CLIError("script not found", exitCode: 2))
        XCTAssertEqual(gone, TerminalNotice(lead: "The script did not run.", text: "Script not found.", needsPermission: false))
        // A prompt can still be open, so the app must not say that nothing ran.
        XCTAssertFalse(TerminalNotice.of(CLIError("x", exitCode: 124, timedOut: true)).text.contains("did not run"))
    }

    // MARK: - many failed

    private func status(_ failedPerSystem: [Int]) -> CLIStatusSnapshot {
        CLIStatusSnapshot(
            schemaVersion: 1, checkedAt: "2026-12-22T00:50:00Z", host: "mini", status: "red", coreCount: 14,
            metrics: CLISystemMetrics(load1: 1, load5: 1, load15: 1, swapUsedMB: 0, swapTotalMB: 1), checks: CLIChecksResult(passes: [], failures: []), disks: [], tailnet: [],
            groups: failedPerSystem.enumerated().map { index, count in
                CLISystemGroup(id: "g\(index)", title: "Workload clusters / System \(index)", rows: [job("com.noa.ok\(index)", exit: 0)] + (0 ..< count).map { job("com.noa.s\(index).j\($0)") })
            }, pendingScripts: [], errors: []
        )
    }

    func testOverviewShowsAFewFailedJobsOrTwoAndACount() {
        let few = FailedJobList(status([2, 1]))
        XCTAssertEqual(few.shown.count, 3)
        XCTAssertNil(few.moreTitle)
        XCTAssertEqual(few.shown.last?.subtitle, "System 1, exit 1")
        let many = FailedJobList(status([2, 0, 30, 8]))
        XCTAssertEqual(many.shown.count, 2)
        XCTAssertEqual([many.moreTitle, many.moreDetail], ["38 more failed jobs", "In 2 systems"])
        XCTAssertEqual(FailedJobList(status([4])).moreDetail, "In 1 system")
        XCTAssertEqual(FailedJobList(nil).shown, [])
    }
}
