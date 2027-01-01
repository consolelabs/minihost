import Foundation
@testable import MiniHostCore
import XCTest

/// A Mac without a settings file: the states, and what the pages say there.
final class OnlyLooksTests: UTCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let now = JobRunFormatting.parseDate("2026-12-27T07:50:00Z")!

    private func object(_ name: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name)
    }

    /// The state as the app has it, with changes to its status.
    private func reads(_ state: String, _ changes: [String: Any] = [:]) throws -> HostReads {
        let drawn = try object("states/\(state).json")
        func read<T: CLIReport>(_ key: String, _ base: String) throws -> T? {
            if drawn[key] is NSNull { return nil }
            var whole = try object(base).merging(drawn[key] as? [String: Any] ?? [:]) { $1 }
            if key == "status" { whole.merge(changes) { $1 } }
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole))
        }
        return HostReads(status: try read("status", "status.json"), topology: try read("topology", "topology.json"), devices: try read("devices", "device-list.json"), plan: try read("plan", "plan.json"), doctor: try read("doctor", "doctor.json"))
    }

    private func version(_ json: String) throws -> CLIVersionReport { try JSONDecoder().decode(CLIVersionReport.self, from: Data("{\"schema_version\":2,\"version\":\"x\",\(json)}".utf8)) }
    private var none: CLIVersionReport { get throws { try version(#""config_found":false,"config_error":"missing","no_settings":true"#) } }
    private var broken: CLIVersionReport { get throws { try version(#""config_found":false,"config_error":"not_valid","config_path":"/noa/minihost.toml""#) } }
    private var good: CLIVersionReport { get throws { try version(#""config_found":true"#) } }

    func testEachMoveOfTheStates() throws {
        let without = try reads("no-settings-none").status, with = try reads("no-settings-none", ["no_settings": false]).status
        func state(_ status: CLIStatusSnapshot?, failed: Bool = false, _ version: CLIVersionReport?, isFirst: Bool = false) -> SettingsState { .of(isFirst: isFirst, status: status, failed: failed, version: version) }
        XCTAssertEqual(state(nil, nil, isFirst: true), .neverLooked)
        XCTAssertEqual(state(nil, nil), .looking, "neverLooked to looking")
        XCTAssertEqual(state(nil, try good), .looking)
        XCTAssertEqual(state(without, try none), .noSettings, "looking to noSettings")
        XCTAssertEqual(state(nil, failed: true, try none), .noSettings, "also when the Mac did not answer")
        XCTAssertEqual(state(with, nil), .settings, "looking to settings")
        XCTAssertEqual(state(nil, failed: true, try broken), .brokenSettings, "looking to brokenSettings")
        XCTAssertEqual(state(with, try none), .settings, "noSettings to settings: the answer is newer than the version")
        XCTAssertEqual(state(with, failed: true, try broken), .brokenSettings, "settings to brokenSettings")
        XCTAssertEqual(state(with, failed: true, try none), .noSettings, "settings to noSettings")
        XCTAssertEqual(state(with, try broken), .settings, "brokenSettings to settings")
    }

    func testAStartByAPersonShowsTheWindow() {
        XCTAssertTrue(OnlyLooks.opensWindow(atLogin: false, arguments: ["Mini Host"]))
        XCTAssertFalse(OnlyLooks.opensWindow(atLogin: true, arguments: ["Mini Host"]), "a start at login")
        XCTAssertFalse(OnlyLooks.opensWindow(atLogin: false, arguments: ["Mini Host", "--background"]))
    }

    func testNoSettingsAreNoProblemAndBrokenOnesAre() throws {
        XCTAssertNil(try none.settingsProblem)
        XCTAssertEqual(try broken.settingsProblem?.word, "Not valid")
        XCTAssertEqual(try version(#""config_found":false,"config_error":"missing","config_path":"/noa/minihost.toml""#).settingsProblem?.word, "Missing")
    }

    func testAJobHasTheEndOfItsLabel() throws {
        defer { HostNames.current = HostNames() }
        XCTAssertEqual(HumanNaming.jobTitle("com.noa.photos.import"), "Import")
        HostNames.current = try none.names
        let names = [
            "com.noa.photos.import": "Photos import", "com.noa.backup": "Backup", "noa.backup": "Backup", "backup": "Backup", "homebrew.mxcl.garden": "Garden",
            "com.example.service": "Example service", "com.example.XPC.agent": "XPC agent", "A1B2C3D4E5.com.example.sync": "Sync",
        ]
        for (label, name) in names { XCTAssertEqual(HumanNaming.jobTitle(label), name) }
    }

    func testAProgramWithAReverseAddressGetsWords() {
        for (name, title) in ["com.example.WebKit.Networking": "WebKit Networking", "com.example.DesktopClient.updater": "DesktopClient updater", "node": "node", "python3.12": "python3.12", "a.b.c": "a.b.c", "photos.noa.home": "photos.noa.home", "com.example.x/y": "com.example.x/y"] {
            XCTAssertEqual(HumanNaming.programTitle(name), title)
        }
    }

    func testOneFailedJobIsAProblemEverywhere() throws {
        HostNames.current = try none.names
        defer { HostNames.current = HostNames() }
        let reads = try reads("no-settings-failed"), status = try XCTUnwrap(reads.status), menu = MenuPresentation.build(status: status, now: now)
        XCTAssertEqual([menu.statusHeadline, HumanNaming.jobsSubtitle(status)], ["1 job failed", "6 jobs"])
        XCTAssertTrue(menu.hasAlert && menu.notSetUpText == nil)
        let first = OnlyLooks.verdict(status, isWrong: false, now: now)
        XCTAssertEqual(first.title, "1 job needs a look")
        XCTAssertEqual(first.text, "Photos import failed at 02:00. 1 job has no result.")
        XCTAssertEqual(OnlyLooks.health(reads).map { "\($0.title): \($0.detail), \($0.word)" }, [
            "Jobs: 4 work, 1 failed, 1 not read, 4 of 6 ok", "Disk: The inside disk of this Mac, 64% full", "Network: Online, through the router at 192.0.2.1, Online",
        ])
        let rows = status.groups[0].rows, book = IssueBook(), card = try XCTUnwrap(IssueCard.of(rows[0], in: book, among: rows, now: now))
        XCTAssertTrue(card.withoutSending().buttons.contains(.runAgain))
        XCTAssertEqual(card.withoutSending().withoutRunning().buttons, [])
        XCTAssertTrue(rows.allSatisfy { JobRunAction.of($0, in: rows) == nil })
        XCTAssertEqual([rows[5].resultState.label, rows[0].logPath], ["Not read", "/Users/noa/Library/Logs/photos-import.log"])
        XCTAssertTrue(rows[5].resultState.hasNoResult && !rows[5].resultState.isOK && !rows[5].resultState.canStart)
    }

    func testABusyMacNeverSaysThatEverythingWorks() throws {
        func status(_ load: Double, _ swap: Double, _ state: String = "no-settings-none") throws -> CLIStatusSnapshot {
            let metrics: [String: Any] = ["load1": load, "load5": 9, "load15": 3, "swap_used_mb": swap, "swap_total_mb": 8192]
            return try XCTUnwrap(reads(state, ["metrics": metrics, "core_count": 4, "status": load > 12 || swap > 4096 ? "amber" : "green"]).status)
        }
        for (load, swap, title, text) in [(12.0, 4096.0, "Everything works", ""), (39.4, 0, "This Mac is busy", "Its load is 39 on 4 cores. "), (1, 5120, "This Mac is busy", "It uses 5.0 GB of swap. ")] {
            let status = try status(load, swap), first = OnlyLooks.verdict(status, isWrong: false, now: now), menu = MenuPresentation.build(status: status, now: now)
            XCTAssertEqual(first.title, title)
            XCTAssertEqual(first.text, text + "There are no jobs on this Mac yet. Mini Host watches the disk and the network.")
            XCTAssertEqual(menu.hasAlert, title != "Everything works", "the sign beside it")
            XCTAssertEqual(menu.statusHeadline, menu.hasAlert ? title : OnlyLooks.noJobsTitle)
        }
        XCTAssertEqual(MenuPresentation.build(status: try status(39, 0, "no-settings-failed"), now: now).statusHeadline, "1 job failed")
        XCTAssertNil(OnlyLooks.verdict(try status(39, 0), isWrong: true, now: now).title, "a full disk says more")
    }

    func testAMacWithNoJobSaysWhatWouldShow() throws {
        let reads = try reads("no-settings-none"), status = try XCTUnwrap(reads.status)
        let first = OnlyLooks.verdict(status, isWrong: false, now: now)
        XCTAssertEqual(first.title, "Everything works")
        XCTAssertEqual(first.text, "There are no jobs on this Mac yet. Mini Host watches the disk and the network.")
        XCTAssertNil(OnlyLooks.verdict(status, isWrong: true, now: now).title, "a full disk")
        XCTAssertEqual(OnlyLooks.health(reads)[0], .init(title: "Jobs", detail: "None of yours. When macOS starts a program for you by itself, it shows here", word: "0", tone: .muted))
        XCTAssertEqual(JobsTableNote.of(status, shown: 0, query: "", filter: nil), .noJobs)
        XCTAssertNil(MenuPresentation.build(status: status, now: now).notKnownText)
        // launchctl gave no answer, so nobody knows that there are none.
        let silent = try XCTUnwrap(self.reads("no-settings-none", ["errors": ["launchctl list probe failed"]]).status)
        XCTAssertEqual(JobsTableNote.of(silent, shown: 0, query: "", filter: nil), .noneReadable)
        XCTAssertEqual(OnlyLooks.verdict(silent, isWrong: false, now: now).text, "The jobs of this Mac were not read.")
    }

    func testNothingIsNamedAsMissing() throws {
        let reads = try reads("no-settings-none"), needsYou = NeedsYouList(status: reads.status, plan: reads.plan, applyDryRun: nil, topology: reads.topology)
        XCTAssertTrue(needsYou.knowsSteps && needsYou.items.isEmpty, "there is no plan to preview")
        XCTAssertEqual(SetupRow.all(reads, dryRun: nil, change: .unread, hasOthers: false, now: now).map(\.card), [.storage])
        let home = WaysIn.home(ThingsHome(), map: reads.topology, track: nil, readEvery: 60), nodes = NodeJobs(reads.status, nil, now: now)
        let more = MoreRows.group(home, reads.topology?.network, reads.devices, [], nodes, reads: reads, now: now)
        let page = WaysIn.page(home, map: reads.topology, asked: true, mac: "Studio mini", more: more, now: now), rows = page.groups.flatMap { $0.rows + $0.more }
        let words = rows.flatMap { [$0.heading ?? "", $0.title, $0.text, $0.state?.word ?? ""] }.joined(separator: "\n")
        for word in ["Not set up", "Tailscale", "tunnel", "device add", "Runnerpool", "Not connected"] { XCTAssertFalse(words.contains(word), "\(word) in \(words)") }
        XCTAssertTrue(words.contains("Router at 192.0.2.1"))
        let drawn = HomeRows(ThingsHome(), told: ThingsTold(), map: reads.topology, now: now).items.first { $0.part == .router }
        XCTAssertNotEqual(drawn?.word, "Not set up")
    }

    func testAMacThatDidNotAnswerHasItsOwnPage() throws {
        let slow = CLIError("minihost timed out", exitCode: 124, kind: .timedOut)
        var reads = HostReads(errors: [.status: slow, .topology: slow])
        XCTAssertEqual(reads.cover(for: .overview), .nothing, "with settings as before")
        reads.version = try none
        XCTAssertEqual(reads.cover(for: .overview), .silent)
        reads.errors[.topology] = nil
        XCTAssertNotEqual(reads.cover(for: .overview), .silent, "the map is still read")
        // The tool answered in time, and every probe behind it was silent.
        let disk: [String: Any] = ["id": "internal", "volume": "/", "bus": "Internal", "link": "", "owners_enabled": false, "mounted": false, "ok": false, "not_read": true]
        let changes: [String: Any] = ["disks": [disk], "errors": ["launchctl list probe failed", "df / probe failed"]]
        XCTAssertEqual(HostReads(status: try self.reads("no-settings-none", changes).status).cover(for: .jobs), .silent)
        XCTAssertNil(HostReads(status: try self.reads("no-settings-none", changes.merging(["no_settings": false]) { $1 }).status).cover(for: .jobs))
        XCTAssertNil(try self.reads("no-settings-none").cover(for: .overview))
    }

    /// The answer of one reader, just read.
    private func home(_ part: HomePart, facts: String = "", gaps: [String: String] = [:]) throws -> ThingsHome {
        let told = gaps.map { "{\"what\":\"\($0)\",\"why\":\"\($1)\"}" }.joined(separator: ","), at = "2026-12-27T07:50:00Z"
        let text = "{\"schema_version\":1,\"at\":\"\(at)\",\"readers\":[{\"reader\":\"\(part.rawValue)\",\"ok\":true,\"took_ms\":1}],\"things\":[{\"id\":\"machine:this\",\"kind\":\"machine\",\"name\":\"Studio mini\",\"facts\":[\(facts)]}],\"gaps\":[\(told)]}"
        var home = ThingsHome()
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.replacingOccurrences(of: "NOW", with: at).utf8)), exitCode: 0)), of: part, now: now)
        return home
    }

    func testMemoryIsFullOnlyWhenMacOSSaysSo() throws {
        let fact = #"{"name":"memory_free","value":50,"unit":"percent","sure":"read","source":"x","at":"NOW","max_age_ns":600000000000"#
        for (look, word) in [("", "Up"), (#","look":"macOS says that memory is short.""#, "Memory is full")] {
            let page = MachinesPage(home: try home(.inside, facts: fact + look + "}"), told: ThingsTold(hasLookedAround: true), jobs: 1, now: now), panel = try XCTUnwrap(page.panel(Thing.thisMac))
            XCTAssertEqual(page.atHome.first?.word, word)
            XCTAssertTrue(panel.button == nil && !panel.groups.contains { $0.title == "One more" })
            XCTAssertEqual(panel.sentence == "macOS says that memory is short.", !look.isEmpty)
        }
    }

    func testTheNetworkSaysOnlyWhatIsTrueHere() throws {
        let map = try reads("no-settings-none").topology
        func ways(_ gaps: [String: String]) throws -> [String] {
            let page = WaysIn.page(try home(.ports, gaps: gaps), map: map, asked: true, mac: "Studio mini", more: nil, now: now)
            return page.groups.flatMap(\.rows).filter { $0.id == "ways" || $0.id.hasPrefix("gap:") }.map { "\($0.title): \($0.text)" }
        }
        XCTAssertEqual(try ways([:]), ["No way in was seen: Nobody asked the router what it lets in"])
        let seen = "A web server runs on this Mac (caddy), and its sites are not read."
        XCTAssertEqual(try ways(["sites of a web server": seen]), ["No way in was seen, but not all was read: Not read: all sites, what the router lets in", "Sites of a web server: \(seen)"])
    }

    func testAMacWithoutHomebrewMissesNothing() throws {
        let page = UpdateRows(home: try home(.copies, gaps: ["How old the list of macOS updates is": "It is as old as the last look of macOS itself"]), told: ThingsTold(hasLookedAround: true), doctor: nil, now: now)
        XCTAssertTrue(page.headline.hasPrefix("No update found"), page.headline)
        XCTAssertEqual(page.notice?.text.hasPrefix("macOS knows of none. "), true)
    }

    func testAJobThatWaitsForItsFirstRunIsNoProblem() throws {
        for (mode, state) in [("on_demand", JobState.idle), ("scheduled", .idle), ("always_on", .neverRun)] {
            let job: [String: Any] = ["id": "user:a", "name": "com.noa.app", "domain": "gui/501", "is_stage": false, "is_root": false, "running": false, "last_exit_text": "never exited", "can_kickstart": false, "packaging": "direct", "state": "scheduled", "start_mode": mode]
            let status = try XCTUnwrap(reads("no-settings-none", ["groups": [["id": "jobs", "title": "Jobs", "rows": [job]]]]).status)
            XCTAssertEqual([status.groups[0].rows[0].resultState], [state])
            XCTAssertEqual(OnlyLooks.verdict(status, isWrong: false, now: now).title, state == .idle ? "Everything works" : nil, mode)
        }
    }
}
