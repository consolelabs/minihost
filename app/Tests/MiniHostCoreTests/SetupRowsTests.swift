import Foundation
@testable import MiniHostCore
import XCTest

/// The closed rows of "This Mac" on Setup. A trouble inside a closed card must stand on its row.
final class SetupRowsTests: XCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-21T13:59:00Z")!

    private func read<T: Decodable>(_ file: String, _ changes: [String: Any] = [:]) throws -> T {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/\(file).json")
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        all.merge(changes) { $1 }
        return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: all))
    }
    private func disk(_ volume: String, _ used: Int, ok: Bool = true) -> [String: Any] {
        ["id": volume, "volume": volume, "mount": volume, "tier": "hot", "bus": "USB", "link": "10 Gb/s", "owners_enabled": true, "used_pct": used, "ok": ok]
    }
    private func node(_ name: String, up: Bool = true, routes: Bool = false) -> [String: Any] { ["name": name, "ip": "192.0.2.1", "interface": "utun5", "running": up, "accept_routes": routes] }
    private func step(_ id: String, _ who: String) -> [String: Any] { ["id": id, "target": "t", "action": "a", "subject": "s", "summary": "x", "privilege": who, "rollback_kind": "none", "requires_bootout": false] }

    private func rows(_ reads: HostReads, _ dryRun: CLIApplyResult? = nil, _ change: ChangeState = .none, others: Bool = false, after: TimeInterval = 0) -> [SetupRow] {
        SetupRow.all(reads, dryRun: dryRun, change: change, hasOthers: others, now: now + after)
    }
    private func says(_ card: SetupRow.Card, _ rows: [SetupRow]) -> String { rows.first { $0.card == card }.map { ($0.needsLook ? "! " : "") + $0.text } ?? "gone" }

    func testATroubleStandsFirstAndOnItsRow() throws {
        let reads = try HostReads(status: read("status"), topology: read("topology"), plan: read("plan"), doctor: read("doctor"))
        let all = try rows(reads, read("apply-dry-run"))
        XCTAssertEqual(all.map(\.card), [.plan, .storage, .doctor, .checks, .tailnets], "what needs a look first, the rest as today")
        XCTAssertEqual(all.map(\.text), ["One step waits for you", "The inside disk is 88% full and TimeMachine is 88% full", "6 warnings", "3 of 15 checks failed", "2 names are up"])
        XCTAssertEqual(all.map(\.needsLook), [true, true, true, true, false])
        XCTAssertEqual(all[0].spoken, "Plan and apply, One step waits for you, needs a look")
        XCTAssertFalse(all.contains { $0.text.contains("s1") || $0.text.contains("gate") }, "no word of the machine")
        XCTAssertEqual(rows(reads, others: true).map(\.title).sorted(), ["Doctor findings", "Host checks and signatures", "Plan and apply, Mini only", "Storage, Mini", "Tailnet names of the Mini"])
    }

    func testACalmMacHasNoDot() throws {
        let doctor: [String: Any] = ["summary": ["pass": 19, "warn": 0, "fail": 0, "skip": 1]]
        let reads = try HostReads(status: read("status", ["checks": ["passes": ["a", "b"], "failures": []], "tailnet": [node("studio-mini")]]), topology: read("topology", ["disks": [disk("/", 61), disk("Backup", 74)]]), plan: read("plan", ["steps": []]), doctor: read("doctor", doctor))
        let all = rows(reads)
        XCTAssertEqual(all.map(\.card), SetupRow.Card.allCases)
        XCTAssertEqual(all.map(\.text), ["This Mac matches the plan", "2 disks, the fullest is 74% full", "studio-mini is up", "No failure and no warning, 1 skipped", "All 2 checks passed"])
        XCTAssertFalse(all.contains(where: \.needsLook))
    }

    func testEveryTroubleOfACardIsSaid() throws {
        func plan(_ steps: [[String: Any]], _ changes: [String: Any] = [:], _ change: ChangeState = .none) throws -> String { try says(.plan, rows(HostReads(plan: read("plan", ["steps": steps].merging(changes) { $1 })), nil, change)) }
        XCTAssertEqual(try plan([step("s1", "human_gate"), step("s2", "human_gate"), step("s3", "user")]), "! 2 steps wait for you")
        XCTAssertEqual(try plan([step("s1", "user")]), "! 1 step is ready to apply")
        XCTAssertEqual(try plan([step("s1", "human_gate")], ["errors": ["no settings"]]).hasPrefix("! The plan cannot run: "), true, "an error is not hidden by a step")
        XCTAssertEqual(try plan([], [:], .locked("x")), "! Another run is changing this Mac")
        XCTAssertEqual(try plan([], [:], .open(XCTUnwrap(OpenChange(code: "unfinished_tx_exists", error: "tx partial_failed\nrun: minihost rollback --latest")))), "! A change stopped halfway")

        XCTAssertEqual(try plan([], ["notes": [step("n1", "human_gate")]]), "This Mac matches the plan, 1 note")

        func disks(_ list: [[String: Any]]) throws -> String { try says(.storage, rows(HostReads(topology: read("topology", ["disks": list])))) }
        XCTAssertEqual(try disks([disk("/", 88), disk("Backup", 20)]), "! The inside disk is 88% full")
        XCTAssertEqual(try disks([disk("/", 61), disk("Backup", 20, ok: false)]), "! Backup needs a look")
        let unread = disk("Backup", 0, ok: false).merging(["not_read": true]) { $1 }
        let map: CLITopologyReport = try read("topology", ["disks": [unread]])
        XCTAssertEqual(map.disks[0].attentionTitle, "Backup was not read", "Needs You says it as Setup does")
        XCTAssertEqual(try disks([disk("/", 61), disk("a", 99), disk("b", 90), disk("c", 85), disk("d", 80)]), "! a is 99% full, b is 90% full and 2 more")
        XCTAssertEqual(try disks([disk("/", 61), disk("TimeMachine", 89).merging(["max_used_pct": 98]) { $1 }]), "2 disks, the fullest is 89% full")
        XCTAssertEqual(try disks([disk("/", 61), disk("TimeMachine", 89).merging(["max_used_pct": 98, "backup_late": "The last backup is 4 days old"]) { $1 }]), "! TimeMachine has no new backup")
        XCTAssertEqual(try disks([disk("/", 79)]), "The inside disk is 79% full")
        XCTAssertEqual(try says(.storage, rows(HostReads(status: read("status")))), "! The inside disk is 88% full", "the status knows it of this disk alone, when the map gave no disks")

        func status(_ changes: [String: Any]) throws -> [SetupRow] { try rows(HostReads(status: read("status", changes))) }
        XCTAssertEqual(try says(.tailnets, status(["tailnet": [node("a", up: false), node("b", routes: true)]])), "! a is down and b takes the routes of others")
        XCTAssertEqual(try says(.tailnets, status(["tailnet": [], "errors": ["mini-tailnet-doctor probe failed"]])), "! The tailnets gave no answer")
        XCTAssertEqual(try says(.checks, status(["checks": ["passes": [], "failures": []]])), "! The host checks did not answer", "no check is not a pass")
        for (fail, warn, words) in [(1, 0, "! 1 failure"), (2, 1, "! 2 failures and 1 warning")] {
            XCTAssertEqual(try says(.doctor, rows(HostReads(doctor: read("doctor", ["summary": ["pass": 1, "warn": warn, "fail": fail, "skip": 0]])))), words)
        }
        XCTAssertEqual(try says(.doctor, rows(HostReads(doctor: read("doctor", ["summary": ["pass": 0, "warn": 0, "fail": 0, "skip": 3]])))), "! Nothing was checked")
    }

    /// The answer of a Mac with no `host-tools.toml`: the parts are empty, and each page says why. No 0, no empty part, and no trouble.
    func testAPartThatIsNotSetUpSaysSo() throws {
        let none: [String: Any] = ["checks": ["passes": [], "failures": []], "tailnet": [], "groups": [], "errors": [], "status": "green", "not_set_up": ["disk_links", "job_systems", "jobs", "systems", "tailnet", "checks"]]
        let status = try (read("status", none) as CLIStatusSnapshot).marked(with: IssueBook())
        let all = rows(HostReads(status: status)), nodes = NodeJobs(status, nil, now: now)
        XCTAssertEqual([says(.tailnets, all), says(.checks, all)], ["Not set up", "Not set up"])
        XCTAssertEqual([status.checksText, nodes.okText, nodes.miniJobs, HumanNaming.jobsSubtitle(status)], Array(repeating: "Not set up", count: 4))
        XCTAssertEqual(JobsTableNote.of(status, groups: [], shown: 0, query: "", filter: nil), .notSetUp)
        let menu = MenuPresentation.build(status: status)
        XCTAssertEqual([menu.statusHeadline, menu.notSetUpText], ["The jobs and host checks are not set up", "jobs and host checks not set up"])
        XCTAssertFalse(menu.hasAlert)
        XCTAssertNil(menu.notKnownText, "nothing broke, so the menu bar has no lamp for it")
        let verdict = OverviewVerdict.of(menu, nodes: nodes, needsYou: NeedsYouList(status: nil, plan: nil, applyDryRun: nil, topology: nil), network: [], badDisk: nil)
        XCTAssertEqual([verdict.title], ["Nothing failed, jobs and host checks not set up"])
        XCTAssertEqual(MenuPresentation.build(status: try read("status", none.merging(["status": "red"]) { $1 })).statusHeadline, "Attention needed, host checks not set up")

        // Without the name in the list the same empty parts are a trouble, as before.
        let silent: CLIStatusSnapshot = try read("status", none.merging(["not_set_up": []]) { $1 })
        XCTAssertEqual([silent.checksText, NodeJobs(silent, nil, now: now).okText, HumanNaming.jobsSubtitle(silent)], ["Not read", "0 / 0 ok", "0 jobs"])
        XCTAssertEqual(MenuPresentation.build(status: silent).notKnownText, "host checks not read")
        // What was read is shown, whatever the list says.
        let full: CLIStatusSnapshot = try read("status", ["not_set_up": ["jobs", "tailnet", "checks"]])
        XCTAssertTrue(full.hasJobs && full.hasTailnet && full.hasChecks)

        // The CLI knows no job exactly when `job_systems` has no name. A script that is gone is a fault, with other names missing too.
        let slip: CLIStatusSnapshot = try read("status", none.merging(["not_set_up": ["job_systems"]]) { $1 })
        XCTAssertEqual([NodeJobs(slip, nil, now: now).okText, HumanNaming.jobsSubtitle(slip)], ["Not set up", "Not set up"])
        let gone: CLIStatusSnapshot = try read("status", none.merging(["not_set_up": ["jobs", "systems"], "status": "red", "errors": ["job-systems failed: the script bin/job-systems is not there"]]) { $1 })
        XCTAssertTrue(gone.hasJobs)
        XCTAssertNotEqual(JobsTableNote.of(gone, groups: [], shown: 0, query: "", filter: nil), .notSetUp)

        let cable: CLITopologyReport = try read("topology", ["disks": [disk("Backup", 20).merging(["link": "not set up"]) { $1 }]])
        XCTAssertEqual(cable.disks[0].linkText, "Not set up")
    }

    func testNoTailnetNameIsNeverConnected() throws {
        func row(_ nodes: [[String: Any]], _ more: [String: Any] = [:]) throws -> TailnetRow { try TailnetRow(read("status", more.merging(["tailnet": nodes]) { $1 })) }
        let general = "Names of this Mac on Tailscale"
        let unset = try row([], ["not_set_up": ["tailnet"], "errors": []])
        XCTAssertEqual([unset.title, unset.word], [general, "Not set up"])
        XCTAssertFalse(unset.isUp || unset.needsLook)
        let gone = try row([], ["errors": ["mini-tailnet-doctor failed: the script bin/mini-tailnet-doctor is not there"]])
        XCTAssertEqual([gone.title, gone.word, gone.detail], [general, "Not read", "The tailnets gave no answer"])
        XCTAssertTrue(gone.needsLook && !gone.isUp)
        let empty = try row([], ["errors": []])
        XCTAssertEqual([empty.word, empty.detail], ["Not read", "No tailnet name was read"])
        XCTAssertFalse(empty.isUp)
        let two = try row([node("a"), node("b")], ["errors": []])
        XCTAssertEqual([two.title, two.word], ["Two tailnet names", "Connected"])
        XCTAssertEqual(try row([node("a"), node("b", up: false)], ["errors": []]).word, "Check")
        XCTAssertFalse(TailnetRow(nil).isUp)
    }

    func testWhatWasNotReadIsNotFine() throws {
        XCTAssertEqual(rows(HostReads()).map(\.text), Array(repeating: "Not read yet", count: 5))
        let late = CLIError("x", kind: .timedOut), broken = rows(HostReads(errors: [.plan: late, .topology: late, .status: late, .doctor: late]))
        XCTAssertEqual(broken.map(\.text), Array(repeating: "Mini Host could not read it", count: 5))
        XCTAssertTrue(broken.allSatisfy(\.needsLook))
        let old = try rows(HostReads(plan: read("plan", ["steps": []])), after: 3 * 3600)
        XCTAssertEqual(says(.plan, old), "This Mac matches the plan, from \(HumanNaming.dayOrTime("2026-12-21T13:58:17Z", now: now + 3 * 3600))", "an old answer says its time")
    }

    private func plain(_ volume: String, _ link: String = "10 Gb/s", mounted: Bool = true, ok: Bool = true) -> [String: Any] { ["id": volume == "/" ? "internal" : volume, "volume": volume, "bus": "USB", "link": link, "owners_enabled": true, "mounted": mounted, "ok": ok] }

    func testDisksAreNotFineBeforeSomebodyReadHowFullTheyAre() throws {
        let status: CLIStatusSnapshot = try read("status", ["disks": [plain("/", "61% used"), plain("Backup")]])
        let words = "2 disks are connected, how full is not read"
        XCTAssertEqual(says(.storage, rows(HostReads(status: status))), words, "the map still reads")
        XCTAssertEqual(says(.storage, rows(HostReads(status: status, errors: [.topology: CLIError("x", kind: .timedOut)]))), "! \(words)", "the map timed out")
        XCTAssertEqual(try says(.storage, rows(HostReads(status: status, topology: read("topology", ["disks": []])))), "! \(words)", "the map came without disks")
        XCTAssertEqual(try says(.storage, rows(HostReads(status: status, topology: read("topology", ["disks": [disk("/", 61), disk("Backup", 97)]])))), "! Backup is 97% full")
        func only(_ disks: [[String: Any]]) throws -> String { try says(.storage, rows(HostReads(status: read("status", ["disks": disks])))) }
        XCTAssertEqual(try only([plain("/", "61% used")]), "The inside disk is 61% full")
        XCTAssertEqual(try only([plain("/", "0% used")]), "! The inside disk was not read")
        XCTAssertEqual(try only([plain("/", "61% used"), plain("Backup", mounted: false, ok: false)]), "! Backup is not connected")
        XCTAssertEqual(try only([]), "! No disk was read")
        // `diskutil` gave no answer: nobody knows if the disk is there.
        let silent = plain("Backup", mounted: false, ok: false).merging(["not_read": true]) { $1 }
        XCTAssertEqual(try only([plain("/", "61% used"), silent]), "! Backup was not read")
        XCTAssertEqual(try self.says(.storage, rows(HostReads(topology: read("topology", ["disks": [disk("/", 61), disk("Backup", 0, ok: false).merging(["not_read": true]) { $1 }]])))), "! Backup was not read")
    }

    func testADiskThatGaveNoNumberIsNotEmpty() throws {
        func disks(_ list: [[String: Any]]) throws -> String { try says(.storage, rows(HostReads(topology: read("topology", ["disks": list])))) }
        XCTAssertEqual(try disks([disk("/", 0)]), "! The inside disk was not read")
        XCTAssertEqual(try disks([disk("Backup", 20)]), "! The inside disk was not read", "df failed, so the map leaves it out")
        XCTAssertEqual(try disks([disk("/", 61), disk("Backup", 0)]), "2 disks, the fullest is 61% full, but how full Backup is, is not known")
        XCTAssertEqual(try disks([]), "! No disk was read")
    }

    func testAConnectedDiskWithoutALevelDoesNotSayZero() throws {
        let map: CLITopologyReport = try read("topology", ["disks": [disk("Backup", 0), disk("Photos", 40, ok: false), disk("Films", 0, ok: false).merging(["mounted": false]) { $1 }, disk("/", 0)]])
        XCTAssertEqual(map.disks.map(\.levelText), ["Not read", "40%", "Not connected", "Not read"])
        XCTAssertEqual(map.disks.map(\.levelSentence), ["Backup needs a look.", "Photos is at 40%.", "Films is not connected.", "Internal SSD needs a look."])
    }

    func testTheNewerOfTwoReadersIsHeard() throws {
        let map: CLITopologyReport = try read("topology", ["generated_at": "2026-12-21T13:50:00Z", "disks": [disk("/", 61), disk("Backup", 74)]])
        func says(_ at: String, _ after: TimeInterval = 0) throws -> String { try self.says(.storage, rows(HostReads(status: read("status", ["checked_at": at, "disks": [plain("/", "61% used"), plain("Backup", mounted: false, ok: false)]]), topology: map), after: after)) }
        XCTAssertEqual(try says("2026-12-21T13:58:00Z"), "! Backup is not connected")
        XCTAssertEqual(try says("2026-12-21T13:40:00Z"), "2 disks, the fullest is 74% full")
        XCTAssertEqual(try says("2026-12-21T14:28:00Z", 1800), "! Backup is not connected", "the time of the older map does not stand at it")
        let kept: CLIStatusSnapshot = try read("status", ["checked_at": "2026-12-21T13:58:00Z", "read_at": ["disk_links": "2026-12-21T13:49:00Z"], "disks": [plain("Backup", mounted: false, ok: false)]])
        XCTAssertEqual(self.says(.storage, rows(HostReads(status: kept, topology: map))), "2 disks, the fullest is 74% full", "a new answer with disks from before the map")
        // Two sources: each has its own sentence, and only the old one has a time.
        func both(_ photos: Int, _ backup: [String: Any]) throws -> String {
            let map: CLITopologyReport = try read("topology", ["generated_at": "2026-12-21T13:50:00Z", "disks": [disk("/", 61), disk("Backup", 74), disk("Photos", photos)]])
            return try self.says(.storage, rows(HostReads(status: read("status", ["checked_at": "2026-12-21T14:28:00Z", "disks": [plain("/", "61% used"), backup]]), topology: map), after: 1800))
        }
        let old = HumanNaming.dayOrTime("2026-12-21T13:50:00Z", now: now + 1800)
        XCTAssertEqual(try both(20, plain("Backup", ok: false)), "! Backup needs a look", "the newer source says it, so no old time stands there")
        XCTAssertEqual(try both(97, plain("Backup", mounted: false, ok: false)), "! Backup is not connected. Photos is 97% full, from \(old)")
    }

    func testASilentProbeAndAFailedReadStandOnTheRow() throws {
        func doctor(_ warn: Int, _ errors: [String]) throws -> CLIDoctorReport { try read("doctor", ["summary": ["pass": 9, "warn": warn, "fail": 0, "skip": 0], "errors": errors]) }
        XCTAssertEqual(try says(.doctor, rows(HostReads(doctor: doctor(0, ["a", "b"])))), "! 2 probes did not answer")
        XCTAssertEqual(try says(.doctor, rows(HostReads(doctor: doctor(6, ["a"])))), "! 6 warnings, 1 probe did not answer")
        let again = try says(.doctor, rows(HostReads(doctor: doctor(0, []), errors: [.doctor: CLIError("x", kind: .timedOut)])))
        XCTAssertTrue(again.hasPrefix("! No failure and no warning, from ") && again.hasSuffix(", and the last read failed"), "the row has only a dot, so its words say why: \(again)")
    }

    func testTheWordsOfOthersStayShortAndClean() throws {
        let long = String(repeating: "x", count: 300), turned = "Back\u{202E}up\u{7}"
        let storage = try says(.storage, rows(HostReads(topology: read("topology", ["disks": [disk("/", 61), disk(turned, 97), disk(long, 90)]]))))
        XCTAssertTrue(storage.hasPrefix("! Backup is 97% full and xxx"), storage)
        XCTAssertLessThan(storage.count, 100)
        XCTAssertEqual(try says(.tailnets, rows(HostReads(status: read("status", ["tailnet": [node(turned)]])))), "Backup is up")
        let plan = try says(.plan, rows(HostReads(plan: read("plan", ["errors": ["no\u{202E}\n" + long]])), after: 3 * 3600))
        XCTAssertTrue(plan.hasPrefix("! The plan cannot run: No xxx") && plan.contains("..., from "), plan)
        XCTAssertLessThan(plan.count, 170, "the time stays in the two lines of the row")
    }
}
