import Foundation
@testable import MiniHostCore
import XCTest

/// Private networks and places on Home, on the state files of the home of Noa. The app draws the same files.
final class HomeNetworksTests: UTCTestCase {
    private typealias Json = [String: Any]
    private struct Scene { var things: ThingsHome, map: CLITopologyReport, told: ThingsTold, look: HomeLook, now: Date }
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let printer = "peer:print-server@tailscale:work", nas = "machine:90:09:d0:00:00:12", family = "tailscale:family", work = "tailscale:work"

    private func json(_ name: String) throws -> Json { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? Json, name) }
    private func read<T: Decodable>(_ value: Any) throws -> T { try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: value)) }

    /// `change` gets the block `network` of the map.
    private func scene(_ state: String, change: (inout Json) -> Void = { _ in }) throws -> Scene {
        let raw = try json("states/home-\(state).json"), words = raw["home"] as? Json ?? [:], its = try XCTUnwrap(json("noa/scenes.json")[XCTUnwrap(raw["things"] as? String)] as? Json)
        let now = try XCTUnwrap(JobRunFormatting.parseDate(its["now"] as? String))
        var things = ThingsHome(), told = ThingsTold(hasLookedAround: true)
        for (part, file) in try XCTUnwrap(its["answers"] as? [String: String]) {
            var answer = try json("noa/\(file)")
            if part == "found" { answer["things"] = (answer["things"] as? [Json] ?? []) + (words["more"] as? [Json] ?? []) }
            things.take(.success(CLIResponse(value: try read(answer), exitCode: 0)), of: HomePart(rawValue: part), now: now)
        }
        for (id, kind) in words["told"] as? [String: String] ?? [:] { told.things[id] = .init(kind: kind, isMine: true) }
        told.placed = words["placed"] as? [String: String]
        var map = try json("topology.json").merging(XCTUnwrap(raw["topology"] as? Json)) { $1 }, network = try XCTUnwrap(map["network"] as? Json)
        change(&network)
        map["network"] = network
        var look = HomeLook(picked: words["pick"] as? String, mode: (words["mode"] as? String).flatMap(HomeMode.init) ?? .connections)
        look.network = words["network"] as? String
        return Scene(things: things, map: try read(map), told: told, look: look, now: now)
    }

    private func page(_ s: Scene) -> HomePage { HomePage(s.things, told: s.told, map: s.map, mapTrack: nil, look: s.look, now: s.now) }
    private func page(_ state: String) throws -> HomePage { page(try scene(state)) }
    /// What stands under each machine that has a place on the map. "-" is pale.
    private func map(_ page: HomePage) -> [String] {
        page.mapItems.filter { page.layout.places[$0.id] != nil && $0.part != .router }.map { "\($0.isOut ? "-" : "")\($0.name): \([$0.word, $0.more].filter { !$0.isEmpty }.joined(separator: ", "))" }
    }
    private func lit(_ page: HomePage) -> [String] { page.layout.cables.filter { $0.look == .net }.map(\.to).sorted() }
    private func part(_ page: HomePage, _ title: String) -> [String] {
        page.panel?.parts.first { $0.title == title }.map { part in part.words.isEmpty ? part.list.map { [($0.isPicked == true ? "* " : "") + $0.name, $0.detail, $0.value].filter { !$0.isEmpty }.joined(separator: " | ") } : [part.words] } ?? []
    }

    // MARK: - private networks

    private func networks(_ block: inout Json, _ change: (inout [Json]) -> Void) {
        var all = block["private_networks"] as? [Json] ?? []
        change(&all)
        block["private_networks"] = all
    }

    /// The state with other members in its first network.
    private func scene(_ state: String, members change: (inout [Json]) -> Void) throws -> Scene {
        try scene(state) { block in networks(&block) { all in
            var members = all[0]["members"] as? [Json] ?? []
            change(&members)
            all[0]["members"] = members
        } }
    }

    /// The main rule of this map: a state is never cut, and all machines of one map say it in the same form.
    func testNoStateWordIsCut() throws {
        for file in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").sorted() where file.hasPrefix("home-nets") || file.hasPrefix("home-places") {
            let page = try page(String(file.dropFirst(5).dropLast(5))), isShort = page.layout.isShort
            for item in page.mapItems where page.near == nil {
                guard let box = page.layout.places[item.id] else { continue }
                XCTAssertLessThanOrEqual(HomeText.state(isShort ? item.brief : item.word), box.words.width, "\(file): \(item.name) says \(isShort ? item.brief : item.word)")
                XCTAssertLessThanOrEqual(HomeText.more(isShort ? "" : item.more), box.words.width, "\(file): \(item.name)")
                if HomeText.name(item.name) > box.words.width { XCTAssertGreaterThanOrEqual(box.words.height, isShort || item.more.isEmpty ? 50 : 66, "\(file): two lines for \(item.name)") }
            }
            XCTAssertTrue(page.layout.blocks.first.map { $0.box.x == 20 } ?? true, "\(file): a place starts where the title does")
            XCTAssertTrue(page.headLine.components(separatedBy: "\n").dropLast().allSatisfy { $0.hasSuffix(".") }, "\(file): \(page.headLine)")
        }
        func said(_ state: String) throws -> [String] { try page(state).mapItems.filter { ![.router, .point].contains($0.part) }.map(\.brief) }
        XCTAssertEqual(try [page("places-nets"), page("places-stops"), page("nets")].map(\.layout.isShort), [true, true, false])
        XCTAssertEqual(try said("places-nets"), ["Not in it", "This Mac", "4 ms", "Not in it", "Not in it", "19 of 20", "38 ms"])
        XCTAssertTrue(try said("places-stops").contains("19 of 20"))
        XCTAssertEqual(["Seen 45 minutes ago", "Seen 2 Dec", "Off, seen 2 Dec", "Needs a look", "Up"].map { HomeItem(id: "a", name: "a", sign: .pc, word: $0).brief }, ["45 min", "2 Dec", "Off", "Look", "Up"])
    }

    func testTheFourthQuestionNeedsANetwork() throws {
        XCTAssertEqual(try page("nets").modes, HomeMode.allCases)
        XCTAssertEqual(try page("nets-signed-out").modes.last, .networks)
        for value in [nil, [Json]()] as [Any?] { // an older CLI, and a Mac without a network
            let page = page(try scene("nets") { $0["private_networks"] = value })
            XCTAssertEqual(page.modes, [.connections, .stops, .internet])
            XCTAssertEqual(page.mode, .connections)
            XCTAssertNil(page.panel)
        }
    }

    func testAMapOfTwoNetworks() throws {
        var its = try scene("nets"), page = page(its)
        XCTAssertEqual(map(page), ["Studio mini: This Mac, Also in Work", "-Attic NAS: Only in Work", "Noa's MacBook Air: Direct, 4 ms, Also in Work", "Garage box: Direct, 11 ms", "-Old PC: Not in Family", "Nina phone: Away, through a relay"], "nobody can read who is in the third network, so it is not \"in no network\"")
        XCTAssertEqual(lit(page), ["internet", "machine:garage-box.local", "machine:noas-macbook-air.local", "machine:this", "peer:nina-phone@tailscale:family"])
        XCTAssertTrue(page.layout.cables.filter { $0.look != .net }.allSatisfy(\.isPale), "the others step back")
        XCTAssertEqual(part(page, ""), ["* Family | Tailscale, 5 devices", "Work | Tailscale, 3 devices", "Parents' home | WireGuard, on"], "the first one that is on")
        XCTAssertEqual(part(page, "Not on the map"), ["Old tablet | Off, seen 2 Dec"])
        XCTAssertEqual(part(page, "Way out"), ["Studio mini | Your own internet"])
        XCTAssertEqual(map(try self.page("nets-one")).filter { $0.hasPrefix("-") }, ["-Attic NAS: In no network", "-Garage box: In no network", "-Old PC: In no network"])
        // A press on another network, on a machine, and the button at the corner.
        its.look.pick("network:\(work)")
        page = self.page(its)
        XCTAssertEqual(map(page), map(try self.page("nets-work")))
        XCTAssertEqual(map(page)[1], "Attic NAS: Direct, 3 ms")
        its.look.pick(nas)
        XCTAssertEqual(self.page(its).pickedOnMap, nas)
        its.look.close()
        XCTAssertEqual([self.page(its).panel?.isList, its.look.mode == .networks], [true, true])
        its.look.close()
        XCTAssertEqual(its.look.mode, .connections)
    }

    func testMembersThatNobodyCanReadAreNotGuessed() throws {
        for (state, name) in [("nets-wireguard", "Parents' home"), ("nets-vpn", "Example VPN"), ("nets-signed-out", "Tailscale")] {
            let page = try page(state)
            XCTAssertEqual(map(page), ["Studio mini: Up", "Attic NAS: Up", "Noa's MacBook Air: Up"], state)
            XCTAssertEqual(lit(page), state == "nets-signed-out" ? [] : ["internet", "machine:this"], state)
            XCTAssertEqual(part(page, name), [state == "nets-signed-out" ? "Tailscale is signed out on this Mac, so nobody knows who is in it." : "Who is in it cannot be read. macOS only says that it is on."])
        }
        XCTAssertEqual(part(try page("nets-vpn"), "Way out"), ["Studio mini | Example VPN"])
        XCTAssertEqual(part(page(try scene("nets") { $0["way_out"] = "not_known" }), "Way out"), ["Studio mini | Not known"])
    }

    func testAClientWithoutAnAnswerKeepsItsLastPicture() throws {
        let before = try scene("nets").map
        func after(_ all: [Json]) throws -> [CLIPrivateNetwork] { try XCTUnwrap(scene("nets") { block in networks(&block) { $0 = all } }.map.keeping(before).network?.privateNetworks) }
        let silent: Json = ["id": "tailscale:homebrew", "kind": "tailscale", "name": "Tailscale", "state": "unread", "clients": ["homebrew"], "members": [Any](), "members_readable": false, "is_way_out": false, "read_at": "2026-12-23T09:00:00Z"]
        let kept = try after([silent])
        XCTAssertEqual(kept.map { "\($0.id) \($0.name) \($0.state) \($0.members.count) \($0.readAt)" }, ["\(family) Family unread 5 2026-12-23T07:50:00Z"])
        var told = silent
        (told["id"], told["state"], told["clients"]) = (family, "on", ["app"])
        XCTAssertEqual(try after([told, silent]).map(\.state), ["on"], "the other client told it")
        XCTAssertEqual(try after([silent.merging(["clients": ["other"]]) { $1 }]).map(\.name), ["Tailscale"], "there is no picture of it")
        let both = try scene("nets") { block in networks(&block) { ($0[0]["clients"], $0[0]["is_way_out"]) = (["homebrew", "app"], true) } }.map
        let now = try scene("nets") { block in networks(&block) { $0 = ["homebrew", "app"].map { silent.merging(["id": "tailscale:\($0)", "clients": [$0]]) { $1 } } } }.map.keeping(both).network?.privateNetworks
        XCTAssertEqual(now?.map { "\($0.name) \($0.isWayOut)" }, ["Family false"], "one row for both clients, and the way out is from now")

        let page = try page("nets-silent")
        XCTAssertEqual(part(page, ""), ["* Family | Tailscale, from 07:31", "Work | Tailscale, 3 devices"])
        XCTAssertEqual(part(page, "Family"), ["Tailscale gives no answer. This is from 07:31."])
        XCTAssertEqual(map(page).last, "Nina phone: Away, through a relay")
        XCTAssertTrue(page.layout.cables.allSatisfy(\.isPale), "nothing of it is from now")
        XCTAssertTrue(page.mapItems.filter { [.home, .away].contains($0.part) }.allSatisfy { $0.light == .off })
    }

    func testTheOnesThatAreAway() throws {
        func away(_ state: String) throws -> [HomeItem] { try page(state).mapItems.filter { $0.part == .away } }
        XCTAssertEqual(try ["nets-one", "nets", "nets-away-two", "nets-away-five"].map { try away($0).count }, [0, 1, 2, 1])
        XCTAssertEqual(try away("nets-away-two").map { "\($0.name) \($0.sign): \($0.word)" }, ["Nina phone phone: Away, through a relay", "Cabin pc any: Away, direct"], "nobody knows what the second one is")
        var its = try scene("nets-away-five")
        let tile = try XCTUnwrap(page(its).mapItems.first { $0.part == .away })
        XCTAssertEqual([tile.name, tile.word], ["5 away", "3 direct, 2 relay"])
        (its.look.showsList, its.look.only) = (true, tile.id)
        XCTAssertEqual(page(its).groups.map { "\($0.title): \($0.items.map(\.name).joined(separator: ", "))" }, ["5 away: Nina phone, Noa phone, Noa ipad, Cabin pc, Cabin camera"])
        // One at home that the map does not draw is not away, and neither is one that is off.
        let home = page(try scene("nets-away-two", members: { ($0[2]["path"], $0[2]["on_lan"], $0[3]["online"]) = ("direct", true, false) }))
        XCTAssertEqual(home.mapItems.filter { $0.part == .away }, [])
        XCTAssertEqual(part(home, "Not on the map"), ["Nina phone | Direct, 92 ms", "Cabin pc | Off"])
    }

    func testAMemberIsAMachineOnlyWhenItIsSure() throws {
        func isMerged(_ state: String = "nets-one", _ change: @escaping (inout Json) -> Void) throws -> Bool {
            page(try scene(state, members: { change(&$0[1]) })).mapItems.contains { ["machine:noas-macbook-air.local", "machine:air"].contains($0.id) && !$0.isOut }
        }
        XCTAssertTrue(try isMerged { _ in })
        XCTAssertFalse(try isMerged { $0["node"] = "noas-macbook-air-1" }, "a name that is only near")
        XCTAssertFalse(try isMerged { $0["on_lan"] = false }, "the one of the home stands here, so this is another one")
        XCTAssertFalse(try isMerged { $0["online"] = false }, "that one is off, and this one stands here")
        XCTAssertTrue(try isMerged("places-nets") { $0["on_lan"] = nil }, "the settings name it")
    }

    func testThePanelOfAMachineHasItsNetworksInEveryView() throws {
        var its = try scene("nets")
        its.look.picked = "machine:noas-macbook-air.local"
        for mode in HomeMode.allCases {
            its.look.mode = mode
            XCTAssertEqual(page(its).panel?.networks.map { "\($0.name) \($0.value)" }, ["Family Direct, 4 ms", "Work Direct, 4 ms"], mode.rawValue)
        }
        its = try scene("nets-silent")
        its.look.picked = "machine:noas-macbook-air.local"
        XCTAssertEqual(page(its).panel?.networks.first?.value, "Direct, 4 ms, at 07:31")
        let far = try page("nets-machine")
        XCTAssertEqual(far.panel?.place, HomePanel.Place(value: "Away", own: "Away", choices: ["Home", "Away"]))
        XCTAssertEqual(far.panel?.hint, "Seems to be in the same place as Build rack.")
        its.look.picked = Thing.thisMac
        XCTAssertNil(page(its).panel?.place, "this Mac is Home")
    }

    // MARK: - places

    func testTwoDevicesWithOneNameAreTwo() throws {
        func twins(_ ids: [String]) throws -> [String] {
            let box = ["node": "attic-nas", "is_this_mac": false, "online": true, "path": "relay", "last_seen": ""] as Json
            return page(try scene("nets-one", members: { $0 += ids.map { id in box.merging(["id": id]) { $1 } } })).mapItems.filter { $0.name == "Attic nas" }.map(\.id)
        }
        XCTAssertEqual(try twins(["a1", "b2"]), ["peer:attic-nas#a1@tailscale:family", "peer:attic-nas#b2@tailscale:family"], "and none of them is the one at home")
        XCTAssertEqual(try twins(["b2", "a1"]).sorted(), try twins(["a1", "b2"]), "the same at each read")
    }

    func testOnePlaceIsTheMapOfToday() throws {
        var its = try scene("nets")
        its.look = HomeLook()
        let page = page(its)
        XCTAssertEqual([page.title, "\(page.layout.blocks.count)"], ["Home", "0"])
        XCTAssertEqual(page.layout, HomeLayout(HomeItem.map(page.items)))
        its.told.placed = [nas: ""]
        XCTAssertEqual(self.page(its).layout, page.layout, "a word that says Home changes nothing")
    }

    func testTwoPlaces() throws {
        let page = try page("places-one")
        XCTAssertEqual([page.title, page.subtitle], ["All places", "2 places, 4 machines. Seen just now"])
        XCTAssertEqual(page.layout.blocks.map { "\($0.name): \($0.detail)" }, ["Home: ", "Office: Seen through Work"])
        XCTAssertEqual(map(page).last, "Print server: Up")
        let cables = Dictionary(uniqueKeysWithValues: page.layout.cables.map { ($0.to, $0.look) })
        XCTAssertEqual(cables["place:Office"], .far)
        XCTAssertNil(cables[printer], "nobody read what it hangs on")
        XCTAssertEqual(page.groups.map(\.title), ["Way out", "At home", "Office"])
        // Its network is not read any more: it stays where the person put it, and says so.
        XCTAssertEqual(map(self.page(try scene("places-one") { $0["private_networks"] = [Json]() })).last, "Print server: Not read")
    }

    func testMorePlacesThanTheMapHasRoomFor() throws {
        var its = try scene("places-five")
        let page = page(its), tile = try XCTUnwrap(page.tile)
        XCTAssertEqual(page.layout.blocks.map(\.name), ["Home", "Boat", "Cabin"])
        XCTAssertEqual([tile.name, tile.detail, page.subtitle], ["3 more places", "Office, Parents, Studio", "6 places, 12 machines. Seen just now"])
        XCTAssertFalse(page.also.contains { $0.holds.contains { tile.holds.contains($0) } }, "they are not at home")
        (its.look.showsList, its.look.only) = (true, tile.id)
        XCTAssertEqual(self.page(its).groups.map { "\($0.title) \($0.items.count)" }, ["Office 2", "Parents 2", "Studio 1"])
    }

    func testAPlaceIsOnlyAWordOfThePerson() throws {
        var its = try scene("nets-machine")
        its.look = HomeLook(picked: printer)
        func put(_ id: String, _ place: String) throws {
            let page = page(its), item = try XCTUnwrap((page.items + [page.panel?.item].compactMap { $0 }).first { $0.id == id })
            var (look, told) = (its.look, its.told)
            look.put(item, in: place, own: look.picked == id ? page.panel?.place?.own ?? "" : "Home", &told)
            (its.look, its.told) = (look, told)
        }
        let before = its.told
        try put(printer, "  Office ")
        XCTAssertEqual(its.told.placed, [printer: "Office"])
        XCTAssertEqual(page(its).foot, .bar("Print server is in Office now", .putBack))
        XCTAssertEqual(page(its).panel?.place, HomePanel.Place(value: "Office", own: "Away", choices: ["Home", "Office", "Away"]))
        var (look, told) = (its.look, its.told)
        look.putBack(&told)
        XCTAssertEqual(told, before)
        try put(nas, "office")
        XCTAssertEqual(its.told.otherPlaces, ["Office"], "one place, however it is written")
        XCTAssertEqual(page(its).order(moving: nas, by: 1), [printer, nas], "a drag stays in its place")
        try put(nas, "Home")
        XCTAssertEqual(its.told.placed, [printer: "Office"], "it says that by itself")
        let here = its.told
        try put(nas, "AWAY")
        XCTAssertEqual([its.told == here, page(its).foot == .bar("Attic NAS is away now", .putBack)], [true, false], "it is at home")
        try put(printer, " ")
        XCTAssertEqual(its.told.placed, [printer: "Office"])
        try put(printer, "Away")
        XCTAssertNil(its.told.placed, "the last machine takes its place with it")
        XCTAssertEqual(page(its).title, "Home")
    }

    /// The panel says the place that the map draws. Build and the cluster are in the settings, and no scan heard them here.
    func testThePanelAndTheMapSayTheSamePlace() throws {
        let ids = ["machine:air", nas, "machine:build", "cluster:Lab cluster", "machine:noa-osaka"]
        func places(_ onLAN: Bool?) throws -> [String] {
            var its = try scene("places-nets", members: { ($0[1]["node"], $0[1]["on_lan"]) = ("noa-build", onLAN) })
            its.told.placed = nil
            return try [work, family].flatMap { network in try ids.map { id in
                (its.look.network, its.look.picked) = (network, id)
                let page = page(its), item = try XCTUnwrap(page.mapItems.first { $0.id == id || $0.id == HomeNetworks.away && $0.holds.contains(id) }), place = page.panel?.place?.value
                XCTAssertEqual(place, item.part == .home ? "Home" : "Away", id)
                return place ?? ""
            } }
        }
        let home = ["Home", "Home", "Home", "Away", "Away"], away = ["Home", "Home", "Away", "Away", "Away"]
        XCTAssertEqual(try places(nil), home + home, "the network Work saw the cluster on another LAN")
        XCTAssertEqual(try places(false), away + away, "also in the question about a network that it is not in")
        var none = try scene("places") { $0["private_networks"] = [Json]() }
        none.told.placed = nil
        for id in ids { none.look.picked = id; XCTAssertEqual(page(none).panel?.place?.value, id == ids[4] ? "Away" : "Home", id) }
    }

    func testAnOlderAppDoesNotDropThePlaces() throws {
        let file = KeptFile<ThingsTold>.told(dir: FileManager.default.temporaryDirectory.appendingPathComponent("told-\(UUID().uuidString)").path)
        defer { try? FileManager.default.removeItem(atPath: file.dir) }
        var told = ThingsTold(hasLookedAround: true)
        XCTAssertEqual(told.form, 1)
        told.placed = [nas: "Office"]
        XCTAssertNil(file.save(told))
        XCTAssertEqual([told.form, ThingsTold.newest], [3, 3])
        XCTAssertEqual(file.load(), .content(told))
    }

    func testAClusterInAPlace() throws {
        let page = try page("places-cluster"), panel = try XCTUnwrap(page.panel)
        XCTAssertNil(page.layout.places["machine:ec:08:6b:00:00:01"], "the router of this home is not there")
        XCTAssertEqual(page.mapItems.count, 20)
        XCTAssertEqual(part(page, "Machines").prefix(3), ["node-1 | Free", "node-2 | Free", "node-3 | 1 job"])
        XCTAssertEqual(part(page, "Machines")[13], "node-14 | Asleep")
        XCTAssertEqual(panel.networks.map(\.value), ["19 of 20 up"])
        XCTAssertEqual(panel.place?.value, "Office")
        var its = try scene("places-cluster")
        its.look.picked = "machine:node-3"
        XCTAssertNil(self.page(its).panel?.place, "it stands where its cluster stands")
    }

    func testTheOtherQuestionsWorkWithPlaces() throws {
        let stops = try page("places-stops"), way = try page("places-internet"), nets = try page("places-nets")
        XCTAssertEqual(way.layout.blocks.count, 2)
        XCTAssertTrue(stops.items.filter { !$0.place.isEmpty }.allSatisfy { !$0.isOut }, "the router of Home stops nothing in the office")
        XCTAssertEqual(stops.internet.light, .off)
        XCTAssertEqual(lit(nets), ["internet", "machine:air", "machine:this", "place:Office"])
        XCTAssertTrue(map(nets).contains("Lab cluster: 19 of 20 up") && map(nets).contains("-Build: In no network"), "\(map(nets))")
        XCTAssertEqual(nets.also, [])
    }
}
