import Foundation
@testable import MiniHostCore
import XCTest

/// Every drawn state of Clean Up says the words of its board.
final class StorageCleanTests: UTCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")

    private func list(_ states: [String]? = nil, _ changes: [String: Any] = [:]) throws -> CLIClean {
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("clean.json"))) as? [String: Any])
        if let states {
            all["folders"] = zip(try XCTUnwrap(all["folders"] as? [[String: Any]]), states).map { folder, state in folder.merging(["state": state, "late": folder["state"] as? String == "ready" && !["removed", "trashed"].contains(state)]) { $1 } }
        }
        all.merge(changes) { $1 }
        return try JSONDecoder().decode(CLIClean.self, from: JSONSerialization.data(withJSONObject: all))
    }

    private func open(_ way: CleanUpWay = .remove, _ answer: CLIClean? = nil) throws -> CleanUpFlow {
        var flow = CleanUpFlow()
        XCTAssertTrue(flow.open(way))
        flow.listed(.success(try answer ?? list()))
        return flow
    }

    /// The flow of a drawn state, as StateFixture makes it, and what its board says.
    private func drawn(_ name: String) throws -> (sheet: CleanUpSheet, board: String) {
        let state = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("states/\(name).json"))) as? [String: Any]), clean = try XCTUnwrap(state["clean"] as? [String: Any])
        var flow = try open(CleanUpWay.of(clean["way"] as? String))
        if let run = clean["run"] as? [String: Any] {
            XCTAssertNotNil(flow.confirm())
            let answer = try list(run["states"] as? [String], run)
            clean["phase"] == nil ? flow.ended(answer, error: nil) : flow.goesOn(answer)
        }
        let board = try String(contentsOf: folder.appendingPathComponent("../../../docs/design/canvas/\(XCTUnwrap(state["board"] as? String)).dc.html"), encoding: .utf8)
        return (CleanUpSheet(flow, now: now), board)
    }

    func testEveryWordIsOnItsBoard() throws {
        for name in ["clean-list", "clean-list-trash", "clean-working", "clean-done", "clean-done-trash", "clean-partly"] {
            let (sheet, board) = try drawn(name)
            XCTAssertFalse(sheet.parts.isEmpty, name)
            var words = [sheet.title, sheet.text, sheet.progressText, sheet.button, sheet.bar?.full ?? ""]
            for part in sheet.parts {
                words += [part.title, part.sum, part.hint]
                // The board has shorter names in the last line of "partly".
                for row in part.rows { words += [row.id == "left" ? "" : row.name, row.by, row.text, row.showsInFinder ? "Show in Finder" : row.value, row.state] }
            }
            for word in words where !word.isEmpty && !board.contains(word.replacingOccurrences(of: "'", with: "&#x27;")) { XCTFail("\(name): not on the board: \(word)") }
        }
        let trash = try drawn("clean-done-trash").sheet
        XCTAssertTrue(trash.opensTrash)
        XCTAssertEqual([trash.bar?.freed, trash.bar?.free], [0, 90_000_000_000], "nothing is free before the Trash is empty")
        XCTAssertEqual(try drawn("clean-working").sheet.progress ?? 0, 0.8, accuracy: 0.001)
        XCTAssertEqual(try drawn("clean-partly").sheet.parts.last?.rows.map(\.name), ["Test copies of projects, work folders and browsers for tests"])
    }

    func testOnlyWhatIsPickedGoes() throws {
        var flow = try open()
        XCTAssertEqual(flow.picked.count, 4)
        flow.toggle("Build files@Xcode")
        XCTAssertEqual(CleanUpSheet(flow, now: now).button, "Remove 62 GB")
        XCTAssertEqual(CleanUpSheet(flow, now: now).parts[0].sum, "3 of 4")
        let run = try XCTUnwrap(flow.confirm())
        XCTAssertEqual(run.id, "K7Q2M4X9T1BC")
        XCTAssertEqual(run.only, ["Downloads of Homebrew@Homebrew", "JavaScript packages@npm", "mine:~/site-check/copies"])
        XCTAssertNil(flow.confirm(), "one press, one run")
        flow.toggle("JavaScript packages@npm")
        XCTAssertEqual(flow.picked.count, 3, "nothing changes while it runs")
        flow.close()
        XCTAssertFalse(flow.open(.trash), "it stays open to the end")
        XCTAssertEqual(flow.phase, .working)
        var none = try open()
        for thing in none.picked { none.toggle(thing) }
        XCTAssertNil(none.confirm(), "without a pick nothing may start, because no name would mean all")
    }

    func testTheListKeepsItsWay() throws {
        XCTAssertEqual([CleanUpWay.of(nil), .of("remove"), .of("trash"), .of("later"), .of("")], [.remove, .remove, .trash, .trash, .trash], "what nobody knows can be undone")
        XCTAssertEqual(CleanUpSheet(try open(.trash), now: now).button, "Move 71 GB to Trash")
    }

    func testNothingReadyClosesTheSheet() throws {
        XCTAssertFalse(try open(.remove, list(Array(repeating: "open", count: 19))).isOpen)
    }

    func testWhyAFolderStays() throws {
        func why(_ states: [String]) throws -> [String] {
            CleanUpSheet(try open(.remove, list(states)), now: now).parts.dropFirst().flatMap { [$0.title] + $0.rows.map { "\($0.name): \($0.text)" } }
        }
        let words = try why(["open", "open", "used", "used", "git", "git", "env", "unsure", "unsure", "ready", "ready", "ready", "ready", "ready", "git", "env", "used", "unsure", "open"])
        XCTAssertEqual(words, [
            "Stays", "Test copies of projects: 2 are open now, 2 were used lately, 2 have work in git that is saved nowhere else, one has a .env file that nobody can make again, and 2 could not be checked",
            "Work folders: It has work in git that is saved nowhere else", "Build files: It has a .env file that nobody can make again", "Downloads of Homebrew: It was used on 15 Dec",
            "JavaScript packages: Not all of it could be checked, so it counts as in use", "Browsers for tests: Open now. An idle session counts too",
        ])
    }

    func testStopAndWhatIsLeft() throws {
        func done(_ states: [String], _ way: CleanUpWay = .remove, freed: Int = 0) throws -> CleanUpSheet {
            var flow = try open(way)
            _ = flow.confirm()
            flow.stop()
            XCTAssertTrue(flow.isStopping)
            flow.ended(try list(states, ["free_after": 90_000_000_000 + freed]), error: nil)
            return CleanUpSheet(flow, now: now)
        }
        let rest = ["open", "used", "open"], copies = Array(repeating: "stopped", count: 12)
        let stopped = try done(copies + rest + ["stopped", "removed", "kept", "unsure"], freed: 4_000_000_000)
        XCTAssertEqual([stopped.title, stopped.parts[0].title, stopped.parts[1].title], ["4 GB freed", "Removed", "Left alone"])
        XCTAssertEqual(stopped.parts[1].rows.map(\.text).prefix(3), ["One is open now, one was used at 06:10, and you stopped before 12", "Open now. An idle session counts too", "You stopped before it"])
        XCTAssertEqual(stopped.parts[1].rows[3].text, "You kept it")
        XCTAssertEqual(try done(copies + rest + ["stopped", "stopped", "stopped", "unsure"]).title, "Nothing was removed")
        // The command was killed: what was under way is left, and what waited is still there.
        let killed = try done(Array(repeating: "removed", count: 12) + rest + ["moving", "ready", "ready", "unsure"], freed: 55_000_000_000)
        XCTAssertEqual([killed.title, killed.parts[0].title, killed.parts[0].rows[0].text, killed.parts[0].hint], ["55 GB freed, 1 thing is left", "Not removed", "A part of it is left. The next list shows it", ""])
        XCTAssertFalse(killed.parts[0].rows[0].showsInFinder, "it is not at its place any more")
        XCTAssertEqual(killed.parts.last?.title, "Left alone")
        let closed = try done(Array(repeating: "refused", count: 12) + rest + ["kept", "kept", "kept", "unsure"], .trash)
        XCTAssertEqual([closed.title, closed.parts[0].rows[0].text], ["Nothing was removed, 1 thing is left", "The Trash did not take it. Nothing in it changed"])
        XCTAssertFalse(closed.opensTrash)
    }

    func testTheRecordSaysWhatHappened() throws {
        let one = try XCTUnwrap(String(data: JSONEncoder().encode(list()), encoding: .utf8))
        XCTAssertNotNil(CLIClean.run(of: "K7Q2M4X9T1BC", in: Data("{\"runs\":[\(one)]}".utf8)))
        for text in ["{\"runs\":[\(one)]}", "{\"runs\":[]}", "{}", "x"] { XCTAssertNil(CLIClean.run(of: "another", in: Data(text.utf8))) }
        XCTAssertNil(CLIClean.run(of: "K7Q2M4X9T1BC", in: nil))
        var flow = try open()
        _ = flow.confirm()
        flow.ended(nil, error: CLIError("minihost: nothing was changed: this list is too old, so make a new one\n", exitCode: 3))
        XCTAssertEqual(CleanUpSheet(flow, now: now).text, "Nothing was changed: this list is too old, so make a new one.")
        flow.close()
        XCTAssertFalse(flow.isOpen)
    }
}
