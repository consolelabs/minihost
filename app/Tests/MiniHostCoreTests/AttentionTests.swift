import Foundation
@testable import MiniHostCore
import XCTest

/// The number in the menu bar, the rows of the menu, the sidebar and Overview are one list.
final class AttentionTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")

    private struct Scene { let list: AttentionList, expected: Int, page: NetGroup, wifi: Set<String>, needsYou: NeedsYouList, jobs: NodeJobs }

    private func object(_ name: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name)
    }

    private func scene(_ file: String) throws -> Scene {
        let state = try object("states/" + file)
        func read<T: CLIReport>(_ key: String, _ base: String) throws -> T? {
            if state[key] is NSNull { return nil }
            let whole = try object(base).merging(state[key] as? [String: Any] ?? [:]) { $1 }
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole))
        }
        let status: CLIStatusSnapshot? = try read("status", "status.json"), topology: CLITopologyReport? = try read("topology", "topology.json")
        let devices: CLIDeviceListReport? = try read("devices", "device-list.json"), plan: CLIPlanReport? = try read("plan", "plan.json")
        let preview: CLIApplyResult? = try read("applyDryRun", "apply-dry-run.json"), fleet: CLIFleetReport? = state["fleet"] == nil ? nil : try read("fleet", "fleet.json")
        let now = try XCTUnwrap(JobRunFormatting.parseDate(state["now"] as? String ?? status?.checkedAt ?? topology?.generatedAt ?? "2026-12-21T13:58:05Z"))
        let jobs = NodeJobs(status, fleet, now: now), network = NetworkAttentionSummary.evaluate(topology: topology, devices: devices, status: status, now: now)
        let needsYou = NeedsYouList(status: status, plan: plan, applyDryRun: preview, topology: topology, change: ChangeState.of(preview).change, nodes: jobs.others)
        let group = MoreRows.group(ThingsHome(), topology?.network, devices, status?.tailnet ?? [], jobs, reads: HostReads(status: status, topology: topology, devices: devices), now: now)
        // Counted here in the old way, so the list cannot agree with itself only.
        return Scene(
            list: AttentionList(jobs, network: network, needsYou: needsYou, now: now),
            expected: jobs.everyRow.filter(\.isProblem).count + network.issueCount + needsYou.count, page: group,
            wifi: Set(["internet", "router"] + (topology?.network?.mesh.nodes ?? []).map { "point:\($0.id)" }), needsYou: needsYou, jobs: jobs
        )
    }

    private func files() throws -> [String] { try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter { $0.hasSuffix(".json") }.sorted() }

    func testTheNumberIsTheRowsInEveryState() throws {
        var most = 0
        for file in try files() {
            let scene = try scene(file), list = scene.list
            XCTAssertEqual(list.count, scene.expected, file)
            XCTAssertEqual(list.count, (AppSection.pages + [.home, .needsYou]).reduce(0) { $0 + list.count(in: $1) }, "\(file): the pages add up to the number")
            XCTAssertEqual(Set(list.rows.map(\.id)).count, list.count, "\(file): a click must know its row")
            most = max(most, list.count)
        }
        XCTAssertGreaterThan(most, 3)
    }

    func testEachRowSaysWhatItIsAndLeadsToARowOfItsPage() throws {
        for file in try files() {
            let scene = try scene(file)
            for row in scene.list.rows {
                XCTAssertFalse(row.title.isEmpty, "\(file): \(row)")
                XCTAssertNil(row.title.range(of: #"\b(so|com)\.[a-z]+\.|_|^/|, /"#, options: .regularExpression), "\(file): raw words in \(row.title)")
                switch row.section {
                case .jobs: XCTAssertTrue(scene.jobs.rows.contains { $0.id == row.id }, "\(file): \(row.id)")
                case .network: XCTAssertTrue(scene.wifi.contains(row.id) || NetworkIssue.row(of: row.id) == "more" || scene.page.more.contains { $0.id == row.id }, "\(file): \(row.id)")
                default: XCTAssertTrue(scene.needsYou.items.contains { $0.id == row.id }, "\(file): \(row.id)")
                }
            }
        }
    }

    private func menu(_ file: String) throws -> [String] { try scene(file).list.rows.map(\.menuTitle) }

    /// Only a row about another machine says where it is. The app runs on the Mini.
    func testTheMenuNamesOnlyAnotherMachine() throws {
        XCTAssertEqual(try menu("pages-menu.json"), ["Photo check failed", "Upkeep failed, Air", "Caddy apply waits for your password", "The disk of this Mac is 88% full", "TimeMachine is 88% full"])
        for file in try files() {
            let scene = try scene(file), others = scene.jobs.others.map(\.name)
            for row in scene.list.rows {
                let title = row.menuTitle, isOther = scene.jobs.rows.first { $0.id == row.id }.map { $0.node != .mini } ?? (scene.needsYou.items.first { $0.id == row.id }?.machine != nil)
                XCTAssertFalse(title.hasSuffix(", Mini") || title.hasSuffix(", Mac mini"), "\(file): \(title)")
                if isOther { XCTAssertFalse(title.localizedCaseInsensitiveContains("this Mac"), "\(file): \(title)") }
                for name in others { XCTAssertLessThan(title.components(separatedBy: name).count, 3, "\(file): \(title) names \(name) twice") }
            }
        }
    }

    /// The second line says what a press shows, in few words, and no row is without it.
    func testEachRowOfTheMenuSaysWhatAPressShows() throws {
        XCTAssertEqual(try scene("pages-menu.json").list.rows.map(\.hint), ["Show what happened", "Show what happened", "Show the script", "Show what to do", "Show what to do"])
        XCTAssertEqual(NeedsYouItem(id: "a", kind: .prepared, title: "", subtitle: "").menuHint, "Show the steps")
        for file in try files() {
            for row in try scene(file).list.rows {
                XCTAssertTrue(row.hint.hasPrefix("Show ") && row.hint.count < 26, "\(file): \(row.hint)")
                XCTAssertEqual(row.hint == "Show it in Network", row.section == .network, "\(file): \(row.id)")
                // No word about a log: a job can have none, or one that was cleaned up.
                XCTAssertEqual(row.hint == "Show what happened", row.section == .jobs, "\(file): \(row.id)")
            }
        }
    }

    func testASentenceThatNamesItsMachineSaysItOnce() throws {
        XCTAssertEqual(try menu("nodes-refused.json"), ["Photo check failed", "The key of Air changed", "Caddy apply waits for your password", "The disk of this Mac is 88% full", "TimeMachine is 88% full"])
        func title(_ title: String, _ machine: String?) -> String { AttentionRow(id: "x", section: .jobs, title: title, machine: machine).menuTitle }
        XCTAssertEqual(title("The Air has a new key", "Air"), "The Air has a new key")
        XCTAssertEqual(title("Airflow failed", "Air"), "Airflow failed, Air", "only a whole word is the name")
        XCTAssertEqual(title("Photo check failed", nil), "Photo check failed")
    }

    /// The network of Noa with some parts changed, in the menu and on the page.
    private func network(wan: String = "up", delay: Double? = 29, dns: String = "ok", mesh: [String: Any] = [:]) throws -> (menu: [NetworkIssue], page: [NetRow], line: PageLine?, map: CLITopologyReport) {
        var whole = try object("topology.json"), net = try XCTUnwrap(whole["network"] as? [String: Any])
        func set(_ part: String, _ values: [String: Any]) { net[part] = (net[part] as? [String: Any] ?? [:]).merging(values) { $1 } }
        set("wan", ["state": wan]); set("dns", ["verdict": dns]); set("mesh", mesh)
        set("latency", ["cloudflare_1_1_1_1_ms": delay ?? NSNull(), "preferred_derp_ms": NSNull()] as [String: Any])
        whole["network"] = net
        let map = try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: whole))
        let now = try XCTUnwrap(JobRunFormatting.parseDate(map.generatedAt))
        var home = ThingsHome()
        let ports = try Data(contentsOf: folder.appendingPathComponent("noa/ports.certificate.json"))
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: ports), exitCode: 0)), of: .ports, now: now)
        home = WaysIn.home(home, map: map, track: nil, readEvery: 60)
        let page = WaysIn.page(home, map: map, asked: true, mac: "Mac mini", now: now)
        return (NetworkAttentionSummary.evaluate(topology: map, devices: nil, status: nil, now: now).issues, page.groups.flatMap(\.rows), NetworkTrouble.line(topology: map, status: nil, offlineSince: nil, now: now), map)
    }

    func testTheMenuSaysNoInternetOnlyWhenNothingAnswers() throws {
        let silent = try network(wan: "down", delay: nil)
        XCTAssertEqual(silent.menu.map(\.title), ["This Mac has no internet"])
        XCTAssertTrue(silent.line?.lead.hasPrefix("No internet since") == true)

        let noAddress = try network(wan: "down")
        XCTAssertEqual(noAddress.menu, [], "the internet answers, and nobody has to do a thing")
        XCTAssertNil(noAddress.line)
        XCTAssertEqual(noAddress.page.first { $0.id == "internet" }?.state, .init(word: "Not read", tone: .muted), "the page asks for no look either")

        func later(_ isUp: Bool) throws -> CLIStatusSnapshot {
            try JSONDecoder().decode(CLIStatusSnapshot.self, from: JSONSerialization.data(withJSONObject: object("status.json").merging(["internet_up": isUp, "checked_at": "2027-01-01T00:00:00Z", "read_at": ["internet": "2027-01-01T00:00:00Z"]]) { $1 }))
        }
        for old in [try network(wan: "up").map, noAddress.map] {
            let lost = old.with(try later(false)).network
            XCTAssertEqual(lost?.wan.state, "down")
            XCTAssertEqual(lost?.internet, .silent, "the delay of an older map is no answer of now")
        }
        XCTAssertEqual(noAddress.map.with(try later(true)).network, noAddress.map.network, "it answers, and the address is still not read")
        XCTAssertEqual(silent.map.with(try later(true)).network?.wan.state, "up")

        let noLink = try network(wan: "degraded")
        XCTAssertEqual(noLink.menu.map(\.title), ["The router says that it has no internet link"])
        XCTAssertEqual(noLink.page.first { $0.id == "internet" }?.state?.tone, .warn)
        XCTAssertEqual(try network(wan: "").menu, [], "nobody read it")
    }

    func testARouterThatWasNotReadIsNoBadDNS() throws {
        let notRead = try network(dns: "unreachable", mesh: ["state": "blind", "reason": "the router script timed out", "nodes": [Any]()])
        XCTAssertEqual(notRead.menu, [], "nobody has to do a thing, and the page says Not read")
        XCTAssertNil(notRead.line)
        XCTAssertEqual(try network(dns: "unreachable").menu, [], "the page says Not read")
        XCTAssertEqual(try network(dns: "upstream-failing").menu.map(\.id), ["more:dns"])
        XCTAssertEqual(try network(mesh: ["state": "blind", "nodes": [Any]()]).menu.map(\.title), ["The router is not answering"])
    }

    func testAPointOnACableIsNeverWeak() throws {
        func point(_ backhaul: String) -> [String: Any] {
            ["nodes": [["alias": "Attic", "role": "node", "online": true, "backhaul": backhaul, "rssi_dbm": -88, "signal_grade": "weak", "firmware": "1", "update_pending": false, "online_clients": 4] as [String: Any]]]
        }
        XCTAssertEqual(try network(mesh: point("wired")).menu, [])
        XCTAssertEqual(try network(mesh: point("5G wireless")).menu.map(\.title), ["Wi-Fi point Attic has a weak signal"])
        let map = try network(mesh: point("wired")).page.first { $0.id.hasPrefix("point:") }
        XCTAssertEqual(map?.state?.tone, .ok)
    }

    private func step(_ action: String, _ subject: String, _ command: String = "") throws -> NeedsYouItem {
        let raw = #"{"id":"s","target":"x","action":"\#(action)","subject":"\#(subject)","summary":"/ is 84% used (threshold <80%)","privilege":"human_gate","rollback_kind":"none","requires_bootout":false,"command_hint":"\#(command)"}"#
        let step = try JSONDecoder().decode(CLIPlanStep.self, from: Data(raw.utf8))
        return NeedsYouItem.of(step, disk: nil)
    }

    func testAStepSaysWhatWhyAndTheNextStep() throws {
        defer { HostNames.current = HostNames() }
        XCTAssertEqual(try step("reclaim_internal_disk", "/", "/x/clean").subtitle, "A full disk stops updates, backups and jobs. Copy the command and run it in Terminal.")
        HostNames.current = HostNames(say: ["note.disk": "Cleaning runs by itself at 04:00."])
        XCTAssertEqual(try step("reclaim_internal_disk", "/", "/x/clean").subtitle, "A full disk stops updates, backups and jobs. Cleaning runs by itself at 04:00.")
        XCTAssertEqual(try step("reclaim_internal_disk", "/").title, "The disk of this Mac is 84% full")
        XCTAssertEqual(try step("update_job", "so.console.minihost.backup").title, "Backup waits for an update")
        XCTAssertEqual(try step("some_new_action", "/x").title, "A step on this Mac waits for you")
    }

    /// Each step that the planner can leave to a person has words of its own.
    func testEveryActionOfThePlannerHasWords() throws {
        let planner = folder.deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("internal/planner/plan.go")
        let source = try String(contentsOf: planner, encoding: .utf8)
        let actions = Set(source.components(separatedBy: "Action: \"").dropFirst().map { String($0.prefix { $0 != "\"" }) })
        XCTAssertGreaterThan(actions.count, 10)
        for action in actions { XCTAssertNotEqual(try step(action, "x").title, "A step on this Mac waits for you", action) }
    }
}
