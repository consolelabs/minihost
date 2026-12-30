import Foundation
@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

@MainActor
final class NodeTests: XCTestCase {
    private let cli = HeldCLI()
    private let now = JobRunFormatting.parseDate("2026-12-21T13:58:05Z")!
    private let sync = "com.noa.host.upkeep"

    override func tearDown() async throws { cli.releaseAll() }

    private func object(_ file: String) throws -> [String: Any] {
        let url = Samples.folder.appendingPathComponent(file)
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    private func text(_ object: [String: Any]) throws -> String { String(decoding: try JSONSerialization.data(withJSONObject: object), as: UTF8.self) }

    /// The fleet answer with one node changed. `failed`: the state of its Upkeep job.
    private func fleet(_ id: String = "air", _ changes: [String: Any] = [:], failed: Bool = false, without: String? = nil) throws -> [String: Any] {
        var report = try object("fleet.json")
        let nodes = try XCTUnwrap(report["nodes"] as? [[String: Any]])
        report["nodes"] = nodes.filter { $0["id"] as? String != without }.map { $0["id"] as? String == id ? $0.merging(changes) { _, new in new } : $0 }
        report["groups"] = try XCTUnwrap(report["groups"] as? [[String: Any]]).map { group in
            var group = group
            group["rows"] = (group["rows"] as? [[String: Any]] ?? []).filter { $0["node"] as? String != without }.map { row in
                var row = row
                if failed, row["node"] as? String == id, var job = row["job"] as? [String: Any], job["name"] as? String == sync || id == "build-mini" {
                    job.merge(["state": "failed", "running": false, "last_exit_code": 1, "last_exit_text": "1", "log_path": "/tmp/other-mac.log", "can_kickstart": true]) { _, new in new }
                    row["job"] = job
                }
                return row
            }
            return group
        }
        return report
    }

    private func decode<T: Decodable>(_ object: [String: Any]) throws -> T { try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object)) }
    private func status() throws -> CLIStatusSnapshot { try decode(object("status.json")) }
    private func jobs(_ fleet: [String: Any]?, picked: String? = nil, now: Date? = nil) throws -> NodeJobs { try NodeJobs(status(), fleet.map { try decode($0) as CLIFleetReport }, picked: picked, now: now ?? self.now) }

    private func store() -> HostStore { HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), preferences: preferences()) }

    /// A test never writes the preferences of another one.
    private func preferences(hasNodes: Bool? = nil) -> AppPreferences {
        let suite = "mh-nodes-\(UUID().uuidString)", defaults = UserDefaults(suiteName: suite)!
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        let preferences = AppPreferences(defaults)
        if let hasNodes { preferences.hasNodes = hasNodes }
        return preferences
    }

    private func shown(_ fleet: [String: Any]?) throws -> HostStore {
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), previewStatus: try status())
        store.fleet = try fleet.map { try decode($0) }
        store.selectedSection = .jobs
        return store
    }

    private func until(_ what: String, _ done: () -> Bool) async {
        for _ in 0 ..< 2000 {
            if done() { return }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("waited 20 seconds for: \(what)")
    }

    // MARK: - the key of a row

    func testOneLabelOnTwoNodesIsTwoRows() throws {
        let list = try jobs(fleet(failed: true)), rows = list.rows.filter { $0.name == sync }
        XCTAssertEqual(rows.map(\.id), ["user:\(sync)", "air/user:\(sync)"])
        XCTAssertEqual(Set(list.rows.map(\.id)).count, list.rows.count)
        XCTAssertEqual(rows.map(\.isProblem), [false, true])
        XCTAssertEqual(list.groups.filter { $0.id == "upkeep" }.count, 1, "both stand in one system")
        XCTAssertTrue(list.hasColumn)
        XCTAssertFalse(try jobs(fleet(), picked: "air").hasColumn)

        let store = try shown(fleet(failed: true))
        store.selectedJobID = rows[1].id
        XCTAssertEqual(store.nodeJobs.rows.filter { $0.id == store.selectedJobID }.map(\.node.id), ["air"])
        // What is known about the job of the Mini says nothing about the one of the Air.
        let entry = IssueEntry(job: rows[0].id, state: .withAgent, stateAt: now, sentAt: now, tries: 1, taken: true, mark: RunMark())
        store.loadIssues(drawing: [entry])
        XCTAssertEqual(store.nodeJobs.rows.filter { $0.name == sync }.map(\.issue), [.withAgent, .none])
        XCTAssertNil(store.issues.entries[rows[1].id])
    }

    func testNamesNeverReachIntoAnotherNode() throws {
        let mini = CLIJobRow(id: "user:a.b", name: "a.b", domain: "user", isStage: false, isRoot: false, running: false, lastExitCode: 0, lastExitText: "0", logPath: "/mini.log", canKickstart: true, packaging: "x")
        let stage = CLIJobRow(id: "stage:a.b/c", name: "a.b/c", domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: nil, canKickstart: false, packaging: "x")
        let air = JobNode(id: "air", name: "Air", access: .jobs), all = [mini.on(air), stage.on(air), mini, stage]
        XCTAssertNil(JobTable.logPath(for: stage.on(air), in: all), "that would be the log of the Mini")
        XCTAssertEqual(JobTable.logPath(for: stage, in: all), "/mini.log")
        XCTAssertEqual(JobTable.parentFacts(for: stage, in: all)?.steps, "0 of 1 ok")
        var target: String?
        JobRunAction.of(stage, in: all)?.perform(in: all) { target = $0.targetJob.id }
        XCTAssertEqual(target, "user:a.b", "the run is on the Mini, also when the Air stands first")
        let script = CLIPendingScript(name: "b-apply.sh", path: "/x", reason: "")
        XCTAssertTrue(JobTable.isWaiting(mini, pending: [script]))
        XCTAssertFalse(JobTable.isWaiting(mini.on(air), pending: [script]), "the script is on the Mini")
    }

    // MARK: - rights

    func testTheTableOfRightsIsTheOneOfTheCLI() throws {
        let file = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../../internal/fleet/testdata/rights.json").standardizedFileURL
        let table = try JSONDecoder().decode([String: [String: Bool]].self, from: Data(contentsOf: file))
        XCTAssertEqual(Set(table.keys), Set(NodeAccess.allCases.map(\.rawValue)))
        for access in NodeAccess.allCases {
            XCTAssertEqual(Set(table[access.rawValue]?.keys.map { $0 } ?? []), Set(NodeAction.allCases.map(\.rawValue)))
            for action in NodeAction.allCases { XCTAssertEqual(NodeRights.allows(access, action), table[access.rawValue]?[action.rawValue], "\(access) \(action)") }
        }
    }

    func testAViewOnlyNodeHasNoButtonThatWorks() throws {
        for id in ["air", "build-mini"] {
            let store = try shown(fleet(id, failed: true)), row = try XCTUnwrap(store.nodeJobs.rows.first { $0.node.id == id && $0.isProblem })
            XCTAssertTrue(row.canKickstart, "the job could run there")
            XCTAssertNil(row.logPath, "the path would open a file of the Mini")
            XCTAssertNotNil(row.node.viewOnlyText)

            // Run again
            XCTAssertNil(JobRunAction.of(row, in: store.nodeJobs.rows))
            store.requestRun(for: row)
            XCTAssertNil(store.pendingJobRun)
            guard case .failure(let error) = HostActions.kickstartUserJob(row, userAgentsDir: "/none", runner: cli) else { return XCTFail("the core ran it") }
            XCTAssertEqual(error.exitCode, 3)
            XCTAssertTrue(error.message.contains("cannot be run from Mini Host"), error.message)

            // Hand to agent, and Send behind it
            store.pressIssue(.request, row)
            XCTAssertNil(store.issues.card)
            store.sendIssue(row)
            var book = IssueBook()
            XCTAssertNil(book.send(row, packet: "p.json", now: now))
            XCTAssertEqual(store.issues.entries, [:])

            // Open Log
            XCTAssertNil(JobTable.logPath(for: row, in: store.nodeJobs.rows))
            XCTAssertEqual(store.logTail(for: row), LogTail())
            XCTAssertEqual(cli.count(), 0, "no command started")
        }
    }

    /// This copy may send, so only the rights stop it. The Air fails with the same label as the Mini.
    func testOnlyTheJobOfTheMiniIsSent() async throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("mh-nodes-\(UUID().uuidString)").path, dir = "\(home)/.local/state/minihost-app"
        try FileManager.default.createDirectory(atPath: home, withIntermediateDirectories: true)
        setenv("ORCA_CLI_COMMAND", "/fake/orca", 1)
        defer { unsetenv("ORCA_CLI_COMMAND"); try? FileManager.default.removeItem(atPath: home) }
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: home, runner: cli), previewStatus: try status())
        store.cliVersion = CLIVersionReport(schemaVersion: 2, version: "x", watchAutomation: "watch-1")
        let mini = try XCTUnwrap(store.nodeJobs.rows.first(where: \.isProblem))
        var report = try fleet(), job = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(mini)) as? [String: Any])
        job["state"] = "failed"
        report["groups"] = [["id": "family", "title": "x", "rows": [["node": "air", "job": job]]]]
        store.fleet = try decode(report)
        store.fixedNow = now
        store.loadIssues()
        XCTAssertNil(store.sendBlock)
        let air = try XCTUnwrap(store.nodeJobs.rows.first { $0.node.id == "air" })
        XCTAssertEqual(air.name, mini.name)

        for row in [air, mini] {
            store.pressIssue(.request, row)
            store.sendIssue(row)
        }
        await until("the send") { self.cli.count("automations", "run") == 1 }
        cli.answer("automations", nth: 0, "")
        await until("with the agent") { store.issues.state(mini.id) == .withAgent }
        let saved = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: URL(fileURLWithPath: "\(dir)/issues.json"))) as? [String: Any])
        XCTAssertEqual((saved["entries"] as? [[String: Any]])?.map { $0["job"] as? String }, ["mini/\(mini.id)"])
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: "\(dir)/handoff").count, 1)
        XCTAssertEqual(store.nodeJobs.rows.filter { $0.name == mini.name }.map(\.lastRunState), [.withAgent, .failed])
    }

    /// Even when the notes had an entry of such a job, in any state.
    func testNoCardOfAViewOnlyNodeOffersASend() throws {
        for id in ["air", "build-mini"] {
            let row = try XCTUnwrap(jobs(fleet(id, failed: true)).rows.first { $0.node.id == id && $0.isProblem })
            for state in IssueState.allCases {
                let book = IssueBook(drawing: state == .none ? [] : [IssueEntry(job: row.id, state: state, stateAt: now, sentAt: now, tries: 1, taken: true, mark: RunMark())])
                let card = try XCTUnwrap(IssueCard.of(row, in: book, now: now))
                XCTAssertEqual(card.buttons, [.hand, .runAgain], "\(state)")
                for button in card.buttons { XCTAssertTrue(card.isOff(button, on: row.node, mayRun: JobRunAction.of(row, in: [row]) != nil, hasLog: true, maySend: true), "\(id) \(button)") }
            }
            for button in [IssueButton.hand, .send, .sendAgain, .tryAgain] { XCTAssertTrue(IssueCard(title: "", text: "").isOff(button, on: row.node, mayRun: true, hasLog: true, maySend: true)) }
        }
        XCTAssertFalse(IssueCard(title: "", text: "").isOff(.hand, on: .mini, mayRun: true, hasLog: true, maySend: true))
    }

    /// A second copy of the app may not change the notes, but it can leave a card that it opened.
    func testACopyThatMayNotSendCannotCloseACardOfTheMini() {
        let failed = IssueCard(title: "", text: "", buttons: [.tryAgain, .cancel]), open = IssueCard(title: "", text: "", buttons: [.send, .cancel])
        for maySend in [true, false] {
            for button in [IssueButton.cancel, .close, .dismiss] { XCTAssertEqual(failed.isOff(button, on: .mini, mayRun: true, hasLog: true, maySend: maySend), !maySend, "\(button)") }
            XCTAssertFalse(open.isOff(.cancel, on: .mini, mayRun: true, hasLog: true, maySend: maySend))
        }
    }

    // MARK: - what a node says

    func testRowsOfANodeThatDoesNotAnswerCountNowhere() throws {
        for (state, reason) in [("away", "hub_not_connected"), ("old", "hub_silent"), ("refused", "key_refused")] {
            let list = try jobs(fleet("air", ["state": state, "reason": reason], failed: true)), upkeep = try XCTUnwrap(list.groups.first { $0.id == "upkeep" })
            XCTAssertTrue(list.rows.contains { $0.node.id == "air" && $0.lastRunState == .failed }, "the last word stays")
            XCTAssertEqual(JobHealth(upkeep).open, 0, state)
            try assertNothingWarns(fleet("air", ["state": state, "reason": reason], failed: true), needs: state == "refused" ? 1 : 0)
            XCTAssertEqual(JobHealth(upkeep).pillText, "Healthy", state)
            XCTAssertEqual(JobTable.worstFirst(upkeep.rows, pending: []).last?.node.id, "air", "it does not push the rows of now down")
            XCTAssertEqual(list.rows.filter { $0.node.id == "air" && ($0.isProblem || $0.runsNow) }.count, 0, state)
        }
        XCTAssertEqual(JobHealth(try XCTUnwrap(jobs(fleet(failed: true)).groups.first { $0.id == "upkeep" })).open, 1, "with an answer it counts in its group")
    }

    /// `needs`: the lines on Needs You that the node adds.
    private func assertNothingWarns(_ fleet: [String: Any], needs: Int) throws {
        // All failures of the Mini are with the agent, so Overview has a lead of its own.
        func pages(_ fleet: [String: Any]?) throws -> HostStore {
            let store = try shown(fleet)
            let entries = store.nodeJobs.rows.filter { $0.node == .mini && $0.isProblem }.map { IssueEntry(job: $0.id, state: .withAgent, stateAt: now, sentAt: now, tries: 1, taken: true, mark: RunMark()) }
            store.loadIssues(drawing: entries)
            return store
        }
        let one = try pages(nil), more = try pages(fleet)
        XCTAssertEqual(more.menuPresentation.warnings, [])
        XCTAssertEqual([more.menuPresentation.hasAlert, more.nodeJobs.verdict == nil], [one.menuPresentation.hasAlert, true])
        let nodes = more.nodeJobs
        XCTAssertNotEqual(OverviewVerdict.of(more.miniMenu, nodes: nodes, needsYou: more.needsYou(nodes), network: [], badDisk: nil).look, .healthy)
        XCTAssertNotNil(nodes.gapText, "it does not warn, and it is not well")
        XCTAssertEqual(more.menuPresentation.statusHeadline, one.menuPresentation.statusHeadline)
        XCTAssertEqual(more.menuPresentation.health.withAgent, 1)
        XCTAssertEqual(more.problemCount, one.problemCount + needs)
        XCTAssertEqual(FailedJobList(more.nodeJobs.groups, book: more.issues, now: now), FailedJobList(one.status, book: one.issues, now: now))
    }

    func testTheLineSaysWhyAndFromWhen() throws {
        let old = "2026-12-21T13:20:00Z", when = HumanNaming.dayOrTime(old, now: now)
        let cases: [(String, String, String, NodeLine.Kind, String, String)] = [
            ("air", "away", "hub_not_connected", .quiet, "Air is asleep.", "Its rows are from \(when)."),
            ("air", "old", "awake_no_answer", .warn, "Air is awake, but did not answer.", "Its rows are from \(when)."),
            ("air", "old", "hub_silent", .warn, "Air did not answer, and neither did Runnerpool Hub.", "Its rows are from \(when)."),
            ("build-mini", "old", "no_answer", .warn, "Runnerpool Hub did not answer.", "build-mini is from \(when)."),
            ("air", "refused", "host_key_changed", .warn, "The key of Air changed.", "Look on Air if that is right. Then put the new key into ~/.config/minihost/fleet_known_hosts. Its rows are from \(when)."),
            ("build-mini", "refused", "hub_refused", .warn, "Runnerpool Hub refused the read.", "Check ~/.config/minihost/fleet-hub-token and the certificate of the Hub. build-mini is from \(when)."),
        ]
        for (id, state, reason, kind, lead, words) in cases {
            let list = try jobs(fleet(id, ["state": state, "reason": reason, "as_of": old]))
            XCTAssertEqual(list.lines, [NodeLine(id: id, kind: kind, lead: lead, text: words, canTryAgain: state != "refused")])
        }
        // Try again does not help after a refusal, so each reason of the CLI has its own words on what to do.
        for reason in ["key_refused", "host_key_changed", "schema_differs", "answer_too_large", "cli_missing"] {
            let line = try XCTUnwrap(jobs(fleet("air", ["state": "refused", "reason": reason])).lines.first)
            XCTAssertFalse(line.canTryAgain, reason)
            XCTAssertNotEqual(line.lead, "Air refused the read.", reason)
            XCTAssertNotNil(["Check", "Look", "Copy", "Run"].first { line.text.hasPrefix($0) }, line.text)
        }
        XCTAssertEqual(try jobs(fleet()).lines, [])
        XCTAssertEqual(try jobs(fleet()).pickedText, "4 machines")
        XCTAssertEqual(try jobs(fleet("air", ["state": "away"])).pickedText, "4 machines, 1 away")
        XCTAssertEqual(try jobs(fleet()).subtitle, "24 jobs on 3 machines")
    }

    func testANodeThatWasNeverRead() throws {
        var report = try fleet("air", ["state": "unread", "read_at": NSNull(), "as_of": NSNull()])
        report["groups"] = [[String: Any]]()
        let list = try jobs(report)
        XCTAssertEqual(list.lines, [NodeLine(id: "air", kind: .quiet, lead: "Reading Air.", text: "No rows yet.", canTryAgain: false)])
        XCTAssertEqual(list.others.first.map(list.menuText), "Not read yet")
        XCTAssertEqual(list.pickedText, "4 machines, 1 not read")
    }

    /// The CLI fails again and again, so the last good answer gets old here.
    func testAnAnswerThatGetsOldStopsCounting() throws {
        let list = try jobs(fleet(failed: true), now: now.addingTimeInterval(16 * 60))
        XCTAssertFalse(list.rows.contains { $0.node.id == "air" && $0.isProblem })
        XCTAssertEqual(list.lines.first?.lead.hasPrefix("Air was not read since "), true)
    }

    func testTheGatewayIsUpOrDownAndHasNoRows() throws {
        let id = "work-gateway", old = "2026-12-21T13:20:00Z", when = HumanNaming.dayOrTime(old, now: now)
        func line(_ changes: [String: Any], picked: String? = nil) throws -> [NodeLine] { try jobs(fleet(id, changes), picked: picked).lines }
        XCTAssertEqual(try line([:]), [], "up is no news on the page of all nodes")
        XCTAssertEqual(try line(["as_of": old], picked: id), [NodeLine(id: id, kind: .quiet, lead: "Work gateway is up.", text: "Watchkeeper last heard it at \(when).", canTryAgain: false)])
        XCTAssertEqual(try line(["as_of": old, "alive": false]), [NodeLine(id: id, kind: .down, lead: "Work gateway is down.", text: "Watchkeeper last heard it at \(when).", canTryAgain: false)])
        XCTAssertEqual(try line(["as_of": old, "reason": "no_answer"]), [NodeLine(id: id, kind: .warn, lead: "Watchkeeper did not answer.", text: "Work gateway was up at \(when).")])
        XCTAssertEqual(try line(["as_of": old, "reason": "watch_key_refused"]), [NodeLine(id: id, kind: .warn, lead: "Watchkeeper refused our key.", text: "Check ~/.config/minihost/fleet-watch-key. Work gateway was up at \(when).", canTryAgain: false)])
        // Even if an answer had a row of it, none shows.
        var report = try fleet()
        var groups = try XCTUnwrap(report["groups"] as? [[String: Any]]), rows = try XCTUnwrap(groups[0]["rows"] as? [[String: Any]])
        rows[1]["node"] = id
        groups[0]["rows"] = rows
        report["groups"] = groups
        XCTAssertFalse(try jobs(report).rows.contains { $0.node.id == id })
        XCTAssertEqual(try jobs(report, picked: id).groups, [])
        XCTAssertEqual(try FleetNode(XCTUnwrap(decode(fleet(id, ["alive": false])) as CLIFleetReport).nodes[3], hasRows: false, now: now, maxAge: 900).dotTone, .err)
    }

    func testAPausedCINodeWaits() throws {
        var report = try fleet("build-mini", failed: true)
        report["groups"] = try XCTUnwrap(report["groups"] as? [[String: Any]]).map { group in
            group.merging(["rows": (group["rows"] as? [[String: Any]] ?? []).map { row in
                row.merging(["job": (row["job"] as? [String: Any] ?? [:]).merging(["state": "waiting", "last_exit_code": NSNull(), "last_exit_text": ""]) { _, new in new }]) { old, new in row["node"] as? String == "build-mini" ? new : old }
            }]) { _, new in new }
        }
        let list = try jobs(report, picked: "build-mini")
        XCTAssertEqual(list.rows.map(\.lastRunState), [.waiting])
        XCTAssertTrue(JobTable.isWaiting(list.rows[0], pending: []))
        XCTAssertNil(JobRunAction.of(list.rows[0], in: list.rows))
    }

    // MARK: - what is missing

    /// The first status failed, or it has another schema, and the nodes answered.
    func testTheNodesShowWhenTheMiniWasNeverRead() throws {
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli))
        store.fleet = try decode(fleet(failed: true))
        store.fixedNow = now
        store.selectedSection = .jobs
        for kind in [CLIError.Kind.stopped, .wrongVersion] {
            store.tracks[.status] = ReadTrack(error: CLIError("x", kind: kind))
            for (picked, words) in [("air", "4 jobs on Air"), (nil, "5 jobs on 2 machines")] as [(String?, String)] {
                store.pickNode(picked)
                let list = store.nodeJobs
                XCTAssertNil(store.cover(list), "the page is covered")
                XCTAssertTrue(list.rows.contains { $0.node.id == "air" && $0.isProblem })
                XCTAssertNil(JobsTableNote.of(store.status, groups: list.groups, shown: list.rows.count, query: "", filter: nil))
                XCTAssertEqual(store.jobsSubtitle(list), words)
                XCTAssertEqual(store.pageLine?.lead, picked != nil ? nil : kind == .stopped ? "Mini Host could not read the jobs of the Mini." : "x")
                XCTAssertEqual(list.pickedText, picked == nil ? "4 machines, 1 not read" : "View only")
            }
        }
        store.fleet = nil
        XCTAssertEqual(store.cover(store.nodeJobs), .nothing)
        XCTAssertEqual(store.jobsSubtitle(store.nodeJobs), "Jobs not read")
        XCTAssertEqual(JobsTableNote.of(nil, groups: [], shown: 0, query: "", filter: nil), .notRead)
    }

    func testANodeGetsOldByTheRuleOfTheOtherReads() throws {
        for (every, fresh, old) in [(ReadEvery.minute, 14.0, 16.0), (.quarterHour, 44, 46)] {
            let suite = "mh-nodes-\(UUID().uuidString)", defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
            defer { defaults.removePersistentDomain(forName: suite) }
            let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), previewStatus: try status(), preferences: AppPreferences(defaults))
            store.fleet = try decode(fleet())
            store.setReadEvery(every)
            for (minutes, isCurrent) in [(fresh, true), (old, false)] {
                store.fixedNow = now.addingTimeInterval(minutes * 60)
                XCTAssertEqual(store.nodeJobs.others.first?.isCurrent, isCurrent, "\(every), \(minutes) minutes")
            }
        }
    }

    func testASystemWithOnlyOldRowsIsNotHealthy() throws {
        let list = try jobs(fleet("air", ["state": "away"]), picked: "air"), shown = JobTable.groups(list.groups, pending: [])
        XCTAssertEqual(shown.map(\.pillText), Array(repeating: "From before", count: 3))
        XCTAssertEqual(shown.map(\.health.state.tone), Array(repeating: .muted, count: 3))
        func page(_ groups: [JobGroupRow], filtered: Bool = false, entry: String? = nil) -> JobList { JobList(groups) { JobList.opens($0, isFiltered: filtered, entryJob: entry) } }
        XCTAssertEqual([page(shown).open.count, page(shown).closed.count], [0, 3])
        XCTAssertEqual(page(shown, filtered: true).open.count, 3)
        XCTAssertEqual(page(shown, entry: shown[0].rows[0].id).open.map(\.id), [shown[0].id])
        let mixed = page(JobTable.groups(try jobs(fleet("air", ["state": "away"])).groups, pending: []))
        XCTAssertTrue(mixed.open.contains { $0.id == "upkeep" }, "the rows of the Mini are from now")
    }

    func testAnUnknownStateIsNotKnown() throws {
        let list = try jobs(fleet("air", ["state": "dreaming"], failed: true)), air = try XCTUnwrap(list.others.first)
        XCTAssertEqual(list.menuText(air), "Not known")
        XCTAssertEqual(list.lines.map(\.lead), ["Mini Host does not know the state of Air."])
        XCTAssertFalse(list.rows.contains { $0.node.id == "air" && $0.isProblem })
        XCTAssertEqual(list.pickedText, "4 machines, 1 not known")
    }

    func testOneBrokenRecordDropsOnlyThatNode() throws {
        let list = try jobs(fleet("air", ["state": 7]))
        XCTAssertEqual(list.others.map(\.id), ["build-mini", "work-gateway"])
        XCTAssertEqual(list.lines.map(\.lead), ["Air could not be read."])
        XCTAssertEqual(list.pickedText, "4 machines, 1 not known")
        XCTAssertEqual(Set(list.rows.map(\.node.id)), ["mini", "build-mini"])
    }

    func testTheDotOfTheMiniIsGreenOnlyWithAnAnswer() throws {
        let store = store()
        XCTAssertEqual(store.miniTone, .muted, "the first read runs")
        store.tracks[.status] = ReadTrack(error: CLIError("x"))
        XCTAssertEqual(store.miniTone, .warn)
        let read = try shown(fleet())
        XCTAssertEqual(read.miniTone, .ok)
        read.fixedNow = now.addingTimeInterval(3600)
        XCTAssertEqual(read.miniTone, .warn, "old")
    }

    func testTheGatewayUpNamesTheDayWhenItIsNotToday() throws {
        let id = "work-gateway", before = "2026-12-19T13:20:00Z"
        XCTAssertEqual(try jobs(fleet(id, ["as_of": before]), picked: id).lines.map(\.text), ["Watchkeeper last heard it at \(HumanNaming.dayOrTime(before, now: now))."])
        XCTAssertFalse(HumanNaming.dayOrTime(before, now: now).contains(":"), "a day, not a time")
    }

    func testADamagedRowCountsOnlyWhenItsNodeAnswered() throws {
        for (state, unreadable, count) in [("up", 1, 4), ("away", 0, 3)] {
            var report = try fleet("air", ["state": state]), groups = try XCTUnwrap(report["groups"] as? [[String: Any]]), rows = try XCTUnwrap(groups[0]["rows"] as? [[String: Any]])
            let index = try XCTUnwrap(rows.firstIndex { $0["node"] as? String == "air" })
            rows[index]["job"] = ["name": 7]
            groups[0]["rows"] = rows
            report["groups"] = groups
            let list = try jobs(report)
            XCTAssertEqual(list.groups.reduce(0) { $0 + $1.unreadable }, unreadable, state)
            XCTAssertEqual(list.counts["air"], count, state)
        }
    }

    func testABrokenRecordOfTheMiniIsNoOtherNode() throws {
        let report = try decode(fleet("mini", ["state": 7])) as CLIFleetReport
        for status in [try status(), nil] {
            let list = NodeJobs(status, report, now: now)
            XCTAssertEqual(list.lines, [], "the Mini has its own answer")
            XCTAssertEqual(list.pickedText, status == nil ? "4 machines, 1 not read" : "4 machines")
        }
    }

    func testAnAnswerWithOnlyErrorsKeepsItsReason() throws {
        struct Fixed: CommandRunning {
            let exit: Int32, text: String
            func run(_: String, args _: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { CommandOutput(exitCode: exit, stdout: text, stderr: "") }
        }
        func error(_ exit: Int32, _ text: String) -> CLIError? {
            guard case .failure(let error) = MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: "/", runner: Fixed(exit: exit, text: text)).fetchFleet() else { return nil }
            return error
        }
        let head = #"{"schema_version":1,"checked_at":"x""#
        for body in [#","nodes":null,"groups":null,"errors":["why"]}"#, #","errors":["why"]}"#, #","nodes":[],"errors":["why"]}"#] {
            for exit in [Int32(2), 1, 0] { XCTAssertEqual(error(exit, head + body)?.message, "why", "\(exit) \(body)") }
        }
        XCTAssertNotNil(error(0, head + "}"), "without a reason it is damaged, and not a Mac with no nodes")
        XCTAssertEqual(error(2, #"{"schema_version":1,"errors":["why"]}"#)?.message, "why", "no time either")
        XCTAssertNil(error(1, head + #","nodes":[],"groups":[],"errors":["tailscale is silent"]}"#), "a whole answer")
        var half = try fleet()
        (half["groups"], half["errors"]) = (NSNull(), ["tailscale is silent"])
        XCTAssertNil(error(1, String(decoding: try JSONSerialization.data(withJSONObject: half), as: UTF8.self)), "it still has its nodes")
    }

    func testNodesStayWhenOnlyTheGroupsAreMissing() throws {
        for groups in [NSNull(), nil] as [Any?] {
            var report = try fleet()
            report["errors"] = ["tailscale is silent"]
            report["groups"] = groups
            let list = try jobs(report)
            XCTAssertEqual(list.others.map(\.name), ["Air", "build-mini", "Work gateway"])
            XCTAssertEqual(list.counts, ["mini": 19])
        }
        var damaged = try fleet()
        damaged["groups"] = NSNull()
        XCTAssertThrowsError(try decode(damaged) as CLIFleetReport, "nobody said why")
    }

    func testTheHeadDoesNotSayAllUpWhenTheMiniIsOld() throws {
        let store = try shown(fleet())
        store.fixedNow = now
        XCTAssertEqual(store.nodeJobs.pickedText, "4 machines")
        store.tracks[.status] = ReadTrack(hasValue: true, error: CLIError("x"))
        XCTAssertEqual(store.nodeJobs.pickedText, "4 machines, Mini is old", "the read failed")
        XCTAssertEqual(store.nodeJobs.upText, "3 up, 1 old")
        store.tracks[.status] = ReadTrack(hasValue: true)
        store.fixedNow = now.addingTimeInterval(6 * 60)
        XCTAssertEqual(store.nodeJobs.pickedText, "4 machines, Mini is old", "six minutes, and the nodes are still new")
    }

    func testRowsWithoutATimeAreStillRows() throws {
        for (id, lead) in [("air", "Air is asleep."), ("build-mini", "build-mini is asleep.")] {
            let line = try jobs(fleet(id, ["state": "away", "as_of": "soon"])).lines.first
            XCTAssertEqual([line?.lead, line?.text], [lead, "Nobody knows from when its rows are."])
        }
    }

    func testAButtonAsksTheRightsOfItsNode() {
        let card = IssueCard(title: "", text: "")
        for access in NodeAccess.allCases {
            let node = JobNode(id: "x", name: "X", access: access)
            for button in [IssueButton.runAgain, .openLog, .hand] {
                XCTAssertEqual(card.isOff(button, on: node, mayRun: true, hasLog: true, maySend: true), access != .full, "\(access) \(button)")
            }
        }
    }

    func testThePacketSaysTheNode() throws {
        let row = try XCTUnwrap(status().groups.first?.rows.first), air = JobNode(id: "air", name: "Air", access: .jobs)
        XCTAssertEqual(AgentHandoffPacket.build(forJob: row, system: "s", host: "h", allRows: [row]).payload.node, "mini")
        XCTAssertEqual(AgentHandoffPacket.build(forJob: row.on(air), system: "s", host: "h", allRows: [row]).payload.node, "air")
    }

    func testTheInputLeavesNoFile() {
        func files() -> Int { ((try? FileManager.default.contentsOfDirectory(atPath: NSTemporaryDirectory())) ?? []).filter { $0.hasPrefix("minihost-input-") }.count }
        let before = files()
        XCTAssertEqual(SystemProcessRunner().run("/bin/cat", args: [], home: "/", timeout: 10, input: "a").stdout, "a")
        XCTAssertEqual(SystemProcessRunner().run("/no/such", args: [], home: "/", timeout: 10, input: "a").exitCode, 127)
        XCTAssertEqual(files(), before)
    }

    func testARefusedCommandSaysWhy() async throws {
        let refused = try text(["schema_version": 1, "checked_at": "x", "nodes": [Any](), "groups": [Any](), "errors": ["device air: two devices have one name"]])
        for (exit, answer, words) in [(2, refused, "Device air: two devices have one name."), (2, "fleet is not in this build", nil)] as [(Int32, String, String?)] {
            let cli = HeldCLI(), store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), previewStatus: try status(), preferences: preferences(hasNodes: words != nil))
            defer { cli.releaseAll() }
            store.refreshAll()
            await until("the status") { cli.count("status", "--timeout") == 1 }
            cli.answer("status", "--timeout", nth: 0, try text(object("status.json")))
            await until("the saved nodes") { cli.count("--last") == 1 }
            cli.answer("--last", nth: 0, exit: exit, answer)
            await until("the nodes") { cli.count("--mini-status") == 1 }
            cli.answer("--mini-status", nth: 0, exit: exit, answer)
            await until("the end") { !store.isReadingFleet }
            XCTAssertEqual(store.nodeJobs.lines.map(\.text), words.map { [$0] } ?? [])
            XCTAssertFalse(store.nodeJobs.hasOthers)
        }
    }

    // MARK: - reads

    func testAnOlderCLIOrOneMacLeavesNoTrace() async throws {
        let one = try jobs(nil)
        for list in [one, try jobs(fleet("air", ["access": "none"], without: "build-mini").merging(["nodes": [["id": "mini", "name": "Mini", "access": "full", "state": "up"], ["id": "m", "name": "m", "access": "none", "state": "unread"], ["id": "gateway", "name": "Work gateway", "access": "liveness", "state": "isolated"]]]) { _, new in new })] {
            XCTAssertFalse(list.hasOthers || list.hasColumn)
            XCTAssertNil(list.subtitle)
            XCTAssertEqual(list.lines, [])
            XCTAssertEqual(list.groups, try status().groups)
        }
        let store = store()
        store.refreshAll()
        await until("the status") { self.cli.count("status", "--timeout") == 1 }
        cli.answer("status", "--timeout", nth: 0, try text(object("status.json")))
        await until("the saved nodes") { self.cli.count("fleet", "--last") == 1 }
        cli.answer("fleet", "--last", nth: 0, exit: 2, "\"fleet\" is not in this build")
        await until("the nodes") { self.cli.count("fleet") == 2 }
        cli.answer("fleet", "--mini-status", nth: 0, exit: 2, try text(["schema_version": 1, "checked_at": "x", "nodes": [Any](), "groups": [Any](), "errors": ["no"]]))
        await until("the end") { !store.isReadingFleet }
        XCTAssertNil(store.fleet)
        XCTAssertNil(store.tracks[.status]?.error)
        XCTAssertFalse(store.nodeJobs.hasOthers)
    }

    func testASlowNodeHoldsNothing() async throws {
        let store = store()
        store.refreshAll()
        await until("the reads") { self.cli.count("apply", "--dry-run") == 1 && self.cli.count("doctor") == 1 && self.cli.count("device") == 1 && self.cli.count("topology") == 1 && self.cli.count("status") == 1 }
        cli.answer("status", nth: 0, try text(object("status.json")))
        await until("the saved nodes") { self.cli.count("fleet", "--last") == 1 }
        XCTAssertEqual(store.nodeJobs.rows.count, 19, "the Mini is there before any node")
        cli.answer("fleet", "--last", nth: 0, try text(fleet()))
        await until("the slow read") { self.cli.count("fleet", "--mini-status") == 1 }
        XCTAssertEqual(store.nodeJobs.rows.count, 24, "what the last run saved")
        cli.answer("apply", "--dry-run", nth: 0, exit: 1, "x")
        await until("the plan alone, because the preview had none") { self.cli.count("plan", "--target") == 1 }
        cli.answer("plan", "--target", nth: 0, exit: 1, "x")
        for word in ["doctor", "device", "topology"] { cli.answer(word, nth: 0, exit: 1, "x") }
        await until("the end of the refresh") { !store.isRefreshing }
        XCTAssertTrue(store.isReadingFleet, "the node still did not answer")
        store.refreshStatusOnly()
        await until("the next minute") { self.cli.count("status", "--timeout") == 2 }
        XCTAssertEqual(cli.count("fleet"), 2, "one read of the nodes at a time")
    }

    /// The CLI gets the answer of the Mini, so it does not read the Mini again.
    func testTheCommandReadsItsInput() {
        let long = String(repeating: "a", count: 300_000)
        XCTAssertEqual(SystemProcessRunner().run("/bin/cat", args: [], home: "/", timeout: 10, input: long).stdout.count, 300_000)
        XCTAssertEqual(SystemProcessRunner().run("/usr/bin/true", args: [], home: "/", timeout: 10, input: long).exitCode, 0, "a command that does not read it")
    }

    func testANodeGoesAwayWhileItsRowIsPicked() async throws {
        let store = store(), id = "air/user:\(sync)"
        func read(_ nth: Int, _ report: [String: Any]) async throws {
            store.refreshAll()
            await until("the status") { self.cli.count("status", "--timeout") == nth + 1 }
            cli.answer("status", "--timeout", nth: nth, try text(object("status.json")))
            if nth == 0 {
                await until("the saved nodes") { self.cli.count("--last") == 1 }
                cli.answer("--last", nth: 0, exit: 2, "")
            }
            await until("the nodes") { self.cli.count("--mini-status") == nth + 1 }
            for word in ["doctor", "device", "topology", "apply", "plan"] {
                await until(word) { self.cli.count(word) == nth + 1 }
                cli.answer(word, nth: nth, exit: 1, "x")
            }
            cli.answer("--mini-status", nth: nth, try text(report))
            await until("the end") { !store.isReadingFleet && !store.isRefreshing }
        }
        store.fixedNow = now
        try await read(0, fleet())
        store.pickNode("air")
        store.selectedJobID = id
        try await read(1, fleet("air", ["state": "away", "reason": "no_new_contact"]))
        XCTAssertEqual([store.selectedJobID, store.pickedNode], [id, "air"], "it sleeps, and its last rows stay")
        XCTAssertEqual(store.nodeJobs.rows.first { $0.id == id }?.node.isCurrent, false)
        try await read(2, fleet(without: "air"))
        XCTAssertNil(store.selectedJobID, "it left the config")
        XCTAssertNil(store.pickedNode)
        XCTAssertEqual(store.nodeJobs.rows.count, 20)
        var alone = try fleet()
        alone["nodes"] = (alone["nodes"] as? [[String: Any]])?.filter { $0["id"] as? String == "mini" }
        try await read(3, alone)
        XCTAssertFalse(store.nodeJobs.hasOthers, "nothing is left to pick")
    }

    func testAPickIsOnlyForThePageJobs() throws {
        let store = try shown(fleet())
        store.selectedSection = .jobs
        store.pickNode("air")
        XCTAssertEqual(store.nodeJobs.rows.count, 4)
        store.jumpToJob("user:\(sync)")
        XCTAssertTrue(store.nodeJobs.rows.contains { $0.id == store.selectedJobID })
        XCTAssertNil(store.pickedNode, "the job runs on another machine")
        store.pickNode("air")
        store.showFailedJobs()
        XCTAssertEqual(store.pickedNode, "air", "the page did not change")
        XCTAssertNil(store.selectedJobID)
        store.selectedSection = .network
        XCTAssertNil(store.pickedNode, "no other page is about one machine")
    }
}
