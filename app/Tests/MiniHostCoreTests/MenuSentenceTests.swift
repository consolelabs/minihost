import Foundation
@testable import MiniHostCore
import XCTest

/// The sentence of the menu bar, in every state of BUILD-PLAN.md, part 2. The home is the one of Noa, the rest is the state file menu-fine.json.
final class MenuSentenceTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let broke = CLIError("it broke"), missing = CLIError("no helper", exitCode: 127, kind: .missing)
    private var now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!
    private var home = ThingsHome(), told = ThingsTold(hasLookedAround: true), reads = HostReads(), dryRun: CLIApplyResult?

    override func setUpWithError() throws {
        let zone = NSTimeZone.default
        NSTimeZone.default = TimeZone(identifier: "UTC")!
        addTeardownBlock { NSTimeZone.default = zone }
        try open("calm")
    }

    private func object(_ name: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name)
    }

    private func open(_ scene: String) throws {
        let all = try object("noa/scenes.json"), one = try XCTUnwrap(all[scene] as? [String: Any])
        now = try XCTUnwrap(JobRunFormatting.parseDate(one["now"] as? String))
        home = ThingsHome()
        for (part, file) in try XCTUnwrap(one["answers"] as? [String: String]) {
            let answer = try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent("noa/\(file)")))
            home.take(.success(CLIResponse(value: answer, exitCode: 0)), of: HomePart(rawValue: part), now: now)
        }
        let state = try object("states/menu-fine.json"), at = one["now"] as? String ?? ""
        func read<T: CLIReport>(_ key: String, _ base: String, _ time: String) throws -> T {
            var whole = try object(base).merging(XCTUnwrap(state[key] as? [String: Any], key)) { $1 }
            whole[time] = at
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole))
        }
        reads = try HostReads(status: read("status", "status.json", "checked_at"), topology: read("topology", "topology.json", "generated_at"), devices: read("devices", "device-list.json", "checked_at"), plan: read("plan", "plan.json", "generated_at"))
        dryRun = try read("applyDryRun", "apply-dry-run.json", "at")
    }

    private func sentence(reading: Set<HostPart> = [], minutes: Double = 0, ports: [NetworkIssue] = [], waiting: Int = 0, working: Int = 0) -> MenuSentence {
        let time = now + minutes * 60, needsYou = NeedsYouList(status: reads.status, plan: reads.plan, applyDryRun: dryRun, topology: reads.topology)
        return MenuSentence.of(
            home: home, told: told, reads: reads, reading: reading,
            today: MenuPresentation.build(status: reads.status, needsYou: needsYou, error: reads.errors[.status], isOld: reads.isOld(.status, now: time), now: time),
            needsYou: needsYou, network: NetworkAttentionSummary.evaluate(topology: reads.topology, devices: reads.devices, status: reads.status, ports: ports, now: time), nodes: NodeJobs(reads.status, nil, now: time), waiting: (waiting, 0), working: working, now: time
        )
    }

    private func says(_ got: MenuSentence, _ lamp: MenuSentence.Lamp, _ text: String, _ detail: String? = nil, line: UInt = #line) {
        XCTAssertEqual(got, MenuSentence(lamp: lamp, text: text, detail: detail), line: line)
    }

    private func fail(_ parts: [HomePart], _ error: CLIError? = nil) { for part in parts { home.take(.failure(error ?? broke), of: part, now: now) } }

    func testANewPortIsToldInTheMenu() {
        let ports = [NetworkIssue(id: "look:x", title: "x", text: "")]
        XCTAssertEqual([sentence().lamp, sentence(ports: ports).lamp], [.fine, .look])
        XCTAssertEqual(sentence(ports: ports).text, "Network, 1 to look at")
        fail([.ports])
        XCTAssertNotEqual(sentence(ports: ports).text, "Network, 1 to look at", "the ports were not read, so nobody says it of now")
    }

    /// The guard: every line of the app that tells a time. The slow parts are 9 minutes old, the answer is one minute old, and the rest is new.
    /// A line with a kept part says its time, and no line says the time of the answer. The scripts and the checks are never kept, so only they may.
    func testNoLineShowsAKeptPartAsNew() throws {
        let iso = { (minutes: Double) in ISO8601DateFormatter().string(from: self.now - minutes * 60) }
        func change<T: CLIReport>(_ report: T?, _ changes: [String: Any]) throws -> T {
            let whole = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(report))) as? [String: Any])
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole.merging(changes) { $1 }))
        }
        let parts = Dictionary(uniqueKeysWithValues: ["disk_links", "tailnet", "job_systems", "steps"].map { ($0, iso(9)) })
        reads.status = try change(reads.status, ["checked_at": iso(1), "read_at": parts])
        // Needs You has the scripts, which are in the answer itself. Its oldest fact is the plan here.
        reads.plan = try change(reads.plan, ["generated_at": iso(2)])
        let offline: CLIStatusSnapshot = try change(reads.status, ["tailnet": [["name": "studio-mini", "ip": "192.0.2.10", "interface": "", "running": false, "accept_routes": false] as [String: Any]]])
        let ran = try XCTUnwrap(object("states/today-old.json")["status"] as? [String: Any])["groups"], today: CLIStatusSnapshot = try change(reads.status, ["groups": XCTUnwrap(ran)])
        let kept = "07:41"

        for failed in [false, true] {
            reads.errors = failed ? [.status: broke] : [:]
            var lines: [(name: String, text: String, hasKept: Bool)] = []
            for section in AppSection.pages {
                let hasKept = [.overview, .jobs, .setup, .network].contains(section)
                if let time = HumanNaming.checkedText(reads.checkedAt(for: section)) { lines.append(("head of \(section)", time, hasKept)) }
                if let line = reads.line(for: section, now: now) { lines.append(("line of \(section)", "\(line.lead) \(line.text)", hasKept)) }
            }
            let menu = sentence()
            lines.append(("menu", "\(menu.text) \(menu.detail ?? "")", true))
            if failed {
                lines.append(("headline", MenuPresentation.build(status: reads.status, error: broke, isOld: true, now: now).statusHeadline, true))
                try lines.append(("strip of today", XCTUnwrap(DayStrip(today, now: now, isOld: true)?.runsText), true))
            }
            for row in SetupRow.all(reads, dryRun: dryRun, change: .none, hasOthers: false, now: now) {
                lines.append(("Setup, \(row.card)", row.text, failed && row.card == .tailnets))
            }
            try lines.append(("trouble", XCTUnwrap(NetworkTrouble.line(topology: reads.topology, status: offline, offlineSince: nil, now: now)).lead, true))
            let map = WaysIn.home(home, map: reads.topology, track: nil, readEvery: 60)
            let more = MoreRows.group(map, reads.topology?.network, reads.devices, offline.tailnet, NodeJobs(reads.status, nil, now: now), reads: reads, now: now)
            let network = WaysIn.page(map, map: reads.topology, asked: true, mac: "Mac mini", more: more, now: now)
            lines.append(("head of the wide Network", network.subtitle, false))
            for row in network.groups.flatMap({ $0.rows + $0.more }) { lines.append(("Network, \(row.id)", "\(row.heading ?? "") \(row.text)", row.id.hasPrefix("more:own:"))) }
            lines.append(("Machines", MachinesPage(home: home, told: told, jobs: 3, now: now).words, false))
            lines.append(("Home", HomePages().page(home, told: told, map: reads.topology, mapTrack: nil, look: HomeLook(), now: now).subtitle, false))
            XCTAssertGreaterThan(lines.filter(\.hasKept).count, 6)
            for line in lines where !["line of needsYou", "Setup, checks"].contains(line.name) {
                XCTAssertFalse(line.text.contains("07:49"), "\(line.name) shows the time of the answer: \(line.text)")
                if line.hasKept { XCTAssertTrue(line.text.contains(kept) && !line.text.contains("just now"), "\(line.name) hides the age: \(line.text)") }
            }
        }
    }

    func testBeforeLookAroundTheJobsOfAnOldVersionAreStillTold() throws {
        (home, told) = (ThingsHome(), ThingsTold())
        says(sentence(), .quiet, "Only this Mac so far", "Checked 07:50")
        reads.status = nil
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
        for part in [HostPart.status, .topology, .plan] { reads.errors[part] = broke }
        XCTAssertNotEqual(sentence().lamp, .fine)
        reads = HostReads()
        says(sentence(), .quiet, "Nothing is read yet")
    }

    func testFineOnlyWhenEveryReaderIsFresh() {
        let fine = "Everything at home is fine"
        says(sentence(), .fine, fine, "Checked 07:50")
        // Nobody reads `use` with a closed window, so it never counts.
        fail([.use])
        says(sentence(), .fine, fine, "Checked 07:50")
        for part in home.readers where part != .use {
            let kept = home
            fail([part])
            says(sentence(), .look, "Old numbers, last read 07:50")
            home = kept
            home.tracks[part] = nil
            says(sentence(), .look, "The last check is not complete", "Checked 07:50")
            home = kept
        }
        for part in [HostPart.status, .topology, .plan] {
            reads.errors = [part: broke]
            says(sentence(), .look, "Old numbers, last read 07:50") // the state file menu-old.json, with the jobs
            reads.errors = [:]
        }
        // The device list has its own read.
        reads.errors = [.devices: broke]
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
        let devices = reads.devices
        (reads.errors, reads.devices) = ([:], nil)
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
        reads.devices = devices
        // A CLI that names fewer readers does not make the others fine.
        let kept = home
        home.tracks[.found] = nil
        home.readers = [.inside]
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
        home = kept
        // A reader that the CLI learned later counts too.
        home.readers.append(HomePart(rawValue: "links"))
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
    }

    func testTheOldOneGivesTheTime() throws {
        says(sentence(minutes: 16), .look, "Old numbers, last read 07:50")
        says(sentence(minutes: 24 * 60), .look, "Old numbers, last read 23 Dec")
        says(sentence(minutes: 6), .look, "Old numbers, last read 07:50") // the jobs are old after 5 minutes
        // The rest is new, only one part is from 04:50.
        home.tracks[.found] = ThingsTrack(kept: now - 3 * 3600)
        says(sentence(), .look, "Old numbers, last read 04:50")
    }

    func testBeforeTheFirstAnswer() {
        let full = reads
        (home, reads, told, dryRun) = (ThingsHome(), HostReads(), ThingsTold(), nil)
        says(sentence(), .quiet, "Nothing is read yet")
        told.hasLookedAround = true
        home.want([.found])
        says(sentence(), .quiet, "Looking...")
        says(sentence(reading: [.status]), .quiet, "Looking...")
        home.wanted = []
        fail(home.readers)
        says(sentence(), .look, "Mini Host could not read this Mac")
        fail([.inside], missing)
        says(sentence(), .look, "Mini Host cannot find its helper")
        reads = full
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
    }

    func testOnlyThisMacIsNotEverythingAtHome() throws {
        let text = #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"found","ok":true}],"things":[],"gaps":[{"what":"The home network","why":"nothing answered","right":"Local Network"}]}"#
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: .found, now: now)
        says(sentence(), .quiet, "Only this Mac so far", "Checked 07:50")
    }

    func testTheFirstOfManyTroubles() throws {
        try open("certificate")
        says(sentence(), .look, "The certificate of photos.noa.home ends in 14 days", "Checked 07:50")
        fail([.found])
        says(sentence(), .look, "The certificate of photos.noa.home ends in 14 days", "Old numbers, last read 07:50")
        fail([.ports])
        says(sentence(), .look, "Old numbers, last read 07:50")

        try open("power") // the copy is 9 days old too
        says(sentence(), .look, "garage-ups: The power is out, so look at the minutes left and turn off what can wait", "Checked 21:40")
        fail([.inside])
        says(sentence(), .look, "restic NAS: The last good copy is 9 days old", "Old numbers, last read 21:40")
    }

    func testANewThingComesLastAndTheWordOfThePersonEndsIt() throws {
        try open("new")
        says(sentence(), .look, "Studio mini: Only about 0.0 GB of memory is free, so close something before you start one more virtual machine", "A guess. Checked 21:40")
        fail([.inside, .copies])
        says(sentence(), .look, "A Linux computer: This is on your network for the first time: say if it is yours", "Old numbers, last read 21:40")
        told.things["machine:4c:5f:70:00:00:40"] = .init(isMine: true)
        says(sentence(), .look, "Old numbers, last read 21:40")

        try open("certificate")
        told.things = ["site:photos.noa.home": .init(isMine: false)]
        says(sentence(), .fine, "Everything at home is fine", "Checked 07:50")
    }

    func testAGuessSaysSo() throws {
        let text = try String(contentsOf: folder.appendingPathComponent("noa/ports.certificate.json"), encoding: .utf8).replacingOccurrences(of: #""sure":"read""#, with: #""sure":"guess""#)
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: .ports, now: now)
        says(sentence(), .look, "The certificate of photos.noa.home ends in 14 days", "A guess. Checked 07:50")
        fail([.copies])
        says(sentence(), .look, "The certificate of photos.noa.home ends in 14 days", "A guess. Old numbers, last read 07:50")
    }

    private func take(_ part: HomePart, _ text: String) throws {
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: part, now: now)
    }

    /// The last thing that anybody read is "the power is out". Nobody read that it came back.
    func testATroubleThatIsTooOldNeverTurnsIntoFine() throws {
        func inside(_ file: String) throws -> String { try String(contentsOf: folder.appendingPathComponent("noa/\(file)"), encoding: .utf8).replacingOccurrences(of: "2026-12-23T21:40:00Z", with: "2026-12-23T07:50:00Z") }
        try take(.inside, inside("inside.power.json"))
        XCTAssertTrue(sentence(minutes: 0.9).text.hasPrefix("garage-ups: The power is out"))
        says(sentence(minutes: 1.1), .look, "Old numbers, last read 07:50")
        let kept = home
        home.tracks[.copies] = nil
        says(sentence(minutes: 1.1), .look, "Old numbers, last read 07:50") // partial
        home = kept
        try take(.found, #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"found","ok":true}],"things":[],"gaps":[{"what":"The home network","why":"nothing answered","right":"Local Network"}]}"#)
        says(sentence(), .look, "garage-ups: The power is out, so look at the minutes left and turn off what can wait", "Checked 07:50")
        says(sentence(minutes: 1.1), .look, "Old numbers, last read 07:50") // only this Mac
        home = kept
        try take(.ports, String(contentsOf: folder.appendingPathComponent("noa/ports.certificate.json"), encoding: .utf8))
        says(sentence(minutes: 1.1), .look, "The certificate of photos.noa.home ends in 14 days", "Old numbers, last read 07:50")
    }

    /// Names come from other machines, so they are data: they may not break the line, turn it around or fill the screen.
    func testANameOfAnotherMachineIsOnlyAName() throws {
        func says(_ name: String, _ look: String, _ want: String, line: UInt = #line) throws {
            func quoted(_ text: String) throws -> String { try String(decoding: JSONEncoder().encode(text), as: UTF8.self) }
            try take(.found, #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"found","ok":true}],"gaps":[],"things":[{"id":"machine:x","kind":"mac","name":\#(quoted(name)),"facts":[{"name":"state","value":"down","sure":"said","source":"x","at":"2026-12-23T07:50:00Z","max_age_ns":0,"look":\#(quoted(look))}]}]}"#)
            XCTAssertEqual(sentence().text, want, line: line)
        }
        try says("Dr. Noas iMac", "Dr. Noas iMac is down, says Watchkeeper. Look at it.", "Dr. Noas iMac is down, says Watchkeeper")
        try says("Dr. Noas iMac", "It is down. Look at it.", "Dr. Noas iMac: It is down")
        try says("a\u{202E}b\n\u{7}c", "It is down.", "ab c: It is down")
        try says("", "It is down.", "It is down")
        let long = String(repeating: "n", count: 600), short = String(repeating: "n", count: 40) + "..."
        try says(long, "It is down.", "\(short): It is down")
        try says(long, "\(long) is down. Look at it.", "\(short) is down")
        try says("x", String(repeating: "y", count: 600), "x: " + String(repeating: "y", count: 157) + "...")
    }

    /// A reader can work while a part of it failed. The gaps of the calm home are there every day, any other one is a failure.
    func testAGapThatIsNotCalmIsNotFine() throws {
        for (why, isCalm) in [("A program holds port 443 (caddy), and no Caddyfile is named in the settings. Add caddyfile under [things] in minihost.toml.", true), ("None is named in the settings. Add [[things.restic]] to minihost.toml", true), ("It ended with error 1", false), ("permission denied", false), ("it did not answer in time", false), ("the program is not there", true)] {
            try take(.inside, #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"inside","ok":true}],"things":[],"gaps":[{"what":"UPS garage-ups","why":"\#(why)"}]}"#)
            says(sentence(), isCalm ? .fine : .look, isCalm ? "Everything at home is fine" : "The last check is not complete", "Checked 07:50")
        }
    }

    /// The jobs, the internet and Needs You stand in no answer of `things`.
    func testWhatTheAppOfTodayKnowsCountsToo() throws {
        try open("certificate")
        func change<T: CLIReport>(_ report: T?, _ keys: [String: Any]) throws -> T {
            let whole = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(report))) as? [String: Any])
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole.merging(keys) { $1 }))
        }
        let calm = reads
        reads.status = try change(calm.status, ["checks": ["passes": [String](), "failures": ["Mini Host.app signature"]], "status": "red"])
        XCTAssertTrue(sentence().text.hasPrefix("1 check failed"), sentence().text)
        try open("power")
        reads.status = try change(reads.status, ["checks": ["passes": [String](), "failures": ["Mini Host.app signature"]], "status": "red"])
        XCTAssertTrue(sentence().text.hasPrefix("garage-ups: The power is out"), "its minutes run out")
        try open("certificate")
        reads.status = try change(calm.status, ["pending_scripts": [["name": "a.sh", "path": "/tmp/a.sh", "reason": "it needs a password"]]])
        says(sentence(), .look, "The certificate of photos.noa.home ends in 14 days", "Checked 07:50")
        told.things = ["site:photos.noa.home": .init(isMine: false)]
        says(sentence(), .look, "Needs You, 1 to look at", "Checked 07:50")
        reads.status = calm.status
        reads.topology = try change(calm.topology, ["errors": ["a probe"]])
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
        reads.topology = try change(calm.topology, ["network": NSNull()])
        says(sentence(), .look, "The last check is not complete", "Checked 07:50")
        let network = try XCTUnwrap(object("topology.json")["network"] as? [String: Any]), wan = try XCTUnwrap(network["wan"] as? [String: Any])
        reads.topology = try change(calm.topology, ["network": network.merging(["wan": wan.merging(["state": "down"]) { $1 }, "latency": ["source": "ping", "mode": "live"]]) { $1 }])
        says(sentence(), .look, "No internet since 07:50", "Checked 07:50")
    }

    /// One line: what works first, then who has the rest, and the time at its end.
    func testTheJobsAreToldByWhatWorks() throws {
        let state = try XCTUnwrap(object("states/fix-menu-nobody.json")["status"] as? [String: Any]), groups = try XCTUnwrap(state["groups"] as? [[String: Any]])
        let sample = try XCTUnwrap((groups[0]["rows"] as? [[String: Any]])?.first)
        func job(_ index: Int, _ exit: Int) -> [String: Any] {
            var row = sample
            (row["id"], row["name"], row["last_exit_code"], row["last_exit_text"]) = ("user:com.noa.job\(index)", "com.noa.job\(index)", exit, "\(exit)")
            (row["day_runs"], row["last_result"]) = (nil, nil)
            return row
        }
        let calm = reads
        func jobs(good: Int, bad: Int) throws {
            let rows = (0..<good).map { job($0, 0) } + (good..<good + bad).map { job($0, 1) }
            let whole = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(calm.status))) as? [String: Any])
            reads.status = try JSONDecoder().decode(CLIStatusSnapshot.self, from: JSONSerialization.data(withJSONObject: whole.merging(["status": bad > 0 ? "red" : "green", "groups": [["id": "home", "title": "Home", "rows": rows]]]) { $1 }))
        }
        try jobs(good: 27, bad: 3)
        XCTAssertEqual([sentence().text, sentence().note], ["27 of 30 jobs are fine", "Checked 07:50"])
        XCTAssertTrue(sentence().isAboutJobs, "a press opens Jobs")
        XCTAssertEqual(sentence(working: 1).text, "27 of 30 jobs are fine, 1 is being fixed")
        XCTAssertEqual(sentence(working: 2).text, "27 of 30 jobs are fine, 2 are being fixed")
        XCTAssertEqual(sentence(waiting: 1, working: 2).text, "27 of 30 jobs are fine, 1 waits for you")
        XCTAssertEqual(sentence(working: 9).progress?.working, 3, "never more than failed")
        try jobs(good: 0, bad: 2)
        XCTAssertEqual(sentence().text, "2 jobs need a fix")
        try jobs(good: 30, bad: 0)
        XCTAssertEqual([sentence().text, sentence().progress?.good.description], ["Everything at home is fine", "30"])
        XCTAssertFalse(sentence().isAboutJobs, "a press opens Overview")
        XCTAssertEqual(sentence().lamp, .fine)
        // One Mac that nobody told about the home yet: the jobs are what is known.
        (home, told) = (ThingsHome(), ThingsTold(hasLookedAround: false))
        XCTAssertEqual([sentence().text, sentence().progress?.good.description], ["All 30 jobs are fine", "30"])
        XCTAssertEqual(sentence().lamp, .quiet, "nobody read the home, so the icon does not say that all is fine")
        try open("calm")
        told = ThingsTold(hasLookedAround: true)
        // A failed check has no row below, so the line keeps saying it.
        try jobs(good: 27, bad: 3)
        let whole = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(reads.status))) as? [String: Any])
        reads.status = try JSONDecoder().decode(CLIStatusSnapshot.self, from: JSONSerialization.data(withJSONObject: whole.merging(["checks": ["passes": [String](), "failures": ["Mini Host.app signature"]]]) { $1 }))
        XCTAssertTrue(sentence().text.hasPrefix("1 check failed"), sentence().text)
        XCTAssertNil(sentence().progress)
        XCTAssertTrue(sentence(waiting: 1).text.hasPrefix("1 check failed"), "the job that waits has its own row")
    }

    func testTheWordsForEachCount() throws {
        func text(_ good: Int, failed: Int = 0, unknown: Int = 0, waiting: Int = 0, working: Int = 0) throws -> String {
            let state = try XCTUnwrap(object("states/fix-menu-nobody.json")["status"] as? [String: Any]), groups = try XCTUnwrap(state["groups"] as? [[String: Any]])
            let sample = try XCTUnwrap((groups[0]["rows"] as? [[String: Any]])?.first)
            let rows = try [(good, 0), (failed, 1)].flatMap { count, exit in
                try (0..<count).map { _ in try JSONDecoder().decode(CLIJobRow.self, from: JSONSerialization.data(withJSONObject: sample.merging(["last_exit_code": exit, "last_exit_text": "\(exit)"]) { $1 })) }
            }
            return try XCTUnwrap(JobProgress(JobHealth(rows, unreadable: unknown), waiting: waiting, working: working)).text
        }
        XCTAssertEqual(try text(1), "1 of 1 job is fine")
        XCTAssertEqual(try text(1, failed: 1), "1 of 2 jobs is fine")
        XCTAssertEqual(try text(0, failed: 1, unknown: 2), "1 job needs a fix")
        XCTAssertEqual(try text(28, unknown: 2), "28 of 30 jobs are fine, 2 not known")
        XCTAssertEqual(try text(0, unknown: 2), "0 of 2 jobs are fine, 2 not known")
        XCTAssertEqual(try text(27, failed: 3, waiting: 2, working: 1), "27 of 30 jobs are fine, 2 wait for you")
        XCTAssertNil(JobProgress(JobHealth()))
    }

    func testTheEndOfTheLineIsShort() {
        for (detail, note) in [("Checked 07:50", "Checked 07:50"), ("A guess. Checked 07:50", "A guess, 07:50"), ("Old numbers, last read 07:50", "Old, 07:50"), ("A guess. Old numbers, last read 23 Dec", "A guess, Old, 23 Dec"), ("The last check is not complete", "Not complete")] {
            XCTAssertEqual(MenuSentence(lamp: .look, text: "x", detail: detail).note, note)
        }
        XCTAssertNil(MenuSentence(lamp: .quiet, text: "Looking...", detail: nil).note)
    }

    func testTheWordsOfTheFirstWindow() throws {
        let board = try String(contentsOf: folder.appendingPathComponent("../../../docs/design/canvas/WideFirst.dc.html").standardizedFileURL, encoding: .utf8)
        for words in [FirstWords.title, FirstWords.text, FirstWords.button, FirstWords.note] { XCTAssertTrue(board.contains(">\(words)<"), words) }
        // One button and no link, on the board and in the view that the sample `first` draws.
        let view = try String(contentsOf: folder.appendingPathComponent("../../../Sources/MiniHostApp/Wide/FirstWindow.swift").standardizedFileURL, encoding: .utf8)
        XCTAssertFalse(board.contains(CopyLookPage.entry) || view.contains("CopyLookPage"))
        XCTAssertEqual(view.components(separatedBy: "Button(").count, 2, "Look Around only")
    }
}
