import Foundation
@testable import MiniHostCore
import XCTest

final class JobStateTests: XCTestCase {
    private func job(_ name: String, state: String?, exit: Int? = nil, text: String? = nil, running: Bool = false, stage: Bool = false) -> CLIJobRow {
        CLIJobRow(
            id: name, name: name, domain: stage ? "stage" : "gui/501", isStage: stage, isRoot: false, running: running, lastExitCode: exit,
            lastExitText: text ?? exit.map(String.init) ?? "unknown", logPath: nil, canKickstart: !stage, packaging: "direct", state: state
        )
    }

    private func status(_ groups: [[CLIJobRow]]) -> CLIStatusSnapshot {
        CLIStatusSnapshot(
            schemaVersion: 1, checkedAt: "2026-12-22T00:50:00Z", host: "mini", status: "green", coreCount: 14,
            metrics: CLISystemMetrics(load1: 1, load5: 1, load15: 1, swapUsedMB: 0, swapTotalMB: 1), checks: CLIChecksResult(passes: ["a"], failures: []),
            disks: [], tailnet: [], groups: groups.enumerated().map { CLISystemGroup(id: "g\($0)", title: "g\($0)", rows: $1) }, pendingScripts: [], errors: []
        )
    }

    // covers: R1 R2 R3 R4 R5 R6 R7 R8
    func testOneWordPerRunState() {
        let unloaded = job("a", state: "waiting", text: "unloaded"), loaded = job("a", state: "scheduled", text: "never exited")
        let runs = job("a", state: "running", running: true), runsAgain = job("a", state: "running", exit: 1, running: true)
        let ok = job("a", state: "ok", exit: 0), failed = job("a", state: "failed", exit: 1)
        let moves: [(String, CLIJobRow, CLIJobRow, String)] = [
            ("R1", unloaded, loaded, "Not loaded > Never run"), ("R2", loaded, runs, "Never run > Running"),
            ("R3", runs, ok, "Running > Healthy"), ("R4", runs, failed, "Running > Failed"),
            ("R5", ok, runs, "Healthy > Running"), ("R6", failed, runsAgain, "Failed > Running"),
            ("R7", ok, unloaded, "Healthy > Not loaded"), ("R8", failed, unloaded, "Failed > Not loaded"),
        ]
        for (id, from, to, words) in moves {
            XCTAssertEqual("\(from.lastRunState.label) > \(to.lastRunState.label)", words, id)
        }
    }

    func testOnlyARealFailureIsAProblem() {
        XCTAssertTrue(job("a", state: "failed", exit: 1).isProblem)
        for row in [job("a", state: "waiting", text: "unloaded"), job("a", state: "waiting"), job("a", state: "scheduled", text: "never")] {
            XCTAssertFalse(row.isProblem)
            XCTAssertTrue(row.lastRunState.hasNoResult)
            XCTAssertFalse(row.lastRunState.isOK)
        }
        XCTAssertEqual(job("a", state: "waiting").lastRunState, .unknown)
        XCTAssertEqual(job("a", state: "a word from a newer CLI").lastRunState, .unknown)
    }

    func testAnOldCLIWithoutTheStateFieldGetsTheSameWords() {
        XCTAssertEqual(job("a", state: nil, exit: 2).lastRunState, .failed)
        XCTAssertEqual(job("a", state: nil, exit: 0).lastRunState, .healthy)
        XCTAssertEqual(job("a", state: nil, running: true).lastRunState, .running)
        XCTAssertEqual(job("a", state: nil, text: "never exited").lastRunState, .neverRun)
        XCTAssertEqual(job("a", state: nil, text: "unloaded").lastRunState, .notLoaded)
        XCTAssertEqual(job("a", state: nil).lastRunState, .unknown)
    }

    func testGroupsCountNoResultApartFromFailedAndHealthy() {
        let unclear = [job("x", state: "ok", exit: 0), job("y", state: "waiting", text: "unloaded"), job("z", state: "scheduled", text: "never")]
        let st = status([[job("a", state: "ok", exit: 0)], unclear, [job("f", state: "failed", exit: 1)]])
        let built = JobTable.groups(st.groups, pending: [])
        XCTAssertEqual(built.map(\.pillText), ["1 failed", "2 no result", "Healthy"])
        let menu = MenuPresentation.build(status: st)
        XCTAssertEqual([menu.failingJobCount, menu.health.notKnown, menu.healthySystemCount], [1, 2, 1])
        let quiet = MenuPresentation.build(status: status([[job("a", state: "ok", exit: 0)], unclear]))
        XCTAssertFalse(quiet.hasAlert)
        let long = JobGroupRow(id: "l", title: "l", rows: (0 ..< 20).map { job("h\($0)", state: "ok", exit: 0) } + unclear, allRows: [], health: JobHealth(unclear))
        XCTAssertEqual(long.moreText(pending: []), "Show 2 more with no result, 17 healthy")
    }

    func testAJobThatIsNotLoadedHasNoRunButton() {
        let off = job("com.noa.office", state: "waiting", text: "unloaded")
        let step = job("com.noa.office/pull", state: "failed", exit: 1, stage: true)
        XCTAssertNil(JobRunAction.of(off, in: [off]))
        XCTAssertNil(JobRunAction.of(step, in: [off, step]))
        let fresh = job("com.noa.office", state: "scheduled", text: "never exited")
        XCTAssertEqual(JobRunAction.of(fresh, in: [fresh]), .confirmJob(label: "com.noa.office"))
    }

    func testAnEmptyJobsTableSaysWhy() {
        let st = status([[job("a", state: "ok", exit: 0), job("b", state: "ok", exit: 0)]])
        XCTAssertEqual(JobsTableNote.of(nil, shown: 0, query: "", filter: nil), .notRead)
        XCTAssertEqual(JobsTableNote.of(status([]), shown: 0, query: "x", filter: nil), .noJobs)
        XCTAssertEqual(JobsTableNote.of(status([[]]), shown: 0, query: "", filter: nil), .noJobs)
        XCTAssertNil(JobsTableNote.of(st, shown: 2, query: "", filter: nil))
        XCTAssertEqual(JobsTableNote.of(st, shown: 0, query: " payrol report ", filter: "Failed"),
                       .noMatch(title: "No job matches payrol report", text: "All 2 jobs are still here.", button: "Clear search"))
        XCTAssertEqual(JobsTableNote.of(st, shown: 0, query: "", filter: "Failed"),
                       .noMatch(title: "No failed jobs", text: "All 2 jobs are still here.", button: "Show all jobs"))
        XCTAssertEqual([nil, status([]), status([[job("a", state: "ok", exit: 0)]]), st].map { HumanNaming.jobsSubtitle($0) },
                       ["Reading jobs...", "0 jobs", "1 job across 1 system", "2 jobs across 1 system"])
    }

    func testThePaneIsOpenOnlyForAPickedRow() {
        XCTAssertEqual(DetailPane.pick("a", picked: nil), "a")
        XCTAssertEqual(DetailPane.pick("b", picked: "a"), "b")
        XCTAssertNil(DetailPane.pick("a", picked: "a"))
        XCTAssertEqual(DetailPane.keep("a", in: ["a", "b"]), "a")
        XCTAssertNil(DetailPane.keep("a", in: ["b"]))
        XCTAssertNil(DetailPane.keep(nil, in: ["b"]))
    }

    private struct OneAnswer: CommandRunning {
        let text: String
        func run(_: String, args _: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { CommandOutput(exitCode: 0, stdout: text, stderr: "") }
    }

    func testAnAnswerOfAnotherVersionIsRefusedWithOneNextStep() throws {
        func devices(_ version: Int) -> Result<CLIResponse<CLIDeviceListReport>, CLIError> {
            let text = #"{"schema_version":\#(version),"checked_at":"2026-12-22T00:50:00Z","devices":[],"isolation_rules":[],"errors":[]}"#
            return MinihostCLIClient(binaryPath: "/x", configPath: nil, home: "/tmp", runner: OneAnswer(text: text)).fetchDevices()
        }
        XCTAssertNoThrow(try devices(2).get())
        guard case .failure(let newer) = devices(3), case .failure(let older) = devices(1) else { return XCTFail("a wrong version was read") }
        XCTAssertEqual(newer.message, "Mini Host is older than its CLI. Install the app again.")
        XCTAssertEqual(older.message, "The CLI is older than Mini Host. Install the app again.")
        XCTAssertEqual([newer.kind, older.kind], [.wrongVersion, .wrongVersion])

        // The version counts even when the rest of the answer has another shape.
        let plan = MinihostCLIClient(binaryPath: "/x", configPath: nil, home: "/tmp", runner: OneAnswer(text: #"{"schema_version":2}"#)).fetchPlan()
        guard case .failure(let err) = plan else { return XCTFail("a plan with no fields was read") }
        XCTAssertEqual(err.kind, .wrongVersion)
    }
}
