import Foundation
@testable import MiniHostCore
import XCTest

/// States that a home has seldom. None of them may lose a machine, or say something that nobody read.
final class RareStatesTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures"), now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!
    private let asked = ThingsTold(hasLookedAround: true)

    private func json(_ name: String) throws -> [String: Any] { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name) }
    private func read<T: Decodable>(_ value: Any) throws -> T { try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: value)) }

    /// The home of Noa. `change` breaks the answer of a reader.
    private func home(_ scene: String = "calm", _ change: (String, inout [String: Any]) throws -> Void = { _, _ in }) throws -> ThingsHome {
        let files = try XCTUnwrap((json("noa/scenes.json")[scene] as? [String: Any])?["answers"] as? [String: String])
        var home = ThingsHome()
        home.readers.append(HomePart(rawValue: "machines"))
        for (part, file) in files {
            var answer = try json("noa/\(file)")
            try change(part, &answer)
            home.take(.success(CLIResponse(value: try read(answer), exitCode: 0)), of: HomePart(rawValue: part), now: now)
        }
        return home
    }

    private func map() throws -> CLITopologyReport { try read(json("topology.json").merging(XCTUnwrap(json("states/home-service.json")["topology"] as? [String: Any])) { $1 }) }

    // MARK: - the map

    private let far = [HomeItem(id: "point", name: "Upstairs", sign: .mesh, part: .point), HomeItem(id: "far", name: "Osaka box", sign: .vps, part: .server), HomeItem(id: "far2", name: "Lisbon box", sign: .vps, part: .server)]

    func testWithoutARouterEveryMachineStandsOnTheMap() {
        let router = HomeItem(id: "router", name: "Router", sign: .router, part: .router)
        for count in 1 ... 12 {
            for isNear in [false, true] {
                let items = far + (0 ..< count).map { HomeItem(id: $0 == 0 ? Thing.thisMac : "m\($0)", name: "Machine \($0)", sign: .pc) }, layout = HomeLayout(items, isNear: isNear)
                XCTAssertEqual(Set(layout.places.keys), Set(items.map(\.id)), "\(count) machines, near \(isNear)")
                let whole = HomeLayout([router] + items, isNear: isNear)
                XCTAssertTrue(items.allSatisfy { layout.places[$0.id] == whole.places[$0.id] }, "nothing jumps when the router is found")
                XCTAssertTrue(layout.cables.isEmpty && layout.internet == nil, "nobody saw what hangs on what")
            }
        }
    }

    /// macOS keeps the network from the app, and the settings know a rented server.
    func testOnlyThisMacIsNotSaidBesideARentedServer() throws {
        let home = try home("machines") { part, answer in
            guard part == "found" else { return }
            answer["things"] = [Any]()
            answer["gaps"] = [["what": "the home network", "why": "macOS did not allow it", "right": "Local Network"]]
        }
        guard case .onlyThisMac = PageState.of(needs: [.found], home: home, asked: true, now: now) else { return XCTFail("not the state of this test") }
        // The map and the ports were read too.
        var whole = home
        whole.take(.success(CLIResponse(value: try read(json("noa/ports.json")), exitCode: 0)), of: .ports, now: now)
        let page = HomePage(whole, told: asked, map: try map(), mapTrack: nil, now: now)
        guard case .onlyThisMac = page.state else { return XCTFail("\(page.state)") }
        let shown = Set(page.layout.places.keys).union(page.also.flatMap(\.holds)), tiles = page.mapItems.filter { shown.contains($0.id) }.flatMap(\.holds)
        XCTAssertGreaterThan(page.items.count, 2)
        XCTAssertEqual(page.items.map(\.id).filter { !shown.contains($0) && !tiles.contains($0) }, [], "each stands on the map or below it")
        XCTAssertFalse(page.isOne)
        XCTAssertEqual(page.foot, .bar("", .lookAgain), "there is still a way to look around")
    }

    func testNothingOfOneMachineLiesUnderThePanel() throws {
        let one = [HomeItem(id: Thing.thisMac, name: "Studio mini", sign: .mini)], layout = HomeLayout(one, isNear: true)
        let words = try XCTUnwrap(layout.places[Thing.thisMac]?.words), field = try XCTUnwrap(layout.field(one[0]))
        XCTAssertTrue([words, field].allSatisfy { $0.x >= 0 && $0.x + $0.width <= HomeLayout.near }, "\(words) \(field)")
        // The big drawing of the only Mac stands in the middle of the whole page. There no panel opens.
        for (home, told) in [(ThingsHome(), ThingsTold()), (ThingsHome(), asked)] {
            for picked in [Thing.thisMac, "app:Photos@machine:this"] {
                let page = HomePage(home, told: told, map: try map(), mapTrack: nil, look: HomeLook(picked: picked), now: now)
                XCTAssertTrue(!page.isOne || page.panel == nil && page.pickedOnMap == nil, "\(page.state)")
            }
        }
        XCTAssertTrue(HomePage(ThingsHome(), told: ThingsTold(), map: try map(), mapTrack: nil, look: HomeLook(picked: Thing.thisMac), now: now).isOne)
    }

    func testATileCountsOnlyWhatWasRead() {
        func word(_ words: [(word: String, light: DeviceShape.Light, isOld: Bool)]) -> String {
            let boxes = words.enumerated().map { i, its in HomeItem(id: "nas\(i)", name: "Box \(i)", sign: .nas, light: its.light, word: its.word, isOld: its.isOld) }
            let others = (0 ..< 12).map { HomeItem(id: "pc\($0)", name: "PC \($0)", sign: .pc) }
            return HomeItem.map(others + boxes).first { $0.sign == .nas }.map { "\($0.word), \($0.light.rawValue)" } ?? "none"
        }
        let up = (word: "Up", light: DeviceShape.Light.up, isOld: false), asleep = (word: "Asleep", light: DeviceShape.Light.off, isOld: false)
        let unread = (word: "Not read", light: DeviceShape.Light.off, isOld: false), old = (word: "Seen 07:10", light: DeviceShape.Light.off, isOld: true)
        XCTAssertEqual(word([unread, unread]), "Not read, off")
        XCTAssertEqual(word([old, unread]), "Not read, off", "an old answer is not down")
        XCTAssertEqual(word([up, up, unread]), "2 up, 1 not read, up")
        XCTAssertEqual(word([up, asleep, old]), "1 of 2 up, 1 not read, up")
        XCTAssertEqual(word([up, asleep]), "1 of 2 up, up")
        XCTAssertEqual(word([asleep, asleep]), "0 of 2 up, off", "both were read")
    }

    // MARK: - addresses

    private func site(_ name: String, _ need: String) -> [String: Any] {
        ["id": "site:\(name)", "kind": "site", "name": name, "needs": [need], "facts": [["name": "leads_to", "value": ["x"], "sure": "guess", "source": "Caddyfile", "at": "2026-12-23T07:50:00Z", "max_age_ns": 3600e9 * 24]]]
    }

    private func webServer(_ more: [[String: Any]]) throws -> [HomeAddress] {
        let home = try home { part, answer in if part == "ports" { answer["things"] = try XCTUnwrap(answer["things"] as? [Any]) + more } }
        return try XCTUnwrap(HomePage(home, told: asked, map: map(), mapTrack: nil, look: HomeLook(picked: "app:Caddy@machine:this"), now: now).panel).parts.flatMap(\.addresses)
    }

    func testAnAddressWithoutAKnownTargetSaysNoGuess() throws {
        let all = try webServer([site("gone.noa.home", "port:192.0.2.99:80"), site("odd.noa.home", "socket:/x"), site("empty.noa.home", "port:"), site("maybe.noa.home", "port:2342")])
        func leads(_ name: String) throws -> String? { try XCTUnwrap(all.first { $0.name == name }, name).lines.first { $0.name == "Leads to" }?.value }
        XCTAssertEqual([try leads("gone.noa.home"), try leads("odd.noa.home"), try leads("empty.noa.home")], [nil, nil, nil])
        XCTAssertEqual(try leads("maybe.noa.home"), "Photos, a guess")
    }

    func testARuleForAWholeDomainIsNoAddressWhereverItsStarStands() throws {
        let names = try webServer([site("*.noa.home", "port:2342"), site("https://*.noa.home", "port:2342"), site("a.*.noa.home", "port:2342"), site("plain.noa.home", "port:2342")]).map(\.name)
        XCTAssertTrue(names.contains("plain.noa.home"))
        XCTAssertEqual(names.filter { $0.contains("*") }, [])
    }

    func testOnlyAPageOfTheWebOpens() {
        XCTAssertEqual(["https://photos.noa.home", "HTTP://192.0.2.10:8080/x"].map { HomeAddress.web($0)?.absoluteString }, ["https://photos.noa.home", "HTTP://192.0.2.10:8080/x"])
        for bad in [nil, "", "photos.noa.home", "file:///etc/hosts", "javascript:alert(1)", "ssh://192.0.2.10", "x-apple.systempreferences:", "https:", "https:///x"] { XCTAssertNil(HomeAddress.web(bad), bad ?? "nil") }
    }

    // MARK: - what needs a look

    private func network(_ change: (inout [String: Any]) -> Void) throws -> NetworkAttentionSummary {
        var all = try json("topology.json")
        change(&all)
        return NetworkAttentionSummary.evaluate(topology: try read(all), devices: nil, status: nil, now: now)
    }

    func testTwoFaultsWithoutARowOfTheirOwnAreTwoRows() throws {
        let its = try network { all in
            var network = all["network"] as! [String: Any]
            network["tunnels"] = [["name": "", "job": "", "subjob": "", "state": "down", "restarts": 0, "source": "", "mode": ""]]
            all["network"] = network
            all["isolation_rules"] = [["from": "a", "to": "b", "expected": "blocked", "status": "open"]]
        }
        let ids = its.issues.map(\.id).filter { $0.hasPrefix("more") }
        XCTAssertTrue(its.tunnelsNeedAttention && its.devicesNeedAttention, "\(its.issues)")
        XCTAssertEqual(Set(ids).count, ids.count, "\(ids)")
        XCTAssertEqual(its.issues.suffix(2).map { NetworkIssue.row(of: $0.id) }, ["more", "more"], "both lead to the group")
        XCTAssertEqual(["more:dns", "internet"].map(NetworkIssue.row), ["more:dns", "internet"])
    }

    func testTheFirstCardOfOverviewKnowsTheNetwork() throws {
        let status: CLIStatusSnapshot = try read(json("status.json").merging(["groups": [Any](), "tailnet": [Any](), "errors": [Any](), "status": "green", "checks": ["passes": ["a"], "failures": [Any]()]]) { $1 })
        let menu = MenuPresentation.build(status: status), nodes = NodeJobs(status, nil, now: now), none = NeedsYouList(status: nil, plan: nil, applyDryRun: nil, topology: nil)
        func look(_ network: [NetworkIssue]) -> OverviewVerdict.Look { OverviewVerdict.of(menu, nodes: nodes, needsYou: none, network: network, badDisk: nil).look }
        XCTAssertNotEqual(look([]), .attention)
        XCTAssertEqual(look([NetworkIssue(id: "internet", title: "x", text: "y")]), .attention)
    }
}
