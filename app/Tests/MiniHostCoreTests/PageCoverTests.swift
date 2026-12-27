import Foundation
@testable import MiniHostCore
import XCTest

final class PageCoverTests: UTCTestCase {
    private let now = Date(timeIntervalSince1970: 1_797_901_320)
    private func clock(_ iso: String) -> String { HumanNaming.dayOrTime(iso, now: now) }

    private func json(_ name: String) throws -> [String: Any] {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "Fixtures", withExtension: nil)).appendingPathComponent(name)
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    private func decode<T: CLIReport>(_ object: [String: Any]) throws -> T {
        try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
    }

    // MARK: - before the first answer

    func testAPageWithNoAnswerNeverLooksHealthy() throws {
        let nothingRead = HostReads()
        let pages = AppSection.pages.filter { (page: AppSection) in !page.isWide }
        XCTAssertTrue(pages.allSatisfy { nothingRead.cover(for: $0) == .reading })
        let failed = HostReads(errors: [.status: CLIError("x", exitCode: 2), .topology: CLIError("x", exitCode: 2)])
        XCTAssertTrue(pages.allSatisfy { failed.cover(for: $0) == .nothing })
        XCTAssertTrue(pages.allSatisfy { failed.line(for: $0, now: now) != nil }, "an empty page says why")
        let noHelper = HostReads(errors: [.status: CLIError("x", exitCode: 127, kind: .missing)])
        XCTAssertEqual(noHelper.cover(for: .jobs), .noHelper)

        let status = HostReads(status: try decode(json("status.json")), errors: [.status: CLIError("x", kind: .missing)])
        XCTAssertNil(status.cover(for: .jobs), "old numbers stay")
        XCTAssertEqual(status.cover(for: .network), .reading)
        XCTAssertTrue(try XCTUnwrap(status.line(for: .overview, now: now)).text.hasPrefix("Mini Host cannot find its helper."))
    }

    func testAMissingHelperIsToldApartFromAHelperThatFailed() {
        struct Fails: CommandRunning {
            func run(_: String, args _: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { CommandOutput(exitCode: 127, stdout: "", stderr: "no such file") }
        }
        func kind(_ path: String) -> CLIError.Kind? {
            guard case .failure(let error) = MinihostCLIClient(binaryPath: path, configPath: nil, home: "/tmp", runner: Fails()).fetchStatus() else { return nil }
            return error.kind
        }
        XCTAssertEqual(kind("/no/such/minihost"), .missing)
        XCTAssertEqual(kind("/bin/ls"), .stopped)
        // The real runner, with a program that is not there.
        guard case .failure(let real) = MinihostCLIClient(binaryPath: "/no/such/minihost", configPath: nil, home: "/tmp", runner: SystemProcessRunner()).fetchStatus() else { return XCTFail("nothing ran") }
        XCTAssertEqual(real.kind, .missing)
        guard case .refused(let why) = SheetEnd.apply(.failure(CLIError("Mini Host cannot find its helper", exitCode: 127, kind: .missing)), now: now) else { return XCTFail("a missing CLI ran nothing") }
        XCTAssertEqual(why.lead, "Nothing ran.")
        XCTAssertEqual(MinihostCLIClient.searchedPlaces(environment: [:]).count, 4)
        XCTAssertEqual(MinihostCLIClient.searchedPlaces(environment: ["MINIHOST_CLI_PATH": "/x"]), ["/x"])
    }

    /// A very busy Mac: the CLI answers in time, and some of its probes do not.
    func testAnAnswerWithSilentProbesIsNotComplete() throws {
        let full = HostReads(status: try decode(json("status.json")), topology: try decode(json("topology.json")))
        let at = try XCTUnwrap(JobRunFormatting.parseDate(full.topology?.generatedAt))
        XCTAssertNil(full.line(for: .network, now: at))
        var status = try json("status.json"), map = try json("topology.json")
        status["errors"] = ["mini-jobs --json failed", "disk-link-check probe failed"]
        status["checks"] = ["passes": [String](), "failures": [String]()]
        map["errors"] = ["disk-link-check probe failed"]
        let part = HostReads(status: try decode(status), topology: try decode(map))
        XCTAssertEqual(part.line(for: .network, now: at), PageLine(kind: .broken, lead: "The last check is not complete.", text: "2 probes did not answer, so numbers here can be missing or wrong."))
        XCTAssertEqual(part.status?.checks.pillText, "Not read", "no check at all is not a pass")
        XCTAssertEqual(CLIChecksResult(passes: ["a"], failures: ["b"]).pillText, "1 / 2 pass")
    }

    // MARK: - one bad record

    func testOneBadJobDoesNotHideTheOthers() throws {
        var object = try json("status.json")
        var groups = try XCTUnwrap(object["groups"] as? [[String: Any]])
        let before: CLIStatusSnapshot = try decode(object)
        var rows = try XCTUnwrap(groups[0]["rows"] as? [Any])
        rows.insert(["id": "user:broken"], at: 0)
        rows.append("not a record")
        groups[0]["rows"] = rows
        object["groups"] = groups
        let after: CLIStatusSnapshot = try decode(object)
        XCTAssertEqual(after.groups.map(\.rows), before.groups.map(\.rows))
        XCTAssertEqual(after.groups[0].unreadable, 2)
        XCTAssertTrue(HumanNaming.jobsSubtitle(after).hasSuffix(", 2 could not be read"))
        let (old, new) = (MenuPresentation.build(status: before), MenuPresentation.build(status: after))
        XCTAssertEqual(new.healthySystemCount, old.healthySystemCount - 1, "a system with an unreadable job is not healthy")
        XCTAssertEqual(new.totalJobCount, old.totalJobCount + 2)
        XCTAssertEqual(new.failingJobCount, old.failingJobCount)

        object["groups"] = [["id": "g", "title": "g", "rows": ["x"]]]
        XCTAssertEqual(HumanNaming.jobsSubtitle(try decode(object)), "1 job across 1 system, 1 could not be read")
        XCTAssertEqual(JobsTableNote.of(try decode(object), shown: 0, query: "", filter: nil), .noneReadable)
        object["groups"] = [["id": "g", "title": "g"]]
        XCTAssertThrowsError(try decode(object) as CLIStatusSnapshot, "a system with no job list is still an error")
    }

    /// One healthy job and one unreadable record: every place that says how the jobs are must not say healthy.
    func testNoPlaceCallsAnUnreadableRecordHealthy() throws {
        var object = try json("status.json")
        let groups = try XCTUnwrap(object["groups"] as? [[String: Any]])
        let rows = groups.flatMap { $0["rows"] as? [[String: Any]] ?? [] }
        let good = try XCTUnwrap(rows.first { $0["last_exit_code"] as? Int == 0 && $0["running"] as? Bool == false })
        object["pending_scripts"] = [Any]()
        object["groups"] = [["id": "g", "title": "g", "rows": [good]]]
        let fine: CLIStatusSnapshot = try decode(object)
        object["groups"] = [["id": "g", "title": "g", "rows": [good, "not a record"]]]
        let part: CLIStatusSnapshot = try decode(object)
        let row = try XCTUnwrap(JobTable.groups(part.groups, pending: []).first)
        XCTAssertEqual([row.pillText, row.countText], ["1 not read", "2 jobs"])
        XCTAssertEqual(row.health.state, .notLoaded, "amber, not green")
        XCTAssertEqual(JobTable.groups(fine.groups, pending: []).first?.health.state, .healthy)
        XCTAssertEqual(JobTable.groups(part.groups, pending: [], isFiltered: true).first?.pillText, "Healthy", "a filter shows what it found")

        XCTAssertTrue(MenuPresentation.build(status: fine).health.isHealthy)
        XCTAssertFalse(MenuPresentation.build(status: part).health.isHealthy)
        XCTAssertEqual(MenuPresentation.build(status: part).healthySystemCount, 0)
        XCTAssertEqual(JobHealth(part.groups[0]).ok, 1, "the menu counts healthy jobs, not the rest")
    }

    func testAFailedFirstReadIsNotStillReading() {
        XCTAssertEqual(HumanNaming.jobsSubtitle(nil), "Reading jobs...")
        XCTAssertEqual(HumanNaming.jobsSubtitle(nil, error: CLIError("x", kind: .missing)), "Jobs not read")
        XCTAssertEqual(NeedsYouList().subtitle(failed: true), "Not read")
    }

    // MARK: - logs

    func testALogSaysWhenItWasWritten() throws {
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("mini-host-log-\(UUID().uuidString).log")
        defer { try? FileManager.default.removeItem(at: file) }
        XCTAssertTrue(LogTail.read(path: file.path).isMissing)
        try "one\ntwo\n".write(to: file, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.modificationDate: try XCTUnwrap(JobRunFormatting.parseDate("2026-12-02T05:00:00Z"))], ofItemAtPath: file.path)
        let old = LogTail.read(path: file.path)
        XCTAssertEqual(old.lines, ["one", "two"])
        XCTAssertEqual(old.writtenText(now: now), "Last written 2 Dec")
        XCTAssertNil(old.note(for: .healthy, canRun: true))
        XCTAssertEqual(LogTail(lines: ["x"], writtenAt: now).writtenText(now: now), "Last written \(HumanNaming.clock(now))")
    }

    func testAnUnreadableLogIsNotEmpty() throws {
        try XCTSkipIf(getuid() == 0, "Root can read every file, and a Linux container often runs as root.")
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("mini-host-log-\(UUID().uuidString).log")
        defer { try? FileManager.default.removeItem(at: file) }
        try "one\n".write(to: file, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file.path)
        XCTAssertEqual(LogTail.read(path: file.path).note(for: .healthy, canRun: true), "Mini Host may not read this log file.")
    }

    func testANoteInPlaceOfALog() {
        let gone = LogTail(isMissing: true)
        XCTAssertEqual(gone.note(for: .healthy, canRun: true), "The log file is not there. The job itself is fine. Run it again to make a new log.")
        XCTAssertEqual(gone.note(for: .failed, canRun: false), "The log file is not there.", "a failed job is not fine")
        XCTAssertEqual(LogTail.read(path: nil).note(for: .healthy, canRun: true), "This job has no log.")
        XCTAssertEqual(LogTail(writtenAt: now).note(for: .healthy, canRun: true), "The log is empty.")
    }

    // MARK: - network faults

    private func trouble(_ change: (inout [String: Any]) -> Void = { _ in }, nodesDown: [String] = [], since: String? = nil) throws -> PageLine? {
        var topology = try json("topology.json"), status = try json("status.json")
        var net = try XCTUnwrap(topology["network"] as? [String: Any])
        change(&net)
        topology["network"] = net
        status["tailnet"] = try XCTUnwrap(status["tailnet"] as? [[String: Any]]).map { node in
            node.merging(["running": !nodesDown.contains(node["name"] as? String ?? "")]) { _, new in new }
        }
        return NetworkTrouble.line(topology: try decode(topology), status: try decode(status), offlineSince: since, now: now)
    }

    private func set(_ key: String, _ values: [String: Any]) -> (inout [String: Any]) -> Void {
        { net in net[key] = (net[key] as? [String: Any] ?? [:]).merging(values) { _, new in new } }
    }

    /// Nothing answers, so there is no delay either.
    private func offline(_ net: inout [String: Any]) {
        set("wan", ["state": "down", "isp": "Noa Fiber"])(&net)
        set("latency", ["cloudflare_1_1_1_1_ms": NSNull(), "preferred_derp_ms": NSNull()])(&net)
    }

    func testEachNetworkFaultHasOneLine() throws {
        XCTAssertNil(try trouble())
        let read = clock("2026-12-21T13:58:24Z")
        let offline = try XCTUnwrap(try trouble(offline, since: "2026-12-21T13:10:00Z"))
        XCTAssertEqual(offline.lead, "No internet since \(clock("2026-12-21T13:10:00Z")).")
        XCTAssertTrue(offline.text.hasSuffix("Check the Noa box."))
        let router = try XCTUnwrap(try trouble(set("mesh", ["state": "blind"])))
        XCTAssertEqual(router, PageLine(kind: .unplugged, lead: "The router is not answering, seen at \(read).", text: "Wi-Fi may still work. Internet and tailnet are up."))
        XCTAssertEqual(try trouble(set("mesh", ["state": "blind"]), nodesDown: ["mac-mini"])?.text, "Wi-Fi may still work.")
        XCTAssertNil(try trouble(set("mesh", ["state": "blind", "reason": "not set up on this host"])), "a home without a router script has no trouble")
        let node = try XCTUnwrap(try trouble(nodesDown: ["mac-mini"]))
        XCTAssertTrue(node.lead.hasPrefix("mac-mini is off the tailnet, seen at "))
        XCTAssertEqual(node.text, "1Password Connect and Solar API do not answer there. SSH still works on noa-mini.")
    }

    func testTwoOfflineNodesAreBothNamed() throws {
        let both = try XCTUnwrap(try trouble(nodesDown: ["mac-mini", "noa-mini"]))
        XCTAssertTrue(both.lead.contains("noa-mini"))
        XCTAssertTrue(both.lead.contains(" are off the tailnet, seen at "), both.lead)
        XCTAssertFalse(both.text.contains("SSH still works"))
    }

    func testATunnelThatIsDownSaysWhatItTakesAway() throws {
        func down(_ names: Set<String>) -> (inout [String: Any]) -> Void {
            { net in
                net["tunnels"] = (net["tunnels"] as? [[String: Any]] ?? []).map { tunnel in
                    names.contains(tunnel["name"] as? String ?? "") ? tunnel.merging(["state": "down"]) { _, new in new } : tunnel
                }
            }
        }
        let one = try XCTUnwrap(try trouble(down(["mini-ingress"])))
        XCTAssertTrue(one.lead.hasPrefix("Tunnel mini-ingress is down, seen at "))
        XCTAssertEqual(one.text, "3 public addresses do not answer. The other 2 tunnels are up.")
        let two = try XCTUnwrap(try trouble(down(["mini-ingress", "mini-wiki"])))
        XCTAssertTrue(two.lead.hasPrefix("2 tunnels are down"))
        XCTAssertEqual(two.text, "4 public addresses do not answer. The other tunnel is up.")
        // No internet explains the tunnels, so it is the one line.
        XCTAssertTrue(try XCTUnwrap(try trouble { net in down(["mini-ingress"])(&net); self.offline(&net) }).lead.hasPrefix("No internet"))
    }
}
