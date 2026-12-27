import Foundation
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

final class JobListTests: XCTestCase {
    private func job(_ name: String, _ state: String) -> CLIJobRow {
        CLIJobRow(id: name, name: name, domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: state == "failed" ? 1 : 0, lastExitText: "0", logPath: nil, canKickstart: true, packaging: "direct", state: state)
    }

    func testClosedGroupsStandInTwoCards() {
        func group(_ id: String, _ state: String, unreadable: Int = 0) -> JobGroupRow {
            let rows = [job("\(id).a", state)]
            return JobGroupRow(id: id, title: id, rows: rows, allRows: rows, health: JobHealth(rows, unreadable: unreadable))
        }
        let groups = [group("bad", "failed"), group("worse", "failed"), group("fine", "ok"), group("good", "ok")]
        let list = JobList(groups) { $0.id == "bad" || $0.id == "good" }
        XCTAssertEqual([list.open, list.attention, list.healthy].map { $0.map(\.id) }, [["bad", "good"], ["worse"], ["fine"]])
        XCTAssertEqual(list.attentionTitle, "Failed or waiting")
        let unclear = JobList(groups + [group("part", "ok", unreadable: 1)]) { _ in false }
        XCTAssertEqual(unclear.attention.map(\.id), ["bad", "worse", "part"], "a group with an unreadable job is not under All healthy")
        XCTAssertEqual(unclear.attentionTitle, "Needs a look")
    }

    func testWithNothingWrongEveryGroupIsClosed() {
        func group(_ id: String, _ state: String, _ count: Int = 1) -> JobGroupRow {
            let rows = (0 ..< count).map { job("\(id).\($0)", state) }
            return JobGroupRow(id: id, title: id, rows: rows, allRows: rows, health: JobHealth(rows))
        }
        func open(_ groups: [JobGroupRow], filtered: Bool = false, entry: String? = nil) -> [String] { groups.filter { JobList.opens($0, in: groups, isFiltered: filtered, entryJob: entry) }.map(\.id) }
        let fine = [group("a", "ok"), group("b", "ok")]
        XCTAssertEqual(open(fine), [])
        XCTAssertEqual(open(fine, filtered: true), ["a", "b"])
        XCTAssertEqual(open(fine, entry: "b.0"), ["b"])
        XCTAssertEqual(open([group("bad", "failed"), group("worse", "failed"), group("a", "ok")]), ["bad", "worse"])
        XCTAssertEqual(open([group("bad", "failed", 10), group("worse", "failed"), group("a", "ok", 5)]), ["bad"], "a long list opens one")
    }

    // MARK: - no run since the Mac started

    private func fresh(_ mode: String?, next: String? = nil, missed: String? = nil, last: CLIJobResult? = nil) -> CLIJobRow {
        var row = CLIJobRow(
            id: "j", name: "com.noa.j", domain: "gui/501", isStage: mode == nil, isRoot: false, running: false, lastExitCode: nil, lastExitText: "never exited",
            logPath: nil, canKickstart: true, packaging: "direct", state: "scheduled", nextRun: next, startMode: mode
        )
        (row.missedRun, row.lastResult) = (missed, last)
        return row
    }

    func testOnlyAJobThatShouldHaveRunNeedsALook() {
        let kinds: [(String, CLIJobRow, JobState)] = [
            ("on demand", fresh("on_demand"), .idle), ("its time is still to come", fresh("scheduled", next: "2026-12-26T20:30:00Z"), .idle),
            ("every few minutes, not due yet", fresh("scheduled"), .idle), ("a step with its next time", fresh(nil, next: "2026-12-23T00:30:00Z"), .idle),
            ("was due and did not run", fresh("scheduled", next: "2026-12-23T03:30:00Z", missed: "2026-12-22T03:30:00Z"), .neverRun),
            ("always on and not started", fresh("always_on"), .neverRun), ("a step that nobody plans", fresh(nil), .neverRun),
        ]
        for (what, row, state) in kinds {
            XCTAssertEqual(row.lastRunState, state, what)
            XCTAssertEqual(JobHealth([row]).isHealthy, state == .idle, what)
            XCTAssertEqual(JobHealth([row]).notKnown, state == .idle ? 0 : 1, what)
            XCTAssertEqual(state.tone, state == .idle ? .muted : .warn, what)
        }
    }

    func testAnOldFailureThatNoRunAnsweredIsNotHealthy() {
        func last(_ status: String, _ before: Bool = true) -> CLIJobResult { CLIJobResult(seenAt: "2026-12-18T07:20:00Z", status: status, beforeRestart: before) }
        for (what, row) in [
            ("on demand", fresh("on_demand", last: last("failed"))), ("its time is still to come", fresh("scheduled", next: "2026-12-26T20:30:00Z", last: last("failed"))),
            ("loaded again", fresh("on_demand", last: last("failed", false))),
        ] {
            let health = JobHealth([row]), group = JobGroupRow(id: "g", title: "g", rows: [row], allRows: [row], health: health)
            XCTAssertEqual(row.lastRunState, .failedBefore, what)
            XCTAssertEqual(row.lastRunState.tone, .warn, what)
            XCTAssertEqual([health.failed, health.notKnown, health.ok], [0, 1, 0], "\(what): not a new failure, and not healthy")
            XCTAssertEqual(JobList([group]) { _ in false }.attention.map(\.id), ["g"], what)
        }
        XCTAssertEqual(fresh("on_demand", last: last("ok")).lastRunState, .idle)
        XCTAssertEqual(fresh("scheduled", missed: "2026-12-22T03:30:00Z", last: last("failed")).lastRunState, .neverRun, "a missed run says more")
    }

    func testAJobWithoutARunSaysWhyAndItsLastResult() throws {
        let now = try XCTUnwrap(JobRunFormatting.parseDate("2026-12-22T05:00:00Z")), seen = "2026-12-18T07:20:00Z", due = "2026-12-22T03:30:00Z"
        func last(_ status: String, _ before: Bool) -> CLIJobResult { CLIJobResult(seenAt: seen, status: status, beforeRestart: before) }
        let time = HumanNaming.dayAndTime(seen, now: now)
        XCTAssertEqual(fresh("on_demand").noRunText(now: now), "Not run since the restart.")
        XCTAssertEqual(fresh("on_demand", last: last("ok", true)).noRunText(now: now), "Not run since the restart. The last result before it was good, seen \(time).")
        XCTAssertEqual(fresh("on_demand", last: last("failed", true)).noRunText(now: now), "Not run since the restart. The last result before it was failed, seen \(time).")
        XCTAssertEqual(fresh("on_demand", last: last("ok", false)).noRunText(now: now), "Not run since it was loaded. The last result was good, seen \(time).")
        XCTAssertEqual(fresh("scheduled", missed: due).noRunText(now: now), "It was due \(HumanNaming.dayAndTime(due, now: now)) and did not run.")
        XCTAssertNil(job("a", "ok").noRunText(now: now))
    }

    func testTheNewFieldsOfTheCLIAreRead() throws {
        let text = #"{"id":"a","name":"a","domain":"d","is_stage":false,"is_root":false,"running":false,"last_exit_code":null,"last_exit_text":"never exited","can_kickstart":true,"packaging":"direct","state":"scheduled","start_mode":"scheduled","missed_run":"2026-12-22T03:30:00Z","last_result":{"seen_at":"2026-12-18T07:20:00Z","status":"failed","exit_code":1,"before_restart":true}}"#
        let row = try JSONDecoder().decode(CLIJobRow.self, from: Data(text.utf8))
        XCTAssertEqual(row.missedRun, "2026-12-22T03:30:00Z")
        XCTAssertEqual(row.lastResult, CLIJobResult(seenAt: "2026-12-18T07:20:00Z", status: "failed", beforeRestart: true))
    }

    func testADayHasAName() throws {
        let now = try XCTUnwrap(Calendar.current.date(from: DateComponents(year: 2026, month: 12, day: 22, hour: 9)))
        func text(_ days: Int) throws -> String {
            HumanNaming.dayAndTime(ISO8601DateFormatter().string(from: try XCTUnwrap(Calendar.current.date(byAdding: .day, value: days, to: now))), now: now)
        }
        XCTAssertEqual(try [0, -1, 1, -2, -6, -7, 2].map(text), ["Today 09:00", "Yesterday 09:00", "Tomorrow 09:00", "Sunday 09:00", "Wednesday 09:00", "15 Dec 09:00", "24 Dec 09:00"])
        XCTAssertEqual(HumanNaming.dayAndTime(nil, now: now), "--")
    }

    func testSearchKeepsOnlyRoutesThatMatch() {
        func route(_ address: String, _ service: String) -> TopologyRoute {
            TopologyRoute(address: address, service: service, kind: "k", state: .up, impact: "", jobTitle: "", jobLabel: "", restarts: nil, tunnelAddresses: [])
        }
        let groups = [
            TopologyRouteGroup(title: "a", routes: [route("buzz.x", "one"), route("chat.x", "two")], opensByDefault: false, limit: 5),
            TopologyRouteGroup(title: "b", routes: [route("192.0.2.1", "three")], opensByDefault: true, limit: 5),
        ]
        XCTAssertEqual(TopologyRoutes.matching(" BUZZ ", in: groups).map { $0.routes.map(\.address) }, [["buzz.x"]])
        XCTAssertEqual(TopologyRoutes.matching("three", in: groups).map(\.title), ["b"])
        XCTAssertEqual(TopologyRoutes.matching(" ", in: groups), groups)
        XCTAssertEqual(TopologyRoutes.matching("nothing", in: groups), [])
    }

    func testDownAddressesStandFirstAndAreNeverCut() {
        func route(_ address: String, _ state: RouteState) -> TopologyRoute {
            TopologyRoute(address: address, service: "s", kind: "k", state: state, impact: "", jobTitle: "", jobLabel: "", restarts: nil, tunnelAddresses: [])
        }
        let group = TopologyRouteGroup(title: "a", routes: [route("1", .up), route("2", .unknown), route("3", .down), route("4", .up), route("5", .down)], opensByDefault: false, limit: 1)
        XCTAssertEqual(group.routes.map(\.address), ["3", "5", "1", "2", "4"])
        XCTAssertEqual(group.downCount, 2, "the closed row shows it")
        XCTAssertEqual(group.limit, 2)
    }

    @MainActor
    func testAnotherPageStartsWithNoSearch() {
        let store = HostStore()
        store.selectedSection = .jobs
        store.search = "books"
        store.selectedSection = .jobs
        XCTAssertEqual(store.search, "books")
        store.selectedSection = .home
        XCTAssertEqual(store.search, "")
    }
}
