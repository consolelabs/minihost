import Foundation
@testable import MiniHostCore
import XCTest

/// "Set up another Mac" and the page of the new Mac. Fixtures/copy holds what the CLI answered for the made-up Mac of Noa in its own tests.
final class CopyPageTests: XCTestCase {
    private func answer<T: Decodable>(_ name: String, _ change: (inout [String: Any]) -> Void = { _ in }) throws -> T {
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/copy/\(name).json")
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
        change(&all)
        return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: all))
    }

    private func made(_ change: (inout [String: Any]) -> Void = { _ in }) throws -> CopyMakePage.Read {
        var read = CopyMakePage.Read()
        read.take(.success(try answer("made", change)), asked: CopyPart.first)
        return read
    }

    private func looked(_ change: (inout [String: Any]) -> Void = { _ in }) throws -> CopyLookPage.Read {
        var read = CopyLookPage.Read(file: "/Users/noa/Downloads/Studio-mini.minihost")
        read.take(.success(try answer("look", change)))
        return read
    }

    private func value(_ name: String, _ lines: [HomePanel.Line]) -> String? { lines.first { $0.name == name }?.value }

    func testThePageSaysWhatGoesAlongAndWhatStays() throws {
        let page = CopyMakePage(try made())
        XCTAssertEqual(page.subtitle, "Studio-mini stays as it is. Nothing is changed on it")
        XCTAssertEqual(page.count, "5 of 6")
        XCTAssertEqual(page.fileName, "Studio-mini.minihost")
        XCTAssertEqual(page.rows.map(\.isOn), [true, true, true, true, true, false], "web addresses only on request")
        XCTAssertEqual(page.rows.map(\.words), [
            "Homebrew packages and apps, 5 in all", "All 1", "2 of 7. The other 5 stay on Studio-mini", "Sleep, time zone, users, what starts by itself",
            "The new Mac gets a name of its own", "Not read. the Caddyfile: It is not there.; the settings of the tunnel: It is not there.",
        ])
        XCTAssertEqual(page.facts.map(\.value), ["5 parts", "None", "3 times"])
        XCTAssertTrue(page.canSave)
    }

    func testAPartThatWasNotReadInFullHasNoWholeCount() throws {
        let page = CopyMakePage(try made { all in
            all["parts"] = (all["parts"] as? [[String: Any]] ?? []).map { one in var one = one; if one["part"] as? String == "jobs" { one["not_read"] = "The folder is closed." }; return one }
        })
        XCTAssertEqual(page.rows[2].words, "2 read, not all. The folder is closed.")
    }

    func testNothingIsClaimedBeforeAnAnswer() {
        var read = CopyMakePage.Read()
        XCTAssertEqual(Set(CopyMakePage(read).rows.map(\.words)), ["Not read"])
        XCTAssertEqual(value("Waits for you", CopyMakePage(read).facts), "Not read")
        read.isReading = true
        XCTAssertEqual(Set(CopyMakePage(read).rows.map(\.words)), ["Reading..."])
        XCTAssertFalse(CopyMakePage(read).canSave)
        read.take(.failure(CLIError("minihost: stopped, a secret may be in the file")), asked: CopyPart.first)
        XCTAssertEqual(CopyMakePage(read).error, "stopped, a secret may be in the file", "without the name of the program")
        XCTAssertNil(CopyMakePage(read).savedTo)
    }

    func testAnotherChoiceTakesBackWhatTheLastAnswerSaid() throws {
        var read = try made { $0["saved_to"] = "/Users/noa/Studio-mini.minihost" }
        XCTAssertEqual(CopyMakePage(read).savedTo, "/Users/noa/Studio-mini.minihost")
        read.toggle(.web)
        XCTAssertEqual(CopyMakePage(read).count, "6 of 6")
        XCTAssertNil(CopyMakePage(read).savedTo, "the saved file does not hold this choice")
        XCTAssertEqual(value("Waits for you", CopyMakePage(read).facts), "Counted when you save")
        CopyPart.allCases.forEach { read.toggle($0) }
        XCTAssertFalse(CopyMakePage(read).canSave, "a file without a part")
    }

    func testTheNewMacShowsEightStepsAndTheThreeStops() throws {
        let page = CopyLookPage(try looked())
        XCTAssertEqual(page.subtitle, "What it takes to become like Studio-mini")
        XCTAssertEqual(page.rows.map(\.title), ["Settings of macOS", "Users", "Network", "Disks", "Passwords", "Tools and apps", "Services and jobs", "Check"])
        XCTAssertEqual(page.rows.map(\.state), ["Nothing to do", "Nothing to do", "Needs you", "Needs you", "Needs you", "Would change", "Waits for files", "Would change"])
        XCTAssertEqual(page.rows[2].words, "Sign in to Tailscale to go on")
        XCTAssertEqual(page.summary, "2 of 8 need nothing")
        XCTAssertEqual(page.waits.map(\.job), ["com.noa.photos"])
        XCTAssertEqual(page.byHand, ["example/tap/packer"])
        XCTAssertNil(page.cover)
        XCTAssertEqual(page.noFacts, "Comparing...")
    }

    /// The command comes with a file of somebody else: only two apps get a button, all else is text to copy.
    func testOnlyTwoAppsGetAButton() throws {
        let page = CopyLookPage(try looked { all in
            var steps = all["steps"] as? [[String: Any]] ?? []
            steps[2]["command"] = "open -a Tailscale"
            steps[3]["command"] = "open -a Terminal"
            all["steps"] = steps
        })
        XCTAssertEqual(page.rows.map(\.app), [nil, nil, "Tailscale", nil, "1Password", nil, nil, nil])
        XCTAssertEqual(page.rows[3].command, "open -a Terminal")
    }

    func testWhatWasNotReadIsNeverFine() throws {
        let page = CopyLookPage(try looked { all in
            var steps = all["steps"] as? [[String: Any]] ?? []
            (steps[0]["state"], steps[0]["detail"]) = ("not_read", "pmset gave no answer")
            steps[1]["state"] = "a word of a newer CLI"
            all["steps"] = steps
        })
        XCTAssertEqual(page.rows[0].words, "pmset gave no answer")
        XCTAssertEqual(page.rows.prefix(2).map(\.state), ["Not read", "Not read"])
        XCTAssertEqual(page.rows.prefix(2).map(\.mark), [.plain, .plain])
        XCTAssertEqual(page.summary, "0 of 8 need nothing")
    }

    func testBothMacsSideBySide() throws {
        var read = try looked()
        read.take(compared: .success(try answer("compare")))
        XCTAssertEqual(CopyLookPage(read).facts.map { "\($0.name): \($0.value)" }, ["Tools and apps: 5 of 6 same", "Services: Not read", "Jobs: None in the file", "Settings of macOS: 4 of 4 same", "Network names: 1 of 1 same"])
        read.take(compared: .failure(CLIError("x")))
        XCTAssertEqual(CopyLookPage(read).noFacts, "Not compared")
    }

    func testARefusedFileShowsItsReasonAndNoStep() {
        var read = CopyLookPage.Read(file: "/Users/noa/x.minihost")
        XCTAssertEqual(CopyLookPage(read).cover, "Reading this Mac...")
        read.take(.failure(CLIError("format 9 is not known", exitCode: 2)))
        let page = CopyLookPage(read)
        XCTAssertEqual([page.cover, page.error, page.subtitle], ["This file was not read", "format 9 is not known", "x.minihost"])
        XCTAssertTrue(page.rows.isEmpty)
    }

    /// The boards of docs/design/copy hold the words of the app.
    func testTheBoardsHaveTheWordsOfTheApp() throws {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../docs/design/copy")
        func board(_ name: String) throws -> String { try String(contentsOf: folder.appendingPathComponent("WideCopy\(name).dc.html"), encoding: .utf8).replacingOccurrences(of: "&quot;", with: "\"") }
        let boards = try ["Make": [CopyMakePage.title, CopyMakePage.fileWords, CopyLookPage.entry] + CopyPart.allCases.map(\.title) + CopyMakePage.never.flatMap { [$0.name, $0.value] },
                          "Try": [CopyMakePage.trySteps, CopyMakePage.tryCommand], "MakeStopped": [CopyMakePage.tryNeeds],
                          "Look": [CopyLookPage.closed, CopyLookPage.closedWords, CopyLookPage.compareWords] + CopyLookPage(looked()).rows.map(\.title)]
        for (name, words) in boards {
            let text = try board(name)
            for one in words { XCTAssertTrue(text.contains(one), "\(name): \(one)") }
        }
    }

    /// Each drawn state stands on its board with the same words, so a person compares only how they look.
    func testEachStateHasTheWordsOfItsBoard() throws {
        let tests = URL(fileURLWithPath: #filePath).deletingLastPathComponent(), states = tests.appendingPathComponent("Fixtures/states")
        let files = try FileManager.default.contentsOfDirectory(atPath: states.path).filter { $0.hasPrefix("copy-") }
        XCTAssertFalse(files.isEmpty)
        for file in files {
            let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: states.appendingPathComponent(file))) as? [String: Any])
            func with(_ key: String) -> (inout [String: Any]) -> Void { { $0.merge(raw[key] as? [String: Any] ?? [:]) { $1 } } }
            let refused = (raw["refused"] as? String).map { CLIError($0, exitCode: 2) }
            var words: [String?]
            if raw["page"] as? String == "make" {
                var read = try made(with("made"))
                if let refused { read.take(.failure(refused), asked: CopyPart.first) }
                if let part = (raw["toggled"] as? String).flatMap(CopyPart.init) { read.toggle(part) }
                read.isSaving = raw["isSaving"] as? Bool ?? false
                let page = CopyMakePage(read)
                words = page.rows.map(\.words) + page.facts.map(\.value) + [page.subtitle, page.count, page.fileName, page.error, page.savedTo, read.isSaving ? "Saving..." : "Save the File..."]
            } else {
                var read = CopyLookPage.Read(file: "/Users/noa/Downloads/Studio-mini.minihost")
                if let refused { read.take(.failure(refused)) } else {
                    read = try looked(with("look"))
                    read.take(compared: .success(try answer("compare", with("compare"))))
                }
                let page = CopyLookPage(read)
                words = page.facts.map(\.value) + [page.subtitle, page.rows.isEmpty ? page.cover : page.summary, page.error]
                if raw["scroll"] == nil {
                    words.append(CopyLookPage.closed)
                    for row in page.rows { words += [row.words, row.state, row.app.map { "Open \($0)" } ?? row.command] }
                } else {
                    for one in page.waits { words += [one.job] + one.files }
                    words.append(page.byHand.joined(separator: ", "))
                }
            }
            let board = try String(contentsOf: tests.appendingPathComponent("../../docs/design/copy/\(XCTUnwrap(raw["board"] as? String)).dc.html"), encoding: .utf8).replacingOccurrences(of: "&quot;", with: "\"")
            for one in words.compactMap({ $0 }) { XCTAssertTrue(board.contains(one), "\(file): \(one)") }
        }
    }

    /// While a real Mac is closed, the app has no way to change one: no call of `copy run` at all.
    func testTheAppOnlyReadsAndWritesTheFile() throws {
        final class Records: CommandRunning, @unchecked Sendable {
            var calls: [[String]] = []
            func run(_: String, args: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { calls.append(args); return CommandOutput(exitCode: 2, stdout: "", stderr: "no") }
        }
        let runner = Records(), client = MinihostCLIClient(binaryPath: "/usr/bin/false", configPath: nil, home: "/", runner: runner)
        _ = (client.copyMake(parts: [.tools, .web]), client.copyMake(parts: [.jobs], to: "/x.minihost"), client.copyLook("/x.minihost"), client.copyCompare("/x.minihost"))
        XCTAssertEqual(runner.calls.map { $0.dropLast(3).joined(separator: " ") }, ["copy make --parts tools,web", "copy make --parts jobs --out /x.minihost", "copy look /x.minihost", "copy compare /x.minihost"])
        XCTAssertFalse(runner.calls.joined().contains("run"))
        XCTAssertFalse(runner.calls.joined().contains("--apply"))
    }
}
