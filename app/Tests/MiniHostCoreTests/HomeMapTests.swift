@testable import MiniHostCore
import XCTest

/// What stands on the map of Home, and what is one tile there.
final class HomeMapTests: XCTestCase {
    func testOnlyComputersAndServersAreOnTheMap() {
        let signs: [DeviceShape.Sign] = [.mini, .book, .pc, .ai, .nas, .lab, .vps, .ups, .hub, .any]
        XCTAssertEqual(HomeItem.map(signs.map { HomeItem(id: $0.rawValue, name: "x", sign: $0) }).map(\.sign), [.mini, .book, .pc, .ai, .nas, .lab, .vps])
        XCTAssertEqual(HomeItem.map([HomeItem(id: "new", name: "New machine", sign: .pc, ask: .mine)]), [], "not before the person said that it is theirs")
        XCTAssertEqual(HomeItem.map([HomeItem(id: "r1", name: "a", sign: .router, part: .router), HomeItem(id: "r2", name: "b", sign: .router, part: .router)]).map(\.id), ["r1"])
    }

    func testMoreThanTwelveMachinesAreOneTileForEachKind() throws {
        let signs: [DeviceShape.Sign] = [.mini, .nas, .ai, .book, .mini, .lab, .pc]
        func home(_ count: Int) -> [HomeItem] { (0 ..< count).map { HomeItem(id: $0 == 0 ? Thing.thisMac : "m\($0)", name: "Machine \($0)", sign: signs[$0 == 0 ? 0 : ($0 + 5) % 6 + 1]) } }
        XCTAssertEqual([12, 13].map { HomeItem.map(home($0)).count }, [12, 7])
        var items = home(20)
        let map = HomeItem.map(items), rows = map.filter { $0.part == .home }
        XCTAssertEqual(rows.map(\.name), ["Machine 0", "4 storage boxes", "3 AI computers", "3 MacBooks", "3 Macs", "3 clusters", "3 small PCs"])
        XCTAssertEqual(rows[0].id, Thing.thisMac, "this Mac keeps its own place")
        XCTAssertEqual(rows.dropFirst().flatMap(\.holds).count, 19)
        XCTAssertTrue(rows.dropFirst().allSatisfy { $0.word == "All up" && $0.light == .up && $0.apps.isEmpty })
        let nas = items.indices.filter { items[$0].sign == .nas }
        (items[nas[0]].light, items[nas[0]].word) = (.off, "Asleep")
        XCTAssertEqual(HomeItem.map(items).first { $0.sign == .nas }?.word, "3 of 4 up")
        (items[nas[1]].light, items[nas[1]].word) = (.warn, "Disk 3 is wearing out")
        XCTAssertEqual(HomeItem.map(items).first { $0.sign == .nas }.map { [$0.word, $0.light.rawValue] }, ["1 needs a look", "warn"])
        XCTAssertEqual(HomeItem.map(items.map(\.faded)).first { $0.sign == .nas }.map { "\($0.word)\($0.isOld)" }, "true", "an old page says no state")
        // More rented servers than there is room for beside the router.
        let far = (0 ..< 3).map { HomeItem(id: "s\($0)", name: "s\($0)", sign: .vps, part: .server) }
        XCTAssertEqual(HomeItem.map(far).map { "\($0.name) \($0.sign)" }, ["3 servers lab"])
        XCTAssertEqual(HomeItem.map(Array(far.prefix(2))).count, 2)
    }

    func testTheCardHasOneRowForNamesAndOneForTheRest() {
        var new = HomeItem(id: "a", name: "New machine", sign: .any, light: .busy, ask: .mine), old = HomeItem(id: "b", name: "Something new", sign: .any)
        (new.isNameless, old.isNameless) = (true, true)
        let mac = HomeItem(id: Thing.thisMac, name: "Studio mini", sign: .mini), ups = HomeItem(id: "ups", name: "garage-ups", sign: .ups, light: .warn, word: "On battery")
        let rows = HomeAlso.rows([mac, old, new, ups], onMap: [mac], kinds: ["tv"], ThingsHome(), isOld: false)
        XCTAssertEqual(rows.map { [$0.title, $0.detail, $0.word] }, [["2 other devices", "garage-ups, a TV", "garage-ups: On battery"], ["2 devices without a name", "Nobody said yet what they are", "1 is new"]])
        XCTAssertEqual(rows[1].look(.stops), HomeLook(picked: "a", showsList: true, mode: .stops, only: "nameless"), "the new one is asked first")
        XCTAssertEqual(HomeAlso.rows([mac], onMap: [mac], kinds: [], ThingsHome(), isOld: false), [])
    }
}
