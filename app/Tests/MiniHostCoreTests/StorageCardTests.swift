import Foundation
@testable import MiniHostCore
import XCTest

/// The words of the card Storage in each state, from the drawn states of the home of Noa.
final class StorageCardTests: UTCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!

    private func report(_ state: String, _ changes: [String: Any] = [:]) throws -> CLIStorageReport {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
        func read(_ file: String) throws -> [String: Any] { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("\(file).json"))) as? [String: Any]) }
        var all = try read("storage")
        all.merge(try XCTUnwrap(read("states/storage-\(state)")["storage"] as? [String: Any])) { $1 }
        all.merge(changes) { $1 }
        return try JSONDecoder().decode(CLIStorageReport.self, from: JSONSerialization.data(withJSONObject: all))
    }
    private func card(_ state: String, isFull: Bool? = true, _ changes: [String: Any] = [:]) throws -> StorageCard { StorageCard(try report(state, changes), isFull: isFull, now: now) }
    private func lines(_ card: StorageCard) -> [String] { card.parts.flatMap { ["# \($0.title) \($0.sum)"] + $0.rows.map(\.spoken) } }

    func testNearlyFull() throws {
        let card = try card("full")
        XCTAssertEqual([card.title, card.text], ["90 GB free of 994 GB", "38 GB less than yesterday, 51 GB less than 7 days ago."])
        XCTAssertNil(card.progress)
        XCTAssertEqual(lines(card), [
            "# Can be made again 112 GB", "Test copies of projects, Job: Site check, 2 of 14 in use, 64 GB, +31 GB", "Work folders, Bot: Helper, In use, 48 GB, +4 GB",
            "# Costly to get back 282 GB", "AI models, App: Ollama, 186 GB, No change", "Phone simulators, App: Xcode, 96 GB, No change",
            "# Only copy 353 GB", "Photo library, You, 312 GB, +1 GB", "Session logs, Bot: Helper, 41 GB, +1 GB",
            "# All the rest ", "macOS and 23 smaller groups, Each group is under 12 GB, 121 GB, +1 GB",
            "# Gets more time tonight ", "Virtual machines, Needs more than 60 seconds, next try 02:00, Not measured, 36 GB yesterday",
        ])
        XCTAssertEqual(card.bar.map(\.mark), [.again, .again, .costly, .costly, .only, .only, .rest, .unread, .free])
        XCTAssertEqual(card.bar.reduce(0) { $0 + $1.bytes }, 994_000_000_000, "the bar is the whole disk")
        let steps = card.parts.compactMap(\.step)
        XCTAssertEqual(steps.map(\.title), ["71 GB can be cleaned now"], "one next step")
        XCTAssertEqual(steps.map(\.text), ["12 test copies of projects that nobody uses, and 3 smaller things. Programs make all of it again when they need it."])
        XCTAssertEqual(steps.first?.folder, "/Users/noa/site-check/copies", "the folder around them, so nothing in it is marked")
    }

    func testNobodyIsCalledIdleWhenNobodyCouldLook() throws {
        let card = try card("full", ["is_use_known": false]), rows = card.parts.flatMap(\.rows)
        XCTAssertEqual(card.parts.compactMap(\.step), [])
        XCTAssertTrue(rows.prefix(6).allSatisfy { $0.use == "Use not checked" && !$0.isUsed })
        // The reader leaves the three fields out then.
        let kept = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(report("full"))) as? [String: Any])
        let bare = try XCTUnwrap(kept["groups"] as? [[String: Any]]).map { (group: [String: Any]) -> [String: Any] in
            var group = group
            for name in ["in_use", "unused_bytes", "unused_paths"] { group[name] = nil }
            return group
        }
        for isKnown in [false, true] {
            let rows = try self.card("full", ["is_use_known": isKnown, "groups": bare]).parts.flatMap(\.rows)
            XCTAssertTrue(rows.prefix(6).allSatisfy { $0.use == "Use not checked" && !$0.isUsed })
            XCTAssertEqual(rows[0].value, "64 GB")
        }
    }

    func testWhatCanBeCleaned() throws {
        func step(_ clean: [String: Any]?, _ again: [[String: Any]] = [["maker": "npm", "in_use": 1]]) throws -> StorageCard.Step? {
            let groups = again.map { ["id": "x", "name": "x", "by": "app", "kind": "again", "bytes": 9_000_000_000].merging($0) { $1 } }
            return try card("full", ["groups": groups, "clean": clean ?? NSNull()]).parts.compactMap(\.step).first
        }
        func clean(_ bytes: Int, _ things: Int, copies: Int = 0) -> [String: Any] {
            ["bytes": bytes, "has_git": false, "is_checked": true, "things": Array(repeating: ["name": "Build files", "copies": copies, "paths": ["/a/x"]] as [String: Any], count: things)]
        }
        XCTAssertEqual(try step(clean(9_000_000_000, 1)), .init(title: "9 GB can be cleaned now", text: "Build files, which nobody uses. Programs make all of it again when they need it.", folder: "/a"))
        XCTAssertEqual(try step(clean(9_000_000_000, 2, copies: 2), [])?.text, "2 build files that nobody uses, and 1 smaller thing. Programs make all of it again when they need it.", "also when no group is large")
        // Before a list nobody looked for unsaved work.
        for isChecked in [false, nil] as [Bool?] {
            var early = clean(9_000_000_000, 2, copies: 16)
            early["is_checked"] = isChecked
            XCTAssertEqual(try step(early), .init(title: "Up to 9 GB can be cleaned", text: "16 build files, and 1 smaller thing. Clean Up checks each thing first.", folder: "/a"))
        }
        XCTAssertNil(try step(nil), "an older command does not say it")
        let none = clean(400_000_000, 1)
        XCTAssertNil(try step(none, []))
        XCTAssertEqual(try step(none), .init(title: "Nothing to clean right now", text: "All of this is in use. It can be cleaned when npm is done with it.", folder: nil))
        XCTAssertEqual(try step(none, [["maker": "npm", "in_use": 1], ["in_use": 1]])?.text, "All of this is in use. It can be cleaned when nobody uses it.")
        XCTAssertEqual(try step(none, [["copies": 3, "in_use": 2]])?.text, "What nobody uses here is not something that Clean Up takes.")
        XCTAssertEqual(try step(none.merging(["has_git": true]) { $1 }, [["in_use": 0]])?.text, "What nobody uses here has work in git that is saved nowhere else.")
    }

    func testFirstLook() throws {
        let card = try card("first")
        XCTAssertEqual([card.title, card.text], ["9 of 14 places are measured", "90 GB of 994 GB are free. The first look takes about 10 minutes, and you can keep working."])
        XCTAssertEqual(try XCTUnwrap(card.progress), 9.0 / 14, accuracy: 0.001)
        XCTAssertEqual(lines(card), ["# Ready now ", "Photo library, You \u{b7} Only copy, 312 GB", "AI models, App: Ollama \u{b7} Costly to get back, 186 GB", "Session logs, Bot: Helper \u{b7} Only copy, 41 GB", "# Next ", "What grew, Shows tomorrow, after the second look"])
        XCTAssertEqual(try self.card("first", ["places": 0, "places_done": 0, "groups": [Any]()]).title, "90 GB free of 994 GB")
        // Nothing to compare with is never "no change".
        let done = try self.card("first", ["places_done": 14])
        XCTAssertEqual(done.text, "This is the first measurement. What grew shows tomorrow.")
        XCTAssertFalse(lines(done).joined().contains("change"))
    }

    func testAllFine() throws {
        let card = try card("fine", isFull: false)
        XCTAssertEqual([card.title, card.text], ["412 GB free of 994 GB", "2 GB more in use since yesterday, 11 GB more in 7 days. Nothing to do."])
        XCTAssertEqual(lines(card), ["# Costly to get back 98 GB", "AI models, App: Ollama, 98 GB, No change", "# Only copy 309 GB", "Photo library, You, 309 GB, +1 GB", "# All the rest ", "macOS and 27 smaller groups, Each group is under 10 GB, 175 GB, +1 GB"])
        XCTAssertEqual(try self.card("fine", isFull: false, ["before": [["days_ago": 3, "free_bytes": 412_000_000_000]]]).text, "No change in 3 days. Nothing to do.")
        XCTAssertEqual(try self.card("full", isFull: false).parts.compactMap(\.step), [], "a disk with room needs no step")
    }

    func testFineIsOnlySaidWhenItIsKnown() throws {
        func disk<T: Decodable>(_ object: [String: Any]) throws -> T { try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object)) }
        let map: CLITopologyDisk = try disk(["id": "internal", "volume": "/", "mount": "/", "tier": "hot", "bus": "NVMe", "link": "internal", "owners_enabled": true, "used_pct": 59, "ok": true])
        func status(_ used: Int) throws -> CLIDiskStatus { try disk(["id": "internal", "volume": "/", "bus": "NVMe", "owners_enabled": true, "link": "\(used)% used", "ok": true, "mounted": true]) }
        let full = try report("full"), fine = try report("fine")
        XCTAssertEqual([full.isFull(map: nil, status: nil), fine.isFull(map: nil, status: nil)], [true, false], "the free space of the report is a fact")
        XCTAssertEqual([full.isFull(map: map, status: nil), full.isFull(map: nil, status: try status(59))], [false, false], "what the page says goes first")
        XCTAssertEqual(full.isFull(map: nil, status: try status(0)), true, "a status without a number knows nothing")
        XCTAssertNil(try report("full", ["total_bytes": 0]).isFull(map: nil, status: nil))
        XCTAssertEqual(try card("fine", isFull: nil).text, "2 GB more in use since yesterday, 11 GB more in 7 days.")
    }

    func testAPartIsNotMeasured() throws {
        let card = try card("unread"), rows = try XCTUnwrap(card.parts.last)
        XCTAssertEqual(rows.title, "Not measured", "more time does not help all of them")
        XCTAssertEqual(rows.rows.map(\.spoken), ["Work folders, Needs more than 2 minutes, next try 02:00, Not measured, 44 GB yesterday", "Virtual machines, Needs more than 8 minutes, Not measured, no size yet", "Documents, No access. Full Disk Access for Mini Host shows its size, Not measured, no size yet"])
        XCTAssertFalse(rows.rows.contains { $0.spoken.contains(", 0 GB") })
        let closed = ["Photo library", "Documents", "Mail", "Trash"].map { ["name": $0, "by": "you", "why": "no_access"] }
        XCTAssertEqual(try self.card("unread", ["not_measured": closed]).parts.last?.rows.map(\.spoken), ["Photo library, Documents and 2 more, No access. Full Disk Access for Mini Host shows their sizes, Not measured, no size yet"])
        // The title promises more time only while there is more.
        for (limit, title, detail) in [(60, "Gets more time tonight", "Needs more than 60 seconds, next try 02:00"), (240, "Gets more time tonight", "Needs more than 4 minutes, next try 02:00"), (480, "Not measured", "Needs more than 8 minutes")] {
            let part = try XCTUnwrap(self.card("unread", ["not_measured": [["name": "x", "by": "you", "why": "time", "limit_seconds": limit] as [String: Any]]]).parts.last)
            XCTAssertEqual([part.title, part.rows[0].detail], [title, detail])
        }
        XCTAssertEqual(try self.card("unread", ["not_measured": [["name": "x", "by": "you", "why": "closed"]]]).parts.last?.rows[0].detail, "No access", "no step where none helps")
    }

    func testOneMeasurementADay() throws {
        XCTAssertFalse(try report("full").isDue(now))
        XCTAssertTrue(try report("full").isDue(now.addingTimeInterval(86400)))
        XCTAssertFalse(try report("full", ["is_running": true]).isDue(now.addingTimeInterval(86400)))
    }

    func testTheHeadAndTheLineOnHome() throws {
        func map(_ used: Int) throws -> CLITopologyReport {
            let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
            var all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("topology.json"))) as? [String: Any])
            all["disks"] = [["id": "internal", "volume": "/", "mount": "/", "tier": "hot", "bus": "NVMe", "link": "internal", "owners_enabled": true, "used_pct": used, "ok": used < 80] as [String: Any]]
            all["generated_at"] = "2026-12-23T07:50:00Z"
            return try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: all))
        }
        func row(_ isOpen: Bool) throws -> SetupRow? { SetupRow.all(HostReads(topology: try map(91)), dryRun: nil, change: .none, hasOthers: false, storage: isOpen, now: now).first { $0.card == .storage } }
        XCTAssertEqual(try row(true)?.text, "Internal SSD, 91% full")
        XCTAssertEqual(try row(true)?.needsLook, true)
        XCTAssertEqual(try row(false)?.text, "The inside disk is 91% full")
        var home = ThingsHome()
        for part in PageState.homeNeeds where part != .map {
            let text = #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"\#(part.rawValue)","ok":true}],"things":[],"gaps":[]}"#
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: part, now: now)
        }
        func foot(_ used: Int) throws -> HomeFoot? { HomePage(home, told: ThingsTold(hasLookedAround: true), map: try map(used), mapTrack: nil, now: now).foot }
        XCTAssertEqual(try foot(91), .disk("This Mac: the disk is 91% full"))
        XCTAssertNotEqual(try foot(79), .disk("This Mac: the disk is 79% full"))
    }
}
