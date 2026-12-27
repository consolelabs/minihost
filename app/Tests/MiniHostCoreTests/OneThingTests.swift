import Foundation
@testable import MiniHostCore
import XCTest

/// One thing is one thing, on every page: Home beside Machines, on the made-up home of Noa.
final class OneThingTests: XCTestCase {
    private struct Scene: Decodable { let now: String, answers: [String: String] }
    private let asked = ThingsTold(hasLookedAround: true)

    private func noa(_ scene: String, change: (String) -> String = { $0 }) throws -> (home: ThingsHome, now: Date) {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa")
        let its = try XCTUnwrap(JSONDecoder().decode([String: Scene].self, from: Data(contentsOf: folder.appendingPathComponent("scenes.json")))[scene]), now = try XCTUnwrap(JobRunFormatting.parseDate(its.now))
        var home = ThingsHome()
        if its.answers["machines"] != nil { home.readers.append(.machines) }
        for (name, file) in its.answers {
            let text = try change(String(contentsOf: folder.appendingPathComponent(file), encoding: .utf8))
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: HomePart(rawValue: name), now: now)
        }
        return (home, now)
    }

    /// Both pages from the same answers. Each machine has one name, one sign and one state, and the sentence is the same.
    @discardableResult
    private func compare(_ home: ThingsHome, _ told: ThingsTold, _ now: Date, _ what: String) -> (home: HomePage, machines: MachinesPage) {
        let page = HomePage(home, told: told, map: nil, mapTrack: nil, now: now), all = MachinesPage(home: home, told: told, jobs: 48, now: now), rows = all.atHome + all.rented
        let items = page.rows.items.filter { [.home, .server].contains($0.part) }
        XCTAssertEqual(items.map(\.id).sorted(), rows.map(\.id).sorted(), what)
        for row in rows {
            guard let item = items.first(where: { $0.id == row.id }) else { continue }
            XCTAssertEqual([item.name, item.sign.rawValue], [row.name, row.sign.rawValue], "\(what): \(row.id)")
            let isUp = [item.light == .up, item.light == .warn, item.light == .off || item.light == .busy]
            XCTAssertEqual(isUp, [row.tone == .ok, row.tone == .warn || row.tone == .err, row.tone == .muted], "\(what): \(row.name) is \(item.word) and \(row.word)")
            // Home says a time as "07:40", Machines as "11 minutes ago".
            if !(item.word.hasPrefix("Seen ") && row.word.hasPrefix("Seen ")) { XCTAssertEqual(item.word, row.word, "\(what): \(row.name)") }
        }
        XCTAssertEqual(page.rows.count.words, all.words.components(separatedBy: ". Checked")[0], what)
        return (page, all)
    }

    func testHomeAndMachinesSayTheSameInEveryScene() throws {
        for scene in ["real", "machines", "machines-evening", "seen", "calm", "trouble", "new", "power"] {
            let (home, now) = try noa(scene)
            compare(home, asked, now, scene)
            for kind in ["ai", "other", "server"] { compare(home, ThingsTold(hasLookedAround: true, things: ["machine:a0:e7:0b:00:00:21": .init(kind: kind)]), now, "\(scene), told \(kind)") }
        }
    }

    func testAReaderThatFailedAfterAGoodAnswerIsGrayOnBothPages() throws {
        for scene in ["real", "machines", "machines-evening", "power"] {
            for part in [HomePart.inside, .machines, .found] {
                var (home, now) = try noa(scene)
                home.take(.failure(CLIError("It did not answer")), of: part, now: now + 60)
                let page = compare(home, asked, now + 60, "\(scene), \(part.rawValue) failed").home
                guard part == .inside, let ups = page.rows.items.first(where: { $0.sign == .ups }) else { continue }
                XCTAssertTrue(ups.word.hasPrefix("Seen ") && ups.isOld, scene)
            }
        }
    }

    func testTheHomeThatIsLikeARealOne() throws {
        let (home, now) = try noa("real"), (page, machines) = compare(home, asked, now, "real")
        XCTAssertEqual(page.subtitle, "8 machines, 1 not known. Seen just now")
        XCTAssertEqual(machines.atHome.map { [$0.name, $0.sign.rawValue, $0.word] }, [
            ["Studio mini", "mini", "Up"], ["A Linux computer", "any", "Which one is it?"], ["Build", "mini", "Up"], ["Attic NAS", "nas", "Up"],
            ["Kitchen", "book", "Up"], ["Noa's MacBook Air", "book", "Up"], ["garage-ups", "ups", "On mains power"], ["Smart home hub", "hub", "Up"],
        ])
        XCTAssertEqual(page.rows.others, ["tv"], "the TV answers twice, and it is one thing and no machine")
        let hub = HomePage(home, told: asked, map: nil, mapTrack: nil, look: HomeLook(picked: "machine:home-hub.local"), now: now)
        XCTAssertEqual([hub.panel?.text, machines.panel("machine:home-hub.local")?.sentence], Array(repeating: "Mini Host sees the hub, not what is behind it.", count: 2))
        // With an answer for the one unknown, all are fine, and both say so.
        let told = ThingsTold(hasLookedAround: true, things: ["machine:a0:e7:0b:00:00:21": .init(kind: "pc")])
        XCTAssertTrue(compare(home, told, now, "told").home.subtitle.hasPrefix("9 machines, all fine"))
    }

    func testTheModelOfAMacSaysWhatItIs() throws {
        for (model, name, sign) in [("Mac14,2", "MacBook Air", DeviceShape.Sign.book), ("Mac16,12", "MacBook Air", .book), ("Mac16,1", "MacBook Pro", .book), ("Mac17,5", "MacBook Neo", .book), ("MacBookPro18,3", "MacBook Pro", .book), ("Mac16,10", "Mac mini", .mini), ("Macmini9,1", "Mac mini", .mini), ("Mac16,9", "Mac Studio", .mini), ("Mac14,8", "Mac Pro", .mini), ("iMac21,1", "iMac", .mini), ("Mac99,1", "A Mac", .any)] {
            let what = try XCTUnwrap(MacModel.what(model), model)
            XCTAssertEqual([what.name, what.sign.rawValue], [name, sign.rawValue], model)
        }
        for model in [nil, "", "DS923+", "Mac", "Mac14", "BigMac1,2", "Mac14,2 or so"] { XCTAssertNil(MacModel.what(model), model ?? "no model") }
        let (home, now) = try noa("real") { $0.replacingOccurrences(of: "Mac14,2", with: "Mac99,1") }, (page, machines) = compare(home, asked, now, "a new Mac")
        XCTAssertEqual(page.rows.items.first { $0.name == "Kitchen" }.map { [$0.sign.rawValue, $0.kind, $0.word] }, ["any", "A Mac", "Up"])
        XCTAssertEqual(machines.atHome.first { $0.name == "Kitchen" }?.detail, "A Mac, Mac99,1")
    }

    func testALaptopThatIsAwayKeepsItsNameAndSign() throws {
        var (home, now) = try noa("machines")
        let answer = try XCTUnwrap(home.answers[.found]), later = now + 60
        var text = String(decoding: try JSONEncoder().encode(answer), as: UTF8.self)
        text = text.replacingOccurrences(of: "noas-macbook-air.local", with: "noa-other.local").replacingOccurrences(of: "Noa's MacBook Air", with: "Another")
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: .found, now: later)
        let page = compare(home, asked, later, "away").home
        XCTAssertEqual(page.rows.items.first { $0.id == "machine:air" }.map { [$0.name, $0.sign.rawValue] }, ["Noa's MacBook Air", "book"])
    }

    /// Before this version the TV of the scene was two things. The one that is gone since then is not lost.
    func testATVThatWasTwoThingsIsNotLost() throws {
        var (home, now) = try noa("real")
        let old = Thing(id: "machine:tv-airplay.local", kind: "machine", name: "Living room TV", on: nil, needs: nil, facts: [ThingFact(value: .text("tv-airplay.local"), sure: "said", maxAge: 0, look: nil, name: "host_name", source: "", at: "", unit: nil)])
        home.seen[old.id] = SeenThing(thing: old, at: now - 600)
        XCTAssertEqual(home.lost.map(\.thing.id), [])
        compare(home, asked, now, "a TV that was two")
        home.seen["machine:x"] = SeenThing(thing: Thing(id: "machine:x", kind: "machine", name: "Living room TV", on: nil, needs: nil, facts: nil), at: now - 600)
        XCTAssertEqual(home.lost.map(\.thing.id), ["machine:x"], "a name alone is not enough")
        now += 60
        compare(home, asked, now, "one more that is lost")
    }
}
