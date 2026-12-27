import Foundation
@testable import MiniHostCore
import XCTest

final class OldNumbersTests: UTCTestCase {
    private let now = Date(timeIntervalSince1970: 1_797_901_320)
    private func at(_ minutesAgo: Double) -> String { ISO8601DateFormatter().string(from: now.addingTimeInterval(-minutesAgo * 60)) }
    private func clock(_ minutesAgo: Double) -> String { HumanNaming.dayOrTime(at(minutesAgo), now: now) }

    private func fixture<T: CLIReport>(_ name: String, _ changes: [String: Any] = [:]) throws -> T {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "Fixtures", withExtension: nil)).appendingPathComponent(name)
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        object.merge(changes) { _, new in new }
        return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
    }

    /// All five answers, each read `age` minutes ago.
    private func reads(_ ages: [HostPart: Double] = [:], errors: [HostPart: CLIError] = [:]) throws -> HostReads {
        func time(_ part: HostPart) -> String { at(ages[part] ?? 0) }
        return try HostReads(
            status: fixture("status.json", ["checked_at": time(.status)]), topology: fixture("topology.json", ["generated_at": time(.topology)]),
            devices: fixture("device-list.json", ["checked_at": time(.devices)]), plan: fixture("plan.json", ["generated_at": time(.plan)]),
            doctor: fixture("doctor.json", ["checked_at": time(.doctor)]), errors: errors
        )
    }

    private let timedOut = CLIError("x", exitCode: 124, kind: .timedOut)
    private let stopped = CLIError("x", exitCode: 2)

    /// The CLI may keep a slow part of the status. A page then shows the time of that part, and never the time of the answer.
    func testAPageShowsTheTimeOfAKeptPart() throws {
        var reads = HostReads(status: try fixture("status.json", ["checked_at": at(1), "read_at": ["tailnet": at(9), "disk_links": at(7), "steps": at(6), "job_systems": at(3), "checks": at(8)]]))
        XCTAssertEqual([AppSection.overview, .jobs, .setup, .needsYou].map { reads.checkedAt(for: $0) }, [at(9), at(6), at(9), at(1)])
        XCTAssertNil(reads.line(for: .jobs, now: now), "a kept part is not a read that failed")
        reads.errors[.status] = timedOut
        XCTAssertTrue(try XCTUnwrap(reads.line(for: .jobs, now: now)).lead.contains(clock(6)))
        let rows = SetupRow.all(reads, dryRun: nil, change: .unread, hasOthers: false, now: now)
        XCTAssertEqual([SetupRow.Card.storage, .tailnets, .checks].map { card in rows.first { $0.card == card }?.text.contains(clock(card == .storage ? 7 : card == .tailnets ? 9 : 8)) }, [true, true, true])
    }

    // covers: F1 F2 F3 F4 F5 F6 F7 F8
    func testAReadMovesThroughEveryPhase() {
        var track = ReadTrack()
        XCTAssertEqual(track.phase, .empty)
        XCTAssertTrue(track.start())            // F1
        XCTAssertEqual(track.phase, .loading)
        track.end(timedOut)                     // F3
        XCTAssertEqual(track.phase, .empty)
        XCTAssertEqual(track.error, timedOut)

        XCTAssertTrue(track.start())
        track.end(nil)                          // F2
        XCTAssertEqual(track.phase, .fresh)
        XCTAssertNil(track.error)

        XCTAssertTrue(track.start())            // F4
        XCTAssertEqual(track.phase, .refreshing)
        XCTAssertFalse(track.start())           // F5
        XCTAssertEqual(track.phase, .refreshing)
        track.end(stopped)                      // F7
        XCTAssertEqual(track.phase, .stale)

        XCTAssertTrue(track.start())            // F8: the numbers stay old until the read has worked
        XCTAssertEqual(track.phase, .refreshing)
        XCTAssertEqual(track.error, stopped)
        track.end(nil)                          // F6
        XCTAssertEqual(track.phase, .fresh)
    }

    func testNewNumbersHaveNoLine() throws {
        let fresh = try reads()
        for section in AppSection.pages {
            XCTAssertNil(fresh.line(for: section, now: now), section.title)
            XCTAssertNil(HostReads().line(for: section, now: now), "the first read is not a failure")
        }
    }

    func testEachPageNamesWhatIsOldAndWhatIsNot() throws {
        let status = try reads([.status: 12], errors: [.status: timedOut])
        XCTAssertEqual(status.line(for: .jobs, now: now), PageLine(kind: .old, lead: "Jobs are from \(clock(12)), 12 minutes ago.", text: "You can still open logs."))
        XCTAssertEqual(status.line(for: .overview, now: now)?.lead, "These numbers are from \(clock(12)), 12 minutes ago.")
        XCTAssertEqual(status.line(for: .overview, now: now)?.text, "The latest check timed out. Logs and buttons still work.")

        let topology = try reads([.topology: 16], errors: [.topology: timedOut])
        XCTAssertNil(topology.line(for: .jobs, now: now))
        XCTAssertEqual(topology.line(for: .network, now: now), PageLine(
            kind: .old, lead: "Network numbers are from \(clock(16)), 16 minutes ago.", text: "The latest check timed out. Jobs are up to date."
        ))

        let plan = try reads([.plan: 4, .doctor: 4], errors: [.plan: stopped, .doctor: stopped])
        XCTAssertEqual(plan.line(for: .setup, now: now), PageLine(
            kind: .broken, lead: "The plan and the checks are from \(clock(4)), 4 minutes ago.", text: "The last read stopped early. Disks and tailnets are up to date."
        ))
        XCTAssertEqual(plan.line(for: .needsYou, now: now)?.lead, "The manual steps are from \(clock(4)), 4 minutes ago.")
    }

    func testAnAnswerThatCannotBeReadSaysToUpdate() throws {
        let bad = try reads([.topology: 4], errors: [.topology: CLIError("x", kind: .badData)])
        XCTAssertEqual(bad.line(for: .network, now: now), PageLine(
            kind: .broken, lead: "Mini Host could not read the latest network numbers.", text: "These are from \(clock(4)). Update Mini Host if it happens again."
        ))
        let other = try reads([.status: 4], errors: [.status: CLIError("Mini Host is older than its CLI. Install the app again.", kind: .wrongVersion)])
        XCTAssertEqual(other.line(for: .jobs, now: now)?.lead, "Mini Host is older than its CLI. Install the app again.")
        XCTAssertEqual(other.line(for: .jobs, now: now)?.text, "These numbers are from \(clock(4)).")
    }

    func testAPartThatNeverLoadedIsNamed() throws {
        XCTAssertEqual(HostReads(errors: [.status: stopped]).line(for: .jobs, now: now)?.lead, "Mini Host could not read jobs.")
        XCTAssertEqual(HostReads(errors: [.status: stopped]).line(for: .overview, now: now)?.lead, "Mini Host could not read this Mac.")
        var half = try reads([.status: 12], errors: [.status: timedOut, .plan: stopped])
        half.plan = nil
        let line = try XCTUnwrap(half.line(for: .needsYou, now: now))
        XCTAssertEqual(line.lead, "The scripts are from \(clock(12)), 12 minutes ago.")
        XCTAssertTrue(line.text.contains("Mini Host could not read the manual steps."))
    }

    func testNumbersGetOldWithNoErrorToo() throws {
        XCTAssertNil(try reads([.status: 4, .topology: 14]).line(for: .overview, now: now))
        XCTAssertEqual(try reads([.status: 180]).line(for: .jobs, now: now)?.lead, "Jobs are from \(clock(180)), 3 hours ago.")
        XCTAssertEqual(try reads([.topology: 16]).line(for: .network, now: now)?.text, "Jobs are up to date.")
    }

    func testAgesAndDays() {
        XCTAssertEqual([0, 1, 59, 60, 1439, 2880].map { HumanNaming.ago(at($0), now: now) }, ["just now", "1 minute ago", "59 minutes ago", "1 hour ago", "23 hours ago", "2 days ago"])
        XCTAssertEqual(HumanNaming.dayOrTime("2026-12-02T05:00:00Z", now: now), "2 Dec")
        XCTAssertEqual(HumanNaming.dayOrTime("soon", now: now), "--:--")
    }

    func testTheMenuSaysThatNumbersAreOld() throws {
        let status: CLIStatusSnapshot = try fixture("status.json", ["checked_at": at(12)])
        let old = MenuPresentation.build(status: status, error: timedOut, isOld: true, now: now)
        XCTAssertEqual([old.statusHeadline, old.statusSymbol, old.refreshTitle], ["Old numbers, last read \(clock(12))", "clock", "Try Again"])
        XCTAssertTrue(old.hasAlert, "the icon keeps its dot")
        let none = MenuPresentation.build(status: nil, error: stopped)
        XCTAssertEqual([none.statusHeadline, none.refreshTitle], ["Mini Host could not read this Mac", "Try Again"])
        XCTAssertEqual(MenuPresentation.build(status: status, now: now).refreshTitle, "Refresh")
    }

    // MARK: - Needs You

    private func disks(_ full: [String: Int]) throws -> CLITopologyReport {
        let base: CLITopologyReport = try fixture("topology.json")
        return try fixture("topology.json", ["disks": base.disks.map { disk -> [String: Any] in
            ["id": disk.id, "volume": disk.volume, "mount": disk.mount, "tier": disk.tier, "bus": disk.bus, "link": disk.link,
             "owners_enabled": true, "used_pct": full[disk.volume] ?? 10, "ok": true]
        }])
    }

    func testAStepOnlyTheApplyPreviewHasIsOnTheListOnce() throws {
        let noSteps: CLIPlanReport = try fixture("plan.json", ["steps": [Any]()])
        let plan: CLIPlanReport = try fixture("plan.json")
        let preview: CLIApplyResult = try fixture("apply-dry-run.json")
        let only = NeedsYouList(status: nil, plan: noSteps, applyDryRun: preview, topology: nil)
        XCTAssertEqual(only.steps.map(\.title), ["The disk of this Mac is 88% full"])
        XCTAssertEqual(only.steps.first?.kind, .manual(command: "/Users/noa/tools/disk-reclaim"))
        XCTAssertEqual(NeedsYouList(status: nil, plan: plan, applyDryRun: preview, topology: nil).count, 1, "both reads name the same step")
        let gateOnly: CLIApplyResult = try fixture("apply-dry-run.json", ["steps": [Any]()])
        XCTAssertEqual(NeedsYouList(status: nil, plan: noSteps, applyDryRun: gateOnly, topology: nil).count, 1)
    }

    func testAFullDiskIsOnTheListAndCountsOnce() throws {
        let plan: CLIPlanReport = try fixture("plan.json"), noSteps: CLIPlanReport = try fixture("plan.json", ["steps": [Any]()])
        let alone = NeedsYouList(status: nil, plan: noSteps, applyDryRun: nil, topology: try disks(["TimeMachine": 80]))
        XCTAssertEqual(alone.steps.map(\.title), ["TimeMachine is 80% full"])
        XCTAssertEqual(NeedsYouList(status: nil, plan: noSteps, applyDryRun: nil, topology: try disks(["TimeMachine": 79])).count, 0)
        // The plan step and the disk are the same work: one item, and it knows its disk.
        let tailscale: CLIPlanReport = try fixture("plan.json", ["steps": [["id": "s1", "target": "network", "action": "start_tailscale_node", "subject": "mac-mini", "summary": "", "privilege": "human_gate", "rollback_kind": "none", "requires_bootout": false]]])
        XCTAssertEqual(NeedsYouList(status: nil, plan: tailscale, applyDryRun: nil, topology: nil).steps.map(\.title), ["mac-mini is off Tailscale"])

        // Full, then pulled out. The status knows it before the map does.
        let gone: CLIStatusSnapshot = try fixture("status.json", ["checked_at": "2026-12-21T14:00:00Z", "disks": [["id": "timemachine", "volume": "TimeMachine", "bus": "", "link": "", "owners_enabled": false, "mounted": false, "ok": false] as [String: Any]]])
        let pulled = try XCTUnwrap(disks(["TimeMachine": 85]).with(gone).disks.first { $0.volume == "TimeMachine" })
        XCTAssertEqual([pulled.attentionTitle, pulled.levelText], ["TimeMachine is not connected", "Not connected"])
        XCTAssertTrue(pulled.needsAttention)

        let both = NeedsYouList(status: nil, plan: plan, applyDryRun: nil, topology: try disks(["/": 90]))
        XCTAssertEqual(both.count, 1)
        XCTAssertEqual(both.steps.first?.disk?.usedPct, 90)
    }

    /// Time Machine fills its disk on purpose, so the CLI says from where on each disk is too full.
    func testEachDiskHasItsOwnLimit() throws {
        func count(_ used: Int, _ more: [String: Any]) throws -> [String] {
            let disk: [String: Any] = ["id": "timemachine", "volume": "TimeMachine", "mount": "/Volumes/TimeMachine", "tier": "backup", "bus": "USB", "link": "10 Gb/s", "owners_enabled": true, "used_pct": used, "ok": true]
            let map: CLITopologyReport = try fixture("topology.json", ["disks": [disk.merging(more) { $1 }]])
            return NeedsYouList(status: nil, plan: nil, applyDryRun: nil, topology: map).items.flatMap { [$0.title, $0.subtitle] }
        }
        XCTAssertEqual(try count(89, ["max_used_pct": 98]), [])
        XCTAssertEqual(try count(98, ["max_used_pct": 98]), ["TimeMachine is 98% full", "A full disk stops backups and jobs. Make room on it."])
        XCTAssertEqual(try count(71, ["max_used_pct": 70]), ["TimeMachine is 71% full", "A full disk stops backups and jobs. Make room on it."])
        XCTAssertEqual(try count(89, [:]).first, "TimeMachine is 89% full", "an older CLI gives no limit")
        XCTAssertEqual(try count(89, ["max_used_pct": 98, "backup_late": "The last backup is 4 days old"]), ["TimeMachine has no new backup", "The last backup is 4 days old. Open Time Machine in System Settings."])
    }

    func testANoteOfThePlanDoesNotCount() throws {
        let note = ["id": "n1", "target": "jobs", "action": "update_job", "subject": "com.noa.backup", "summary": "x", "privilege": "human_gate", "rollback_kind": "none", "requires_bootout": false] as [String: Any]
        let plan: CLIPlanReport = try fixture("plan.json", ["steps": [Any](), "notes": [note]])
        XCTAssertEqual(NeedsYouList(status: nil, plan: plan, applyDryRun: nil, topology: nil).count, 0)
        XCTAssertFalse(plan.hasFault)
        XCTAssertEqual(plan.shownNotes.map(\.subject), ["com.noa.backup"])
        XCTAssertEqual((try fixture("plan.json") as CLIPlanReport).shownNotes.count, 0, "an older CLI has none")
    }

    func testBadgeMenuAndSubtitleReadTheSameList() throws {
        let list = NeedsYouList(status: try fixture("status.json"), plan: try fixture("plan.json"), applyDryRun: nil, topology: try disks(["TimeMachine": 88]))
        XCTAssertEqual(list.items.map(\.title), ["Caddy apply waits for your password", "The disk of this Mac is 88% full", "TimeMachine is 88% full"])
        XCTAssertEqual(MenuPresentation.build(status: nil, needsYou: list).openNeedsYouCount, list.items.count)
        XCTAssertEqual(list.subtitle(), "1 password script, 2 manual steps")
        XCTAssertEqual(NeedsYouList().subtitle(), "Reading...")
    }

    func testAnEmptyListIsGoodNewsOnlyWhenEveryReportWasRead() throws {
        let status: CLIStatusSnapshot = try fixture("status.json", ["pending_scripts": [Any]()])
        let plan: CLIPlanReport = try fixture("plan.json", ["steps": [Any]()]), preview: CLIApplyResult = try fixture("apply-dry-run-ok.json", ["steps": [Any]()])
        let map = try disks([:])
        func knows(_ list: NeedsYouList) -> [Bool] { [list.count == 0, list.knowsScripts, list.knowsSteps] }
        XCTAssertEqual(knows(NeedsYouList(status: status, plan: plan, applyDryRun: preview, topology: map)), [true, true, true])
        XCTAssertEqual(knows(NeedsYouList(status: status, plan: nil, applyDryRun: preview, topology: map)), [true, true, false])
        XCTAssertEqual(NeedsYouList(status: status, plan: nil, applyDryRun: preview, topology: map).subtitle(), "0 password scripts, manual steps not read")
        XCTAssertEqual(NeedsYouList(status: nil, plan: plan, applyDryRun: preview, topology: map).subtitle(), "password scripts not read, 0 manual steps")
        XCTAssertEqual(knows(NeedsYouList(status: status, plan: plan, applyDryRun: nil, topology: map)), [true, true, false])
        XCTAssertEqual(knows(NeedsYouList(status: status, plan: plan, applyDryRun: preview, topology: nil)), [true, true, false])
        XCTAssertEqual(knows(NeedsYouList(status: nil, plan: plan, applyDryRun: preview, topology: map)), [true, false, true])
    }

    func testAGateWithAnEmptyCommandHasNoCopyButton() throws {
        let gate: CLIApplyResult = try fixture("apply-dry-run.json", ["steps": [Any](), "human_gate": ["code": "x", "reason": "y", "command": ""]])
        XCTAssertEqual(NeedsYouList(status: nil, plan: nil, applyDryRun: gate, topology: nil).steps.first?.kind, .manual(command: nil))
    }

    func testPlainTextAfterAFailureIsNotBadData() {
        struct Says: CommandRunning {
            let output: CommandOutput
            func run(_: String, args _: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { output }
        }
        func error(_ exit: Int32, _ stdout: String, _ stderr: String = "") -> CLIError? {
            let client = MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: "/tmp", runner: Says(output: CommandOutput(exitCode: exit, stdout: stdout, stderr: stderr)))
            guard case .failure(let error) = client.fetchStatus() else { return nil }
            return error
        }
        XCTAssertEqual(error(2, "usage: minihost status"), CLIError("usage: minihost status", exitCode: 2))
        XCTAssertEqual(error(2, "usage", "config not found"), CLIError("config not found", exitCode: 2))
        XCTAssertEqual(error(0, "hello")?.kind, .badData)
        XCTAssertEqual(error(1, #"{"schema_version":1}"#)?.kind, .badData, "JSON of another shape is still bad data")
    }

    func testTheLineReadsWellForEveryPart() throws {
        let bad = try reads([.status: 4], errors: [.status: CLIError("x", kind: .badData)])
        XCTAssertEqual(bad.line(for: .overview, now: now)?.lead, "Mini Host could not read the latest numbers.")
        XCTAssertEqual(try reads([.status: 4], errors: [.status: timedOut]).line(for: .network, now: now)?.text, "The latest check timed out. Network numbers are up to date.")
    }
}
