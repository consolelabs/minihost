import Foundation
@testable import MiniHostCore
import XCTest

/// The scene `real`: two tunnels and no Caddyfile in the settings, and 15 virtual machines that are all asleep.
final class RealHomeTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let asked = ThingsTold(hasLookedAround: true)
    private struct Real { var home: ThingsHome, map: CLITopologyReport, now: Date }

    /// `change` gets the text of each answer and of the map.
    private func real(_ change: (String) -> String = { $0 }) throws -> Real {
        func json(_ name: String) throws -> [String: Any] { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any]) }
        func read<T: Decodable>(_ value: Any) throws -> T {
            let text = String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys, .withoutEscapingSlashes]), as: UTF8.self)
            return try JSONDecoder().decode(T.self, from: Data(change(text).utf8))
        }
        let scene = try XCTUnwrap(json("noa/scenes.json")["real"] as? [String: Any]), now = try XCTUnwrap(JobRunFormatting.parseDate(scene["now"] as? String))
        var home = ThingsHome()
        for (part, file) in try XCTUnwrap(scene["answers"] as? [String: String]) { home.take(.success(CLIResponse(value: try read(json("noa/\(file)")), exitCode: 0)), of: HomePart(rawValue: part), now: now) }
        let map: CLITopologyReport = try read(json("topology.json").merging(XCTUnwrap(json("states/home-real.json")["topology"] as? [String: Any])) { $1 })
        return Real(home: WaysIn.home(home, map: map, track: nil, readEvery: 60), map: map, now: now)
    }

    private func network(_ real: Real, after seconds: Double = 0) -> [String: [String]] {
        let page = WaysIn.page(real.home, map: real.map, asked: true, mac: "x", now: real.now + seconds)
        return Dictionary(uniqueKeysWithValues: page.groups.map { ($0.title, $0.rows.map { [$0.title, $0.text, $0.state?.word].compactMap { $0 }.joined(separator: " | ") }) })
    }
    private let ways = "Ways in from the internet", near = "Open to your home", all = ["All ports of this Mac | Also those that only this Mac can use", "All addresses | Addresses of this Mac, and what answers there"]
    private let noFile = "Sites of a web server | A program holds port 443 (caddy), and no Caddyfile is named in the settings. Add caddyfile under [things] in minihost.toml. | Not read"

    func testTheTunnelsAreTheWaysIn() throws {
        let real = try real(), groups = network(real)
        XCTAssertEqual(groups[ways], [
            "wiki.noa.home | A guess: the tunnel home leads here | Tunnel up", "photos.noa.home | A guess: the tunnel home leads here | Tunnel up",
            "garden.noa.home | A guess: the tunnel garden leads here | Tunnel down", noFile,
        ])
        XCTAssertEqual(groups[near], ["Port 443, Caddy | A guess: everyone at home can use it. The router was not asked | Home only", "Port 11434, Ollama | A guess: everyone at home can use it. The router was not asked | Home only"] + all)
        // Home names those that are up, on this Mac.
        let page = HomePage(real.home, told: asked, map: real.map, mapTrack: nil, look: HomeLook(picked: Thing.thisMac, mode: .internet), now: real.now)
        XCTAssertEqual(page.panel?.text, "Your family may reach it from outside.")
        XCTAssertEqual(page.panel?.parts.map(\.words), ["Internet, router, Studio mini", "A guess. The tunnel home on this Mac is meant for it, but nobody has tried it from outside."])
        XCTAssertTrue(page.panel?.button?.says?.contains("photos.noa.home, wiki.noa.home. ") == true)
        XCTAssertEqual(page.layout.cables.filter { $0.look == .hot }.map(\.to).sorted(), ["internet", Thing.thisMac])
    }

    private let nameless = "The names of the tunnel ", up = " were not read | It is up, so it can be a way in | Not read"

    func testATunnelWithoutNamesIsToldBesideTheOther() throws {
        let one = try real { $0.replacingOccurrences(of: #""routes":["garden.noa.home"]"#, with: #""routes":null"#).replacingOccurrences(of: #""state":"down""#, with: #""state":"up""#) }
        XCTAssertEqual(network(one)[ways]?.map { $0.components(separatedBy: " | ")[0] }, ["wiki.noa.home", "photos.noa.home", "The names of the tunnel garden were not read", "Sites of a web server"])
        XCTAssertEqual(network(one)[ways]?[2], nameless + "garden" + up)
        XCTAssertEqual(network(one, after: 7200)[ways]?[2].hasPrefix(nameless + "garden"), true)
    }

    func testWithoutAWayInThePageSaysWhatWasNotRead() throws {
        let none = try real { $0.replacingOccurrences(of: #""routes":["#, with: #""x":["#) }
        XCTAssertEqual(network(none)[ways], [nameless + "home" + up, "No way in was seen, but not all was read | Not read: the names of a tunnel, all sites, what the router lets in", "Names of a tunnel | No file of cloudflared is named in the settings. Add cloudflared under [things] in minihost.toml. | Not read", noFile])
        let unread = try real { $0.replacingOccurrences(of: #""cloudflare-tunnel-run""#, with: #""other""#).replacingOccurrences(of: #""routes":["#, with: #""x":["#) }
        XCTAssertTrue(network(unread)[ways]?.contains { $0.hasSuffix("Not read: the tunnels, all sites, what the router lets in") } == true)
    }

    func testASiteOfATunnelStandsOnce() throws {
        var real = try real()
        let ports = try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent("noa/ports.certificate.json")))
        real.home.take(.success(CLIResponse(value: ports, exitCode: 0)), of: .ports, now: real.now)
        XCTAssertEqual(network(real)[ways]?.map { $0.components(separatedBy: " | ")[0] }, ["wiki.noa.home", "garden.noa.home", "photos.noa.home"], "the certificate of photos needs a look, so its site stays")
        // A name of the internet is the same in large and in small letters.
        let large = try String(contentsOf: folder.appendingPathComponent("noa/ports.certificate.json"), encoding: .utf8).replacingOccurrences(of: "wiki.noa.home", with: "Wiki.noa.home").replacingOccurrences(of: "photos.noa.home", with: "Photos.noa.home")
        var other = real
        other.home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(large.utf8)), exitCode: 0)), of: .ports, now: real.now)
        XCTAssertEqual(network(other)[ways]?.map { $0.components(separatedBy: " | ")[0] }, ["wiki.noa.home", "garden.noa.home", "Photos.noa.home"])
        let links = HomePage(real.home, told: asked, map: real.map, mapTrack: nil, look: HomeLook(picked: "app:Photos@machine:this", mode: .internet), now: real.now)
        XCTAssertEqual(links.panel?.text, "Your family may reach it from outside, through Caddy.")
    }

    func testAtMostFivePortsOfTheHome() throws {
        let port = { (n: Int) in #"{"id":"port:\#(n):x","kind":"port","name":"x","facts":[{"name":"port","value":\#(n),"sure":"read","source":"","at":"2026-12-23T07:50:00Z","max_age_ns":0},{"name":"reach","value":"home","sure":"guess","source":"","at":"2026-12-23T07:50:00Z","max_age_ns":0}]}"# }
        let text = #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"ports","ok":true}],"gaps":[],"things":[\#((1 ... 7).map(port).joined(separator: ","))]}"#
        var real = try real()
        real.home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: .ports, now: real.now)
        XCTAssertEqual(network(real)[near]?.map { $0.components(separatedBy: ", ")[0] }, ["Port 1", "Port 2", "Port 3", "Port 4", "Port 5", all[0], "All addresses | Addresses of this Mac"])
        XCTAssertEqual(WaysIn.page(real.home, map: real.map, asked: true, mac: "x", now: real.now).groups.first { $0.title == near }?.detail, "7 ports")
    }

    func testAsleepMachinesTakeNoMemory() throws {
        func panel(_ change: (String) -> String = { $0 }) throws -> MachinePanel { let one = try real(change); return try XCTUnwrap(MachinesPage(home: one.home, told: asked, jobs: 1, now: one.now).panel(Thing.thisMac)) }
        func bar(_ panel: MachinePanel) -> [String]? { panel.bar.map { $0.parts.map(\.label) + [$0.free ?? "-"] } }
        let quiet = try panel(), list = try XCTUnwrap(quiet.groups.first { !$0.more.isEmpty })
        XCTAssertEqual(bar(quiet), ["44 used", "20 free"])
        XCTAssertEqual(quiet.bar?.spoken, "Memory, 64 GB, 44 used, 20 free")
        XCTAssertEqual(quiet.bar?.parts.map(\.share).reduce(0, +) ?? 0, 44.0 / 64, accuracy: 0.02)
        XCTAssertEqual(list.lines.map { "\($0.name): \($0.value)" }, ["Old test 1: 8 GB, asleep", "Old test 10: 8 GB, asleep", "Old test 11: 8 GB, asleep", "12 more: asleep"])
        XCTAssertEqual(list.more.count, 12)
        // The last one of the list runs: it stands first, and only it is in the bar beside the rest.
        let one = try panel { text in
            guard let at = text.range(of: #""name":"Old test 9""#) ?? text.range(of: "Old test 9"), let state = text.range(of: #""stopped""#, options: .backwards, range: text.startIndex ..< at.lowerBound) ?? text.range(of: #""stopped""#, range: at.upperBound ..< text.endIndex) else { return text }
            return text.replacingCharacters(in: state, with: #""running""#)
        }
        XCTAssertEqual(bar(one), ["8", "36 used", "20 free"])
        XCTAssertTrue(one.groups[0].lines[0].value.hasSuffix(", runs"))
        XCTAssertEqual(one.groups[0].lines.last?.name, "11 more")
        let unread = try panel { $0.replacingOccurrences(of: "memory_free", with: "x") }
        XCTAssertNil(unread.bar, "nobody read what is free")
        XCTAssertEqual(unread.groups[0].lines, [.init(name: "All of it", value: "64 GB"), .init(name: "Free", value: "Not read")])
    }

    func testTheRouterHasTheNameOfItsMainPoint() throws {
        let real = try real { $0.replacingOccurrences(of: #""alias":"Router""#, with: #""alias":"Hallway""#) }
        XCTAssertEqual(HomeRows(real.home, told: asked, map: real.map, now: real.now).router?.name, "Hallway")
        XCTAssertEqual(network(real)["Router and Wi-Fi"]?[0], "Hallway | Main router | 2 devices")
    }

    func testWithoutANamedBackupJobTheOtherPlacesWereNotRead() throws {
        func copies(_ change: (String) -> String = { $0 }) throws -> CopyRows { let one = try real(change); return MachinesPage(home: one.home, told: asked, jobs: 1, now: one.now).copies }
        let rows = try copies(), note = CopyRows.Note(lead: "Other backup jobs", text: "None is named in the settings. Add [[things.restic]] to minihost.toml.")
        XCTAssertEqual(rows.rows.first?.cells.dropFirst().map(\.word), ["Not read", "Not read"])
        XCTAssertEqual(rows.rows.first?.cells[0].isNone, false, "Time Machine has a copy there")
        XCTAssertTrue(rows.notes.contains(note))
        XCTAssertTrue(rows.card?.words.hasSuffix("Not all was read, so there can be a newer one.") == true)
        // Time Machine has no disk: the card still helps, and says how little was read.
        let none = try copies { $0.replacingOccurrences(of: #""kind":"copy""#, with: #""kind":"x""#) }
        XCTAssertEqual(none.rows.first?.cells.map(\.word), ["None", "Not read", "Not read"])
        XCTAssertEqual(none.card?.words, "Mini Host looked only at Time Machine. Its settings name no other backup job.")
    }

    func testSmallGapsOfTheWebServerAreOneRow() throws {
        func groups(_ whats: [String]) throws -> NetGroup {
            let gaps = whats.map { #"{"what":"\#($0)","why":"Why."}"# }.joined(separator: ",")
            let text = #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"ports","ok":true}],"gaps":[\#(gaps)],"things":[]}"#
            var real = try real()
            real.home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: .ports, now: real.now)
            return try XCTUnwrap(WaysIn.page(real.home, map: real.map, asked: true, mac: "x", now: real.now).groups.first { $0.title == ways })
        }
        let small = ["sites with no name, on port 8443", "the certificate of wiki.noa.home", "what answers behind files.noa.home"]
        let many = try groups(small + ["the Caddyfile"])
        XCTAssertEqual(many.rows.map(\.title), ["wiki.noa.home", "photos.noa.home", "garden.noa.home", "The Caddyfile"], "what a person must do stays")
        XCTAssertEqual([many.opener.title, many.opener.link], ["3 things were not read", "Show"])
        XCTAssertEqual(many.more.map(\.title), ["Sites with no name, on port 8443", "The certificate of wiki.noa.home", "What answers behind files.noa.home"])
        let one = try groups([small[1]])
        XCTAssertEqual([one.rows.last?.title, "\(one.more.count)"], ["The certificate of wiki.noa.home", "0"])
    }

    func testALongPanelShowsEightOfEachKind() {
        let apps = (1 ... 9).map { HomeApp("App \($0)") }
        let (ids, item) = (apps.map(\.name), HomeItem(id: Thing.thisMac, name: "Studio mini", sign: .mini))
        var here = item
        here.apps = apps
        let panel = HomePanel.stops(here, nil, id: Thing.thisMac, HomeLinks(ThingsHome(), [here], hasMap: true, now: Date()))
        XCTAssertEqual(panel.parts.first?.apps.map(\.name), ids, "all are there")
        XCTAssertEqual([panel.parts.first?.limit, panel.parts.first?.more], [8, 1])
        XCTAssertEqual(HomePanel.Part("Port", rows: ["1", "2"], limit: 3).more, 0)
        XCTAssertEqual(HomePanel.Part("Runs here", apps: apps).more, 0, "the other panels stay as they are")
    }

    func testANameHasTwoLinesWhereNothingStandsBelow() throws {
        for isNear in [false, true] {
            var mini = HomeItem(id: Thing.thisMac, name: "Studio mini", sign: .mini)
            mini.apps = [HomeApp("Caddy")]
            let layout = HomeLayout([HomeItem(id: "router", name: "Router", sign: .router, part: .router), mini, HomeItem(id: "nas", name: "Storage box of the hallway", sign: .nas)], isNear: isNear)
            XCTAssertEqual(["router", "nas", Thing.thisMac].map { layout.places[$0]?.lines }, [1, 2, 1])
        }
    }
}
