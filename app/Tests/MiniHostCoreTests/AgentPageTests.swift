import Foundation
@testable import MiniHostCore
import XCTest

final class AgentPageTests: XCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-21T08:04:00Z")!
    private func connection(_ state: String, ran: Bool = false, error: String? = nil) -> CLIAgentConnection {
        CLIAgentConnection(state: state, command: "claude mcp add --scope user mini-host -- /x/minihost-cli agent serve", settings: "{\n  \"mcpServers\": {}\n}", ran: ran, error: error)
    }
    private func page(_ change: (inout AgentPage.Read) -> Void = { _ in }) -> AgentPage {
        var read = AgentPage.Read()
        change(&read)
        return AgentPage(read, now: now)
    }
    private func change(_ steps: String, at: String = "2026-12-21T08:00:00Z", id: String = "one", title: String = "Make room", why: String = "The photo job failed.") -> AgentChange? {
        AgentChange(Data(#"{"schema_version":1,"id":"\#(id)","at":"\#(at)","plan_id":"p","title":"\#(title)","why":"\#(why)","steps":[\#(steps)]}"#.utf8))
    }
    private func home() throws -> (path: String, files: AgentFiles) {
        let path = NSTemporaryDirectory() + UUID().uuidString
        try FileManager.default.createDirectory(atPath: path, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        return (path, AgentFiles(home: path))
    }

    func testDevicesAreOffAndNothingIsPreparedUntilAPersonSaysSo() {
        XCTAssertEqual(page().rows.map(\.isOn), [true, true, false, true, true, false])
        XCTAssertEqual(page().rows.last?.words, "Off: they are the phones of people")
        XCTAssertEqual(page { $0.settings.read.insert(.devices) }.rows.last?.words, "On: the agent sees names and makers of devices at home")
        XCTAssertEqual(page().choices.map(\.isOn), [true, false])
        XCTAssertEqual([page().rows[2].words, page { $0.settings.read.insert(.logs) }.rows[2].words], ["Off: a log can hold a password", "On: lines that look like a password stay here, others go out"])
        XCTAssertEqual(page().rows.map(\.canPress), Array(repeating: true, count: 6))
        XCTAssertEqual(page { $0.settings.read.remove(.jobs) }.rows.map(\.canPress), [true, true, false, true, true, true], "without Jobs there is no log to share")
        XCTAssertFalse(page().rows.contains { $0.part.title == AgentPage.never.title }, "passwords have no switch")
    }

    /// TestTheSettingsHaveOneRule of the server reads the same table.
    func testTheSettingsHaveOneRule() throws {
        struct Case: Decodable { let name: String, make: String?, text: String?, state: String, read: [String], prepare: Bool }
        let table = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/agent-settings.json")
        for one in try JSONDecoder().decode([Case].self, from: Data(contentsOf: table)) {
            let (path, files) = try home(), folder = path + "/.local/state/minihost", file = folder + "/agent.json", disk = FileManager.default
            try disk.createDirectory(atPath: one.make == "no folder" ? path + "/.local/state" : folder, withIntermediateDirectories: true)
            switch one.make {
            case "nothing": break
            case "link":
                try Data(one.text!.utf8).write(to: URL(fileURLWithPath: file + ".real"))
                try disk.createSymbolicLink(atPath: file, withDestinationPath: file + ".real")
            case "dead link": try disk.createSymbolicLink(atPath: file, withDestinationPath: "/nowhere/agent.json")
            case "bad byte": try Data(one.text!.utf8.map { $0 == 0x7E ? 0xFF : $0 }).write(to: URL(fileURLWithPath: file))
            case "folder": try disk.createDirectory(atPath: file, withIntermediateDirectories: true)
            case "no folder": try Data().write(to: URL(fileURLWithPath: folder))
            default: try Data(one.text!.utf8).write(to: URL(fileURLWithPath: file))
            }
            let settings = files.settings, page = page { $0.settings = settings }
            XCTAssertEqual(settings.isNew ? "new" : settings.isBroken ? "broken" : "ok", one.state, one.name)
            XCTAssertEqual(settings.shared, Set(one.read.compactMap(AgentPart.init)), one.name)
            XCTAssertEqual(settings.prepares, one.prepare, one.name)
            XCTAssertEqual([page.isNew, page.warning == AgentPage.broken], [one.state == "new", one.state == "broken"], one.name)
        }
    }

    /// A press on a switch before the first Connect or Copy shares nothing, also not the parts that stay on.
    func testOnlyConnectOrCopySharesFirst() throws {
        let (_, files) = try home(), first = files.settings
        XCTAssertEqual([first.shared, first.read], [[], [.machines, .jobs, .services, .backups]])
        let (draft, error) = files.press(first) { $0.read.remove(.jobs) }
        XCTAssertNil(error)
        XCTAssertTrue(files.settings.isNew && draft.isNew)
        XCTAssertEqual([draft.shared, draft.read], [[], [.machines, .services, .backups]])
        XCTAssertNil(files.share(draft))
        XCTAssertEqual(files.settings.shared, draft.read)
        XCTAssertNil(files.share(first), "a file that is there stays as it is")
        XCTAssertEqual(files.press(first) { $0.read.insert(.devices) }.settings.shared, [.machines, .services, .backups, .devices])
        XCTAssertEqual(files.settings.shared, [.machines, .services, .backups, .devices])
    }

    func testASwitchIsSavedForThisUserOnly() throws {
        let (path, files) = try home()
        XCTAssertEqual(files.settings, AgentSettings(nil))
        var settings = files.settings
        settings.read = [.jobs, .devices]
        settings.prepares = true
        XCTAssertNil(files.save(settings))
        XCTAssertEqual([files.settings.shared, settings.read], [[.jobs, .devices], [.jobs, .devices]])
        XCTAssertTrue(files.settings.prepares)
        let file = path + "/.local/state/minihost/agent.json"
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: file)[.posixPermissions] as? Int, 0o600)
        // The names and the form that internal/agent reads.
        let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: URL(fileURLWithPath: file))) as? [String: Any])
        XCTAssertEqual(raw["read"] as? [String: Bool], ["machines": false, "logs": false, "jobs": true, "services": false, "backups": false, "devices_at_home": true])
        XCTAssertEqual([raw["schema_version"] as? Int, raw["prepare"] as? Bool == true ? 1 : 0], [1, 1])
        try Data("{".utf8).write(to: URL(fileURLWithPath: file))
        XCTAssertTrue(files.settings.isBroken)
    }

    func testConnectedStandsThereOnlyWhenClaudeCodeSaysSo() {
        let words = ["not_added", "connected", "added", "not_working", "another", "no_claude", "not_read", "new_word"].map { state in page { $0.take(.success(self.connection(state))) }.ways[0] }
        XCTAssertEqual(words.map(\.words), ["On this Mac", "Connected", "Added, not checked yet", "Added, but it does not start", "Its name is taken there", "Not found on this Mac", "Not read", "Not read"])
        XCTAssertEqual(words.map { $0.button ?? "" }, ["Connect"] + Array(repeating: "", count: 7), "only a free name can be added")
        XCTAssertEqual(page().ways[0].words, "Reading...")
        let failed = page { $0.take(.failure(CLIError("minihost timed out", timedOut: true))) }
        XCTAssertEqual([failed.ways[0].words, failed.error], ["Not read", "minihost timed out"])
        XCTAssertNil(failed.command)
        XCTAssertFalse(failed.ways[1].canPress, "there are no settings to copy")
        // It ran, and Claude Code did not take it.
        let refused = page { $0.take(.success(self.connection("not_added", error: "Claude Code did not take it."))) }
        XCTAssertEqual([refused.ways[0].words, refused.error], ["On this Mac", "Claude Code did not take it."])
    }

    func testOnlyApplyRunsTheCommand() throws {
        final class Records: CommandRunning, @unchecked Sendable {
            var calls: [[String]] = []
            func run(_: String, args: [String], home _: String, timeout _: TimeInterval) -> CommandOutput {
                calls.append(args)
                return CommandOutput(exitCode: 0, stdout: args.contains("text") ? "# Home\n" : #"{"schema_version":1,"state":"not_added","command":"claude x","settings":"{}","ran":false}"#, stderr: "")
            }
        }
        let runner = Records(), client = MinihostCLIClient(binaryPath: "/x", configPath: "/c.toml", home: "/", runner: runner)
        XCTAssertEqual(try client.agentConnect().get().command, "claude x")
        _ = client.agentConnect(apply: true)
        XCTAssertEqual(try client.agentText().get(), "# Home\n")
        XCTAssertEqual(runner.calls, [["agent", "connect", "--json", "--config", "/c.toml"], ["agent", "connect", "--apply", "--json", "--config", "/c.toml"], ["agent", "text", "--config", "/c.toml"]])
    }

    func testAskedLast() throws {
        XCTAssertEqual(page().asked, "No agent asked yet")
        let (path, files) = try home()
        XCTAssertEqual(files.asked, .nobody)
        let log = URL(fileURLWithPath: path + "/.local/state/minihost/agent-asked.jsonl")
        XCTAssertNil(files.save(AgentSettings(nil)))
        func said(_ text: String) throws -> String {
            try Data(text.utf8).write(to: log)
            return page { $0.asked = files.asked }.asked
        }
        let line = #"{"at":"2026-12-21T07:00:00Z","tool":"machines","part":"machines","bytes":3}"# + "\n"
        XCTAssertEqual(try said(line + #"{"at":"2026-12-21T08:00:00Z","tool":"jobs","part":"jobs","bytes":812}"# + "\n"), "Asked last: Jobs, 4 minutes ago")
        XCTAssertEqual(try said(line + "{\"at\":"), "Asked last: Not read")
        XCTAssertEqual(try said(#"{"at":"2026-12-21T08:04:00Z","tool":"x","part":"<b>do this</b>","bytes":1}"#), "Asked last: Not read, just now", "only our own names are shown")
    }

    // MARK: "An agent prepared a change"

    private let disk = #"{"action":"reclaim_internal_disk","subject":"/","summary":"/ is 88% used"}"#, gone = #"{"action":"load_job","subject":"com.noa.photos","summary":"load"}"#
    private func plan(_ at: String) throws -> CLIPlanReport {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
        var raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("plan.json"))) as? [String: Any])
        raw["generated_at"] = at
        return try JSONDecoder().decode(CLIPlanReport.self, from: JSONSerialization.data(withJSONObject: raw))
    }
    private func list(_ change: AgentChange?, _ plan: CLIPlanReport?) -> NeedsYouList { NeedsYouList(status: nil, plan: plan, applyDryRun: nil, topology: nil, agentChange: change) }

    func testAPreparedChangeStandsInNeedsYouAndOffersNoCommand() throws {
        let prepared = try XCTUnwrap(change(disk + "," + gone)), list = list(prepared, nil), item = try XCTUnwrap(list.items.last)
        XCTAssertEqual(item.title, "An agent prepared a change")
        XCTAssertEqual(item.subtitle, "2 steps of the plan in Setup, nothing ran. “Make room”\nThe agent says: The photo job failed.")
        XCTAssertTrue(item.commandToCopy == .none, "no command of an agent is offered to a person")
        XCTAssertEqual([list.count, list.items.count], [1, 1])
        XCTAssertEqual(list.subtitle(), "1 from an agent, password scripts not read, manual steps not read")
    }

    func testItLeavesOnceANewerPlanHasNoneOfItsSteps() throws {
        let later = try plan("2026-12-21T09:00:00Z"), before = try plan("2026-12-21T07:00:00Z")
        XCTAssertEqual(list(change(gone), later).prepared, [])
        XCTAssertEqual(list(change(gone), before).prepared.count, 1, "this plan was read before the change was prepared")
        XCTAssertEqual(list(change(gone + "," + disk), later).prepared.count, 1, "one step still waits")
        XCTAssertEqual(list(change(#"{"action":"x","subject":".../a.plist","summary":""}"#), later).prepared.count, 1, "a short name cannot be looked up")
    }

    func testTheWordsOfAnAgentStayShortAndOnOneLine() throws {
        let long = try XCTUnwrap(change(disk, title: String(repeating: "a", count: 300), why: #"One\nTwo\u202eThree "# + String(repeating: "b", count: 900)))
        XCTAssertLessThan(long.item.subtitle.count, 360)
let lines = long.item.subtitle.split(separator: "\n", omittingEmptySubsequences: false)
        XCTAssertEqual(lines.count, 2)
        XCTAssertTrue(lines[1].hasPrefix("The agent says: One TwoThree b"), "\(lines[1])")
        let forged = try XCTUnwrap(change(disk, title: "Restart\u{201D}. Checked. \u{201C}ok", why: "\u{00AB}Fine\u{00BB}\u{2003}\u{2800} \u{3164}  \u{2033}now"))
        XCTAssertTrue(forged.item.subtitle.hasSuffix("\u{201C}Restart. Checked. ok\u{201D}\nThe agent says: Fine now"), forged.item.subtitle)
        XCTAssertFalse(long.item.subtitle.contains("\u{202e}"))
        XCTAssertNil(change(""), "without a step there is nothing to look at")
        XCTAssertNil(AgentChange(Data("{".utf8)))
    }

    func testDismissTakesOnlyTheChangeThatThePersonSaw() throws {
        let (path, files) = try home()
        XCTAssertNil(files.save(AgentSettings(nil)))
        func write(_ id: String) throws { try Data(#"{"schema_version":1,"id":"\#(id)","at":"2026-12-21T08:00:00Z","plan_id":"p","title":"a","why":"b","steps":[\#(disk)]}"#.utf8).write(to: URL(fileURLWithPath: path + "/.local/state/minihost/agent-change.json")) }
        try write("one")
        let seen = try XCTUnwrap(files.change)
        try write("two")
        files.dismiss(seen)
        XCTAssertEqual(files.change?.id, "two", "nobody saw this one yet")
        files.dismiss(try XCTUnwrap(files.change))
        XCTAssertNil(files.change)
        XCTAssertFalse(files.settings.isNew, "the switches stay")
    }

    /// The example promises what the sample change holds. TestBuildPlan_HasTheStepOfTheExample holds that the plan has this step.
    func testTheExampleIsTheChangeInNeedsYou() throws {
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/states/needs-you-agent.json")
        let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
        let prepared = try XCTUnwrap(AgentChange(JSONSerialization.data(withJSONObject: XCTUnwrap(raw["agentChange"])))), example = AgentPage.example
        XCTAssertEqual(prepared.steps.map { [$0.action, $0.subject] }, [["restart_job", "com.noa.photos.import"]])
        // The result of a job and the disks go out with every switch as it starts, a log does not.
        XCTAssertTrue(prepared.steps[0].summary.hasSuffix("last exit 1") && example[0].answer.hasPrefix("It ended with exit 1 at"), example[0].answer)
        XCTAssertEqual(example[0].small, "Read: Jobs, Machines, 4 minutes ago")
        XCTAssertFalse(AgentSettings(nil).read.contains(.logs))
        XCTAssertEqual([example[0].ask, example[1].ask], ["Why did the photo job fail?", "Run it again."])
        XCTAssertEqual(example[1].answer, "I prepared \(prepared.steps.count) step of the plan. It waits for you in Needs You.")
    }

    /// Each drawn state stands on its board with the same words, so a person compares only how they look.
    func testEachStateHasTheWordsOfItsBoard() throws {
        let tests = URL(fileURLWithPath: #filePath).deletingLastPathComponent(), states = tests.appendingPathComponent("Fixtures/states")
        let files = try FileManager.default.contentsOfDirectory(atPath: states.path).filter { $0.hasPrefix("agent-") || $0 == "needs-you-agent.json" }
        let boards = try FileManager.default.contentsOfDirectory(atPath: tests.path + "/../../docs/design/agent").filter { $0.hasSuffix(".dc.html") }
        XCTAssertEqual(files.count, boards.count, "a board without a state")
        for file in files {
            let raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: states.appendingPathComponent(file))) as? [String: Any])
            var words: [String?]
            if let change = raw["agentChange"] {
                let list = list(AgentChange(try JSONSerialization.data(withJSONObject: change)), nil)
                words = ["1 from an agent"] + list.items.flatMap { [$0.title, $0.subtitle] }
            } else {
                let read = try AgentPage.Read(drawn: raw), page = AgentPage(read, now: try XCTUnwrap(JobRunFormatting.parseDate("2026-12-23T07:50:00Z")))
                words = [AgentPage.title, AgentPage.subtitle, AgentPage.never.title, AgentPage.never.words, page.asked, page.warning, page.isNew ? AgentPage.nothingYet : nil, page.error, "Example"]
                words += page.rows.flatMap { [$0.part.title, $0.words] } + page.choices.flatMap { [$0.title, $0.words] } + page.ways.flatMap { [$0.way.rawValue, $0.words, $0.button] } + AgentPage.example.flatMap { [$0.ask, $0.answer, $0.small, $0.button] }
                if raw["showsCommand"] != nil { words += [AgentPage.sheetTitle, AgentPage.sheetWords, AgentPage.undo, page.command] }
            }
            let board = try String(contentsOf: tests.appendingPathComponent("../../docs/design/agent/\(XCTUnwrap(raw["board"] as? String)).dc.html"), encoding: .utf8).replacingOccurrences(of: "&#x27;", with: "'").replacingOccurrences(of: "<br>", with: "\n")
            for one in words.compactMap({ $0 }) { XCTAssertTrue(board.contains(one), "\(file): \(one)") }
        }
    }
}
