import Foundation
@testable import MiniHostCore
import XCTest

/// The samples of the made-up home of Noa. The real readers make them, see home_test.go in internal/things/home.
final class NoaTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa")

    private func json(_ name: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name)
    }

    func testEveryStoryHasOneStateAndEverySceneAndAnswerIsUsed() throws {
        let places = try String(contentsOf: folder.appendingPathComponent("../../../../docs/design/wide/PLACES.md").standardizedFileURL, encoding: .utf8)
        let table = try XCTUnwrap(places.components(separatedBy: "## The 20 stories\n").last?.components(separatedBy: "\n\n").first)
        let stories = table.split(separator: "\n").dropFirst(2).compactMap { $0.split(separator: "|").last?.trimmingCharacters(in: .whitespaces) }
        var boards: [String] = [], scenes: Set<String> = [], used: Set = ["scenes.json"]
        for file in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/../states") {
            let state = try json("../states/" + file)
            guard let scene = state["things"] as? String else { continue }
            scenes.insert(scene)
            boards.append(try XCTUnwrap(state["board"] as? String, file))
        }
        XCTAssertEqual(scenes, try Set(json("scenes.json").keys))
        for (name, value) in try json("scenes.json") {
            let scene = try XCTUnwrap(value as? [String: Any], name), answers = try XCTUnwrap(scene["answers"] as? [String: String], name)
            used.formUnion(answers.values)
            for (reader, file) in answers {
                let answer = try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent(file)))
                XCTAssertNil(answer.failure(of: try XCTUnwrap(HomePart(rawValue: reader))), file)
                XCTAssertEqual(answer.at, scene["now"] as? String, "\(name): \(file) was not read at the time of the scene")
            }
        }
        XCTAssertEqual(stories.count, 20)
        XCTAssertEqual(boards.sorted().filter(stories.contains), stories.sorted())
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: folder.path)), used)
    }

    func testNoNameIsFromOutsideTheHomeOfNoa() throws {
        let known: Set = ["Studio mini", "Router", "Attic NAS", "Noa's MacBook Air", "A Linux computer", "This machine", "Home server", "Windows", "Test", "garage-ups", "Smart home hub", "Air", "Build", "Osaka", "Kitchen", "Living room TV"]
        for file in try FileManager.default.contentsOfDirectory(atPath: folder.path) where file != "scenes.json" {
            for thing in try XCTUnwrap(json(file)["things"] as? [[String: Any]], file) {
                let name = thing["name"] as? String ?? "", kind = thing["kind"] as? String ?? ""
                if ["machine", "computer", "router", "nas", "vm", "ups", "tv", "hub"].contains(kind) { XCTAssertTrue(known.contains(name) || name.hasPrefix("Old test ") || name.hasPrefix("node-"), "\(file): \(name)") }
                if kind == "site" { XCTAssertTrue(name.hasSuffix(".noa.home"), "\(file): \(name)") }
                for fact in thing["facts"] as? [[String: Any]] ?? [] where fact["name"] as? String == "address" {
                    XCTAssertTrue((fact["value"] as? String ?? "").hasPrefix("192.0.2."), "\(file): an address that is not for samples")
                }
            }
        }
    }

    /// One home has one name for its Mac. Only the scan of the home (`found`) reads it. Before the first look around, and when that scan failed or was held back, the side says the model, as the app does.
    func testTheSidebarOfEveryWindowSaysOneName() throws {
        let sampleOfTheMac = try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent("../this-mac.json"))), now = Date(), scenes = try json("scenes.json")
        var count = 0
        for file in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/../states").sorted() {
            let state = try json("../states/" + file), scene = state["things"] as? String
            if state["section"] as? String == "menu" || ["first", "scan"].contains(scene) || (state["failed"] as? [String: String])?["found"] != nil { continue }
            var home = ThingsHome()
            if let scene {
                for (part, name) in try XCTUnwrap((scenes[scene] as? [String: Any])?["answers"] as? [String: String]) where (state["failed"] as? [String: String])?[part] == nil {
                    home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent(name))), exitCode: 0)), of: HomePart(rawValue: part), now: now)
                }
            } else {
                home.take(.success(CLIResponse(value: sampleOfTheMac, exitCode: 0)), of: .use, now: now)
                XCTAssertEqual(PageState.of(needs: PageState.homeNeeds, home: home, asked: false, now: now), .invite, "\(file): the name says nothing else of the home")
            }
            XCTAssertEqual(home.macName, "Studio mini", file)
            count += 1
        }
        XCTAssertGreaterThan(count, 150)
    }

    /// The README shows both pages.
    func testJobsAndAllGroupsAreOneHome() throws {
        func groups(_ name: String) throws -> [[String: Any]] { try XCTUnwrap((json("../states/\(name).json")["status"] as? [String: Any])?["groups"] as? [[String: Any]], name) }
        XCTAssertEqual(try groups("home-groups") as NSArray, try groups("jobs-logos") as NSArray)
        XCTAssertEqual(try groups("home-groups").flatMap { $0["rows"] as? [Any] ?? [] }.count, 30)
        for name in ["home-groups-fine", "home-groups-unread"] { XCTAssertEqual(try groups(name).flatMap { $0["rows"] as? [Any] ?? [] }.count, 30, name) }
    }
}
