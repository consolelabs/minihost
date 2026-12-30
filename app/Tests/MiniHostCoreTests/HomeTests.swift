import Foundation
@testable import MiniHostCore
import XCTest

/// The page Home: its places, its rows and its words, on the made-up home of Noa.
final class HomeTests: UTCTestCase {
    // MARK: - places

    private func item(_ i: Int, _ sign: DeviceShape.Sign = .pc) -> HomeItem {
        var item = HomeItem(id: i == 0 ? Thing.thisMac : "m\(i)", name: "Machine \(i)", sign: i == 0 ? .mini : sign)
        item.apps = (0 ..< (i == 0 ? 9 : i % 5)).map { HomeApp("App \($0)") }
        return item
    }

    private func home(_ count: Int) -> [HomeItem] {
        let signs: [DeviceShape.Sign] = [.nas, .ai, .book, .mini, .lab, .pc]
        return [HomeItem(id: "router", name: "Router", sign: .router, part: .router), HomeItem(id: "point", name: "Upstairs", sign: .mesh, part: .point), HomeItem(id: "far", name: "Osaka box", sign: .vps, part: .server), HomeItem(id: "far2", name: "Lisbon box", sign: .vps, part: .server)]
            + (0 ..< count).map { item($0, signs[($0 + 5) % 6]) }
    }

    /// Every cable against the words, the shelves and the signs of all others.
    private func faults(_ layout: HomeLayout, _ items: [HomeItem]) -> [String] {
        var boxes = layout.places.map { (id: $0.key, what: "words", box: $0.value.words) }
        if let net = layout.internet { boxes.append(("internet", "words", net.words)) }
        boxes += layout.blocks.map { ("the block \($0.name)", "words", $0.words) } + (layout.tile.map { [("the tile", "words", $0)] } ?? [])
        for item in items {
            if let shelf = layout.shelf(item) { boxes.append((item.id, "shelf", shelf)) }
            guard let foot = layout.places[item.id]?.foot else { continue }
            let (w, h) = (item.shape.width * layout.scale, item.shape.height * layout.scale)
            boxes.append((item.id, "sign", HomeBox(x: foot.x - w / 2, y: foot.y - h, width: w, height: h)))
        }
        var out = Set<String>()
        for cable in layout.cables {
            for (a, b) in zip(cable.points, cable.points.dropFirst()) {
                let steps = Int(hypot(b.x - a.x, b.y - a.y)) + 1 // one for each point
                for step in 0 ... steps {
                    let t = Double(step) / Double(steps), p = HomeSpot(a.x + (b.x - a.x) * t, a.y + (b.y - a.y) * t)
                    // A cable goes in behind the signs at its two ends.
                    for (id, what, box) in boxes where box.has(p) && !(what == "sign" && (id == cable.to || items.contains { $0.id == id && $0.part == .router })) { out.insert("the cable of \(cable.to) crosses the \(what) of \(id)") }
                }
            }
        }
        for (i, a) in boxes.enumerated() {
            for b in boxes[..<i] where a.id != b.id && a.box.x < b.box.x + b.box.width && b.box.x < a.box.x + a.box.width && a.box.y < b.box.y + b.box.height && b.box.y < a.box.y + a.box.height {
                out.insert("the \(a.what) of \(a.id) lies on the \(b.what) of \(b.id)")
            }
        }
        return out.sorted()
    }

    func testNoCableCrossesAWordAndNothingLiesOnAnother() {
        for count in 1 ... 12 {
            for isNear in [false, true] {
                let items = home(count), layout = HomeLayout(items, isNear: isNear), wide = isNear ? HomeLayout.near : HomeLayout.width
                XCTAssertEqual(faults(layout, items), [], "\(count) machines, near \(isNear)")
                XCTAssertEqual(Set(layout.places.keys), Set(items.map(\.id)))
                let servers = items.filter { $0.part == .server }.compactMap { item in layout.places[item.id].map { min($0.words.x, $0.foot.x - item.shape.width * layout.scale / 2) } }
                XCTAssertTrue(servers.allSatisfy { $0 >= (isNear ? 20 : 0) }, "beside a panel no server stands left of the title: \(servers)")
                XCTAssertEqual(layout, HomeLayout(items, isNear: isNear), "the same things, the same places")
                XCTAssertTrue(layout.places.values.allSatisfy { $0.words.x >= 0 && $0.words.x + $0.words.width <= wide && $0.words.y + $0.words.height <= layout.height })
                XCTAssertTrue(layout.cables.allSatisfy { $0.points.allSatisfy { (0 ... wide).contains($0.x) } })
            }
        }
    }

    /// The numbers of `spots` in wide-boards, for 4, 5, 7 and 12 machines.
    func testTheRowsAreThoseOfTheBoards() {
        func rows(_ count: Int) -> [Int] {
            let layout = HomeLayout(home(count))
            return Dictionary(grouping: home(count).filter { $0.part == .home }.compactMap { layout.places[$0.id]?.foot.y }) { $0 }.sorted { $0.key < $1.key }.map(\.value.count)
        }
        XCTAssertEqual([1, 4, 5, 6, 7, 8, 9, 12].map(rows), [[1], [4], [5], [6], [4, 3], [4, 4], [6, 3], [6, 6]])
        XCTAssertEqual([HomeLayout(home(4)).scale, HomeLayout(home(5)).scale, HomeLayout(home(12)).scale], [1, 0.72, 0.72])
        // 720 is the smallest window. Under the map stand a title and three rows of 40.
        XCTAssertLessThan(HomeLayout(home(12)).height + 145, 720 - 16, "12 machines and the card need no scrolling")
        XCTAssertEqual(HomeLayout(home(4)).places[Thing.thisMac]?.foot, HomeSpot(120, 310))
        for layout in [HomeLayout(home(4)), HomeLayout(home(4), places: [("Home", "")], isNear: true)] {
            guard let net = layout.internet, let line = layout.cables.first(where: { $0.to == "internet" })?.points.first else { return XCTFail("no internet") }
            XCTAssertEqual(net.words.x + net.words.width / 2, line.x, "the word stands in the middle above its line")
            XCTAssertTrue(net.words.y + net.words.height <= line.y && layout.head < net.words.y, "and the page does not cut it off")
        }
    }

    func testALineSaysHowAMachineIsConnected() {
        var items = home(5)
        XCTAssertEqual(items.map(\.sign), [.router, .mesh, .vps, .vps, .mini, .nas, .ai, .book, .mini])
        func looks(_ items: [HomeItem]) -> [String: HomeCable.Look] { Dictionary(uniqueKeysWithValues: HomeLayout(items).cables.map { ($0.to, $0.look) }) }
        XCTAssertEqual(looks(items), ["internet": .line, "point": .air, "far": .far, "far2": .far, Thing.thisMac: .line, "m1": .line, "m2": .line, "m3": .air, "m4": .line])
        XCTAssertFalse(HomeLayout(items).cables.contains(where: \.isPale))
        (items[0].isOld, items[0].word) = (true, "No answer")
        XCTAssertEqual(HomeLayout(items).cables.filter { !$0.isPale }.map(\.to), ["internet"], "the router is silent, so what hangs on it is from before")
    }

    /// Homes that nobody thought of. The seed is fixed, so a fault comes back.
    func testRandomHomesHaveNoFault() {
        var seed: UInt64 = 7282
        func pick(_ count: Int) -> Int {
            seed = seed &* 6_364_136_223_846_793_005 &+ 1_442_695_040_888_963_407
            return Int(seed >> 33) % count
        }
        let kinds: [DeviceShape.Sign] = [.mini, .book, .pc, .ai, .nas, .lab, .vps, .board, .tv, .ups, .hub, .any]
        for number in 0 ..< 400 {
            var all = [HomeItem(id: "router", name: "Router", sign: .router, part: .router)]
            if pick(2) == 0 { all.append(HomeItem(id: "point", name: "Upstairs", sign: .mesh, part: .point)) }
            for i in 0 ..< pick(5) { all.append(HomeItem(id: "far\(i)", name: "Server \(i)", sign: .vps, part: .server)) }
            for i in 0 ..< number % 20 + 1 {
                var item = HomeItem(id: i == 0 ? Thing.thisMac : "m\(i)", name: "Machine \(i)", sign: i == 0 ? .mini : kinds[pick(kinds.count)], ask: i > 0 && pick(8) == 0 ? .mine : nil)
                item.apps = (0 ..< pick(8)).map { HomeApp("App \($0)") }
                all.append(item)
            }
            let map = HomeItem.map(all), what = all.map { "\($0.sign)\($0.apps.count)" }.joined(separator: " ")
            for isNear in [false, true] { XCTAssertEqual(faults(HomeLayout(map, isNear: isNear), map), [], "home \(number), near \(isNear): \(what)") }
        }
    }

    /// Places, and what stands beside the internet, in both questions. 12 machines need no scrolling with the title and three rows of 40 below the map.
    func testPlacesAndNetworksCrossNothingAndFit() {
        let splits = [(0, 0), (1, 0), (1, 1), (2, 1), (4, 3), (6, 0), (5, 5), (10, 1)]
        for count in [1, 2, 3, 4, 5, 6, 8, 10, 12] {
            for (a, b) in splits where a + b < count {
                for (servers, away) in [(0, 0), (1, 1), (2, 0), (2, 2)] {
                    for isNear in [false, true] {
                        for isNets in [false, true] where isNets ? isNear : a > 0 && away == 0 {
                            var items = home(count).filter { $0.part != .point && ($0.part != .server || servers == 2 || servers == 1 && $0.id == "far") }
                            for (i, at) in items.indices.filter({ items[$0].part == .home && items[$0].id != Thing.thisMac }).enumerated() where i < a + b { items[at].place = i < a ? "Office" : "Cabin" }
                            for i in items.indices where items[i].id == "m2" { items[i].name = "Noa's MacBook Air" } // two lines
                            if isNets { for i in items.indices { (items[i].word, items[i].more, items[i].short) = ("Direct, 38 ms", "Also in Work", "38 ms") } }
                            items += (0 ..< away).map { HomeItem(id: "away\($0)", name: "Phone", sign: $0 == 0 ? .phone : .book, part: .away) }
                            let names = [("Home", "")] + (a > 0 ? [("Office", "Seen through Work")] : []) + (b > 0 ? [("Cabin", "")] : [])
                            let layout = HomeLayout(items, places: names, hasTile: b > 0, isNear: isNear), wide = isNear ? HomeLayout.near : HomeLayout.width
                            let what = "\(count) machines, \(a) and \(b) elsewhere, \(servers) servers, \(away) away, near \(isNear), networks \(isNets)"
                            XCTAssertEqual(faults(layout, items), [], what)
                            XCTAssertEqual(Set(layout.places.keys), Set(items.map(\.id)), what)
                            XCTAssertTrue(layout.places.values.allSatisfy { $0.words.x >= 0 && $0.words.x + $0.words.width <= wide && $0.words.y + $0.words.height <= layout.height }, what)
                            XCTAssertTrue(layout.cables.allSatisfy { $0.points.allSatisfy { (0 ... wide).contains($0.x) } }, what)
                            XCTAssertLessThanOrEqual(layout.height + (isNets && a > 0 ? 0 : 145), 720 - 16, what)
                        }
                    }
                }
            }
        }
    }

    /// A cable that is out, and the names below a shelf, for each machine of each home.
    func testAPulledCableAndTheNamesCrossNothing() {
        for count in 1 ... 12 {
            for isNear in [false, true] {
                let items = home(count), links = HomeLinks(ThingsHome(), items, hasMap: true, now: Date())
                for item in items where !item.apps.isEmpty {
                    var layout = HomeLayout(items, isNear: isNear)
                    let marks = HomeMarks(links, .stops, picked: item.id, items, layout)
                    layout.mark(marks, items)
                    XCTAssertEqual(layout.plug != nil, layout.cables.contains { $0.to == item.id && $0.look != .far }, item.id)
                    if let plug = layout.plug, let foot = layout.places[item.id]?.foot { XCTAssertLessThan(hypot(plug.x - foot.x, plug.y - foot.y), 160, "the end stays near its sign") }
                    var all = faults(layout, items)
                    let names = marks.names.map { HomeBox(x: $0.spot.x - 39, y: $0.spot.y, width: 78, height: 15) }
                    for name in names {
                        if layout.cables.contains(where: { name.touches($0.points) }) { all.append("a cable crosses a name") }
                        for (id, place) in layout.places where place.words.x < name.x + name.width && name.x < place.words.x + place.words.width && place.words.y < name.y + name.height && name.y < place.words.y + place.words.height { all.append("a name lies on the words of \(id)") }
                    }
                    XCTAssertEqual(all, [], "\(count) machines, near \(isNear), \(item.id)")
                }
            }
        }
    }

    // MARK: - what stands on the map

    func testTheTilesOfManyMachinesLieOnNothing() {
        let map = HomeItem.map(home(20))
        XCTAssertEqual(map.filter { !$0.holds.isEmpty }.count, 6)
        for isNear in [false, true] { XCTAssertEqual(faults(HomeLayout(map, isNear: isNear), map), []) }
    }

    func testAlsoAtHome() throws {
        let (home, now) = try noa("real"), page = HomePage(home, told: asked, map: try map(now, points: true), mapTrack: nil, now: now)
        XCTAssertEqual(page.also.map { [$0.title, $0.detail, $0.word] }, [
            ["3 other devices", "garage-ups, Smart home hub, a TV", ""], ["1 device without a name", "Nobody said yet what it is", ""], ["15 virtual machines", "They run inside Studio mini", ""],
        ])
        let calm = try noa("calm")
        XCTAssertEqual(HomePage(calm.home, told: asked, map: nil, mapTrack: nil, now: calm.now).also.last?.word, "2 running, a guess")
        XCTAssertTrue(Set(page.mapItems.map(\.id)).isDisjoint(with: page.also.flatMap(\.holds)), "a thing stands in one place")
        XCTAssertNil(page.foot, "the card says it, so no line at the bottom does")
        // "Look" opens the list with only these.
        let look = HomePage(home, told: asked, map: nil, mapTrack: nil, look: page.also[1].look(.connections), now: now)
        XCTAssertTrue(look.showsList)
        XCTAssertEqual(look.groups.map(\.title), ["1 device without a name"])
        XCTAssertEqual(look.groups[0].detail, "", "the title has the count")
        XCTAssertEqual(look.groups[0].items.map(\.id), [linux])
        XCTAssertEqual(look.panel?.item.ask, .kind)
        // After the last one has its name nothing is left to show, so all are back.
        XCTAssertGreaterThan(HomePage(home, told: told(linux, .pc), map: nil, mapTrack: nil, look: page.also[1].look(.connections), now: now).groups.flatMap(\.items).count, 3)
        XCTAssertEqual(HomePage(home, told: asked, map: nil, mapTrack: nil, now: now + 3 * 3600).also.map(\.word), ["", "", ""], "an old page says no state")
    }

    func testATileOpensTheListOfItsKind() throws {
        let boxes = (0 ..< 13).map { Thing(id: "machine:nas\($0)", kind: "nas", name: "Box \($0)", on: nil, needs: nil, facts: nil) }
        let (home, now) = try with(boxes), page = HomePage(home, told: asked, map: nil, mapTrack: nil, now: now)
        let tile = try XCTUnwrap(page.mapItems.first { !$0.holds.isEmpty })
        XCTAssertEqual(tile.name, "14 storage boxes")
        let list = HomePage(home, told: asked, map: nil, mapTrack: nil, look: HomeLook(showsList: true, only: tile.id), now: now)
        XCTAssertEqual(list.groups.map { "\($0.title): \($0.items.count)" }, ["14 storage boxes: 14"])
        let way = HomePage(home, told: asked, map: nil, mapTrack: nil, look: HomeLook(picked: boxes[0].id), now: now)
        XCTAssertEqual(way.panel?.item.name, "Box 0", "its panel opens from the list")
    }

    func testANewThingStandsInTheCardAndNotOnTheMap() throws {
        let (home, now) = try noa("new"), page = HomePage(home, told: asked, map: try map(now, points: true), mapTrack: nil, now: now)
        XCTAssertFalse(page.mapItems.contains { $0.id == new })
        let row = try XCTUnwrap(page.also.first { $0.holds.contains(new) })
        XCTAssertEqual([row.word, row.light.rawValue], ["1 is new", "busy"])
        XCTAssertEqual(row.look(.connections).picked, new, "the new one is asked first")
        // Two new things: both are counted and both are in the list.
        let (two, _) = try noa("new") { part, text in
            guard part == .found, var all = try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any], var things = all["things"] as? [[String: Any]], var copy = things.first(where: { $0["id"] as? String == self.new }) else { return text }
            copy["id"] = "machine:02:00:00:00:00:77"
            things.append(copy)
            all["things"] = things
            return String(decoding: try JSONSerialization.data(withJSONObject: all), as: UTF8.self)
        }
        let both = HomePage(two, told: asked, map: nil, mapTrack: nil, now: now)
        XCTAssertEqual(both.items.filter { $0.ask == .mine }.count, 2)
        XCTAssertTrue(both.subtitle.hasPrefix("2 new things. "), both.subtitle)
    }

    // MARK: - the home of Noa

    private struct Scene: Decodable { let now: String; let answers: [String: String] }

    private func noa(_ scene: String, change: (HomePart, String) throws -> String? = { $1 }) throws -> (home: ThingsHome, now: Date) {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa")
        let its = try XCTUnwrap(JSONDecoder().decode([String: Scene].self, from: Data(contentsOf: folder.appendingPathComponent("scenes.json")))[scene]), now = try XCTUnwrap(JobRunFormatting.parseDate(its.now))
        var home = ThingsHome()
        for (name, file) in its.answers {
            guard let text = try change(HomePart(rawValue: name), String(contentsOf: folder.appendingPathComponent(file), encoding: .utf8)) else { continue }
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: HomePart(rawValue: name), now: now)
        }
        return (home, now)
    }

    /// The answer of the map with the internet up and four apps. `points`: the router is connected.
    private func map(_ now: Date, points: Bool = false, wan: String = "up", reason: String? = nil) throws -> CLITopologyReport {
        let states = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
        var base = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: states.appendingPathComponent("topology.json"))) as? [String: Any])
        let state = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: states.appendingPathComponent("states/\(points ? "home-list" : "home-seen").json"))) as? [String: Any])
        base.merge(try XCTUnwrap(state["topology"] as? [String: Any])) { $1 }
        var network = try XCTUnwrap(base["network"] as? [String: Any]), way = try XCTUnwrap(network["wan"] as? [String: Any]), mesh = try XCTUnwrap(network["mesh"] as? [String: Any])
        (way["state"], mesh["reason"]) = (wan, reason)
        (network["wan"], network["mesh"]) = (way, mesh)
        if wan == "down" { network["latency"] = ["source": "ping", "mode": "live"] } // a delay would be an answer
        base["network"] = network
        base["generated_at"] = ISO8601DateFormatter().string(from: now)
        return try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: base))
    }

    private let asked = ThingsTold(hasLookedAround: true)
    private let nas = "machine:90:09:d0:00:00:12", linux = "machine:a0:e7:0b:00:00:21", new = "machine:4c:5f:70:00:00:40", routerID = "machine:ec:08:6b:00:00:01"
    private func told(_ id: String, _ act: HomeAct) -> ThingsTold { var out = asked; _ = act.tell(id, &out); return out }

    func testWideSeen() throws {
        let (home, now) = try noa("seen"), page = HomePage(home, told: asked, map: try map(now), mapTrack: nil, now: now)
        XCTAssertEqual(page.state, .fresh(at: now))
        XCTAssertEqual(page.subtitle, "3 machines, 1 not known. Seen just now")
        XCTAssertEqual(page.items.map { "\($0.name): \($0.word)" }.sorted(), ["A Linux computer: Which one is it?", "Attic NAS: Up", "Noa's MacBook Air: Up", "Router: Not connected", "Studio mini: Up"])
        XCTAssertNil(page.foot)
        XCTAssertEqual(page.internet.word, "Up")
        XCTAssertTrue(page.hasList, "also without a router")
        XCTAssertEqual(page.mapItems.map(\.name).sorted(), ["Attic NAS", "Noa's MacBook Air", "Router", "Studio mini"])
        XCTAssertEqual(page.layout.cables.filter { $0.look == .air }.map(\.to), ["machine:noas-macbook-air.local"])
        XCTAssertEqual(page.items.first { $0.id == Thing.thisMac }?.apps.map(\.name), ["Caddy", "Photos", "Database", "Home assistant"])
    }

    func testTheListSaysAGuessOnce() throws {
        let (home, now) = try noa("seen"), net = try map(now, points: true), list = HomePage(home, told: asked, map: net, mapTrack: nil, now: now).groups
        let mine = try XCTUnwrap(list.first { $0.title == "At home" }), out = try XCTUnwrap(list.first { $0.title == "Way out" })
        XCTAssertEqual(mine.detail, "4. Router links are a guess, except Studio mini")
        XCTAssertEqual(mine.items.map(mine.link), ["Router", "Router", "Router", "Router"])
        XCTAssertEqual(mine.items.filter { $0.hangsOn == HomeItem.guess }.count, 3, "VoiceOver still hears it at each row")
        XCTAssertEqual([out.detail, out.items[0].word, out.link(out.items[0]), out.link(out.items[1])], ["2", "Up", "Internet", "Router, a guess"], "one guess stays at its row")
        let old = HomePage(home, told: asked, map: net, mapTrack: nil, now: now + 3 * 3600)
        XCTAssertTrue(old.groups.flatMap(\.items).allSatisfy(\.word.isEmpty), "an old router is not up")
        let lost = HomePage.Group(title: "Way out", items: [HomeItem(id: "router", name: "Router", sign: .router, part: .router, light: .off, word: "", hangsOn: "Internet")])
        XCTAssertEqual(lost.items[0].word, "Not read")
        let guesses = HomePage.Group(title: "At home", items: ["a", "b"].map { HomeItem(id: $0, name: $0, sign: .pc) })
        XCTAssertEqual(guesses.detail, "2. Router links are a guess")
        let mixed = HomePage.Group(title: "Not yours", items: guesses.items + [HomeItem(id: "c", name: "vps1", sign: .vps, hangsOn: "Internet")])
        XCTAssertEqual(mixed.detail, "3. Router links are a guess", "a server on the internet has no link to the router")
        let mac = HomeRows(ThingsHome(), told: asked, map: net, now: now).items.first { $0.id == Thing.thisMac }
        XCTAssertEqual(mac?.hangsOn, HomeItem.guess, "no reader told a router, so its link is a guess too")
    }

    func testARawNameHasItsKind() throws {
        let (home, now) = try noa("trouble"), page = HomePage(home, told: asked, map: nil, mapTrack: nil, now: now)
        let ups = try XCTUnwrap(page.groups.flatMap(\.items).first { $0.sign == .ups })
        XCTAssertEqual([ups.name, ups.detail], ["garage-ups", "Power supply with a battery"])
        XCTAssertEqual(HomeItem(id: "a", name: "box-7", sign: .any).listed.detail, "", "nobody knows its kind")
        XCTAssertEqual([HomeItem(id: "a", name: "Attic", sign: .nas).listed.detail, HomeItem(id: "a", name: "box", sign: .nas, word: "Storage box").listed.detail], ["", ""], "a name of words, and a kind that stands in the row")
    }

    func testTheSideSaysTheNameOfThePages() throws {
        let (home, _) = try noa("seen")
        XCTAssertEqual([home.macName, ThingsHome().macName], ["Studio mini", nil])
        func head(_ told: String?, _ model: String = "Mac mini") -> [String] { let head = ThisMac.head("Mac mini", "M4 Pro, 14 cores", told: told, model: model); return [head.name, head.text] }
        XCTAssertEqual(head(home.macName), ["Studio mini", "Mac mini, M4 Pro, 14 cores"])
        XCTAssertEqual(head(nil), ["Mac mini", "M4 Pro, 14 cores"], "as today until a reader told it")
        XCTAssertEqual([head("Mac mini"), head("Studio mini", "This Mac")], [["Mac mini", "M4 Pro, 14 cores"], ["Studio mini", "M4 Pro, 14 cores"]])
    }

    func testWidePaleAndWhatThePersonSays() throws {
        let (home, now) = try noa("seen"), look = HomeLook(picked: linux)
        let panel = try XCTUnwrap(HomePage(home, told: asked, map: try map(now), mapTrack: nil, look: look, now: now).panel)
        XCTAssertEqual(panel.acts.map(\.title), ["AI Computer", "Small PC", "Server", "Something Else", "Not Mine, Hide It"])
        let ai = HomePage(home, told: told(linux, .ai), map: try map(now), mapTrack: nil, look: look, now: now)
        XCTAssertEqual(ai.panel?.item.sign, .ai)
        XCTAssertEqual(ai.panel?.acts.first, .ai, "a wrong answer can be changed")
        XCTAssertEqual(ai.subtitle, "4 machines, all fine. Seen just now", "that the router is not connected says nothing of a machine")
        let hidden = HomePage(home, told: told(linux, .notMine), map: try map(now, points: true), mapTrack: nil, look: look, now: now)
        XCTAssertFalse(hidden.items.contains { $0.id == linux })
        XCTAssertFalse(hidden.also.contains { $0.id == HomeAlso.nameless }, "a hidden thing is counted nowhere")
        XCTAssertEqual(hidden.panel?.acts, [.putBack])
    }

    func testWideNewThing() throws {
        let (home, now) = try noa("new"), page = HomePage(home, told: asked, map: try map(now, points: true), mapTrack: nil, look: HomeLook(picked: new), now: now)
        XCTAssertEqual(page.subtitle, "One new thing. Seen just now")
        XCTAssertEqual(page.panel?.item.word, "Is it yours?")
        XCTAssertEqual(page.panel?.acts, [.mine, .notMine])
        XCTAssertEqual(page.panel?.text, "It came at \(HumanNaming.dayOrTime("2026-12-23T18:20:07Z", now: now)). A guess: a Linux computer from Intel.")
        let mine = HomePage(home, told: told(new, .mine), map: try map(now), mapTrack: nil, now: now)
        XCTAssertEqual(mine.items.first { $0.id == new }?.ask, .kind, "after Yes it is asked what it is")
    }

    func testWideBroken() throws {
        let (home, now) = try noa("trouble"), page = HomePage(home, told: asked, map: try map(now, points: true), mapTrack: nil, look: HomeLook(picked: Thing.thisMac), now: now)
        XCTAssertEqual(page.panel?.item.light, .warn)
        XCTAssertEqual(page.subtitle, "1 machine needs a look. Seen just now")
        XCTAssertTrue(page.panel?.text.hasPrefix("Only about 0.0 GB of memory is free") == true)
        let ups = try XCTUnwrap(page.items.first { $0.sign == .ups })
        XCTAssertEqual(ups.word, "On mains power")
        XCTAssertFalse(page.layout.cables.contains { $0.to == ups.id }, "nobody knows what hangs on it")
        // A minute later its numbers are too old, so no word says that it is fine.
        let later = HomeRows(home, told: asked, map: nil, now: now + 90)
        XCTAssertEqual(later.items.first { $0.sign == .ups }?.word, "Not read")
    }

    // MARK: - the eight states

    func testTheStatesOfThePage() throws {
        let (home, now) = try noa("seen"), net = try map(now)
        let invite = HomePage(ThingsHome(), told: ThingsTold(), map: net, mapTrack: nil, now: now)
        XCTAssertEqual(invite.state, .invite, "the map alone is no look around")
        XCTAssertTrue(invite.isOne)
        XCTAssertEqual(invite.subtitle, "This Mac and its 4 apps. Seen just now")
        XCTAssertEqual(HomePage(ThingsHome(), told: ThingsTold(), map: nil, mapTrack: nil, now: now).subtitle, "This Mac. Seen just now", "no number of apps before they are read")

        var scan = try noa("scan").home
        scan.want([.found])
        let first = HomePage(scan, told: asked, map: net, mapTrack: nil, now: now)
        XCTAssertEqual(first.state, .firstScan(waiting: [.found]))
        XCTAssertEqual(first.foot, .looking(0.75))
        XCTAssertEqual(first.items.map(\.sign).sorted { $0.rawValue < $1.rawValue }, [.mini, .router])

        let later = now + 3 * 3600
        let old = HomePage(home, told: asked, map: net, mapTrack: nil, now: later)
        XCTAssertEqual(old.state, .old(at: now, isReading: false))
        XCTAssertEqual(old.subtitle, "All of this is from \(HumanNaming.dayOrTime("2026-12-23T07:50:00Z", now: later)), 3 hours old")
        XCTAssertTrue(old.items.allSatisfy { $0.isOld && $0.word.isEmpty })
        XCTAssertEqual(old.foot, .bar("", .lookAgain))
        var again = home
        again.want([.found])
        XCTAssertEqual(HomePage(again, told: asked, map: net, mapTrack: nil, now: later).foot, .bar("It looks again now", .stop))

        var broke = home
        broke.take(.failure(CLIError("no")), of: .found, now: now)
        let partial = HomePage(broke, told: asked, map: net, mapTrack: nil, now: now)
        XCTAssertEqual(partial.items.filter(\.isOld).count, 4, "all but this Mac")
        XCTAssertEqual(partial.foot, .bar("Mini Host could not read the home network. The last answer is from \(HumanNaming.dayOrTime("2026-12-23T07:50:00Z", now: now))", .tryAgain))

        var never = ThingsHome()
        for part in HomePart.readers { never.take(.failure(CLIError("no")), of: part, now: now) }
        XCTAssertEqual(HomePage(never, told: asked, map: nil, mapTrack: nil, now: now).subtitle, "The last read stopped early.")
        let missing = CLIError("no", exitCode: 127, kind: .missing)
        never.take(.failure(missing), of: .found, now: now)
        XCTAssertEqual(HomePage(never, told: asked, map: nil, mapTrack: nil, now: now).state, .noHelper)
        XCTAssertEqual(HomePage(ThingsHome(), told: asked, map: nil, mapTrack: nil, now: now).internet.word, "Not known", "nobody read it")
    }

    func testTheRouterGivesNoAnswer() throws {
        var (home, now) = try noa("seen")
        now += 60
        let text = try JSONEncoder().encode(XCTUnwrap(home.answers[.found]))
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: text) as? [String: Any])
        all["things"] = try XCTUnwrap(all["things"] as? [[String: Any]]).filter { $0["kind"] as? String != "router" }
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: all)), exitCode: 0)), of: .found, now: now)
        let page = HomePage(home, told: asked, map: try map(now), mapTrack: nil, now: now), time = HumanNaming.dayOrTime("2026-12-23T07:50:00Z", now: now)
        XCTAssertEqual(page.subtitle, "The router gives no answer since \(time)")
        XCTAssertEqual(page.foot, .bar("The machines still answer. What hangs on what is from \(time)", .tryAgain))
        XCTAssertEqual(page.internet.word, "Not known")
        XCTAssertEqual(page.layout.cables.filter { !$0.isPale }.map(\.to), ["internet"], "what hangs on what is from before")
        let gone = HomePage(home, told: asked, map: nil, mapTrack: nil, now: now + 15 * 86400)
        XCTAssertFalse(gone.items.contains { $0.part == .router })
        XCTAssertEqual(gone.rows.gone.map(\.word), ["Gone since 23 Dec"])
    }

    func testAMachineOfTheSettingsAndTheOneOnTheNetworkAreOne() {
        func thing(_ id: String, _ name: String, _ key: String, _ value: String) -> Thing {
            Thing(id: id, kind: "machine", name: name, on: nil, needs: nil, facts: [ThingFact(value: .text(value), sure: "said", maxAge: 0, look: nil, name: key, source: "", at: "", unit: nil)])
        }
        let laptop = thing("machine:laptop", "Laptop", "tailscale_name", "Noas-Air"), seen = thing("machine:aa", "x", "host_name", "noas-air.local")
        XCTAssertEqual(HomeRows.linked([laptop, seen]).things.map(\.id), ["machine:laptop"])
        XCTAssertEqual(HomeRows.linked([laptop, seen, thing("machine:bb", "y", "host_name", "noas-air.lan")]).things.count, 3, "a name that two have links nothing")
    }

    // MARK: - what nobody read

    private func fact(_ name: String, _ value: JSONValue) -> ThingFact { ThingFact(value: value, sure: "read", maxAge: 0, look: nil, name: name, source: "", at: "2026-12-23T07:50:00Z", unit: nil) }

    /// The home of Noa with things that another reader found.
    private func with(_ things: [Thing], scene: String = "seen") throws -> (home: ThingsHome, now: Date) {
        var (home, now) = try noa(scene)
        home.readers.append(HomePart(rawValue: "machines"))
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(XCTUnwrap(home.answers[.found]))) as? [String: Any])
        all["things"] = try JSONSerialization.jsonObject(with: JSONEncoder().encode(things))
        all["readers"] = [["reader": "machines", "ok": true]]
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: all)), exitCode: 0)), of: HomePart(rawValue: "machines"), now: now)
        return (home, now)
    }

    func testAMachineThatNobodyReadIsNotUp() throws {
        let laptop = Thing(id: "machine:work", kind: "machine", name: "Work laptop", on: nil, needs: nil, facts: nil), far = Thing(id: "machine:osaka", kind: "machine", name: "Osaka box", on: nil, needs: nil, facts: nil)
        let (home, now) = try with([laptop, far]), net = try map(now, points: true)
        for told in [asked, told("machine:osaka", .server)] {
            let page = HomePage(home, told: told, map: net, mapTrack: nil, look: HomeLook(picked: "machine:osaka"), now: now)
            for id in ["machine:work", "machine:osaka"] {
                let item = try XCTUnwrap(page.items.first { $0.id == id })
                XCTAssertEqual([item.word, item.light.rawValue], ["Not read", "off"], id)
            }
            XCTAssertEqual(page.panel?.text, "", "nobody knows that it answers")
            XCTAssertEqual(page.panel?.acts.first, .ai, "the person can say what it is")
        }
        // The state that another reader read counts, and the network does not make a second sign of it.
        let known = Thing(id: "machine:air", kind: "machine", name: "Laptop", on: nil, needs: nil, facts: [fact("tailscale_name", .text("noas-macbook-air"))])
        let near = try with([known])
        XCTAssertEqual(HomeRows(near.home, told: asked, map: net, now: near.now).items.filter { $0.sign == .book }.map { "\($0.id) \($0.word)" }, ["machine:air Up"], "the scan heard it")
    }

    func testAllFineNeedsEverythingRead() throws {
        var item = HomeItem(id: "a", name: "a", sign: .pc)
        item.apps = [HomeApp("Photos", isSick: true)]
        XCTAssertTrue(item.spoken.contains("Photos, which needs a look"))
        // With an answer for the one unknown, the calm home is fine. A lab that nobody read takes that back.
        let net = try map(noa("calm").now, points: true), lab = Thing(id: "machine:lab", kind: "machine", name: "Lab", on: nil, needs: nil, facts: [fact("state", .text("unread"))])
        let (calm, now) = try noa("calm")
        XCTAssertTrue(HomePage(calm, told: told(linux, .pc), map: net, mapTrack: nil, now: now).subtitle.contains("all fine"))
        XCTAssertFalse(HomePage(calm, told: told(linux, .pc), map: try map(now, points: true, wan: "down"), mapTrack: nil, now: now).subtitle.contains("all fine"), "without the internet")
        let more = try with([lab], scene: "calm")
        XCTAssertFalse(HomePage(more.home, told: told(linux, .pc), map: net, mapTrack: nil, now: now).subtitle.contains("all fine"))
    }

    func testAnOldDownIsNotSaid() throws {
        let alive = ThingFact(value: .bool(false), sure: "said", maxAge: 60e9, look: "Osaka is down", name: "alive", source: "", at: "2026-12-20T07:50:00Z", unit: nil)
        let (home, now) = try with([Thing(id: "machine:osaka", kind: "machine", name: "Osaka", on: nil, needs: nil, facts: [alive])])
        let page = HomePage(home, told: asked, map: nil, mapTrack: nil, look: HomeLook(picked: "machine:osaka"), now: now)
        XCTAssertEqual([page.panel?.item.word, page.panel?.text], ["Not read", ""])
    }

    /// The word beside the dot is a state, so the kind stands in the list and in the panel.
    func testTheKindIsNotAState() throws {
        let alive = ThingFact(value: .bool(true), sure: "said", maxAge: 60e9, look: nil, name: "alive", source: "", at: ISO8601DateFormatter().string(from: try noa("seen").now), unit: nil)
        let (home, now) = try with([Thing(id: "machine:osaka", kind: "machine", name: "Osaka", on: nil, needs: nil, facts: [alive])])
        for (id, kind) in [(nas, "Storage box"), ("machine:osaka", "Rented server")] {
            let page = HomePage(home, told: asked, map: nil, mapTrack: nil, look: HomeLook(picked: id), now: now)
            XCTAssertEqual([page.panel?.item.word, page.panel?.lines.first.map { "\($0.name): \($0.value)" }, page.panel?.item.listed.detail.components(separatedBy: ", ").first], ["Up", "Kind: \(kind)", kind])
            XCTAssertEqual([page.panel?.item.spoken.contains(", \(kind), Up"), page.panel?.item.listed.spoken.contains(kind)], [true, false], "VoiceOver says it once, in the list with the second line")
        }
    }

    func testARouterWithoutTheMapIsNotRead() throws {
        let (home, now) = try noa("seen"), page = HomePage(home, told: asked, map: nil, mapTrack: ReadTrack(hasValue: false, error: CLIError("no")), now: now)
        XCTAssertEqual(page.items.first { $0.part == .router }?.word, "Not read")
        XCTAssertTrue(page.hasList)
        for (reason, word) in [("<urlopen error timed out>", "Not read"), ("signal: killed", "Not read"), ("cannot reach http://192.0.2.1 (<urlopen error [Errno 65] No route to host>)", "Not read"), ("asus_mesh returned empty or invalid JSON", "Not read"), ("asus_mesh returned no nodes", "Not read"), ("asus-mesh: login rejected (wrong creds, or 3-strike lockout, wait ~1 min).", "Not read"), ("Expecting value: line 1 column 1 (char 0)", "Not read"), ("asus-mesh: could not read op://example/Router/username: ", "Not connected"), ("not set up on this host", "Not set up")] {
            XCTAssertEqual(HomePage(home, told: asked, map: try map(now, reason: reason), mapTrack: nil, now: now).items.first { $0.part == .router }?.word, word, reason)
            let foot = HomePage(home, told: asked, map: try map(now, reason: reason), mapTrack: nil, look: HomeLook(mode: .internet), now: now).foot
            XCTAssertEqual(foot, .more("The router \(word == "Not read" ? "was not read, so nobody knows" : "is \(word.lowercased()), so nobody asked it for") its ways in."), reason)
        }
    }

    func testAHiddenThingAlwaysHasItsWayBack() throws {
        let (home, now) = try noa("seen")
        for (what, home, map) in [("with a router", home, try map(now, points: true)), ("without", home, try map(now)), ("no map", home, nil), ("after a new start, no scan sees it", ThingsHome(), nil)] {
            let page = HomePage(home, told: told(linux, .notMine), map: map, mapTrack: nil, look: HomeLook(picked: linux, showsList: true), now: now)
            XCTAssertTrue(page.showsList, what)
            XCTAssertEqual(page.groups.last?.items.map(\.id), [linux], what)
            XCTAssertEqual(page.panel?.acts, [.putBack], what)
        }
        XCTAssertFalse(HomePage(ThingsHome(), told: asked, map: nil, mapTrack: nil, look: HomeLook(showsList: true), now: now).showsList, "only this Mac has no list")
    }

    func testANewThingComesAfterTheMachinesOfTheSettings() throws {
        func lab(_ id: String) -> Thing { Thing(id: "machine:\(id)", kind: "machine", name: id, on: nil, needs: nil, facts: [fact("state", .text("up"))]) }
        let fresh = Thing(id: "machine:02:00:00:00:00:77", kind: "computer", name: "x", on: nil, needs: nil, facts: [fact("first_seen", .text("2026-12-23T07:49:00Z"))])
        let (before, now) = try with([lab("lab"), lab("work")]), (after, _) = try with([lab("lab"), lab("work"), fresh])
        let a = HomeRows(before, told: asked, map: nil, now: now).items.filter { $0.part == .home }.map(\.id), b = HomeRows(after, told: asked, map: nil, now: now).items.filter { $0.part == .home }.map(\.id)
        XCTAssertEqual(b, a + [fresh.id])
    }

    func testWordsOfOtherDevicesAreClean() throws {
        let bad = Thing(id: "machine:02:00:00:00:00:78", kind: "machine", name: "Lab\u{202E}\u{7}\nbox \u{200F}" + String(repeating: "x", count: 500), on: nil, needs: nil, facts: [fact("model", .text("M\u{1B}[31m1\u{2066}"))])
        let (home, now) = try with([bad]), page = HomePage(home, told: asked, map: nil, mapTrack: nil, look: HomeLook(picked: bad.id), now: now)
        let item = try XCTUnwrap(page.panel?.item)
        XCTAssertEqual(item.name, "Lab box " + String(repeating: "x", count: 52) + "...")
        XCTAssertEqual(page.panel?.lines.map(\.value), ["M [31m1"])
        XCTAssertEqual("Kho ảnh & phim 日本".shown(), "Kho ảnh & phim 日本")
        XCTAssertEqual("\u{200B}".shown(), "")
        XCTAssertEqual("👩‍💻 می‌خواهم".shown(), "👩‍💻 می‌خواهم")
        XCTAssertLessThan(("a" + String(repeating: "\u{301}", count: 5000)).shown().unicodeScalars.count, 500)
    }

    func testTheMapFitsASmallWindow() {
        XCTAssertEqual(HomeLayout.fit(839, hasPanel: false), 1)
        XCTAssertEqual(HomeLayout.fit(839, hasPanel: true), 1)
        XCTAssertEqual(HomeLayout.width * HomeLayout.fit(699, hasPanel: false), 699, accuracy: 0.01)
        XCTAssertLessThanOrEqual(HomeLayout.near * HomeLayout.fit(699, hasPanel: true), 699 - 308 + 0.01)
    }

    func testTheCountOfTheRest() {
        XCTAssertEqual(HomeWords.kinds(["tv", "tv", "printer", "machine"]), "a printer, 2 TVs and more")
        XCTAssertEqual(HomeWords.kinds(["machine"]), "")
    }

    // MARK: - a cluster

    private let lab = "cluster:Lab cluster"
    private func cluster(_ picked: String?, _ scene: String = "cluster", told: ThingsTold? = nil, change: (String) -> String = { $0 }) throws -> HomePage {
        let (home, now) = try noa(scene) { $0.rawValue == "machines" ? change($1) : $1 }
        return HomePage(home, told: told ?? asked, map: try map(now, points: true), mapTrack: nil, look: HomeLook(picked: picked), now: now)
    }

    func testAClusterIsOneSignOnTheMap() throws {
        let page = try cluster(nil), sign = try XCTUnwrap(page.mapItems.first { $0.id == lab })
        XCTAssertEqual([sign.name, sign.word, sign.light.rawValue, sign.sign.rawValue], ["Lab cluster", "1 of 20 is away", "warn", "lab"])
        XCTAssertEqual([sign.holds.count, sign.isTile ? 1 : 0], [20, 0])
        XCTAssertFalse(page.mapItems.contains { $0.name.hasPrefix("node-") }, "they stand in the cluster")
        XCTAssertFalse("\(page.also)".contains("node-"), "and not below the map")
        XCTAssertEqual(page.items.first { $0.name == "node-3" }?.hangsOn, "Lab cluster", "the list has each of them")
        XCTAssertNil(page.near)
        XCTAssertEqual(page.subtitle, "1 thing needs a look. Seen just now")
        XCTAssertEqual(try cluster(nil) { $0.replacingOccurrences(of: #""value":"away""#, with: #""value":"up""#) }.mapItems.first { $0.id == lab }.map { "\($0.word) \($0.light)" }, "20 of 20 up up")
        XCTAssertEqual(try cluster(nil) { $0.replacingOccurrences(of: #"\{"name":"state","value":"(up|away)","#, with: #"{"name":"x","value":"","#, options: .regularExpression) }.mapItems.first { $0.id == lab }.map { "\($0.word) \($0.light)" }, "Not read off", "nobody read it: not up and not away")
    }

    func testAClusterFromNear() throws {
        for picked in [lab, "machine:node-14"] {
            let page = try cluster(picked), nodes = page.mapItems.filter { $0.part == .home }
            XCTAssertEqual(page.near, lab)
            XCTAssertEqual(page.subtitle, "Lab cluster, near. Seen just now")
            XCTAssertEqual(nodes.map(\.name), (1 ... 20).map { "node-\($0)" }, "9 comes before 10")
            XCTAssertEqual(nodes.filter(\.isAway).map(\.near), ["node-14, away"])
            XCTAssertEqual(faults(page.layout, page.mapItems), [])
            XCTAssertEqual(page.layout.places[nodes[0].id]?.foot, HomeSpot(56, 266))
            XCTAssertEqual(page.layout.places[nodes[19].id]?.foot, HomeSpot(440, 584))
            XCTAssertEqual(page.layout.scale, 0.85)
            XCTAssertTrue(page.layout.cables.allSatisfy { $0.points.allSatisfy { (0 ... HomeLayout.near).contains($0.x) } }, "not below the panel")
            XCTAssertNil(page.layout.internet)
            XCTAssertEqual(page.also, [])
        }
        XCTAssertEqual(try cluster("machine:node-14").panel?.item.name, "node-14")
        XCTAssertNil(try cluster("machine:air").near)
    }

    func testThePanelOfACluster() throws {
        let panel = try XCTUnwrap(cluster(lab).panel)
        XCTAssertEqual(panel.text, "It still works. It needs 11 to agree, so 8 more may go.")
        XCTAssertEqual(panel.lines.map { "\($0.name) \($0.value)" }, ["Up 19", "Busy now 3"])
        XCTAssertEqual(panel.parts.map { "\($0.title): \($0.words)" }, ["Machines: ", "On the whole map: It is one sign: three machines and the number 20."])
        XCTAssertEqual([panel.button?.title, panel.button?.pick], ["Look at node-14", "machine:node-14"])
        func text(_ agree: String) throws -> String? { try cluster(lab) { $0.replacingOccurrences(of: #"{"name":"agree","value":11,"#, with: #"{"name":"\#(agree.isEmpty ? "x" : "agree")","value":\#(agree.isEmpty ? "11" : agree),"#) }.panel?.text }
        XCTAssertEqual(try text("19"), "It still works. It needs 19 to agree, so no more may go.")
        XCTAssertEqual(try text("20"), "It needs 20 to agree, and only 19 are up.")
        XCTAssertEqual(try text(""), "", "nobody said how many have to agree")
        let quiet = try XCTUnwrap(cluster(lab) { $0.replacingOccurrences(of: #""name":"running_jobs""#, with: #""name":"x""#) }.panel)
        XCTAssertEqual(quiet.lines.map(\.name), ["Up"], "nobody read it, so there is no 0")
    }

    // MARK: - a machine that the person moved

    func testAMachineIsMoved() throws {
        let (home, now) = try noa("calm"), net = try map(now, points: true)
        func page(_ told: ThingsTold, _ look: HomeLook = HomeLook()) -> HomePage { HomePage(home, told: told, map: net, mapTrack: nil, look: look, now: now) }
        func names(_ page: HomePage) -> [String] { page.mapItems.filter { $0.part == .home }.map(\.name) }
        let before = page(asked), row = before.mapItems.filter { $0.part == .home }, last = try XCTUnwrap(before.layout.places[row[row.count - 1].id]?.foot)
        XCTAssertGreaterThan(row.count, 2)
        XCTAssertNil(try before.order(moving: row[0].id, to: XCTUnwrap(before.layout.places[row[0].id]?.foot)), "it was put down where it stood")
        let order = try XCTUnwrap(before.order(moving: row[0].id, to: HomeSpot(last.x + 30, last.y - 20)))
        XCTAssertEqual(order, row.dropFirst().map(\.id) + [row[0].id])

        var told = asked, look = HomeLook()
        look.move(row[0].name, to: order, &told)
        let after = page(told, look)
        XCTAssertEqual(names(after), row.dropFirst().map(\.name) + [row[0].name])
        XCTAssertEqual(after.foot, .bar("\(row[0].name) stays here now", .putBack))
        XCTAssertEqual(after.items, before.items, "the list and the machines are the same")
        XCTAssertEqual(try JSONDecoder().decode(ThingsTold.self, from: JSONEncoder().encode(told)), told, "it is there after a restart")
        var other = look
        other.picked = row[1].id
        XCTAssertNil(page(told, other).foot, "until the next press")

        look.putBack(&told)
        XCTAssertEqual([told == asked, look == HomeLook()], [true, true])
        XCTAssertEqual(names(page(told, look)), row.map(\.name))
    }

    func testAPlaceIsKeptForAMachineThatIsNotThere() {
        XCTAssertEqual(ThingsTold.places(["c", "a"], in: ["a", "gone", "c"]), ["c", "gone", "a"])
        XCTAssertEqual(ThingsTold.places(["b", "a"], in: nil), ["b", "a"])
        let items = ["a", "b", "new"].map { HomeItem(id: $0, name: $0, sign: .mini) }
        XCTAssertEqual(HomeItem.map(items, order: ["b", "gone", "a"]).map(\.id), ["b", "a", "new"], "a new one goes to the end")
    }
}
