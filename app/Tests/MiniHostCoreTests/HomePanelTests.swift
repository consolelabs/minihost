import Foundation
@testable import MiniHostCore
import XCTest

/// The side panel of Home: rows with whole names, a service one level deeper, and the addresses of a web server. On the home of Noa.
final class HomePanelTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let caddy = "app:Caddy@machine:this", photos = "app:Photos@machine:this", now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!

    private func json(_ name: String) throws -> [String: Any] { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name) }

    private func site(_ name: String, _ needs: [String] = ["port:2342:photos"], days: Int? = 78, at: String = "2026-12-23T07:50:00Z") -> [String: Any] {
        func fact(_ name: String, _ value: Any, _ source: String, sure: String = "read") -> [String: Any] { ["name": name, "value": value, "sure": sure, "source": source, "at": at, "max_age_ns": 3600e9 * 24] }
        let certificate = days.map { [fact("days_left", $0, "TLS handshake"), fact("issuer", "Let's Encrypt", "TLS handshake")] } ?? []
        return ["id": "site:\(name)", "kind": "site", "name": name, "needs": needs, "facts": certificate + [fact("leads_to", needs.map { "127.0.0.1:\($0.dropFirst(5).prefix { $0 != ":" })" }, "Caddyfile"), fact("reach", "home", "Caddyfile", sure: "guess")]]
    }

    private func page(_ look: HomeLook, more: [[String: Any]] = [], apps: [(String, Int)] = [], told: [[String: Any]] = [], logos: SignCatalog = .empty, after seconds: Double = 0) throws -> HomePage {
        var raw = try json("states/home-service.json"), answers = try XCTUnwrap((json("noa/scenes.json")["calm"] as? [String: Any])?["answers"] as? [String: String]).mapValues { try json("noa/\($0)") }
        let sites = try XCTUnwrap(answers["ports"]?["things"] as? [[String: Any]]) + more
        answers["ports"]?["things"] = sites
        var things = ThingsHome(), map = try XCTUnwrap(raw["topology"] as? [String: Any])
        for (part, answer) in answers { things.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: answer)), exitCode: 0)), of: HomePart(rawValue: part), now: now) }
        let changed = Set(told.compactMap { $0["name"] as? String })
        map["services"] = try XCTUnwrap(map["services"] as? [[String: Any]]).filter { !changed.contains($0["name"] as? String ?? "") } + (apps.map { ["name": $0.0, "port": $0.1] } + told).map { $0.merging(["bind": "127.0.0.1", "owner_job": "", "healthy": true]) { $1 } }
        raw = try json("topology.json").merging(map) { $1 }
        return HomePage(things, told: ThingsTold(hasLookedAround: true), map: try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: raw)), mapTrack: nil, look: look, logos: logos, now: now + seconds)
    }

    func testAMachineHasOneRowForEachService() throws {
        let panel = try XCTUnwrap(page(HomeLook(picked: Thing.thisMac), apps: [("solar-api", 8820), ("zebra", 9001)]).panel), part = try XCTUnwrap(panel.parts.first)
        XCTAssertEqual([part.title, "\(part.count ?? 0)", "\(part.more)"], ["Runs here", "6", "0"])
        XCTAssertEqual(part.apps.map(\.name), ["Caddy", "Photos", "Database", "Home assistant", "Solar API", "Zebra"], "the whole name")
        XCTAssertEqual(part.apps.map(\.purpose), ["Opens your web addresses", "Keeps your photos", "Keeps the data of other services", "Runs your smart home", "Reads the solar panels", ""], "nobody guesses what Zebra is for")
        XCTAssertEqual(part.apps.map(\.opens), part.apps.map { $0.key(on: Thing.thisMac) }, "a press opens it")
        XCTAssertNil(panel.back)
        XCTAssertFalse(panel.lines.isEmpty, "About")
    }

    func testAServiceWithoutAKnownSignHasTheLineSignOfItsKind() {
        XCTAssertEqual(["Solar API", "Assistant family", "SSH", "Models", "Zebra"].map { HomeApp($0).symbol }, ["sun.max", "bubble.left", "terminal", "sparkle", "gearshape"], "no letter")
        XCTAssertEqual(HomeApp("noa.home", symbol: "globe").symbol, "globe")
        XCTAssertEqual(HomeApp("1Password Connect").purpose, "Gives jobs their passwords", "it fits the panel")
        XCTAssertEqual([HomeApp("Zebra").hue, HomeApp("noa.home", symbol: "globe").hue], [.setup, .setup], "gray when nobody knows the kind")
        XCTAssertEqual(["Profile sync", "Assistant family", "Assistant personal"].map { HomeApp($0).purpose }, ["", "The assistant of the family", "Your assistant"], "a file is a word, not a part of one")
    }

    func testTheSettingsOfTheHostSayWhatAServiceIs() throws {
        let told: [[String: Any]] = [
            ["name": "solar-api", "port": 8820, "title": "Roof power", "line": "What the roof gives today", "sign": "solar"], ["name": "zebra", "port": 9001, "title": "Chores", "line": "Who does what this week", "sign": "notes"],
            ["name": "wiki", "port": 9002, "line": "Nobody knows its sign", "sign": "yak"], ["name": "caddy", "port": 443, "title": "Front door"],
        ]
        let panel = try XCTUnwrap(page(HomeLook(picked: Thing.thisMac), told: told).panel), apps = try XCTUnwrap(panel.parts.first).apps
        func app(_ name: String) -> [String] { apps.first { $0.name == name }.map { [$0.symbol, $0.purpose] } ?? [] }
        XCTAssertEqual(app("Roof power"), ["sun.max", "What the roof gives today"])
        XCTAssertEqual(app("Chores"), ["book.fill", "Who does what this week"])
        XCTAssertEqual(app("Wiki"), ["gearshape", "Nobody knows its sign"], "a sign that this app does not know, also when the name says one")
        XCTAssertEqual(app("Front door").last, "Opens your web addresses", "what the settings do not say stays")
        XCTAssertFalse(try XCTUnwrap(page(HomeLook(picked: caddy), told: told).panel).parts.isEmpty, "with a title of the host it is still the web server")
    }

    /// The words for `sign` in docs/design/CLI-DESIGN.md are those that the app knows.
    func testTheDocsNameEverySign() throws {
        let docs = try String(contentsOf: folder.appendingPathComponent("../../../../docs/design/CLI-DESIGN.md").standardizedFileURL, encoding: .utf8)
        let line = try XCTUnwrap(docs.components(separatedBy: "\n").first { $0.hasPrefix("- `sign` of `[[things.service]]` is one of ") })
        XCTAssertEqual(Set(line.components(separatedBy: "`").filter { !$0.contains(" ") && !$0.contains("[") && $0 != "sign" && !$0.isEmpty && $0 != "." }), Set(HomeApp.signs.keys))
    }

    func testKnownLogosStandFirstAndGearsLast() throws {
        let catalog = SignCatalog.read(folder.appendingPathComponent("../../../docs/design/signs").standardizedFileURL)
        let apps: [(String, Int)] = [("zebra", 9001), ("sshd", 22), ("1p-connect", 8090), ("orca", 6768), ("runnerpool-hub", 9443)]
        let panel = try XCTUnwrap(page(HomeLook(picked: Thing.thisMac), apps: apps, logos: catalog).panel)
        XCTAssertEqual(panel.parts.first?.apps.map(\.name), ["Caddy", "Home assistant", "1Password Connect", "Runnerpool Hub", "Photos", "Database", "SSH", "Zebra", "Orca"])
    }

    func testAWebServerShowsItsAddressesByDomain() throws {
        let more = [site("books.noa.home", ["port:5188"], days: 61), site("*.noa.home"), site("shop.example.com", days: 1), site("example.com", days: -2), site("studio-mini.noa-home.ts.net", days: nil), site("a.b.noa.home")]
        let panel = try XCTUnwrap(page(HomeLook(picked: caddy), more: more).panel)
        XCTAssertEqual([panel.item.name, panel.item.word, panel.text], ["Caddy", "Running", "Opens your web addresses. Port 443."])
        XCTAssertEqual(panel.back, HomePanel.Back(id: Thing.thisMac, name: "Studio mini"))
        let groups = panel.parts.filter { !$0.addresses.isEmpty }
        XCTAssertEqual(groups.map { "\($0.title) \($0.count ?? 0): \($0.addresses.map(\.label).joined(separator: ", "))" },
                       ["noa.home 4: a.b, books, photos, wiki", "example.com 2: example.com, shop", "Tailscale only 1: studio-mini"], "the most first, and a rule for a whole domain is no row")
        let all = Dictionary(uniqueKeysWithValues: groups.flatMap(\.addresses).map { ($0.name, $0) })
        func lines(_ name: String) -> [String] { (all[name]?.lines ?? []).map { "\($0.name): \($0.value)" } }
        XCTAssertEqual(lines("photos.noa.home"), ["Address: photos.noa.home", "Leads to: Photos", "Certificate: Good for 78 days"])
        XCTAssertEqual(lines("books.noa.home"), ["Address: books.noa.home", "Leads to: Port 5188", "Certificate: Good for 61 days"])
        XCTAssertEqual(lines("wiki.noa.home").first { $0.hasPrefix("Leads") }, nil, "nobody read what stands there")
        XCTAssertEqual([lines("shop.example.com").last, lines("example.com").last], ["Certificate: Ends in less than 2 days", "Certificate: Has ended"])
        XCTAssertEqual(lines("studio-mini.noa-home.ts.net"), ["Address: studio-mini.noa-home.ts.net", "Leads to: Photos"], "no certificate was read, so no word about one")
        XCTAssertEqual([all["photos.noa.home"]?.app?.name, all["books.noa.home"]?.app?.symbol], ["Photos", "globe"], "the sign of the service behind it, or the gray globe")
        XCTAssertEqual([all["photos.noa.home"]?.page, all["studio-mini.noa-home.ts.net"]?.page], ["https://photos.noa.home", nil])
        XCTAssertFalse(panel.parts.contains { ["Port", "Used by"].contains($0.title) })
    }

    func testAnotherServiceSaysWhereItOpens() throws {
        let panel = try XCTUnwrap(page(HomeLook(picked: photos)).panel)
        XCTAssertEqual([panel.text, panel.back?.name], ["Keeps your photos.", "Studio mini"])
        XCTAssertEqual(panel.parts.first.map { [$0.title] + $0.addresses.map(\.label) }, ["Opens at", "photos.noa.home"])
        XCTAssertEqual(panel.parts.first?.addresses.first?.app?.symbol, "globe", "its own sign stands above it")
        XCTAssertEqual(panel.lines.map { "\($0.name): \($0.value)" }, ["Port: 2342, only this Mac", "Opened by: Caddy"])
        let database = try XCTUnwrap(page(HomeLook(picked: "app:Database@machine:this")).panel)
        XCTAssertFalse(database.parts.contains { $0.title == "Opens at" }, "a part without content does not show")
        XCTAssertEqual(database.lines.map(\.name), ["Port"])
    }

    /// The two state files that the app draws for the boards.
    func testTheStateFilesShowTheirBoards() throws {
        for (name, look) in [("machine", HomeLook(picked: Thing.thisMac)), ("web", HomeLook(picked: caddy))] {
            let raw = try json("states/home-\(name).json"), home = try XCTUnwrap(raw["home"] as? [String: Any])
            XCTAssertEqual(home["pick"] as? String, look.picked)
            let services = try XCTUnwrap((raw["topology"] as? [String: Any])?["services"] as? [[String: Any]]).dropFirst(4).map { ($0["name"] as! String, $0["port"] as! Int) }
            let panel = try XCTUnwrap(page(look, more: home["more"] as? [[String: Any]] ?? [], apps: services).panel)
            if name == "machine" { XCTAssertEqual(panel.parts.first?.count, 7) } else {
                XCTAssertEqual(panel.parts.map(\.title), ["noa.home", "example.com", "Tailscale only"])
                XCTAssertTrue(panel.parts.flatMap(\.addresses).contains { $0.id == home["open"] as? String })
            }
        }
    }

    func testAnOldPageHasNoAddress() throws {
        let panel = try XCTUnwrap(page(HomeLook(picked: caddy), after: 3 * 3600).panel)
        XCTAssertEqual([panel.parts.count, panel.lines.count], [0, 0])
        XCTAssertEqual(panel.back?.id, Thing.thisMac, "the way back is there")
    }

    func testAPressOpensOneAddressAndAnotherThingClosesIt() {
        var look = HomeLook()
        look.pick(caddy)
        look.open("site:a")
        XCTAssertEqual([look.picked, look.opened], [caddy, "site:a"])
        look.open("site:b")
        XCTAssertEqual(look.opened, "site:b")
        look.open("site:b")
        XCTAssertNil(look.opened)
        look.open("site:a")
        look.pick(Thing.thisMac)
        XCTAssertEqual([look.picked, look.opened], [Thing.thisMac, nil])
        look.pick(Thing.thisMac)
        XCTAssertNil(look.picked, "the same press closes the panel")
    }

    /// The gray field lies under the drawing, the words and the shelf, also when only a service of the machine is open.
    func testThePickedMachineHasAField() throws {
        let page = try page(HomeLook(picked: photos)), mini = try XCTUnwrap(page.mapItems.first { $0.id == Thing.thisMac })
        XCTAssertEqual(page.pickedOnMap, Thing.thisMac)
        let field = try XCTUnwrap(page.layout.field(mini)), words = try XCTUnwrap(page.layout.places[Thing.thisMac]?.words), shelf = try XCTUnwrap(page.layout.shelf(mini))
        for box in [words, shelf] {
            XCTAssertTrue(field.x <= box.x && field.y <= box.y && field.x + field.width >= box.x + box.width && field.y + field.height >= box.y + box.height)
        }
        for other in page.mapItems where other.id != mini.id && other.part == .home {
            let its = try XCTUnwrap(page.layout.places[other.id]?.words)
            XCTAssertTrue(field.x + field.width <= its.x || its.x + its.width <= field.x, "it does not reach \(other.name)")
        }
    }
}
