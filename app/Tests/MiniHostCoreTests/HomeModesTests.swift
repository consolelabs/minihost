import Foundation
@testable import MiniHostCore
import XCTest

/// The modes of Home, on the state files of the home of Noa. A link that nobody saw is never told as "none".
final class HomeModesTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let photos = "app:Photos@machine:this", database = "app:Database@machine:this", caddy = "app:Caddy@machine:this", nas = "machine:90:09:d0:00:00:12", ups = "ups:nut/garage-ups"

    private func json(_ name: String) throws -> [String: Any] { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name) }
    private func read<T: Decodable>(_ value: Any) throws -> T { try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: value)) }
    private func program(_ name: String, _ needs: String...) -> [String: Any] {
        ["id": "program:\(name)", "kind": "program", "name": name, "facts": [["name": "needs_guess", "value": Dictionary(uniqueKeysWithValues: needs.map { ($0, "seen 5 of 10 times") }), "sure": "guess", "source": "", "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]]
    }

    private func reader(_ thing: [String: Any]) -> String { thing["reader"] as? String ?? ["site": "ports", "program": "links"][thing["kind"] as? String ?? ""] ?? "found" }

    private struct Home { var things: ThingsHome, map: CLITopologyReport?, look: HomeLook, now: Date }

    /// One state file, as HomeSamples of the app reads it. `change` can break the answer of a reader. Without `isWhole` the things of its other readers stay out.
    private func home(_ state: String, isWhole: Bool = false, more: [[String: Any]] = [], change: (String, inout [String: Any]) -> Void = { _, _ in }) throws -> Home {
        let raw = try json("states/home-\(state).json"), words = raw["home"] as? [String: Any] ?? [:], scene = try XCTUnwrap(json("noa/scenes.json")[XCTUnwrap(raw["things"] as? String)] as? [String: Any])
        let now = try XCTUnwrap(scene["now"] as? String), files = try XCTUnwrap(scene["answers"] as? [String: String]), all = (words["more"] as? [[String: Any]] ?? []).filter { isWhole || $0["reader"] == nil } + more
        var things = ThingsHome()
        for part in files.keys.sorted() + (all.contains { reader($0) == "links" } ? ["links"] : []) {
            var answer: [String: Any] = try files[part].map { try json("noa/\($0)") } ?? ["schema_version": 1, "at": now, "readers": [["reader": "links", "ok": true]], "gaps": [Any](), "things": [Any]()]
            answer["things"] = try XCTUnwrap(answer["things"] as? [[String: Any]]) + all.filter { reader($0) == part }
            change(part, &answer)
            things.take(.success(CLIResponse(value: try read(answer), exitCode: 0)), of: HomePart(rawValue: part), now: try XCTUnwrap(JobRunFormatting.parseDate(now)))
        }
        let mode = (words["mode"] as? String).flatMap(HomeMode.init) ?? .connections
        return Home(things: things, map: try read(json("topology.json").merging(XCTUnwrap(raw["topology"] as? [String: Any])) { $1 }), look: HomeLook(picked: words["pick"] as? String, mode: mode), now: try XCTUnwrap(JobRunFormatting.parseDate(now)))
    }

    private func page(_ home: Home, _ picked: String? = nil, _ mode: HomeMode? = nil, after seconds: Double = 0) -> HomePage {
        HomePage(home.things, told: ThingsTold(hasLookedAround: true), map: home.map, mapTrack: nil, look: HomeLook(picked: picked ?? home.look.picked, mode: mode ?? home.look.mode), now: home.now + seconds)
    }

    private func parts(_ page: HomePage) -> [String] { (page.panel?.parts ?? []).map { "\($0.title): \($0.words)\(($0.rows.prefix($0.limit) + $0.addresses.map(\.name) + ($0.more > 0 ? ["\($0.more) more"] : [])).joined(separator: ", "))\($0.apps.map(\.name).joined(separator: ", "))" } }
    private let around = "Goes on: The internet and the Wi-Fi."
    private let gap = "Not read: Ports of other users and of macOS, What stands behind the site wiki.noa.home"

    /// A full disk and a router that nobody asked: each page says its own, so none of the two is lost.
    func testTheDiskHidesNoOtherSentence() throws {
        let home = try home("way-in"), asks = "The router is not connected, so nobody asked it for its ways in."
        var map = try XCTUnwrap(home.map)
        func foot(_ mode: HomeMode, moved: Bool = false) -> HomeFoot? {
            var look = HomeLook(picked: nil, mode: mode), told = ThingsTold(hasLookedAround: true)
            if moved { look.move("Attic NAS", to: ["x"], &told) }
            return HomePage(home.things, told: told, map: map, mapTrack: nil, look: look, now: home.now).foot
        }
        map.disks = [try read(["id": "internal", "volume": "/", "mount": "/", "tier": "hot", "bus": "NVMe", "link": "internal", "owners_enabled": true, "used_pct": 91, "ok": false])]
        XCTAssertEqual(HomeMode.allCases.map { foot($0) }, HomeMode.allCases.map { $0 == .internet ? .more(asks) : .disk("Studio mini: the disk is 91% full") })
        XCTAssertEqual(foot(.connections, moved: true), .bar("Attic NAS stays here now", .putBack), "what the person just did goes first")
        map.disks = []
        XCTAssertEqual([foot(.internet), foot(.connections)], [.more(asks), nil])
    }

    func testWideWayIn() throws {
        let home = try home("way-in"), page = page(home)
        XCTAssertTrue(page.hasModes, "also without the router")
        XCTAssertEqual(page.foot, .more("The router is not connected, so nobody asked it for its ways in."))
        XCTAssertNotEqual(self.page(home, nil, .connections).foot, page.foot)
        XCTAssertNotEqual(self.page(try self.home("service"), database, .internet).foot, page.foot, "this router was asked")
        XCTAssertEqual([page.panel?.item.name, page.panel?.item.word, page.panel?.text], ["Photos", "Running", "Your family may reach it from outside, through Caddy."])
        XCTAssertEqual(parts(page), ["The way in: Internet, router, Caddy, Photos", "How sure: A guess. Caddy on this Mac has a site for it, but nobody has tried it from outside."])
        XCTAssertTrue(page.panel?.button?.says?.contains("photos.noa.home") == true)
        XCTAssertEqual(page.layout.cables.filter { $0.look == .hot }.map(\.to).sorted(), ["internet", Thing.thisMac], "all of the way is a guess")
        XCTAssertEqual(page.marks.names.map(\.text), ["Photos"], "Caddy keeps its colour, and only the panel names it")
        XCTAssertEqual(page.marks.pale, [database, "app:Home assistant@machine:this", "app:Files@\(nas)"])
        // The reader failed: no way is told, and none is denied.
        var broken = home
        for _ in 0 ..< 2 { broken.things.take(.failure(CLIError("no")), of: .ports, now: home.now) }
        let lost = self.page(broken)
        XCTAssertFalse(lost.layout.cables.contains { $0.look == .hot })
        XCTAssertEqual(parts(self.page(broken, photos, .connections)).filter { $0.hasPrefix("Not read") }, ["Not read: The ports and sites of this Mac"])
        broken.map = try self.home("service").map
        XCTAssertEqual(self.page(broken, photos, .internet).panel?.text, "The sites of this Mac were not read, so nobody knows a way in.")
        XCTAssertEqual(self.page(try self.home("service"), database, .internet).panel?.text, "No way in from the internet was seen. That does not say that there is none.")
    }

    /// `leads`: the targets as the CLI gives them, when they are not the same as what it needs.
    private func site(_ name: String, _ sure: String = "read", _ needs: String..., leads: [String]? = nil) -> [String: Any] {
        ["id": "site:\(name)", "kind": "site", "name": name, "needs": needs, "facts": [["name": leads == [] ? "reach" : "leads_to", "value": leads == [] ? "home" : leads ?? needs, "sure": sure, "source": "Caddyfile", "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]]
    }

    func testASiteStopsOnlyWhenThatIsSure() throws {
        // Two targets: Caddy can go on with the other one. One target that is a guess is a guess too.
        let sites = [site("two.noa.home", "read", "port:2342:photos", "port:5432:postgres"), site("maybe.noa.home", "guess", "port:5432:postgres")]
        let home = try home("stops", more: sites)
        XCTAssertEqual(parts(page(home, database)).first, "2 may stop, a guess: maybe.noa.home, two.noa.home")
        // The CLI never names Caddy, but each site of its file stops with it.
        XCTAssertEqual(parts(page(home, caddy)).first?.hasSuffix("two.noa.home, wiki.noa.home"), true)
        // A target that is not on the map, and one port with and without its program.
        let far = try self.home("stops", more: [site("far.noa.home", "read", "port:192.0.2.99:80"), site("a.noa.home", "read", "port:11434"), site("b.noa.home", "read", "port:11434:ollama")])
        XCTAssertTrue(parts(page(far, database)).contains { $0.hasPrefix("Not read") && $0.contains("What stands behind the site far.noa.home") })
        XCTAssertFalse(parts(page(far, Thing.thisMac)).contains { $0.contains("Port 11434") })
    }

    /// A site stops for sure only with its one target. The other cases are a socket file and the own port of Caddy.
    func testTheTargetsOfASiteAreCounted() throws {
        let sites = [site("sock.noa.home", "read", "port:5432:postgres", leads: ["127.0.0.1:5432", "a socket file"]), site("own.noa.home", "read", "port:443:caddy", "port:5432:postgres"),
                     site("one.noa.home", "read", "port:5432:postgres"), site("files-only.noa.home", "guess", leads: [])]
        let home = try home("stops", more: sites)
        let all = parts(page(home, database))
        XCTAssertEqual(Array(all.prefix(2)), ["1 thing stops: one.noa.home", "2 may stop, a guess: own.noa.home, sock.noa.home"])
        XCTAssertEqual(all.last, gap + ", What stands behind the site sock.noa.home, 11 more")
        XCTAssertEqual(parts(page(home, database, .connections)).first, "Opens at: one.noa.home, own.noa.home, sock.noa.home", "that they lead there was read")
        // All of them are in the file of Caddy, also the one without a target. The way of photos.noa.home can go past it, through the tunnel.
        let its = parts(page(home, caddy))
        XCTAssertEqual(Array(its.prefix(2)), ["6 things stop: files-only.noa.home, files.noa.home, one.noa.home, own.noa.home, sock.noa.home, wiki.noa.home", "1 may stop, a guess: photos.noa.home"])
        XCTAssertEqual(page(home, caddy).panel?.parts.last?.rows, ["Ports of other users and of macOS", "What stands behind the site wiki.noa.home", "What stands behind the site sock.noa.home", "What stands behind the site files-only.noa.home", "Which app uses which", "Copies that other machines make by themselves", "Where the backup restic NAS goes", "What Database needs", "What Photos needs", "What Files needs", "What Home assistant needs", "What Ollama needs"], "each on its own line")
        XCTAssertEqual(page(try self.home("stops", more: [site("files-only.noa.home", "guess", leads: [])]), caddy).panel?.parts.last?.rows.contains("What stands behind the site files-only.noa.home"), true)
    }

    /// The reader could not read one target of a site. It says so only in a gap, with the names of all such sites.
    func testATargetThatWasNotReadIsATargetToo() throws {
        let long = (0 ..< 9).map { (i: Int) -> String in "a-long-name-\(i).noa.home" }.joined(separator: ", ")
        func all(_ gaps: String...) throws -> [String] {
            let sites = [site("a.noa.home", "read", "port:5432:postgres"), site("b.noa.home", "read", "port:5432:postgres")]
            return parts(page(try home("stops", more: sites, change: { (part: String, answer: inout [String: Any]) in
                if part == "ports" { answer["gaps"] = gaps.map { (what: String) -> [String: Any] in ["what": what, "why": "A name or an address there is a variable or is not understood."] } }
            }), database))
        }
        XCTAssertEqual(try all().first, "2 things stop: a.noa.home, b.noa.home")
        let one = try all("where a site leads: a.noa.home")
        XCTAssertEqual(Array(one.prefix(2)), ["1 thing stops: b.noa.home", "1 may stop, a guess: a.noa.home"])
        XCTAssertEqual(one.last?.contains("Where a site leads: a.noa.home"), true)
        XCTAssertEqual(try all("where a site leads: far.noa.home, A.noa.home, b.noa.home").first, "2 may stop, a guess: a.noa.home, b.noa.home")
        XCTAssertEqual(try all("where a site leads: \(long), a.noa.home").prefix(2).last, "1 may stop, a guess: a.noa.home", "the words on the page are cut, the names are not")
        XCTAssertEqual(try all("where a site leads: far.noa.home, and more").first, "2 may stop, a guess: a.noa.home, b.noa.home", "the reader left names out")
        XCTAssertEqual(try all("where a site listens: a.noa.home").first, "2 things stop: a.noa.home, b.noa.home")
        // Two gaps with the same words and another reason are one line.
        XCTAssertEqual(try all("a part of the Caddyfile", "a part of the Caddyfile").last?.components(separatedBy: "A part of the Caddyfile").count, 2)
    }

    func testAPageIsComputedOnceForEachAnswer() throws {
        let sites = (0 ..< 500).map { (i: Int) -> [String: Any] in site("s\(i).noa.home", "read", "port:\(20000 + i):app\(i)") }
        var home = try home("stops", more: sites)
        let pages = HomePages(), told = ThingsTold(hasLookedAround: true)
        func draw(_ look: HomeLook, after seconds: Double = 0) -> HomePage { pages.page(home.things, told: told, map: home.map, mapTrack: nil, look: look, now: home.now + seconds) }
        let start = Date()
        XCTAssertEqual(draw(home.look).panel?.item.name, "Attic NAS")
        let first = Date().timeIntervalSince(start)
        for i in 0 ..< 100 { _ = draw(home.look, after: Double(i) / 100) }
        print("500 sites: the first draw \(Int(first * 1000)) ms, 100 more \(Int((Date().timeIntervalSince(start) - first) * 1000)) ms")
        XCTAssertEqual(pages.count, 1)
        XCTAssertNil(draw(HomeLook()).panel, "a press")
        XCTAssertEqual(draw(HomeLook(), after: 9.9).subtitle, draw(HomeLook()).subtitle)
        XCTAssertEqual(pages.count, 2)
        _ = draw(HomeLook(), after: 10)
        XCTAssertEqual(pages.count, 3, "the words count minutes")
        _ = draw(HomeLook(), after: 9)
        XCTAssertEqual(pages.count, 4, "the clock went back")
        home.things.take(.failure(CLIError("no")), of: .found, now: home.now + 9)
        XCTAssertNotNil(draw(HomeLook(), after: 9).items.first { $0.id == nas }?.isOld)
        home.map = nil
        XCTAssertEqual(draw(HomeLook(), after: 9).items.first { $0.id == Thing.thisMac }?.apps, [])
        XCTAssertEqual(pages.count, 6, "a new answer of a reader, and one of the map")
    }

    func testOnlyThePickedServiceHasItsName() throws {
        let page = page(try home("way-in")), box = try XCTUnwrap(page.layout.shelf(XCTUnwrap(page.items.first { $0.id == Thing.thisMac })))
        XCTAssertEqual(page.marks.names.map(\.spot), [HomeSpot(box.x + page.layout.gap * 2 + page.layout.icon + page.layout.icon / 2, box.y + box.height + 4)], "in the middle under the second icon")
        let stops = try home("stops")
        for mode in HomeMode.allCases {
            XCTAssertEqual(self.page(stops, nas, mode).marks.names, [], "a machine has its name already")
            XCTAssertEqual(self.page(stops, database, mode).marks.names.map(\.text), ["Database"])
        }
    }

    func testTheTimeOnBatteryStaysOverARestart() throws {
        var home = try home("power")
        let start = home.now
        func answer(_ time: Date) throws {
            var raw = try json("noa/inside.power.json")
            raw["at"] = ISO8601DateFormatter().string(from: time)
            raw["things"] = (raw["things"] as? [[String: Any]])?.map { (thing: [String: Any]) -> [String: Any] in thing.merging(["facts": (thing["facts"] as? [[String: Any]] ?? []).map { (fact: [String: Any]) -> [String: Any] in fact.merging(["at": ISO8601DateFormatter().string(from: time)]) { $1 } }]) { $1 } }
            home.things.take(.success(CLIResponse(value: try read(raw), exitCode: 0)), of: .inside, now: time)
        }
        func restart(at time: Date) throws {
            let kept = try JSONDecoder().decode(ThingsKept.self, from: JSONEncoder().encode(ThingsKept(home.things, told: ThingsTold())))
            home.things = ThingsHome(kept: kept, now: time)
        }
        let time = { (date: Date) -> String in HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: date), now: date) }
        try restart(at: start + 300)
        try answer(start + 600)
        XCTAssertEqual(page(home, after: 600).panel?.item.word, "On battery, seen since \(time(start))")
        // Nobody read for longer than 15 minutes, so the power can have been back.
        try restart(at: start + 3600)
        try answer(start + 3600)
        XCTAssertEqual(home.things.onBattery[ups], start + 3600)
        // One day later it has its day and its hour.
        for step in 1 ... 96 { try answer(start + 3600 + Double(step) * 900) }
        let day = HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: start + 3600), now: start + 90000)
        XCTAssertEqual(page(home, after: 90000).panel?.item.word, "On battery, seen since \(day) \(time(start + 3600))")
        // The clock goes back by two days: no day and no hour of the future.
        home.things.clockIs(start - 86400)
        XCTAssertEqual(home.things.onBattery[ups], start - 86400)
        XCTAssertEqual(page(home, after: -86400).panel?.text, "It was on battery in the last read. Nobody read it since.")
        XCTAssertEqual(HomeWords.time(start + 86400, now: start), time(start))
        // A file of an older app has no such time.
        XCTAssertNil(try JSONDecoder().decode(ThingsKept.self, from: Data(#"{"answers":{},"seen":{}}"#.utf8)).onBattery)
    }

    func testTheThreeQuestionsNeedALink() throws {
        for state in ["seen", "scan", "pale", "right", "old"] { XCTAssertTrue(page(try home(state)).hasModes, state) }
        let one = try home("one")
        XCTAssertFalse(HomePage(one.things, told: ThingsTold(), map: one.map, mapTrack: nil, now: one.now).hasModes, "only this Mac")
        // Nobody read an app or a site: no link, so each question would be empty.
        var none = try home("seen", change: { part, answer in answer["things"] = (answer["things"] as? [[String: Any]])?.filter { part != "ports" && $0["id"] as? String != nas } })
        none.map = nil
        XCTAssertTrue(page(none).hasList)
        XCTAssertFalse(page(none, nil, .stops).hasModes)
        XCTAssertEqual(page(none, nil, .stops).mode, .connections)
        // A failed read: the foot says what failed, and that nobody asked the router.
        var failed = try home("seen")
        for _ in 0 ..< 2 { failed.things.take(.failure(CLIError("no")), of: .ports, now: failed.now) }
        XCTAssertEqual(foot(page(failed, nil, .internet)), "The router is not connected. Mini Host could not read the ports. The last answer is from \(HumanNaming.dayOrTime("2026-12-23T07:50:00Z", now: failed.now))")
        // Nobody read the map, so nobody knows if the router is connected.
        failed.map = nil
        XCTAssertFalse(foot(page(failed, nil, .internet)).contains("not connected"))
        XCTAssertTrue(foot(page(failed, nil, .internet)).hasPrefix("The router was not read. "))
    }

    private func foot(_ page: HomePage) -> String {
        if case .bar(let text, _)? = page.foot { return text }
        return String(describing: page.foot)
    }

    func testWideRight() throws {
        let page = page(try home("right"))
        XCTAssertEqual([page.panel?.item.word, page.panel?.text], ["Not connected", "Mini Host sees the router, not what is behind it."])
        XCTAssertEqual(parts(page), ["With its account you also see: Cable or Wi-Fi, for each thing, Wi-Fi points, and who uses them, Every way in from the internet", "Mini Host cannot: Change a setting, Show your password again"])
        XCTAssertNil(page.panel?.button, "no button that leads nowhere")
    }

    func testWideStops() throws {
        let home = try home("stops"), page = page(home)
        XCTAssertTrue(page.hasModes)
        XCTAssertEqual([page.panel?.item.word, page.panel?.text], ["If this stops", "These stop with it. Mini Host counts only links that it saw."])
        XCTAssertEqual(parts(page), ["2 things stop: Files, files.noa.home", around, gap + ", Which app uses which, 8 more"])
        XCTAssertEqual(page.marks.out, [nas, "app:Files@\(nas)", "site:files.noa.home"])
        XCTAssertNotNil(page.layout.plug)
        XCTAssertNil(page.foot)
        let out = try XCTUnwrap(page.items.first { $0.id == nas })
        XCTAssertTrue(out.dot == .off && out.opacity == 0.5, "what stops is pale, and its dot is gray")
        // No link: no cable is pulled out, and the words do not say "nothing".
        let none = self.page(home, ups)
        XCTAssertEqual(none.panel?.text, "No link was seen. Something can still need it.")
        XCTAssertNil(none.layout.plug)
        XCTAssertTrue(none.marks.out.isEmpty)
        // A page that is old as a whole tells no link, and neither does a map that nobody read.
        let old = self.page(home, after: 3 * 3600)
        XCTAssertEqual([old.panel?.text, "\(old.panel?.parts.count ?? -1)"], ["All of this is old. Nobody read what needs it now.", "0"])
        XCTAssertEqual(old.marks, HomeMarks())
    }

    func testARingEndsAndAGuessStaysAGuess() throws {
        let ring = [program("photos", "port:5432:postgres"), program("postgres", "port:443:caddy"), program("caddy", "port:2342:photos")]
        let home = try home("stops", more: ring), page = page(home, database)
        // The site needs Photos for sure, but that Photos needs the database is a guess, so the site is one too.
        XCTAssertEqual(parts(page), ["5 may stop, a guess: Caddy, Photos, files.noa.home, photos.noa.home, wiki.noa.home", "Goes on: Ollama, the internet and the Wi-Fi. For apps this is a guess.", gap + ", Copies that other machines make by themselves, 3 more"])
        XCTAssertEqual(page.panel?.text, "These may stop with it. Mini Host counts only links that it saw.")
        XCTAssertEqual(page.marks.out, [database], "a guess is not drawn as stopped")
        XCTAssertTrue(page.marks.lines.count == 2 && page.marks.lines.allSatisfy(\.isGuess))
        XCTAssertEqual(parts(self.page(home, photos)).first, "5 may stop, a guess: Caddy, Database, files.noa.home, photos.noa.home, wiki.noa.home", "the site leads to Caddy too")
        // An hour after the last of the ten reads nobody knows it, also when the answer itself is new.
        let old = try self.home("stops", more: ring, change: { part, answer in
            if part == "links" { answer["things"] = (answer["things"] as? [[String: Any]])?.map { thing in thing.merging(["facts": (thing["facts"] as? [[String: Any]] ?? []).map { $0.merging(["at": "2026-12-23T20:00:00Z"]) { $1 } }]) { $1 } } }
        })
        XCTAssertEqual(parts(self.page(old, database)), ["Goes on: Ollama, the internet and the Wi-Fi. For apps this is a guess.", gap + ", Which services photos uses, 10 more"])
        // Two apps with one port: nobody knows which of them the site needs.
        var two = home
        let raw = try JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(home.map))) as? [String: Any]
        two.map = try read(XCTUnwrap(raw).merging(["services": ["photos", "wiki"].map { ["name": $0, "bind": "127.0.0.1", "port": 2342, "owner_job": "", "healthy": true] }]) { $1 })
        XCTAssertEqual(parts(self.page(two, "app:Wiki@machine:this", .connections)).first, "Opens at: photos.noa.home")
        XCTAssertEqual(self.page(two, "app:Wiki@machine:this", .connections).panel?.parts.first?.addresses.first?.lines.first { $0.name == "Leads to" }?.value, "Photos, Wiki, a guess")
    }

    // MARK: - the three groups. The table of the cases stands in docs/verification/stops-goes-on.md.

    /// A fact as the reader `links` gives it, `age` minutes before the page.
    private func link(_ id: String, _ kind: String, _ name: String, _ fact: String, _ value: Any, needs: [String] = [], age: Double = 0) throws -> [String: Any] {
        let at = try XCTUnwrap(JobRunFormatting.parseDate("2026-12-23T21:40:00Z")) - age * 60
        return ["id": id, "kind": kind, "name": name, "reader": "links", "needs": needs, "facts": [["name": fact, "value": value, "sure": "read", "source": "lsof", "at": ISO8601DateFormatter().string(from: at), "max_age_ns": 300e9]]]
    }
    private func title(_ all: [String], _ start: String) -> String? { all.first { $0.hasPrefix(start) } }
    private func rows(_ page: HomePage) -> [String] { page.panel?.parts.first { $0.title == "Not read" }?.rows ?? [] }

    /// The sentence has the proper name of the list of signs. What the person calls it stays.
    func testWhatGoesOnHasItsProperName() throws {
        let logos = SignCatalog.read(URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../docs/design/signs").standardized)
        let port: [String: Any] = ["id": "port:8123:python3", "kind": "port", "name": "python3", "reader": "ports", "facts": [["name": "port", "value": 8123, "sure": "read", "source": "lsof", "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]]
        let home = try home("stops", more: [program("photos", "port:5432:postgres"), port])
        let page = HomePage(home.things, told: ThingsTold(hasLookedAround: true), map: home.map, mapTrack: nil, look: home.look, logos: logos, now: home.now)
        let says = try XCTUnwrap(title(parts(page), "Goes on"))
        XCTAssertTrue(says.contains("Home Assistant"), says)
        XCTAssertFalse(says.contains("Home assistant"), says)
        XCTAssertEqual(["home-assistant", "Ollama", "My Tool"].map { HomeApp($0).title(logos) }, ["Home Assistant", "Ollama", "My Tool"])
        var named = HomeApp("home-assistant")
        named.take(try JSONDecoder().decode(CLIService.self, from: Data(#"{"name":"home-assistant","bind":"127.0.0.1","port":8123,"owner_job":"x","healthy":true,"title":"House"}"#.utf8)))
        XCTAssertEqual(named.title(logos), "House")
    }

    func testOnlyWhatWasReadGoesOn() throws {
        // Ten whole reads: what the reader saw goes on, and it is a guess. Port 8123 is not in the answer, so nobody read Home Assistant.
        let whole = [program("photos", "port:5432:postgres")], home = try home("stops", more: whole), page = page(home)
        XCTAssertEqual(title(parts(page), "Goes on"), "Goes on: Caddy, Database, Photos, Ollama, photos.noa.home, the internet and the Wi-Fi. For apps this is a guess.", "what most others use comes first")
        XCTAssertTrue(rows(page).contains("What Home assistant needs"))
        XCTAssertFalse(rows(page).contains { $0.contains("Photos") })
        XCTAssertFalse(page.marks.out.contains(photos), "the map leaves it as it is")
        // Each of these takes the word back: no reader, too few reads, one end that nobody knows.
        func others(_ more: [[String: Any]], _ what: String? = nil) throws -> HomePage {
            self.page(try self.home("stops", more: more, change: { part, answer in if part == "links", let what { answer["gaps"] = [["what": what, "why": "x"]] } }))
        }
        for (name, one) in [("no reader", self.page(try self.home("stops"))), ("9 reads", try others(whole, "which program uses which port again and again")), ("disks", try others(whole, "which disks of other machines are open here"))] {
            XCTAssertEqual(title(parts(one), "Goes on"), around, name)
            XCTAssertTrue(rows(one).contains("What Photos needs") && rows(one).contains("What photos.noa.home needs"), name)
        }
        let blind = try others(whole + [link("program:postgres", "program", "postgres", "uses_unread", true)])
        XCTAssertEqual(title(parts(blind), "Goes on"), "Goes on: Caddy, Ollama, the internet and the Wi-Fi. For apps this is a guess.", "Photos needs the database, so nobody knows it of both")
        XCTAssertTrue(rows(blind).contains("What Database needs") && rows(blind).contains("What Photos needs"))
    }

    func testAReaderThatFailedSaysNothing() throws {
        var home = try home("stops", more: [program("photos", "port:5432:postgres")])
        for _ in 0 ..< 2 { home.things.take(.failure(CLIError("no")), of: HomeLinks.talks, now: home.now) }
        XCTAssertEqual(title(parts(page(home)), "Goes on"), around)
        XCTAssertTrue(rows(page(home)).contains("Which app uses which"))
        // The map answers no more: no app is named, and the internet and the Wi-Fi are left out.
        home.map = nil
        XCTAssertNil(title(parts(page(home)), "Goes on"))
        XCTAssertTrue(rows(page(home)).contains("The apps of this Mac"))
    }

    func testBetweenMachines() throws {
        let whole = program("photos", "port:5432:postgres")
        // Photos opened a connection to the NAS, a job runs over SSH there, and its disk is open here.
        let more = [whole, try link(nas, "nas", "nas", "opened_by", ["program:photos"]), try link("mount:192.0.2.12:445/films", "mount", "films", "leads_to", ["192.0.2.12:445"], needs: ["port:192.0.2.12:445"])]
        let one = parts(page(try home("stops", more: [more[0], more[1]])))
        XCTAssertEqual(Array(one.prefix(3)), ["2 things stop: Files, files.noa.home", "2 may stop, a guess: Photos, photos.noa.home", "Goes on: Caddy, Database, Ollama, the internet and the Wi-Fi. For apps this is a guess."])
        let disk = page(try home("stops", more: more))
        XCTAssertEqual(Array(parts(disk).prefix(3)), ["3 things stop: Disk films, Files, files.noa.home", "2 may stop, a guess: Photos, photos.noa.home", around])
        XCTAssertTrue(rows(disk).contains("What Database needs"), "nobody read which app uses the disk")
        let files = page(try home("stops", more: more), "app:Files@\(nas)")
        XCTAssertTrue(["What Disk films needs", "What files.noa.home needs"].allSatisfy(rows(files).contains), "nobody read which app of that machine they lead to")
        let job = page(try home("stops", more: [whole, link(nas, "nas", "nas", "ssh_jobs", ["home.noa.nightly-copy"])]))
        XCTAssertEqual(title(parts(job), "1 may"), "1 may stop, a guess: Nightly copy")
        // Six minutes later the connection says nothing, so Photos is not told to go on.
        let old = page(try home("stops", more: [whole, link(nas, "nas", "nas", "opened_by", ["program:photos"], age: 6)]))
        XCTAssertTrue(rows(old).contains("What Photos needs"))
        XCTAssertFalse(title(parts(old), "Goes on")!.contains("Photos"))
        // A machine that nobody found.
        let far = page(try home("stops", more: [whole, link("mount:192.0.2.99:445/x", "mount", "x", "leads_to", ["192.0.2.99:445"], needs: ["port:192.0.2.99:445"]), link("machine:gone", "nas", "gone", "opened_by", ["program:photos"])]))
        XCTAssertTrue(["Which machine has the disk x", "What Disk x needs", "What Photos needs"].allSatisfy(rows(far).contains), "\(rows(far))")
    }

    // The false "Goes on" of the first review. Each needs a reason that was read, else the thing stands under "Not read".

    private func goesOn(_ page: HomePage) -> String { title(parts(page), "Goes on") ?? "" }
    private func port(_ number: Int, _ name: String) -> [String: Any] {
        ["id": "port:\(number):\(name)", "kind": "port", "name": name, "reader": "ports", "facts": [["name": "port", "value": number, "sure": "read", "source": "lsof", "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]]
    }
    /// The map with only these services on this Mac.
    private func with(_ home: Home, _ services: [(name: String, port: Int, job: String)]) throws -> Home {
        var home = home
        let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(home.map))) as? [String: Any])
        home.map = try read(raw.merging(["services": services.map { ["name": $0.name, "bind": "127.0.0.1", "port": $0.port, "owner_job": $0.job, "healthy": true] }]) { $1 })
        return home
    }

    func testAProgramWithoutAPortOfItsOwn() throws {
        let syncer = program("syncer", "port:5432:postgres"), on = page(try home("stops", more: [syncer]))
        XCTAssertTrue(goesOn(on).contains("Syncer"), "all of its links were read")
        // With and without a guess about what it needs, the reader saw that it opened a connection to the NAS.
        for more in [[syncer], []] {
            let one = page(try home("stops", more: more + [link(nas, "nas", "nas", "opened_by", ["program:syncer"])]))
            XCTAssertEqual(title(parts(one), "1 may"), "1 may stop, a guess: Syncer")
            XCTAssertFalse(goesOn(one).contains("Syncer"))
        }
        let old = page(try home("stops", more: [syncer, link(nas, "nas", "nas", "opened_by", ["program:syncer"], age: 6)]))
        XCTAssertTrue(rows(old).contains("What Syncer needs") && !goesOn(old).contains("Syncer"))
        XCTAssertTrue(page(try home("stops", more: [syncer]), Thing.thisMac).panel?.parts.first?.apps.contains { $0.name == "Syncer" } == true, "it runs here")
        // It talks to the database now, and too seldom for a guess.
        let seldom = page(try home("stops", more: [program("photos"), link("program:photos", "program", "photos", "talks_to", ["port:5432:postgres"])]), database)
        XCTAssertTrue(rows(seldom).contains("What Photos needs") && !goesOn(seldom).contains("Photos"))
    }

    func testAnOldJobOverSSHIsNotRead() throws {
        let services = [("photos", 2342, "home.noa.photos"), ("database", 5432, ""), ("ollama", 11434, "")], whole = program("photos", "port:5432:postgres")
        for (id, age, isRead) in [(nas, 0.0, true), (nas, 6, false), ("machine:gone", 0, false)] {
            let one = page(try with(home("stops", more: [whole, link(id, "nas", "nas", "ssh_jobs", ["home.noa.photos"], age: age)]), services)), all = parts(one)
            XCTAssertEqual(title(all, "2 may"), isRead ? "2 may stop, a guess: Photos, photos.noa.home" : nil, "\(id) \(age)")
            XCTAssertEqual(rows(one).contains("What Photos needs"), !isRead, "\(id) \(age)")
            XCTAssertFalse(goesOn(one).contains("Photos"), "\(id) \(age)")
            XCTAssertTrue(goesOn(one).contains("Database"))
        }
        // The app of no service: the job stands for itself.
        let job = page(try home("stops", more: [whole, link(nas, "nas", "nas", "ssh_jobs", ["home.noa.nightly-copy"], age: 6)]))
        XCTAssertTrue(rows(job).contains("What Nightly copy needs"))
        XCTAssertNil(title(parts(job), "1 may"))
    }

    /// The service Photos runs ssh to an end that nobody can place, so the reader names only its job.
    func testAJobOverSSHToAnUnknownEndIsNotRead() throws {
        let whole = program("photos", "port:5432:postgres"), ssh = try link("program:ssh", "program", "ssh", "uses_unread", true)
        func job(_ label: String) throws -> [String: Any] { try link("job:\(label)", "job", label, "uses_unread", true) }
        // By the job that the map names, and by the job of its port.
        for (owner, more) in [("home.noa.photos", []), ("", [try link("port:2342:photos", "port", "photos", "job", "home.noa.photos")])] {
            let services = [("photos", 2342, owner), ("database", 5432, ""), ("ollama", 11434, "")]
            let one = page(try with(home("stops", more: [whole, ssh, job("home.noa.photos")] + more), services))
            XCTAssertTrue(["What Photos needs", "What photos.noa.home needs"].allSatisfy(rows(one).contains), "\(rows(one))")
            XCTAssertEqual(goesOn(one), "Goes on: Caddy, Database, Ollama, the internet and the Wi-Fi. For apps this is a guess.")
        }
        // The map knows no service of this job.
        let alone = page(try home("stops", more: [whole, ssh, job("home.noa.nightly-copy")]))
        XCTAssertTrue(rows(alone).contains("What Nightly copy needs") && goesOn(alone).contains("Photos"))
        // Nobody read whose connection it is: each app can own it.
        let lost = page(try home("stops", more: [whole, link(nas, "nas", "nas", "opened_by", ["program:ssh"])], change: { part, answer in if part == "links" { answer["gaps"] = [["what": "the job of a connection over SSH", "why": "x"]] } }))
        XCTAssertEqual(goesOn(lost), around)
        XCTAssertTrue(["The job of a connection over SSH", "What Photos needs", "What Database needs"].allSatisfy(rows(lost).contains))
    }

    func testADiskThatNobodyCouldPlaceTakesTheAppsOut() throws {
        let whole = program("photos", "port:5432:postgres")
        func disk(_ host: String, age: Double = 0) throws -> [String: Any] { try link("mount:\(host):445/films", "mount", "films", "leads_to", ["\(host):445"], needs: ["port:\(host):445"], age: age) }
        for (name, one, gap) in [("nobody found it", try disk("198.51.100.12"), "Which machine has the disk films"), ("old", try disk("192.0.2.12", age: 6), "The disk films")] {
            let page = page(try home("stops", more: [whole, one]))
            XCTAssertEqual(goesOn(page), around, name)
            XCTAssertTrue([gap, "What Disk films needs", "What Photos needs", "What Database needs"].allSatisfy(rows(page).contains), "\(name): \(rows(page))")
        }
        // The disk is of the NAS, and that stays: the apps go on.
        XCTAssertTrue(goesOn(page(try home("stops", more: [whole, disk("192.0.2.12")]), "point")).contains("Photos"))
        XCTAssertEqual(goesOn(page(try home("stops", more: [whole, disk("192.0.2.12")]), "app:Files@\(nas)")), around, "it can be the app that shares the disk")
    }

    func testCloudflaredTakesTheSitesOfTheTunnel() throws {
        func site(_ name: String, _ source: String, _ needs: [String]) -> [String: Any] {
            ["id": "site:\(name)", "kind": "site", "name": name, "needs": needs, "facts": [["name": needs.isEmpty ? "reach" : "leads_to", "value": needs.isEmpty ? "internet" : needs as Any, "sure": "read", "source": source, "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]]
        }
        let tunnel = "settings of the tunnel", sites = [site("only.noa.home", tunnel, ["port:2342:photos"]), site("bare.noa.home", tunnel, []), site("both.noa.home", "Caddyfile and \(tunnel)", ["port:2342:photos"])]
        let whole = [program("photos", "port:5432:postgres"), port(20241, "cloudflared")], services = [("caddy", 443, ""), ("photos", 2342, ""), ("database", 5432, "")]
        for name in ["cloudflared", "ways"] { // by its name, and by the program on its port
            let home = try with(home("stops", more: sites + whole), services + [(name, 20241, "")]), app = try XCTUnwrap(page(home).items.first { $0.id == Thing.thisMac }?.apps.first { $0.ports.contains(20241) })
            let all = parts(page(home, app.key(on: Thing.thisMac)))
            XCTAssertEqual(Array(all.prefix(2)), ["2 things stop: bare.noa.home, only.noa.home", "2 may stop, a guess: both.noa.home, photos.noa.home"], "\(name): photos.noa.home is in both files")
            XCTAssertTrue(all[2].hasPrefix("Goes on: ") && all[2].contains("files.noa.home"), "a site of the Caddyfile: \(all[2])")
        }
        // Nobody saw the program of the tunnel: it can run on the machine that stops.
        let none = page(try with(home("stops", more: sites + [whole[0]]), services))
        XCTAssertTrue(rows(none).contains("What only.noa.home needs") && !goesOn(none).contains("only.noa.home"))
    }

    func testContainersBehindOneProgramAreNotRead() throws {
        let services = [("photos", 2342, ""), ("database", 5432, ""), ("shop", 8001, ""), ("shopdb", 8002, "")]
        for (name, ports) in [("helper", [port(8001, "helper"), port(8002, "helper")]), ("OrbStack Helper", [port(8001, "OrbStack Helper"), port(8002, "shopdb")])] {
            let home = try with(home("stops", more: ports + [program("photos", "port:5432:postgres"), program("web", "port:8001:\(name)")]), services), one = page(home, "app:Shopdb@\(Thing.thisMac)")
            XCTAssertFalse(goesOn(one).contains("Shop"), name)
            XCTAssertTrue(rows(one).contains("What Shop needs") && rows(one).contains("What Web needs"), "\(name): \(rows(one))")
            XCTAssertTrue(goesOn(one).contains("Photos"))
        }
        // Two services with a program each are read.
        let own = page(try with(home("stops", more: [port(8001, "shop"), port(8002, "shopdb"), program("photos", "port:5432:postgres")]), services), "app:Shopdb@\(Thing.thisMac)")
        XCTAssertTrue(goesOn(own).contains("Shop"))
    }

    func testTheRouterThisMacAndAUPS() throws {
        let home = try home("stops", more: [program("photos", "port:5432:postgres")]), router = page(home, "machine:ec:08:6b:00:00:01")
        XCTAssertEqual(parts(router).filter { !$0.hasPrefix("Not read") }, ["1 thing stops: Internet", "5 may stop, a guess: Files, Wi-Fi, files.noa.home, photos.noa.home, wiki.noa.home", "Goes on: Caddy, Database, Photos and Ollama. For apps this is a guess."])
        XCTAssertEqual(router.internet.light, .off, "the map shows it too")
        XCTAssertEqual(page(home).internet.light, .up)
        let mac = page(home, Thing.thisMac)
        XCTAssertEqual(parts(mac).first, "8 things stop: Caddy, Database, Photos, Home assistant, Ollama, files.noa.home, restic NAS, wiki.noa.home")
        XCTAssertEqual(title(parts(mac), "Goes on"), around)
        XCTAssertEqual(rows(mac).filter { $0.hasPrefix("What ") && $0.hasSuffix("needs") }, ["What Files needs"], "its machine was read, its needs were not")
        // The job runs here and saves another machine, so it stops with each of the two.
        let laptop = try link("copy:nas", "copy", "Laptop copy", "machine", nas), both = try self.home("stops", more: [laptop.merging(["reader": "copies"]) { $1 }])
        for id in [nas, Thing.thisMac] { XCTAssertTrue(parts(page(both, id))[0].contains("Laptop copy"), id) }
        let power = page(home, ups)
        XCTAssertNil(title(parts(power), "Goes on"), "the router can hang on it too")
        XCTAssertEqual(rows(power).first, "What hangs on garage-ups")
        XCTAssertEqual(title(parts(page(home, "point")), "Goes on")?.contains("Wi-Fi"), false)
    }

    /// The state for the picture, as the board: something in each of the groups.
    func testTheSampleHasAllGroups() throws {
        let home = try home("stops", isWhole: true)
        XCTAssertEqual(parts(page(home)), ["2 things stop: Files, files.noa.home", "3 may stop, a guess: Photos, Nightly copy, photos.noa.home", "Goes on: Caddy, Database, Home Assistant, Ollama, the internet and the Wi-Fi. For apps this is a guess.",
                                           gap + ", Copies that other machines make by themselves, 1 more"])
        XCTAssertEqual(Array(parts(page(home, "machine:ec:08:6b:00:00:01")).prefix(2)), ["1 thing stops: Internet", "7 may stop, a guess: Photos, Files, Nightly copy, Wi-Fi, files.noa.home, photos.noa.home, wiki.noa.home"])
    }

    func testTheMachinesOfAClusterStopWithIt() throws {
        let site = Thing(id: "site:a", kind: "site", name: "a", on: nil, needs: ["port:192.0.2.40:80"], facts: [])
        var node = HomeItem(id: "machine:n1", name: "n1", sign: .pc), lab = HomeItem(id: "cluster:lab", name: "Lab", sign: .lab)
        node.thing = try read(["id": "machine:n1", "kind": "machine", "name": "n1", "facts": [["name": "address", "value": "192.0.2.40", "sure": "read", "source": "arp", "at": "2026-12-23T21:40:00Z", "max_age_ns": 0]]])
        lab.holds = [node.id]
        var home = ThingsHome()
        let report: ThingsReport = try read(["schema_version": 1, "at": "2026-12-23T21:40:00Z", "readers": [["reader": "ports", "ok": true]], "gaps": [Any](), "things": [JSONSerialization.jsonObject(with: JSONEncoder().encode(site))]])
        let now = try XCTUnwrap(JobRunFormatting.parseDate("2026-12-23T21:40:00Z"))
        home.take(.success(CLIResponse(value: report, exitCode: 0)), of: .ports, now: now)
        XCTAssertEqual(HomeLinks(home, [node, lab], hasMap: false, now: now).stops(with: lab.id).sure, [node.id, site.id])
    }

    /// A site of the Caddyfile without a target, whose address nobody understood, has no fact at all.
    func testASiteWithoutAFactStandsUnderCaddy() throws {
        let bare: [String: Any] = ["id": "site:bare.noa.home", "kind": "site", "name": "bare.noa.home"], home = try home("stops", more: [bare])
        XCTAssertEqual(title(parts(page(home, caddy)), "3 things"), "3 things stop: bare.noa.home, files.noa.home, wiki.noa.home")
    }

    func testEightRowsAndTheNamedOnesFirst() throws {
        let sites = (0 ..< 12).map { (i: Int) -> [String: Any] in site("s\(i + 10).noa.home", "read", "port:192.0.2.12:445") }
        let home = try home("stops", more: sites + [program("photos", "port:5432:postgres")]), all = parts(page(home))
        XCTAssertEqual(all.first, "14 things stop: 6 moreFiles, files.noa.home, \((10 ..< 22).map { "s\($0).noa.home" }.joined(separator: ", "))")
        XCTAssertEqual(page(home).panel?.parts.first?.more, 6)
        XCTAssertEqual(title(parts(page(home, photos)), "Goes on"), "Goes on: Caddy, Database, Ollama, files.noa.home, s10.noa.home, s11.noa.home, s12.noa.home, s13.noa.home, 8 more, the internet and the Wi-Fi. For apps this is a guess.")
        var named = home
        let raw = try JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(home.map))) as? [String: Any]
        named.map = try read(XCTUnwrap(raw).merging(["services": [("caddy", ""), ("photos", ""), ("wiki", "Zoo")].map { ["name": $0, "title": $1, "bind": "127.0.0.1", "port": 1, "owner_job": "", "healthy": true] }]) { $1 })
        XCTAssertEqual(page(named, Thing.thisMac).panel?.parts.first?.apps.prefix(3).map(\.name), ["Zoo", "Caddy", "Photos"])
    }

    func testFiveHundredThingsAndTwoThousandLinksAreFast() throws {
        // A ring of programs, each with four needs.
        let ring = (0 ..< 500).map { (i: Int) -> [String: Any] in
            let needs = (1 ... 4).map { (step: Int) -> (String, String) in let to = (i + step) % 500; return ("port:\(20000 + to):p\(to)", "seen 5 of 10 times") }
            return ["id": "program:p\(i)", "kind": "program", "name": "p\(i)", "facts": [["name": "needs_guess", "value": Dictionary(uniqueKeysWithValues: needs), "sure": "guess", "source": "", "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]]
        }
        let open = (0 ..< 500).map { (i: Int) -> [String: Any] in ["id": "port:\(20000 + i):p\(i)", "kind": "port", "name": "p\(i)", "reader": "ports", "facts": [["name": "port", "value": 20000 + i, "sure": "read", "source": "", "at": "2026-12-23T21:40:00Z", "max_age_ns": 3600e9]]] }
        let home = try home("stops", more: ring + open), item = HomeItem(id: Thing.thisMac, name: "Mac", sign: .mini)
        let links = HomeLinks(home.things, [item], hasMap: true, now: home.now), all = links.links.count, to = "port:20000:p0"
        XCTAssertGreaterThan(all, 2000)
        var best = Double.infinity
        for _ in 0 ..< 5 {
            let start = Date(), panel = HomePanel.stops(item, nil, id: to, links)
            best = min(best, Date().timeIntervalSince(start))
            XCTAssertGreaterThan(panel.parts.first?.apps.count ?? 0, 490)
        }
        print("500 things, \(all) links: \(Int(best * 1000)) ms")
        XCTAssertLessThan(best, 0.05)
    }

    func testWideMapService() throws {
        let home = try home("service"), page = page(home)
        XCTAssertEqual(page.panel?.text, "Keeps your photos.")
        XCTAssertEqual(parts(page), ["Opens at: photos.noa.home", "Needs, a guess: Database", "Used by, a guess: Caddy"])
        XCTAssertEqual(page.panel?.lines.first?.value, "2342, only this Mac")
        // Fewer than ten whole reads: the reader has a gap, so no word about "Needs".
        let young = try self.home("service", change: { part, answer in
            if part == "links" { (answer["things"], answer["gaps"]) = ([Any](), [["what": "which program uses which port again and again", "why": "it takes 10 whole reads to say it, and there are 3"]]) }
        })
        XCTAssertEqual(parts(self.page(young)), ["Opens at: photos.noa.home"])
        XCTAssertEqual(parts(self.page(home, "app:Files@\(nas)")), [], "a part without content does not show")
        XCTAssertEqual(self.page(home, "app:Files@\(nas)").panel?.item.word, "", "nobody checked if it runs")
    }

    func testWidePowerCut() throws {
        var home = try home("power")
        let time = HumanNaming.dayOrTime("2026-12-23T21:40:00Z", now: home.now), first = page(home)
        XCTAssertEqual(first.subtitle, "The power is out. Seen just now")
        XCTAssertEqual([first.panel?.item.word, first.panel?.text], ["On battery, seen since \(time)", ""])
        XCTAssertEqual(first.panel?.lines.map { "\($0.name) \($0.value)" }, ["Charge 22%", "Lasts About 11 minutes", "Read \(time)"])
        XCTAssertFalse(first.layout.cables.contains { $0.to == ups }, "nobody knows what hangs on it")
        // Its facts are good for one minute. After it no number stays, and nobody says that the power is back.
        let later = page(home, after: 90)
        XCTAssertEqual([later.panel?.item.word, later.panel?.text, later.subtitle.hasPrefix("The power") ? "out" : ""], ["Not read", "It was on battery at \(time). Nobody read it since.", ""])
        XCTAssertEqual(later.panel?.lines, [])
        // "Since" stays over the reads that follow each other, and starts again after a pause.
        for (minutes, since) in [(5.0, 0.0), (10, 0), (40, 40)] {
            var raw = try json("noa/inside.power.json")
            raw["at"] = ISO8601DateFormatter().string(from: home.now + minutes * 60)
            home.things.take(.success(CLIResponse(value: try read(raw), exitCode: 0)), of: .inside, now: home.now + minutes * 60)
            XCTAssertEqual(home.things.onBattery[ups], home.now + since * 60, "\(minutes)")
        }
        XCTAssertEqual(page(try self.home("stops"), ups, .connections).subtitle, "2 things need a look. Seen just now", "on mains power")
    }
}
