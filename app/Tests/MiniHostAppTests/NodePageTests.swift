import Foundation
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

/// The pages next to Jobs, and the menu bar.
@MainActor
final class NodePageTests: XCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-21T13:58:05Z")!, gateway = "work-gateway", old = "2026-12-21T13:20:00Z"

    private func object(_ file: String) throws -> [String: Any] {
        let url = Samples.folder.appendingPathComponent(file)
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    private func decode<T: Decodable>(_ object: [String: Any]) throws -> T { try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object)) }

    private func defaults() -> UserDefaults {
        let suite = "mh-pages-\(UUID().uuidString)", defaults = UserDefaults(suiteName: suite)!
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        return defaults
    }

    /// `nodes`: what is changed, by id. `failed`: the Upkeep job of the Air failed. Nil for one Mac.
    private func store(_ nodes: [String: [String: Any]]? = [:], failed: Bool = false, picked: String? = nil, _ section: AppSection = .overview, calm: Bool = false) throws -> HostStore {
        // Nothing is wrong on the Mini.
        let changes = calm ? try object("states/pages-calm.json") : [:]
        func base(_ file: String, _ key: String = "") throws -> [String: Any] { try self.object(file).merging(changes[key] as? [String: Any] ?? [:]) { _, new in new } }
        let store = HostStore(
            client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: HeldCLI()), previewStatus: try decode(base("status.json", "status")),
            previewTopology: try decode(base("topology.json", "topology")), previewDevices: try decode(base("device-list.json")), previewPlan: try decode(base("plan.json", "plan")),
            previewApplyDryRun: try decode(base("apply-dry-run-ok.json", "applyDryRun")), preferences: AppPreferences(defaults())
        )
        if let nodes {
            var report = try self.object("fleet.json")
            report["nodes"] = try XCTUnwrap(report["nodes"] as? [[String: Any]]).map { $0.merging(nodes[$0["id"] as? String ?? ""] ?? [:]) { _, new in new } }
            if failed { report["groups"] = (try self.object("states/nodes-failed-view-only.json")["fleet"] as? [String: Any])?["groups"] }
            store.fleet = try decode(report)
        }
        store.selectedSection = section
        store.pickNode(picked)
        return store
    }

    private func asleep(_ state: String = "away", _ reason: String = "hub_not_connected") -> [String: [String: Any]] { ["air": ["state": state, "reason": reason, "as_of": old]] }

    func testTheMenuBarWarnsForAFailedJobThatIsNewAndForAHostThatIsDown() throws {
        XCTAssertEqual(try store().menuPresentation, try store(nil).miniMenu.with([]), "nodes that are up change nothing")
        XCTAssertEqual(try store(failed: true).menuPresentation.warnings, [NodeWarning(id: "air", text: "1 job failed on Air")])
        XCTAssertEqual(try store([gateway: ["alive": false]]).menuPresentation.warnings, [NodeWarning(id: gateway, text: "Work gateway is down")])
        for (state, reason) in [("away", "hub_not_connected"), ("old", "hub_silent"), ("refused", "key_refused")] {
            XCTAssertEqual(try store(asleep(state, reason), failed: true).menuPresentation.warnings, [], state)
        }
        XCTAssertEqual(try store([gateway: ["reason": "no_answer"]]).menuPresentation.warnings, [], "the last word was up")

        // A Mac with nothing wrong turns to a warning.
        let calm = MenuPresentation.build(status: nil), menu = calm.with([NodeWarning(id: "air", text: "1 job failed on Air")])
        XCTAssertFalse(calm.hasAlert)
        XCTAssertTrue(menu.hasAlert)
        XCTAssertEqual(menu.statusSymbol, "exclamationmark.triangle")
        XCTAssertTrue(menu.statusHeadline.hasPrefix("1 job failed on Air, "))
        let failed = try store(failed: true)
        XCTAssertEqual(failed.problemCount, try store().problemCount + 1)
        failed.pickNode("build-mini")
        XCTAssertEqual(failed.menuPresentation.warnings.count, 1, "whatever the window shows")
    }

    /// A machine that is down has no row in the menu, so its line must not count jobs. A failed job on another machine has one.
    func testTheLineOfTheMenuCountsTheJobsOfEveryMachine() throws {
        func line(_ store: HostStore) -> MenuSentence { store.menuSentence(ThingsHome(), told: ThingsTold(hasLookedAround: true)) }
        let failed = line(try store(failed: true, calm: true)), down = line(try store([gateway: ["alive": false]], failed: true, calm: true))
        XCTAssertTrue(failed.isAboutJobs, failed.text)
        XCTAssertEqual(failed.progress.map { $0.all - $0.good }, 1)
        XCTAssertEqual([down.text, down.progress?.text], ["Work gateway is down, 1 job failed on Air", nil])
        let before = line(try store([gateway: ["alive": false, "reason": "no_answer", "as_of": old]], failed: true, calm: true))
        XCTAssertTrue(before.text.hasPrefix("Work gateway was down at"), before.text)
    }

    /// The first question of a person who sees the number: what is it, and where do I look.
    func testAClickOnACountedThingOpensItsPageWithTheRowChosen() throws {
        let store = try store(failed: true), rows = store.attention.rows
        XCTAssertEqual(rows.count, store.problemCount)
        XCTAssertTrue(rows.contains { $0.section == .jobs } && rows.contains { $0.section == .needsYou })
        for row in rows {
            store.pickNode(nil)
            store.selectedSection = .overview
            store.show(row)
            XCTAssertEqual(store.selectedSection, row.section)
            XCTAssertEqual(row.section == .jobs ? store.selectedJobID : store.chosenRow, row.id)
        }
        store.selectedSection = .setup
        XCTAssertNil(store.chosenRow, "another page starts with none")
    }

    func testOverviewNamesTheNode() throws {
        XCTAssertEqual(try store().nodeJobs.verdict, "1 job needs a look, on Mini")
        XCTAssertEqual(try store([gateway: ["alive": false]], failed: true).nodeJobs.verdict, "Work gateway is down, 2 jobs need a look, on Mini and Air")
        XCTAssertEqual(try store(failed: true, picked: "air").nodeJobs.verdict, "1 job needs a look, on Air")
        XCTAssertEqual(try store(asleep(), failed: true, picked: "air").nodeJobs.verdict, "Air is asleep")
        XCTAssertEqual(try store(picked: "build-mini").nodeJobs.verdict, "Nothing failed on build-mini")
        XCTAssertEqual(try store(picked: gateway).nodeJobs.verdict, "Work gateway is up")
        XCTAssertEqual(try store(asleep()).nodeJobs.upText, "3 up, 1 asleep")
        XCTAssertNil(try store(nil).nodeJobs.verdict, "one Mac keeps its words")

        let nodes = try store(failed: true).nodeJobs, failed = FailedJobList(nodes.groups, namesNodes: true, now: now).shown
        XCTAssertEqual(failed.map(\.subtitle), ["Mini, Home backup, exit 1", "Air, Kit and workspace upkeep, exit 1"])
        let heard = HumanNaming.dayOrTime("2026-12-21T13:57:51Z", now: now), from = HumanNaming.dayOrTime(old, now: now)
        XCTAssertEqual(nodes.others.map { nodes.overviewText($0, now: now) }, ["4 jobs, load 1.9, disk 74%", "Runner ready, 1 job running, view only", "Up or down only, from Watchkeeper, last heard \(heard)"])
        let sleeping = try store(asleep()).nodeJobs
        XCTAssertEqual(sleeping.overviewText(sleeping.others[0], now: now), "4 jobs, from \(from)")
    }

    func testNeedsYouHasOneLineForEachRefusal() throws {
        let refused: [String: [String: Any]] = [
            "air": ["state": "refused", "reason": "cli_missing", "as_of": old], "build-mini": ["state": "refused", "reason": "hub_refused"], gateway: ["reason": "watch_key_refused"],
        ]
        let all = try store(refused), alone = try store(nil).needsYou
        XCTAssertEqual(all.needsYou.refused.map(\.title), ["Air has no minihost command", "Runnerpool Hub refused the read", "Watchkeeper refused our key"])
        XCTAssertEqual(all.needsYou.refused.map(\.commandToCopy), [.some("'/bin/ls' fleet push 'air' --apply"), .some(nil), .some(nil)])
        XCTAssertEqual(all.needsYou.count, alone.count + 3)
        XCTAssertTrue(all.needsYou.subtitle().hasPrefix("3 refused, "))
        for item in all.needsYou.refused { XCTAssertNotNil(["Check", "Copy"].first { item.subtitle.hasPrefix($0) }, item.subtitle) }

        for changes in [asleep(), asleep("old", "hub_silent"), [gateway: ["reason": "no_answer"]], [gateway: ["alive": false]]] { XCTAssertEqual(try store(changes).needsYou, alone) }
        XCTAssertEqual(all.needsYou(try store(refused, picked: "air").nodeJobs).items.map(\.id), ["node:air"], "only its own")
        XCTAssertEqual(all.needsYou(try store(refused, picked: "mini").nodeJobs), alone)
        XCTAssertEqual(all.needsYou(try store(picked: "build-mini").nodeJobs).count, 0)
    }

    func testTheSheetNamesTheNodeAndOpensForTheMiniOnly() throws {
        let store = try store(failed: true, .jobs), office = "com.noa.backup"
        store.requestRun(for: try XCTUnwrap(store.nodeJobs.rows.first { $0.name == office }))
        let sheet = try XCTUnwrap(store.pendingJobRun)
        XCTAssertEqual([sheet.title, sheet.confirmButtonTitle, sheet.nodeName], ["Run Job on Mini", "Run on Mini", "Mini"])
        XCTAssertTrue(sheet.summary.hasPrefix("This runs all of Backup again on the Mini, 6 steps."), sheet.summary)
        store.cancelJobRun()
        store.requestRun(for: try XCTUnwrap(store.nodeJobs.rows.first(where: \.isProblem)))
        XCTAssertEqual(store.pendingJobRun?.title, "Run Parent on Mini")
        XCTAssertEqual(store.pendingJobRun?.confirmButtonTitle, "Run parent")
        store.cancelJobRun()

        for id in ["air", "build-mini", gateway] {
            store.pickNode(id)
            for row in store.nodeJobs.rows { store.requestRun(for: row) }
            store.openApplyConfirmSheet()
            store.openRollbackConfirmSheet()
            XCTAssertNil(store.pendingJobRun, id)
            XCTAssertFalse(store.applyFlow.isOpen || store.rollbackFlow.isOpen, id)
        }
        store.pickNode("mini")
        store.openApplyConfirmSheet()
        XCTAssertTrue(store.applyFlow.isOpen)

        let one = try self.store(nil, .jobs)
        one.requestRun(for: try XCTUnwrap(one.nodeJobs.rows.first { $0.name == office }))
        XCTAssertEqual([one.pendingJobRun?.title, one.pendingJobRun?.nodeName], ["Confirm Run Job", nil], "one Mac")
    }

    func testThePaneSaysHowTheNodeWasRead() throws {
        let nodes = try store().nodeJobs, read = HumanNaming.dayOrTime("2026-12-21T13:58:05Z", now: now)
        func facts(_ id: String, in list: NodeJobs) throws -> [String] { list.facts(try XCTUnwrap(list.rows.first { $0.id == id }), now: now).map { "\($0.name): \($0.value)" } }
        let air = ["Type: Scheduled", "Read: \(read), over SSH", "Last exit: 0", "Also on: Mini, Healthy"]
        XCTAssertEqual(try facts("air/user:com.noa.host.upkeep", in: nodes), air)
        XCTAssertEqual(try facts("air/user:com.noa.host.upkeep", in: store(picked: "air").nodeJobs), air, "the Mini is not picked, and still known")
        XCTAssertEqual(try facts("build-mini/hub:runner-node", in: nodes), ["Type: Always on", "Read: \(read), from the Hub", "Last contact: 8 s ago", "Running jobs: 1", "Disk: ok"])
        XCTAssertEqual(try facts("user:com.noa.host.upkeep", in: nodes).last, "Also on: Air, Healthy")
        let alone = try store(nil).nodeJobs, row = try XCTUnwrap(alone.rows.first)
        XCTAssertEqual(alone.facts(row, now: now).map(\.name), JobFacts.rows(for: row, in: alone.rows, now: now).map(\.name))
    }

    func testSetupAndNetworkSayWhatIsKnown() throws {
        let air = try XCTUnwrap(store(["air": ["cli_version": "1.3.0"]]).nodeJobs.others.first), others = try store().nodeJobs.others
        XCTAssertEqual(air.setup(mini: "1.4.0").text, "CLI 1.3.0, the Mini has 1.4.0. Its rows still show.")
        XCTAssertEqual([air.setup(mini: "1.4.0").word, air.setup(mini: "1.3.0").word, air.setup(mini: "1.2.9").word], ["CLI is older", "Up to date", "CLI differs"])
        XCTAssertEqual(air.setup(mini: "1.4.0").command, "'/bin/ls' fleet push 'air' --apply", "Terminal may not find minihost")
        XCTAssertNil(air.setup(mini: "1.2.9").command, "a push would make it older")
        XCTAssertNil(air.setup(mini: "1.3.0").command)
        XCTAssertEqual(others[1...].map { $0.setup(mini: "1").word }, ["View only", "Kept apart"])
        XCTAssertEqual(others[2].networkText(pool: nil), "Kept apart. Only Watchkeeper speaks for it")
    }

    func testNoPageOfAnotherNodeIsCovered() throws {
        for section in AppSection.pages {
            let store = try store(picked: "air", section)
            (store.status, store.topology) = (nil, nil)
            store.tracks[.status] = ReadTrack(error: CLIError("x"))
            XCTAssertNil(store.cover(store.nodeJobs), "\(section)")
        }
        let one = try store(nil)
        one.status = nil
        XCTAssertNotNil(one.cover(one.nodeJobs))
    }

    // MARK: - what is not known is not healthy

    private func verdict(_ store: HostStore) -> OverviewVerdict {
        let nodes = store.nodeJobs
        return OverviewVerdict.of(store.overviewMenu(nodes), nodes: nodes, needsYou: store.needsYou(nodes), network: [], badDisk: nil)
    }

    func testOverviewIsHealthyOnlyWhenEveryNodeAnsweredNow() throws {
        let when = HumanNaming.dayOrTime(old, now: now), late = "2026-12-21T13:30:00Z"
        func check(_ changes: [String: [String: Any]], _ look: OverviewVerdict.Look, _ title: String, line: UInt = #line) throws {
            let store = try store(changes, calm: true), first = verdict(store)
            store.fixedNow = now
            XCTAssertEqual([first.title], [title], line: line)
            XCTAssertEqual(first.look, look, line: line)
            XCTAssertEqual(store.nodeJobs.upText == "4 up", look == .healthy, line: line)
            XCTAssertEqual(store.nodeJobs.pickedText == "4 machines", look == .healthy, line: line)
        }
        try check([:], .healthy, "Everything is healthy")
        try check(asleep(), .gap, "Nothing failed, Air is asleep")
        try check(asleep("old", "awake_no_answer"), .gap, "Nothing failed, Air did not answer")
        try check(asleep("refused", "key_refused"), .gap, "Nothing failed, Air refused the read")
        try check(asleep("unread", "x"), .gap, "Nothing failed, Air was not read yet")
        try check(asleep("new word", "x"), .gap, "Nothing failed, Air is not known")
        try check(["air": ["read_at": late]], .gap, "Nothing failed, Air was not read since \(HumanNaming.dayOrTime(late, now: now))")
        try check(["air": ["read_at": NSNull()]], .gap, "Nothing failed, nobody knows when Air was read")
        try check(["air": ["read_at": "x"]], .gap, "Nothing failed, nobody knows when Air was read")
        try check(["build-mini": ["state": "old", "reason": "hub_silent"]], .gap, "Nothing failed, build-mini was not read")
        try check(["build-mini": ["runner": ["state": 7]]], .gap, "Nothing failed, build-mini is not known")
        try check(["build-mini": ["runner": ["state": "ready", "connected": false]]], .gap, "Nothing failed, build-mini is not ready")
        try check([gateway: ["reason": "no_answer", "as_of": old]], .gap, "Nothing failed, Work gateway was up at \(when)")
        try check([gateway: ["alive": NSNull()]], .gap, "Nothing failed, Work gateway is not known")
        try check([gateway: ["read_at": late, "as_of": old]], .gap, "Nothing failed, Work gateway was up at \(when)")
        try check([gateway: ["alive": false]], .attention, "Work gateway is down")
        try check([gateway: ["alive": false, "reason": "no_answer", "as_of": old]], .attention, "Work gateway was down at \(when)")
        try check([gateway: ["alive": false, "read_at": late, "as_of": old]], .attention, "Work gateway was down at \(when)")
        try check(asleep().merging([gateway: ["reason": "no_answer", "as_of": old], "build-mini": ["state": "away"]]) { a, _ in a }, .gap, "Nothing failed, Air is asleep, build-mini is asleep, and 1 more")
        try check(["air": ["state": 7]], .gap, "Nothing failed, Air could not be read")

        // The nodes could not be read, with rows from before and without any.
        for nodes in [[:], nil] as [[String: [String: Any]]?] {
            let store = try store(nodes, calm: true)
            for _ in 0 ..< 2 { store.fleetTrouble.ended(CLIError("x", exitCode: 124, kind: .timedOut), hadNodes: true) }
            XCTAssertEqual(verdict(store), OverviewVerdict(look: .gap, title: "Nothing failed, the machines could not be read", lead: nil))
        }
        for id in ["air", "build-mini", gateway] {
            XCTAssertEqual(verdict(try store(picked: id, calm: true)).look, .healthy, id)
            XCTAssertEqual(verdict(try store([id: ["read_at": late]], picked: id, calm: true)).look, .gap, id)
        }
        XCTAssertEqual(verdict(try store(asleep(), picked: "mini", calm: true)).look, .healthy, "that page is about the Mini")
        XCTAssertEqual(verdict(try store(nil, calm: true)).title, "Everything is healthy", "one Mac")
    }

    /// Every node answered, and still nobody can say that this job is fine.
    func testAJobThatIsNotKnownIsNotHealthy() throws {
        let row: [String: Any] = ["id": "user:x", "name": "x", "domain": "user", "is_stage": false, "is_root": false, "running": false, "can_kickstart": true, "packaging": "none", "last_exit_code": NSNull(), "last_exit_text": "-"]
        let cases: [(String, [String: Any], String)] = [
            ("damaged", ["id": 7], "1 job not known"), ("not loaded", row.merging(["state": "waiting", "last_exit_text": "unloaded"]) { $1 }, "1 job not known"),
            ("no result", row.merging(["state": "scheduled", "last_exit_text": "never exited"]) { $1 }, "1 job not known"), ("waiting", row.merging(["state": "waiting"]) { $1 }, "1 job waiting"),
        ]
        for (name, job, words) in cases {
            for (id, title) in [("air", "Air"), ("build-mini", "build-mini")] where name == "damaged" || (id == "build-mini") == (name == "waiting") {
                var report = try object("fleet.json"), groups = try XCTUnwrap(report["groups"] as? [[String: Any]])
                for index in groups.indices { groups[index]["rows"] = try XCTUnwrap(groups[index]["rows"] as? [[String: Any]]).filter { $0["node"] as? String != id } }
                groups.append(["id": "extra", "title": "Extra", "rows": [["key": "\(id)/user:x", "node": id, "job": job]]])
                report["groups"] = groups
                for picked in [nil, id] {
                    let store = try store(picked: picked, calm: true)
                    store.fleet = try decode(report)
                    XCTAssertEqual(verdict(store), OverviewVerdict(look: .gap, title: "Nothing failed, \(words)", lead: nil), "\(title) \(name) \(picked ?? "all")")
                    XCTAssertFalse(JobHealth(store.nodeJobs.rows, unreadable: store.nodeJobs.groups.reduce(0) { $0 + $1.unreadable }).isHealthy)
                }
                let mini = try store(picked: "mini", calm: true)
                mini.fleet = try decode(report)
                XCTAssertEqual(verdict(mini).look, .healthy, "that page is about the Mini")
            }
        }
    }

    func testARunnerThatTheHubCannotUseIsNotUp() throws {
        for state in ["offline", "unhealthy", "revoked", "removed", "unknown", "degraded"] {
            let nodes = try store(["build-mini": ["runner": ["state": state, "connected": true]]], calm: true).nodeJobs
            XCTAssertEqual([nodes.others[1].stateWord, nodes.others[1].line?.lead], ["Not ready", "Runnerpool Hub says that build-mini is \(state)."])
            XCTAssertNotEqual(nodes.others[1].dotTone, .ok)
            XCTAssertEqual(nodes.upText, "3 up, 1 not ready")
        }
        for state in ["ready", "busy", "paused"] { XCTAssertTrue(try store(["build-mini": ["runner": ["state": state, "connected": true]]]).nodeJobs.others[1].isUp, state) }
    }

    func testTheAttentionNamesTheMiniNextToOtherNodes() throws {
        for (nodes, title) in [([:], "Attention needed on the Mini"), (nil, "Attention needed on this host")] as [([String: [String: Any]]?, String)] {
            let store = try store(nodes, calm: true), jobs = store.nodeJobs
            let disk = try XCTUnwrap(store.status?.disks.first)
            XCTAssertEqual(OverviewVerdict.of(store.overviewMenu(jobs), nodes: jobs, needsYou: store.needsYou(jobs), network: [], badDisk: disk).title, title)
        }
    }

    func testAnOldMiniIsNotUp() throws {
        let store = try store(calm: true)
        store.fixedNow = now
        XCTAssertEqual(store.nodeJobs.miniWord, "Up")
        store.tracks[.status] = ReadTrack(hasValue: true, error: CLIError("x"))
        XCTAssertEqual(store.nodeJobs.miniWord, "Old")
        XCTAssertEqual(verdict(store).title, "Nothing failed, the numbers of the Mini are old")
        XCTAssertNotEqual(verdict(store).look, .healthy)
        store.status = nil
        XCTAssertEqual([store.nodeJobs.miniWord, store.nodeJobs.upText], ["Not read", "3 up, 1 not read"])
    }

    func testOldRowsStandApartFromTheOkOnes() throws {
        let now = JobHealth(try store(calm: true).nodeJobs.rows), old = JobHealth(try store(asleep(), calm: true).nodeJobs.rows)
        XCTAssertEqual(now.okText, "24 / 24 ok")
        XCTAssertEqual(old.okText, "20 / 20 ok, 4 old")
    }

    func testOneWordForANodeOnEveryPage() throws {
        let when = HumanNaming.dayOrTime(old, now: now)
        for (state, word) in [("away", "Asleep"), ("old", "No answer"), ("refused", "Refused"), ("unread", "Not read yet"), ("x", "Not known")] {
            let store = try store(asleep(state, "x"), calm: true), node = try XCTUnwrap(store.nodeJobs.others.first)
            XCTAssertFalse(node.isUp)
            XCTAssertEqual([node.stateWord, node.setup(mini: "1.4.0").word], [word, word], "it had the version of the Mini")
        }
        let silent = try XCTUnwrap(store([gateway: ["reason": "no_answer", "as_of": old]]).nodeJobs)
        XCTAssertEqual(silent.others.last?.stateWord, "Up at \(when)")
        XCTAssertEqual([silent.upText, silent.pickedText], ["3 up, 1 up at \(when)", "4 machines, 1 up at \(when)"])
        XCTAssertEqual(try store(["build-mini": ["runner": ["state": "ready", "connected": false]]]).nodeJobs.others[1].dotTone, .warn)
        for version in ["unknown", "", "dev"] {
            let air = try XCTUnwrap(store(["air": ["cli_version": version]]).nodeJobs.others.first)
            XCTAssertEqual(air.setup(mini: version).word, "Not known", version)
            XCTAssertNil(air.setup(mini: "1.4.0").command)
        }
        XCTAssertEqual(try store().nodeJobs.others.first?.setup(mini: "unknown").word, "Not known")
    }

    func testNodesWithoutTheirJobsSayWhy() throws {
        let store = try store(calm: true)
        var report = try object("fleet.json")
        (report["groups"], report["errors"]) = (NSNull(), ["tailscale is silent"])
        store.fleet = try decode(report)
        XCTAssertEqual(store.nodeJobs.answerLines.map(\.text), ["Tailscale is silent."])
        XCTAssertEqual(store.nodeJobs.pickedText, "4 machines, last read failed")
        XCTAssertEqual(verdict(store), OverviewVerdict(look: .gap, title: "Nothing failed, the jobs of the machines could not be read", lead: nil))
    }

    func testNoKeyOfTheNodesOpensAsALog() {
        for name in ["fleet-connect-token", "fleet-hub-token", "fleet-watch-key"] { XCTAssertTrue(HostActions.isProtectedPath("/Users/noa/.config/minihost/\(name)"), name) }
    }

    func testAWrongPartNeverDropsTheNode() throws {
        for part in ["load", "disks", "runner", "cli_version", "as_of", "reason", "alive"] {
            let store = try store(["air": [part: ["x": 1]]], failed: true)
            XCTAssertEqual(store.fleet?.broken, [], part)
            XCTAssertEqual(store.menuPresentation.warnings.map(\.text), ["1 job failed on Air"], part)
        }
        XCTAssertEqual(try store(["air": ["cli_version": 7]]).nodeJobs.others.first?.setup(mini: "1.4.0").word, "Not known")
        for id in ["air", gateway] {
            for part in ["reason", "alive"] {
                let store = try store([id: [part: 7]], calm: true), node = try XCTUnwrap(store.nodeJobs.others.first { $0.id == id })
                XCTAssertEqual(node.stateWord, "Not known", "\(id) \(part)")
                XCTAssertEqual(verdict(store).title, "Nothing failed, \(node.name) is not known")
                XCTAssertNotNil(node.line)
            }
        }
        XCTAssertEqual(try store([gateway: ["read_at": 7]], calm: true).nodeJobs.others.count, 3)
        XCTAssertEqual(verdict(try store([gateway: ["reason": 7, "alive": false]], calm: true)).look, .attention, "its last word was down")
        let broken = try store(["air": ["state": 7]], calm: true).nodeJobs
        XCTAssertEqual([broken.upText, broken.pickedText], ["3 up, 1 not known", "4 machines, 1 not known"])
        XCTAssertEqual(broken.nodeCount, 4, "the head of Overview has it too")
    }

    func testNeedsYouOfANodeThatIsNotKnownIsNotGreen() throws {
        let when = HumanNaming.dayOrTime(old, now: now)
        func title(_ id: String, _ changes: [String: Any]) throws -> String? { try store([id: changes], picked: id).nodeJobs.nothingNeeded?.title }
        XCTAssertEqual(try title(gateway, [:]), "Nothing on Work gateway needs you")
        XCTAssertEqual(try title(gateway, ["alive": false]), "Work gateway is down")
        XCTAssertEqual(try title(gateway, ["alive": false, "reason": "no_answer", "as_of": old]), "Work gateway was down at \(when)")
        XCTAssertEqual(try title(gateway, ["alive": NSNull()]), "Work gateway is not known")
        XCTAssertEqual(try title("air", ["state": "old"]), "Air did not answer")
        XCTAssertEqual(try title("air", ["state": "away"]), "Air is asleep")
        XCTAssertNil(try store().nodeJobs.nothingNeeded)
        let other = try store(["air": ["state": 7]], picked: gateway, calm: true)
        XCTAssertEqual(other.nodeJobs.nothingNeeded?.title, "Nothing on Work gateway needs you", "the damaged record is the one of the Air")
        XCTAssertEqual(verdict(other).look, .healthy)
        let unknown = try store(["build-mini": ["runner": ["state": "ready", "connected": true]]], picked: "air", calm: true)
        var report = try object("fleet.json")
        report["groups"] = [["id": "x", "title": "X", "rows": [["key": "air/x", "node": "air", "job": ["id": 7]]]]]
        unknown.fleet = try decode(report)
        XCTAssertEqual(unknown.nodeJobs.nothingNeeded?.title, "Nothing on Air needs you", "a job without a result is on Jobs")
        XCTAssertEqual(try store([gateway: ["alive": false]], picked: "air", calm: true).nodeJobs.nothingNeeded?.isKnown, true)
    }

    func testNeedsYouOfAllNodesIsGreenOnlyWithEveryAnswer() throws {
        func card(_ changes: [String: [String: Any]]?, trouble: Bool = false, picked: String? = nil) throws -> (title: String, text: String, isKnown: Bool)? {
            let store = try store(changes, picked: picked, calm: true)
            if trouble { for _ in 0 ..< 2 { store.fleetTrouble.ended(CLIError("x", exitCode: 124, kind: .timedOut), hadNodes: true) } }
            XCTAssertEqual(store.needsYou.count, 0)
            return store.nodeJobs.nothingNeeded
        }
        XCTAssertNil(try card([:]), "the green words of today")
        XCTAssertNil(try card(nil), "one Mac")
        for changes in [[:], nil] as [[String: [String: Any]]?] {
            let failed = try XCTUnwrap(card(changes, trouble: true))
            XCTAssertEqual([failed.title, failed.text], ["The machines could not be read", "Nobody can say now if a machine needs you."])
            XCTAssertFalse(failed.isKnown)
        }
        XCTAssertEqual(try card(["air": ["state": 7]])?.title, "Air could not be read")
        XCTAssertEqual(try card(asleep("old", "x"))?.title, "Air did not answer")
        XCTAssertNil(try card([:], trouble: true, picked: "mini"), "that page is about the Mini")
    }

    func testAPageHasOnlyTheWarningsOfItsNodes() throws {
        let changes: [String: [String: Any]] = [gateway: ["alive": false]]
        func look(_ picked: String?) throws -> OverviewVerdict.Look { verdict(try store(changes, picked: picked, calm: true)).look }
        XCTAssertEqual(try [nil, gateway].map(look), [.attention, .attention])
        XCTAssertEqual(try ["air", "build-mini", "mini"].map(look), [.healthy, .healthy, .healthy])
    }

    func testACommandIsSafeWhateverTheNameIs() throws {
        XCTAssertEqual(HostActions.shellQuoted("it's a; b"), #"'it'\''s a; b'"#)
        XCTAssertEqual(OpenChange(code: "unfinished_tx_exists", error: "run: minihost rollback x", helper: "/Users/noa/o'neil/a b/minihost")?.command, #"'/Users/noa/o'\''neil/a b/minihost' rollback x"#)
        let id = "a'b; touch x"
        for changes in [["state": "refused", "reason": "cli_missing"], ["cli_version": "1.3.0"]] {
            let node = try XCTUnwrap(store(["air": changes.merging(["id": id]) { $1 }]).nodeJobs.others.first)
            XCTAssertEqual(node.setup(mini: "1.4.0").command, #"'/bin/ls' fleet push 'a'\''b; touch x' --apply"#)
        }
    }

    func testABuildOfTheSameVersionIsNotOlder() throws {
        func setup(_ own: String, _ mini: String) throws -> (text: String, word: String, command: String?) { try XCTUnwrap(store(["air": ["cli_version": own]]).nodeJobs.others.first).setup(mini: mini) }
        for (own, mini) in [("1.4.0", "1.4.0-modified"), ("1.4.0-modified", "1.4.0"), ("1.4.0-rc1", "1.4.0"), ("1.4.0-rc1", "1.4.0-rc2"), ("20261221.135800-07515b2a3", "20261221.135800-ffff")] {
            XCTAssertEqual(try setup(own, mini).word, "CLI differs", own)
            XCTAssertNil(try setup(own, mini).command, own)
        }
        XCTAssertEqual(try setup("1.9.0", "1.10.0").word, "CLI is older")
        XCTAssertNotNil(try setup("20261220.235959-a", "20261221.135800-b").command)
    }

    func testTheHeadHasTheWordOfTheRow() throws {
        let late = "2026-12-21T13:30:00Z"
        for changes in [["alive": false, "reason": "no_answer", "as_of": old], ["alive": false, "read_at": late, "as_of": old], ["read_at": late, "as_of": old], ["reason": "no_answer", "as_of": old], ["reason": "no_answer", "as_of": NSNull()], ["alive": false, "reason": "no_answer", "as_of": NSNull()], ["reason": "watch_key_refused"], ["alive": NSNull()], ["alive": false]] as [[String: Any]] {
            let nodes = try store([gateway: changes]).nodeJobs, word = try XCTUnwrap(nodes.others.last).stateWord.lowercased()
            XCTAssertEqual([nodes.upText, nodes.pickedText], ["3 up, 1 \(word)", "4 machines, 1 \(word)"])
        }
    }

    func testAPageWithoutJobsIsNotGreen() throws {
        XCTAssertEqual(verdict(try store(["build-mini": ["runner": NSNull()]], picked: "build-mini", calm: true)), OverviewVerdict(look: .gap, title: "build-mini is not known", lead: nil))
        let empty = try store(picked: "air", calm: true)
        var report = try object("fleet.json")
        report["groups"] = [[String: Any]]()
        empty.fleet = try decode(report)
        XCTAssertEqual(verdict(empty), OverviewVerdict(look: .gap, title: "Nothing failed, Air sent no jobs", lead: nil))
        XCTAssertFalse(empty.nodeJobs.health.isAllOK)
        XCTAssertTrue(try store(picked: "air", calm: true).nodeJobs.health.isAllOK)
    }

    func testTheMenuHeadHasWholeFacts() throws {
        let down: [String: [String: Any]] = [gateway: ["alive": false]], when = HumanNaming.dayOrTime(old, now: now)
        XCTAssertEqual(try store(down, failed: true).menuPresentation.statusHeadline, "3 checks failed, Work gateway is down, and 1 more", "a failed check has no row of its own")
        XCTAssertEqual(try store(down, failed: true, calm: true).menuPresentation.statusHeadline, "Work gateway is down, 1 job failed on Air", "good news is not one more")
        XCTAssertEqual(try store([gateway: ["alive": false, "reason": "no_answer", "as_of": old]]).menuPresentation.warnings.map(\.text), ["Work gateway was down at \(when)"])
        let warnings = [NodeWarning(id: "a", text: "A"), NodeWarning(id: "b", text: "B")], calm = try store(calm: true)
        func head(_ status: CLIStatusSnapshot?, _ error: CLIError? = nil, isOld: Bool = false) -> String { MenuPresentation.build(status: status, error: error, isOld: isOld, now: now).with(warnings).statusHeadline }
        XCTAssertEqual(head(calm.status, isOld: true), "Old numbers, last read \(HumanNaming.dayOrTime(calm.status?.checkedAt, now: now)), A, and 1 more")
        XCTAssertEqual(head(nil, CLIError("x")), "Mini Host could not read this Mac, A, and 1 more")
        XCTAssertEqual(head(calm.status), "A, B")
        // Its failed job has a row in the menu.
        let status: CLIStatusSnapshot = try decode(object("status.json").merging(["checks": try XCTUnwrap((object("states/pages-calm.json")["status"] as? [String: Any])?["checks"])]) { $1 })
        XCTAssertEqual(head(status), "A, B, and 1 more")
        XCTAssertFalse(MenuPresentation.build(status: status).problemGroups.isEmpty)
    }

    // MARK: - the notes of the review

    func testACommandThatBreaksSaysSoTheSecondTime() {
        for error in [CLIError("x", exitCode: 124, kind: .timedOut), CLIError("x", exitCode: 9)] {
            var trouble = FleetTrouble()
            trouble.ended(error, hadNodes: true)
            XCTAssertNil(trouble.text, "the next one can work")
            trouble.ended(error, hadNodes: true)
            XCTAssertEqual(trouble.text, error.timedOut ? "The command took too long, 2 times in a row." : "The command stopped early, 2 times in a row.")
            trouble.ended(nil, hadNodes: true)
            XCTAssertNil(trouble.text)
            trouble.ended(error, hadNodes: true)
            XCTAssertNil(trouble.text, "in a row")
        }
        var older = FleetTrouble()
        for _ in 0 ..< 3 { older.ended(CLIError("not in this build", exitCode: 2), hadNodes: false) }
        XCTAssertNil(older.text)
    }

    /// Tailscale is off, so the CLI cannot tell which Mac this is, and ends with 2.
    func testAMacThatIsAloneHasNoLineAboutNodes() async throws {
        let refused = #"{"schema_version":1,"checked_at":"x","nodes":[],"groups":[],"errors":["cannot tell if this is the primary host"]}"#
        let status = String(decoding: try JSONSerialization.data(withJSONObject: object("status.json")), as: UTF8.self)
        for hasNodes in [false, true] {
            let cli = HeldCLI(), preferences = AppPreferences(defaults())
            defer { cli.releaseAll() }
            preferences.hasNodes = hasNodes
            let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), preferences: preferences)
            func until(_ done: () -> Bool) async { for _ in 0 ..< 500 where !done() { try? await Task.sleep(nanoseconds: 10_000_000) } }
            store.refreshAll()
            await until { cli.count("status", "--timeout") == 1 }
            cli.answer("status", "--timeout", nth: 0, status)
            await until { cli.count("--last") == 1 }
            cli.answer("--last", nth: 0, exit: 2, refused)
            await until { cli.count("--mini-status") == 1 }
            cli.answer("--mini-status", nth: 0, exit: 2, refused)
            await until { !store.isReadingFleet }
            XCTAssertNotNil(store.fleetTrouble.text)
            XCTAssertEqual(store.nodeJobs.lines.count, hasNodes ? 1 : 0)
        }
    }

    func testTheSidebarDoesNotSayAllUpNextToATrouble() throws {
        let fleet = try store().fleet, status: CLIStatusSnapshot = try decode(object("status.json"))
        XCTAssertEqual(NodeJobs(status, fleet, now: now).pickedText, "4 machines")
        XCTAssertEqual(NodeJobs(status, fleet, now: now, error: "x").pickedText, "4 machines, last read failed")
        XCTAssertEqual(try store([gateway: ["reason": "watch_key_refused"]]).nodeJobs.pickedText, "4 machines, 1 refused")
    }

    func testTheStripSaysAtLeastWhenRunsAreMissing() throws {
        func text(_ file: String) throws -> String? {
            let state = try object("states/\(file).json"), changes = try XCTUnwrap(state["status"] as? [String: Any])
            let status: CLIStatusSnapshot = try decode(object("status.json").merging(changes) { _, new in new })
            return DayStrip(status, now: try XCTUnwrap(JobRunFormatting.parseDate(state["now"] as? String)), isOld: false)?.runsText
        }
        let whole = try XCTUnwrap(text("today-normal"))
        XCTAssertFalse(whole.contains("at least"))
        XCTAssertEqual(try text("today-cut"), "at least \(whole)")
    }
}
