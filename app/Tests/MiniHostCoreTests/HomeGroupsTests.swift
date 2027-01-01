import Foundation
@testable import MiniHostCore
import XCTest

/// The page "All groups" on Home: which group stands where, every word, and the one step of each.
final class HomeGroupsTests: XCTestCase {
    private typealias Json = [String: Any]
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private struct Drawn { let page: HomeGroups, attention: AttentionList, menu: MenuSentence, nodes: NodeJobs, side: String?, hasList: Bool, home: (HomeLook) -> HomePage }

    override func setUp() {
        let zone = NSTimeZone.default
        NSTimeZone.default = TimeZone(identifier: "UTC")!
        addTeardownBlock { NSTimeZone.default = zone }
    }

    private func object(_ name: String) throws -> Json { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? Json, name) }

    /// A state file as the app opens it. `things` changes the list of one reader, `state` the file itself.
    private func draw(_ file: String, devices: DevicesRead = DevicesRead(), hasPages: Bool = HomeGroups.hasPages, state change: (inout Json) -> Void = { _ in }, things: (String, [Json]) -> [Json] = { $1 }, gaps: [String: [(String, String)]] = [:], failed: [String] = [], fleetError: String? = nil) throws -> Drawn {
        var state = try object("states/\(file).json")
        change(&state)
        func read<T: CLIReport>(_ key: String, _ base: String) throws -> T? {
            if state[key] is NSNull { return nil }
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object(base).merging(state[key] as? Json ?? [:]) { $1 }))
        }
        let scene = try (state["things"] as? String).flatMap { try object("noa/scenes.json")[$0] as? Json }
        var reads = try HostReads(status: read("status", "status.json"), topology: read("topology", "topology.json"), devices: read("devices", "device-list.json"), plan: read("plan", "plan.json"))
        for part in HostPart.allCases where (state["errors"] as? Json)?["\(part)"] != nil { reads.errors[part] = CLIError("it broke") }
        let now = try XCTUnwrap(JobRunFormatting.parseDate(state["now"] as? String ?? scene?["now"] as? String ?? reads.status?.checkedAt ?? reads.topology?.generatedAt ?? "2026-12-21T13:58:05Z"))
        var home = ThingsHome()
        if (scene?["answers"] as? Json)?["machines"] != nil { home.readers = HomePart.readers + [.machines] }
        for (part, name) in scene?["answers"] as? [String: String] ?? [:] {
            var answer = try object("noa/\(name)")
            answer["things"] = things(part, answer["things"] as? [Json] ?? [])
            answer["gaps"] = (answer["gaps"] as? [Json] ?? []) + (gaps[part] ?? []).map { ["what": $0.0, "why": $0.1] }
            if failed.contains(part) { home.take(.failure(CLIError("it broke")), of: HomePart(rawValue: part), now: now); continue }
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: answer)), exitCode: 0)), of: HomePart(rawValue: part), now: now)
        }
        let told = ThingsTold(hasLookedAround: !home.answers.isEmpty), preview: CLIApplyResult? = try read("applyDryRun", "apply-dry-run.json")
        let fleet: CLIFleetReport? = state["fleet"] == nil ? nil : try read("fleet", "fleet.json"), nodes = NodeJobs(reads.status, fleet, now: now, error: fleetError)
        let needsYou = NeedsYouList(status: reads.status, plan: reads.plan, applyDryRun: preview, topology: reads.topology, change: ChangeState.of(preview).change, nodes: nodes.others)
        let network = NetworkAttentionSummary.evaluate(topology: reads.topology, devices: reads.devices, status: reads.status, now: now), attention = AttentionList(nodes, network: network, needsYou: needsYou, now: now)
        let today = MenuPresentation.build(status: reads.status, needsYou: needsYou, error: reads.errors[.status], isOld: reads.isOld(.status, now: now), now: now).with(nodes.warnings)
        let page = HomePage(home, told: told, map: reads.topology, mapTrack: nil, now: now)
        return Drawn(
            page: HomeGroups(page, home: home, told: told, reads: reads, nodes: nodes, attention: attention, needsYou: needsYou, today: today, devices: devices, hasPages: hasPages, now: now), attention: attention,
            menu: MenuSentence.of(home: home, told: told, reads: reads, today: today, needsYou: needsYou, network: network, nodes: nodes, now: now),
            nodes: nodes, side: nodes.headText(home, told: told, now: now), hasList: page.hasList,
            home: { HomePage(home, told: told, map: reads.topology, mapTrack: nil, look: $0, now: now) }
        )
    }

    private func calm(_ more: Json = [:], devices: DevicesRead = DevicesRead(), hasPages: Bool = HomeGroups.hasPages, things: (String, [Json]) -> [Json] = { $1 }) throws -> HomeGroups {
        try draw("menu-fine", devices: devices, hasPages: hasPages, state: { for (key, value) in more { $0[key] = ($0[key] as? Json ?? [:]).merging(value as? Json ?? [:]) { $1 } } }, things: things).page
    }
    private func row(_ page: HomeGroups, _ kind: HomeGroups.Kind) throws -> HomeGroups.Row { try XCTUnwrap(page.rows.first { $0.kind == kind }) }

    // MARK: - where a group stands

    func testAllFine() throws {
        let page = try calm()
        XCTAssertEqual(page.rows.map(\.part), Array(repeating: .fine, count: 9))
        XCTAssertEqual(page.parts.map(\.title), ["All fine"])
        XCTAssertEqual(page.subtitle, "Nothing waits for you. Seen just now")
        XCTAssertFalse(page.rows.contains(where: \.isMain))
    }

    func testEachGroupIsOneRowInTheOrderOfTheDrawing() throws {
        XCTAssertEqual(try calm().rows.map(\.title), ["Jobs", "Disks and backups", "Network", "Machines", "Apps and services", "Web addresses", "AI", "Passwords", "Tools and updates"])
    }

    /// The drawing HomeAll: a job failed, this Mac has no backup, and five devices have no name.
    func testThreeNextSteps() throws {
        let page = try three(), next = try XCTUnwrap(page.parts.first).rows
        XCTAssertEqual(page.parts.map { "\($0.title) \($0.rows.count)" }, ["Next steps 3", "All fine 6"])
        XCTAssertEqual(next.map(\.kind), [.jobs, .disks, .network])
        XCTAssertEqual(page.subtitle, "3 things have a next step, the rest is fine. Seen just now")
        XCTAssertEqual(next.map { $0.step?.title }, ["See what failed", "Turn on backups", "Name them"])
        XCTAssertEqual(try row(page, .jobs).words, "30 jobs, 1 failed", "as on Jobs, see NoaTests")
        XCTAssertTrue(try row(page, .disks).words.hasSuffix("1 Mac has no backup"))
        XCTAssertTrue(try row(page, .network).words.hasSuffix("have no name"))
    }

    func testOnlyTheFirstRowThatFailedHasTheBlueButton() throws {
        XCTAssertEqual(try three().rows.filter(\.isMain).map(\.kind), [.jobs])
        // No name and no backup are a next step, and nothing failed.
        let page = try calm(devices: noa(), things: withoutCopies)
        XCTAssertEqual(page.parts.map(\.title), ["Next steps", "All fine"])
        XCTAssertFalse(page.rows.contains(where: \.isMain))
    }

    private func three() throws -> HomeGroups { try draw("home-groups", devices: noa()).page }
    private func noa(at day: String? = nil) throws -> DevicesRead {
        var read = DevicesRead(), answer = try object("home-devices.json")
        if let day { answer["at"] = day }
        read.take(.success(try JSONDecoder().decode(CLIHomeDevices.self, from: JSONSerialization.data(withJSONObject: answer))), now: try XCTUnwrap(JobRunFormatting.parseDate("2026-12-23T07:50:00Z")))
        return read
    }
    private func withoutCopies(_ part: String, _ things: [Json]) -> [Json] { things.filter { $0["kind"] as? String != "copy" } }

    func testNothingReadIsNotFineAndNotZero() throws {
        let page = try draw("menu-fine", state: { for key in ["status", "topology", "devices", "plan", "applyDryRun"] { $0[key] = NSNull() }; $0["things"] = nil }).page
        XCTAssertEqual(page.parts.map { "\($0.title) \($0.rows.count)" }, ["Not read 9"])
        for row in page.rows {
            XCTAssertNil(row.words.rangeOfCharacter(from: .decimalDigits), "\(row.kind) counts what nobody read: \(row.words)")
            XCTAssertEqual(row.step?.goal, .again)
        }
        XCTAssertEqual(page.subtitle, "9 groups were not read")
    }

    func testAGroupWhoseSourceFailedStandsUnderNotRead() throws {
        for (part, kinds) in [("topology", [HomeGroups.Kind.disks, .network, .apps, .ai, .passwords]), ("status", [.jobs, .tools]), ("plan", [.tools])] {
            let page = try draw("menu-fine", state: { $0["errors"] = [part: "stopped"] }).page
            XCTAssertEqual(page.rows.filter { $0.part == .notRead }.map(\.kind), kinds, part)
            XCTAssertEqual(page.parts.map(\.title), ["All fine", "Not read"])
            XCTAssertEqual(page.subtitle, "\(kinds.count == 1 ? "1 group was" : "\(kinds.count) groups were") not read, the rest is fine. Seen just now")
        }
    }

    func testDisksOfAnOldAnswerAreNotCounted() throws {
        let disks = try XCTUnwrap(object("topology.json")["disks"])
        let page = try draw("menu-fine", state: { $0["errors"] = ["topology": "stopped"]; $0["topology"] = ($0["topology"] as? Json ?? [:]).merging(["disks": disks]) { $1 } }).page
        XCTAssertFalse(try row(page, .disks).words.contains("5 disks"))
        XCTAssertTrue(try row(page, .disks).words.hasSuffix("Not read: the disks"))
    }

    func testAPartThatIsMissingIsNamed() throws {
        let page = try draw("menu-fine", state: { $0["things"] = "scan" }).page
        XCTAssertEqual(try row(page, .machines).part, .notRead)
        XCTAssertTrue(try row(page, .machines).words.contains("Not read: the home network"))
    }

    /// The remarks of the readers that stand there every day. The main facts of the group were read.
    func testARemarkDoesNotMoveAGroupToNotRead() throws {
        let nameless = "It gives only a port or an address, so there is no host name to show.", noServer = "No program of this user listens on that port. It is off, or it belongs to another user."
        func page(_ part: String, _ gaps: [(String, String)]) throws -> HomeGroups { try draw("menu-fine", state: { if part == "machines" { $0["things"] = part } }, gaps: [part: gaps]).page }
        let ports = try page("ports", [("sites of the Caddyfile with no name, on port 8080, 8090", nameless), ("what answers behind wiki.noa.home", noServer), ("where a site leads: photos.noa.home", "A name or an address there is a variable or is not understood.")])
        XCTAssertEqual(try row(ports, .web).words, "2 addresses, 2 more have no name. The next certificate ends in 71 days")
        XCTAssertEqual(try row(page("ports", [("sites of the Caddyfile with no name, on port 8080", nameless)]), .web).words, "2 addresses, 1 more has no name. The next certificate ends in 71 days")
        XCTAssertEqual(try row(page("ports", [("sites of the tunnel with no name", nameless)]), .web).words, "2 addresses. The next certificate ends in 71 days", "the reader gives no number")
        for (part, gaps) in [("copies", [("Test of the backup restic NAS", "The file is not there"), ("Version of macOS now", "It ended with error 1")]),
                             ("machines", [("The free memory of Air", "It is older than a day"), ("The state of Air", "The settings give Mini Host no right to read it")]), ("found", [("the machine or the address of 3 names", "they did not answer in time")]), ("inside", [("GPU", "it is not understood")])] {
            XCTAssertFalse(try page(part, gaps).rows.contains { $0.part == .notRead && (part != "machines" || $0.kind == .machines) }, part) // that scene has no web server
        }
        XCTAssertEqual(ports.parts.map(\.title), ["All fine"])
        XCTAssertFalse(ports.rows.contains { $0.words.contains("Not read") })
    }

    /// Each main fact that a reader can miss.
    func testAMainFactThatWasNotReadMovesItsGroup() throws {
        for (part, what, why, kind) in [
            ("ports", "the Caddyfile", "This user may not read it.", HomeGroups.Kind.web), ("ports", "a part of the Caddyfile", "It is cut, not understood, or in another file. Some sites can be missing.", .web), ("ports", "the certificate of wiki.noa.home", "It did not answer in time.", .web),
            ("copies", "Time Machine", "It ended with error 1", .disks), ("copies", "Log of the backup restic NAS", "The file is not there", .disks), ("copies", "Updates of Homebrew", "It did not answer in time", .tools),
            ("found", "names on the network", "nothing said its name, or macOS holds the answers back", .machines), ("inside", "virtual machines of lume", "a file could not be read", .machines), ("found", "a gap of tomorrow", "nobody knows it yet", .machines), ("ports", "a gap of tomorrow", "nobody knows it yet", .web), ("copies", "a gap of tomorrow", "nobody knows it yet", .disks), ("copies", "Homebrew entries that could not be read: 2", "The name or the version is missing", .tools), ("machines", "The state of Air", "There is no saved answer that can be used", .machines),
        ] {
            let row = try row(draw("menu-fine", state: { if part == "machines" { $0["things"] = part } }, gaps: [part: [(what, why)]]).page, kind)
            XCTAssertEqual(row.part, .notRead, what)
            XCTAssertTrue(row.words.hasSuffix("Not read: \(["Time Machine", "Homebrew entries that could not be read: 2"].contains(what) ? what : what.prefix(1).lowercased() + what.dropFirst())"), row.words)
        }
    }

    /// "None" needs a reader that could look there.
    func testNoneIsSaidOnlyWhenItWasRead() throws {
        func words(_ part: String, _ what: String, _ why: String, _ kind: HomeGroups.Kind) throws -> String { try row(draw("menu-fine", things: { $1.filter { !["site", "update"].contains($0["kind"] as? String) } }, gaps: [part: [(what, why)]]).page, kind).words }
        XCTAssertEqual(try words("ports", "the Caddyfile", "It is not there.", .web), "Not read: the Caddyfile")
        XCTAssertEqual(try words("ports", "the sites of the tunnel", "The settings on this Mac have no list of sites. Cloudflare can keep that list.", .web), "Not read: the sites of the tunnel")
        XCTAssertEqual(try words("ports", "sites of a web server", "A program holds port 443 (caddy), and no Caddyfile is named in the settings.", .web), "Not read: sites of a web server")
        XCTAssertEqual(try words("copies", "Updates of Homebrew", "It did not answer in time", .tools), "Not read: updates of Homebrew")
        XCTAssertEqual(try row(draw("menu-fine", gaps: ["ports": [("the sites of the tunnel", "The settings on this Mac have no list of sites. Cloudflare can keep that list.")]]).page, .web).part, .fine, "the addresses of the Caddyfile are there")
    }

    /// The head of the sidebar says "last read failed".
    func testJobsOfMachinesThatWereNotReadAreNotFine() throws {
        for file in ["menu-fine", "pages-calm"] {
            let jobs = try row(draw(file, fleetError: "it broke").page, .jobs)
            XCTAssertEqual(jobs.part, .notRead, file)
            XCTAssertTrue(jobs.words.hasSuffix("Not read: the jobs of the other machines"), jobs.words)
        }
    }

    /// One other machine that gives no answer. Its jobs are from before.
    func testAMachineThatDidNotAnswerIsANextStep() throws {
        let drawn = try silent(1), jobs = try row(drawn.page, .jobs), machines = try row(drawn.page, .machines)
        XCTAssertEqual(jobs.part, .notRead)
        XCTAssertTrue(jobs.words.hasSuffix("Not read: the jobs of Air"), jobs.words)
        XCTAssertEqual(machines.part, .next)
        XCTAssertTrue(machines.words.hasSuffix(". 1 machine did not answer"), machines.words)
        XCTAssertEqual(machines.step?.title, "See it")
        XCTAssertEqual(drawn.page.subtitle, "1 thing has a next step, 1 group was not read, the rest is fine. Seen just now")
        XCTAssertEqual(drawn.menu.text, "1 machine did not answer")
        XCTAssertEqual(drawn.menu.lamp, .look)
        let two = try silent(2)
        XCTAssertTrue(try row(two.page, .machines).words.hasSuffix(". 2 machines did not answer"))
        XCTAssertEqual(try row(two.page, .machines).step?.title, "See them")
        XCTAssertEqual(two.menu.text, "2 machines did not answer")
    }

    /// The calm home, with the first machines of a fleet silent. The others are up.
    private func silent(_ count: Int, isNew: Bool = false) throws -> Drawn {
        var fleet = try object("states/pages-calm-air-old.json")["fleet"] as? Json ?? [:], nodes = try XCTUnwrap(fleet["nodes"] as? [Json])
        for index in nodes.indices where nodes[index]["access"] as? String != "full" { nodes[index]["read_at"] = "2026-12-23T07:49:00Z" }
        let others = nodes.indices.filter { !["full", "liveness"].contains(nodes[$0]["access"] as? String ?? "") }
        for index in others.prefix(count) { nodes[index]["state"] = "old" }
        if isNew {
            nodes[others[0]]["as_of"] = nil
            fleet["groups"] = [Json]()
        }
        fleet["nodes"] = nodes
        return try draw("menu-fine", state: { $0["fleet"] = fleet })
    }

    func testNoStateSaysFineOfAMachineThatIsSilent() throws {
        var seen: Set<String> = []
        for name in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter({ $0.hasSuffix(".json") }) {
            let drawn = try draw(String(name.dropLast(5)))
            for node in drawn.nodes.others {
                let isBad = node.troubleText != nil && !node.isAsleep
                if isBad {
                    XCTAssertNotEqual(try row(drawn.page, .machines).part, .fine, "\(name): \(node.troubleText ?? "")")
                    XCTAssertNotEqual(drawn.menu.lamp, .fine, name)
                }
                if isBad, !node.isCurrent, drawn.nodes.counts[node.id] ?? 0 > 0 { XCTAssertNotEqual(try row(drawn.page, .jobs).part, .fine, "\(name): \(node.name)") }
                seen.insert(isBad ? node.word ?? "" : node.isAsleep ? "asleep" : "up")
            }
        }
        XCTAssertTrue(seen.isSuperset(of: ["up", "asleep", "No answer", "Refused", "Down"]), "\(seen)")
    }

    func testAnAsleepMachineIsFine() throws {
        let drawn = try draw("nodes-asleep")
        XCTAssertTrue(drawn.nodes.others.contains(where: \.isAsleep))
        XCTAssertFalse(try row(drawn.page, .machines).words.contains("Not read: Air"))
    }

    func testTheTunnelBelongsToTheWebAddresses() throws {
        for what in ["the settings of the tunnel", "a part of the settings of the tunnel"] {
            let page = try draw("menu-fine", things: { $1.filter { $0["kind"] as? String != "site" } }, gaps: ["ports": [(what, "It could not be read.")]]).page
            XCTAssertEqual(try row(page, .web).words, "Not read: \(what)")
            XCTAssertEqual(try row(page, .web).part, .notRead)
            XCTAssertEqual(try row(page, .network).part, .fine, "its own facts were read")
        }
    }

    /// Caddy documents `{$SITE}` as a site name. The site is there, and nobody knows its address, so the calm reason does not win.
    func testASiteWhoseNameWasNotReadIsNotFine() throws {
        let why = "A name or an address there is a variable or is not understood."
        func home(_ what: String, sites: Int) throws -> Drawn {
            try draw("menu-fine", things: { part, all in
                let named = all.filter { $0["kind"] as? String == "site" }.prefix(sites).compactMap { $0["id"] as? String }
                return part == "ports" ? all.filter { $0["kind"] as? String != "site" || named.contains($0["id"] as? String ?? "") } : all
            }, gaps: ["ports": [(what, why)]])
        }
        for what in ["a part of the Caddyfile", "a part of the settings of the tunnel"] {
            let none = try home(what, sites: 0), one = try home(what, sites: 1)
            XCTAssertEqual(try row(none.page, .web).words, "Not read: \(what)")
            XCTAssertEqual(try row(none.page, .web).part, .notRead)
            XCTAssertNotEqual(none.menu.text, "Everything at home is fine")
            XCTAssertTrue(try row(one.page, .web).words.hasPrefix("1 address. "))
            XCTAssertTrue(try row(one.page, .web).words.hasSuffix("Not read: \(what)"))
            XCTAssertEqual(try row(one.page, .web).part, .notRead)
        }
        XCTAssertEqual(try row(home("the certificate of wiki.noa.home", sites: 1).page, .web).part, .fine, "a certificate keeps the reason")
    }

    /// Without a good answer there is no list of its jobs, so nobody can count them.
    func testTheJobsOfAMachineThatNeverAnsweredAreNotRead() throws {
        let drawn = try silent(1, isNew: true), jobs = try row(drawn.page, .jobs)
        XCTAssertEqual(drawn.nodes.counts["air"] ?? 0, 0)
        XCTAssertEqual(jobs.part, .notRead)
        XCTAssertTrue(jobs.words.hasSuffix("Not read: the jobs of Air"), jobs.words)
    }

    /// Without a Caddyfile and a tunnel in the settings nobody looked for an address.
    func testNoAddressSaysWhy() throws {
        let server = ("sites of a web server", "No Caddyfile is named in the settings. Add caddyfile under [things] in minihost.toml."), tunnel = ("names of a tunnel", "No file of cloudflared is named in the settings. Add cloudflared under [things] in minihost.toml.")
        func web(_ gaps: [(String, String)]) throws -> HomeGroups.Row { try row(draw("menu-fine", things: { part, all in part == "ports" ? all.filter { $0["kind"] as? String != "site" } : all }, gaps: ["ports": gaps]).page, .web) }
        XCTAssertEqual(try web([server, tunnel]).words, "Not set up")
        XCTAssertEqual(try web([server, tunnel]).part, .fine)
        XCTAssertNil(try web([server, tunnel]).step)
        XCTAssertEqual(try web([("sites of the tunnel with no name", "It gives only a port or an address, so there is no host name to show.")]).words, "No web address has a name")
    }

    func testDevicesOfAnotherDaySayHowOldTheyAre() throws {
        for (day, age) in [("20T07:50", ", read 3 days ago. "), ("22T07:50", ", read 1 day ago. "), ("22T07:51", "devices. ")] {
            let words = try row(calm(devices: noa(at: "2026-12-\(day):00Z")), .network).words
            XCTAssertTrue(words.contains(age), words)
        }
    }

    func testABackupThatOnlyFailedIsNoBackup() throws {
        let page = try calm { part, all in
            part != "copies" ? all : all.compactMap { thing in
                guard thing["kind"] as? String == "copy" else { return thing }
                var failed = thing
                failed["facts"] = (thing["facts"] as? [Json] ?? []).filter { $0["name"] as? String != "last_good" } + [["name": "last_failed", "value": "2026-12-22T07:31:05Z", "sure": "read", "source": "x", "at": "2026-12-23T07:50:00Z", "max_age_ns": 0]]
                return failed
            }
        }
        XCTAssertFalse(try row(page, .disks).words.contains("has a backup"))
    }

    /// The ports failed: the web addresses say it. The router, the Wi-Fi points and the devices were read.
    func testNetworkNeedsOnlyItsMainFacts() throws {
        let page = try draw("menu-fine", failed: ["ports", "found"]).page
        XCTAssertEqual(page.rows.filter { $0.part == .notRead }.map(\.kind), [.machines, .web])
    }

    /// A line that is too long loses whole sentences from its end.
    func testALineGetsShorterByWholeSentences() throws {
        XCTAssertEqual(try row(draw("menu-trouble").page, .web).lines, ["2 addresses. The certificate of photos.noa.home ends in 14 days", "2 addresses"])
        for row in try calm().rows { XCTAssertEqual(row.lines.first, row.words) }
    }

    /// A problem that somebody read stays a next step, also when a part of its group is missing now.
    func testAKnownProblemNeverMovesToNotRead() throws {
        let page = try draw("needs-you-disk", state: { $0["errors"] = ["topology": "stopped"] }).page
        XCTAssertEqual(try row(page, .disks).part, .next)
        XCTAssertTrue(try row(page, .disks).words.contains("Not read"))
    }

    // MARK: - words and steps

    func testOneMachineOnly() throws {
        let page = try calm { $0 == "found" || $0 == "inside" || $0 == "ports" ? $1.filter { ["machine:this", "machine:ec:08:6b:00:00:01"].contains($0["id"] as? String) || $0["kind"] as? String == "site" } : $1 }
        XCTAssertTrue(try row(page, .machines).words.hasPrefix("1 machine"))
    }

    func testAHomeWithoutServices() throws {
        let page = try calm(["topology": ["services": [Json]()]]) { part, all in part == "ports" ? all.filter { $0["kind"] as? String != "site" } : all }
        for (kind, words) in [(HomeGroups.Kind.apps, "No service was found on this Mac"), (.web, "No web address was found"), (.ai, "No assistant and no model was found"), (.passwords, "1Password was not found on this Mac")] {
            let row = try row(page, kind)
            XCTAssertEqual(row.words, words)
            XCTAssertEqual(row.step, kind == .ai ? .init(title: "Connect an agent", goal: .agent) : nil, "\(kind) has nowhere to go")
            XCTAssertEqual(row.part, .fine)
        }
    }

    private func service(_ name: String, _ healthy: Bool = true) -> Json { ["name": name, "bind": "127.0.0.1", "port": 8000 + name.count, "owner_job": "", "healthy": healthy] }

    func testServicesStandInOneGroupEach() throws {
        let page = try calm(["topology": ["services": ["caddy", "photos", "family-assistant", "ollama", "1password-connect", "database", "wiki", "solar-api"].map { service($0) }]])
        XCTAssertEqual(try row(page, .apps).words, "5 run on Studio mini")
        XCTAssertEqual(try row(page, .apps).apps.count + row(page, .apps).more, 5)
        XCTAssertEqual(try row(page, .apps).step?.goal, .panel(Thing.thisMac))
        XCTAssertEqual(try row(page, .ai).words, "1 assistant, 1 model on this Mac")
        XCTAssertEqual(try row(page, .passwords).words, "1Password answers. Mini Host knows names only")
        XCTAssertEqual(try row(page, .passwords).step, .init(title: "Check now", goal: .refresh))
        XCTAssertEqual(try row(page, .web).step?.goal, .panel("app:Caddy@\(Thing.thisMac)"))
    }

    func testAServiceThatNobodyAskedIsNeitherRunningNorBroken() throws {
        let far = service("wiki", false).merging(["bind": "198.51.100.77", "not_read": true]) { _, new in new }
        let error = "host map: service wiki was not asked, because only Tailscale can say whose address it has, and a Tailscale client was not read"
        let apps = try row(calm(["topology": ["services": [service("photos"), far], "errors": [error]]]), .apps)
        XCTAssertEqual(apps.part, .notRead)
        XCTAssertFalse(apps.hasFailed || apps.words.contains("Wiki") || apps.words.contains("2 run"), apps.words)
        XCTAssertTrue(apps.words.contains("one service"), apps.words)
    }

    func testAServiceThatDoesNotAnswerIsNotCountedAsRunning() throws {
        let page = try calm(["topology": ["services": [service("photos"), service("wiki", false), service("1password-connect", false)]]])
        XCTAssertEqual(try row(page, .apps).words, "1 runs on Studio mini. Wiki does not answer")
        XCTAssertEqual(try row(page, .apps).part, .next)
        XCTAssertEqual(try row(page, .passwords).words, "1Password does not answer")
    }

    func testWebAddressesSayWhenTheNextCertificateEnds() throws {
        XCTAssertEqual(try row(calm(), .web).words, "2 addresses. The next certificate ends in 71 days")
    }

    func testUpdatesAreCountedAndTheSafeOnesNamed() throws {
        let row = try row(calm(), .tools)
        XCTAssertEqual(row.words, "5 updates, 2 of them are safe to take now")
        XCTAssertEqual(row.step, .init(title: "See the 2", goal: .section(.setup)))
    }

    func testDevicesAreNamedOnlyAfterTheRouterWasAsked() throws {
        let page = try draw("home-list").page
        XCTAssertFalse(try row(page, .network).words.contains("no name"))
        XCTAssertEqual(try row(page, .network).step?.goal, .devices(.all))
        XCTAssertEqual(try row(three(), .network).step?.goal, .devices(.noName))
    }

    func testBackupsOpenAtTheMachineWithoutOne() throws { XCTAssertEqual(try row(three(), .disks).step?.goal, .backups) }

    /// ThingsStoreTests presses each of them on a Mac. Here the text of HomeView has to do something for each goal, so no press is lost.
    func testEachCardAndEachStepOpensAPageThatExists() throws {
        XCTAssertTrue(HomeGroups.hasPages)
        let view = try String(contentsOf: folder.appendingPathComponent("../../../Sources/MiniHostApp/Wide/HomeView.swift"), encoding: .utf8)
        let go = try XCTUnwrap(view.components(separatedBy: "func go(_ goal: HomeGroups.Goal) {").last?.components(separatedBy: "\n    }\n").first)
        XCTAssertFalse(go.contains("break") || go.contains("default"), go)
        XCTAssertTrue(go.contains("case .agent: agent.open()") && go.contains("case .copy: copy.openMake()"), go)
        XCTAssertEqual(try calm().cards.map(\.goal), [.copy, .agent])
        for name in ["home-groups", "home-groups-fine", "home-groups-unread"] { for row in try draw(name).page.rows where row.part != .fine { XCTAssertNotNil(row.step, "\(name): \(row.kind)") } }
    }

    func testTheCardsAreThereOnlyWithTheirPages() throws {
        let off = try calm(["topology": ["services": [service("ollama")]]], hasPages: false)
        XCTAssertEqual(off.cards, [])
        XCTAssertEqual(try row(off, .ai).step?.goal, .panel("app:Ollama@\(Thing.thisMac)"))
        let on = try calm(["topology": ["services": [service("ollama")]]], hasPages: true)
        XCTAssertEqual(on.cards.map(\.title), ["Set up another Mac like this", "Let an AI agent know this home"])
        XCTAssertEqual(try row(on, .ai).step, .init(title: "Connect an agent", goal: .agent))
    }

    func testTheListIsTheOpenFormOfMachines() throws {
        XCTAssertEqual(try row(calm(hasPages: false), .machines).step, .init(title: "See them", goal: .list))
        var look = HomeLook(showsGroups: true)
        look.showsList = true
        XCTAssertTrue(look.showsGroups, "the switch leads back to the groups")
    }

    /// A thing that the person hid stands only in the list. So the group opens it in every state, also with "Look again" or "Add a machine" as its step.
    func testMachinesAlwaysOpensTheList() throws {
        var seen: Set<HomeGroups.Part> = []
        for name in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter({ $0.hasSuffix(".json") }) {
            for hasPages in [false, true] {
                let drawn = try draw(String(name.dropLast(5)), hasPages: hasPages), machines = try row(drawn.page, .machines)
                XCTAssertEqual(machines.opens, drawn.hasList ? .list : nil, name)
                if drawn.hasList { seen.insert(machines.part) }
            }
        }
        XCTAssertEqual(seen, Set(HomeGroups.Part.allCases))
        XCTAssertEqual(try calm().rows.filter { $0.opens != nil }.map(\.kind), [.machines])
    }

    func testTheListOpensAndGoesBackInEveryStateOfMachines() throws {
        var seen: Set<HomeGroups.Part> = []
        for name in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter({ $0.hasSuffix(".json") }) {
            let drawn = try draw(String(name.dropLast(5))), machines = try row(drawn.page, .machines)
            guard machines.opens == .list else { continue }
            var look = HomeLook(showsGroups: true)
            look.openList()
            XCTAssertTrue(drawn.home(look).showsList, name)
            look.goBack()
            XCTAssertFalse(drawn.home(look).showsList, name)
            XCTAssertTrue(look.showsGroups, "\(name): back to All groups")
            seen.insert(machines.part)
        }
        XCTAssertEqual(seen, Set(HomeGroups.Part.allCases))
        // The list of a tile of the map goes back to the map.
        var tile = HomeLook(showsList: true, only: "x")
        tile.goBack()
        XCTAssertEqual(tile, HomeLook())
    }

    func testARowDoesNotContradictItself() throws {
        XCTAssertEqual(try row(draw("menu-trouble").page, .web).words, "2 addresses. The certificate of photos.noa.home ends in 14 days", "the certificate is said once")
        XCTAssertFalse(try row(draw("home-list").page, .disks).words.contains("No disk"), "a disk that is full is a disk")
        XCTAssertFalse(try row(draw("pages-menu").page, .tools).words.contains("No update"), "nobody read the updates")
        XCTAssertTrue(try row(draw("menu-fine", state: { $0["errors"] = ["topology": "stopped"] }).page, .network).words.hasPrefix("Not read since "))
    }

    func testANewThingAsksWhoseItIs() throws {
        let page = try draw("home-new", things: { part, all in part == "inside" ? [] : all }).page, row = try row(page, .machines)
        XCTAssertTrue(row.words.contains("A Linux computer is new here"), "\(row.words)")
        XCTAssertEqual([row.step?.title, "\(row.hasFailed)"], ["See what is new", "false"])
        guard case .panel = row.step?.goal else { return XCTFail("its panel asks if it is yours: \(String(describing: row.step))") }
    }

    // MARK: - the menu

    /// The number of the menu is the sum over the groups, and nobody says "fine" where the other sees trouble.
    func testGroupsAndMenuNeverContradictEachOther() throws {
        var seen: Set<String> = []
        for name in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter({ $0.hasSuffix(".json") }).sorted() {
            let file = String(name.dropLast(5)), drawn = try draw(file), rows = drawn.page.rows
            XCTAssertEqual(rows.map(\.waiting).reduce(0, +), drawn.attention.count, "\(file): the sum is the number of the menu")
            for row in rows where row.waiting > 0 { XCTAssertEqual(row.part, .next, "\(file): \(row.kind) waits for the person") }
            switch drawn.menu.lamp {
            case .fine: XCTAssertEqual(rows.filter { $0.hasFailed || $0.part == .notRead }.map(\.words), [], "\(file): the menu says fine")
            case .look: XCTAssertTrue(rows.contains { $0.part != .fine }, "\(file): the menu says \(drawn.menu.text)")
            case .quiet: XCTAssertTrue(rows.contains { $0.part != .fine } || drawn.menu.text == "Only this Mac so far", "\(file): the menu says \(drawn.menu.text)")
            }
            if !rows.contains(where: { $0.hasFailed || $0.part == .notRead }) { XCTAssertTrue([.fine, .quiet].contains(drawn.menu.lamp), "\(file): all groups are fine, and the menu says \(drawn.menu.text)") }
            XCTAssertLessThan(rows.filter(\.isMain).count, 2, file)
            XCTAssertEqual(rows.count, 9, file)
            seen.insert("\(drawn.menu.lamp)")
        }
        XCTAssertEqual(seen, ["fine", "look", "quiet"])
    }

    /// "4 machines, 1 not known" at the top left and in the group.
    func testMachinesAreCountedByOneRule() throws {
        var seen: Set<String> = []
        for name in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter({ $0.hasSuffix(".json") }).sorted() {
            let file = String(name.dropLast(5)), drawn = try draw(file), words = try row(drawn.page, .machines).words
            guard let side = drawn.side, words.first?.isNumber == true, !words.contains("Not read yet") else { continue }
            func count(_ text: String) -> [String] { text.components(separatedBy: ". ")[0].components(separatedBy: ", ").filter { $0.contains(" machine") || $0.hasSuffix("not known") } }
            XCTAssertEqual(count(side), count(words), "\(file): \(side) | \(words)")
            seen.formUnion(count(side))
        }
        XCTAssertTrue(seen.contains { $0.hasSuffix("not known") } && seen.count > 2, "\(seen)")
    }

    /// signs.json and tokens.json are the source of the boards and of the app.
    func testEachGroupHasASignAndAColourOfItsOwn() throws {
        let kinds = HomeGroups.Kind.allCases, design = folder.appendingPathComponent("../../../docs/design").standardizedFileURL
        let signs = SignCatalog.read(design.appendingPathComponent("signs"))
        XCTAssertEqual(Set(kinds.compactMap { signs.draw(of: $0) }).count, 9)
        let colors = try XCTUnwrap((JSONSerialization.jsonObject(with: Data(contentsOf: design.appendingPathComponent("tokens.json"))) as? Json)?["colors"] as? [String: Json])
        for theme in ["light", "dark"] { XCTAssertEqual(Set(kinds.compactMap { colors["group" + $0.rawValue.prefix(1).uppercased() + $0.rawValue.dropFirst()]?[theme] as? String }).count, 9, theme) }
    }

    func testMachinesOffersAnotherMacOnlyWhenItsPageIsThere() throws {
        XCTAssertEqual(try row(calm(hasPages: false), .machines).step, .init(title: "See them", goal: .list))
        XCTAssertEqual(try row(calm(hasPages: true), .machines).step, .init(title: "Add a machine", goal: .copy))
    }

    /// Words of the CLI, a step without a title, a long dash.
    func testNoRowIsEmptyOrRaw() throws {
        for name in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter({ $0.hasSuffix(".json") }) {
            for row in try draw(String(name.dropLast(5))).page.rows {
                XCTAssertFalse(row.words.isEmpty, "\(name): \(row.kind)")
                XCTAssertNil(row.words.range(of: "\u{2013}|\u{2014}|\\.\\.(?!\\.)|\\. ?,|com\\.|_", options: .regularExpression), "\(name): \(row.words)")
            }
        }
    }
}
