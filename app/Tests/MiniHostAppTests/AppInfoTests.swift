import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

final class AppInfoTests: XCTestCase {
    private func home() throws -> String {
        let path = FileManager.default.temporaryDirectory.appendingPathComponent("mh-info-\(UUID().uuidString)").path
        try FileManager.default.createDirectory(atPath: path, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        return path
    }

    private func preferences() throws -> AppPreferences {
        let name = "mh-test-\(UUID().uuidString)"
        addTeardownBlock { UserDefaults.standard.removePersistentDomain(forName: name) }
        return AppPreferences(try XCTUnwrap(UserDefaults(suiteName: name)))
    }

    func testTheVersionOfTheCLIIsShort() throws {
        func report(_ version: String) -> CLIVersionReport { CLIVersionReport(schemaVersion: 2, version: version, configPath: nil, configFound: nil) }
        XCTAssertTrue(report("20261221.120000-07515b2a3").shortText.hasSuffix("Dec 2026, 07515b2a3"))
        XCTAssertEqual(report("unknown").shortText, "Unknown build")
        let old = try JSONDecoder().decode(CLIVersionReport.self, from: Data(#"{"schema_version":2,"version":"unknown"}"#.utf8))
        XCTAssertNil(old.configFound, "an older CLI does not say it, and that is not missing")
    }

    @MainActor
    func testSettingsStayAndChangeTheAge() throws {
        let preferences = try preferences()
        XCTAssertTrue(preferences.showsProblemCount)
        XCTAssertEqual(preferences.readEvery, .minute)
        let store = HostStore(preferences: preferences)
        store.setReadEvery(.quarterHour)
        store.setShowsProblemCount(false)
        XCTAssertEqual(preferences.readEvery, .quarterHour)
        XCTAssertFalse(preferences.showsProblemCount)
        XCTAssertEqual(store.reads.maxAge(.status), 45 * 60, "numbers that are read each quarter hour are not old after five minutes")
        XCTAssertEqual(HostReads().maxAge(.status), 5 * 60)
        XCTAssertEqual(HostStore(preferences: preferences).readEvery, .quarterHour)
    }

    func testSettingsOfTheOldAppIDAreCopiedOnce() throws {
        let old = "mh-old-\(UUID().uuidString)", new = "mh-new-\(UUID().uuidString)"
        addTeardownBlock { for name in [old, new] { UserDefaults.standard.removePersistentDomain(forName: name) } }
        let before = try XCTUnwrap(UserDefaults(suiteName: old)), after = try XCTUnwrap(UserDefaults(suiteName: new))
        XCTAssertFalse(AppPreferences.takeOver(from: old, to: new, store: after), "nothing to copy")
        for (key, value) in ["hasNodes": true, "readEverySeconds": 300, "NSWindow Frame main": "1 2 3 4", "somethingElse": 1] as [String: Any] { before.set(value, forKey: key) }
        XCTAssertFalse(AppPreferences.takeOver(from: nil, to: new, store: after), "a build with the old id has nothing to copy")
        XCTAssertTrue(AppPreferences.takeOver(from: old, to: new, store: after))
        XCTAssertEqual(AppPreferences(after).hasNodes, true)
        XCTAssertEqual(AppPreferences(after).readEvery, .fiveMinutes)
        XCTAssertEqual(after.string(forKey: "NSWindow Frame main"), "1 2 3 4")
        XCTAssertNil(after.object(forKey: "somethingElse"))
        AppPreferences(after).readEvery = .quarterHour
        XCTAssertFalse(AppPreferences.takeOver(from: old, to: new, store: after), "only once")
        XCTAssertEqual(AppPreferences(after).readEvery, .quarterHour)
        XCTAssertEqual(AppPreferences(before).readEvery, .fiveMinutes, "the old settings are the undo")
    }

    func testTheLoginItemAnswersAScript() {
        var state = LoginItem.State.on, said: [String] = []
        func ask(_ word: String?) -> Int32 { LoginItem.answer(word, read: { state }, set: { state = $0 ? .on : .off }, say: { said.append($0) }) }
        XCTAssertEqual([ask("read"), ask("off"), ask("on")], [0, 0, 0])
        XCTAssertEqual(said, ["on", "off", "on"])
        XCTAssertEqual([ask(nil), ask("maybe")], [64, 64])
        XCTAssertEqual(state, .on, "an unknown word changes nothing")
        XCTAssertEqual(LoginItem.answer("off", read: { .on }, set: { _ in throw CocoaError(.featureUnsupported) }, say: { _ in }), 1)
        XCTAssertGreaterThan(LoginItem.flag.utf8.count, 15, "Swift hides a shorter text from grep")
    }

    func testChoosingAFileKeepsTheOtherLines() throws {
        let home = try home(), file = "\(home)/.config/minihost/config.toml"
        XCTAssertNoThrow(try HostSettingsFile.choose("/a/one.toml", home: home).get())
        XCTAssertEqual(try String(contentsOfFile: file, encoding: .utf8), "manifest_path = \"/a/one.toml\"\n")
        try "state_dir = \"/s\"\nmanifest_path = \"/a/one.toml\"\n".write(toFile: file, atomically: true, encoding: .utf8)
        XCTAssertNoThrow(try HostSettingsFile.choose("/a/tw\"o.toml", home: home).get())
        XCTAssertEqual(try String(contentsOfFile: file, encoding: .utf8), "manifest_path = \"/a/tw\\\"o.toml\"\nstate_dir = \"/s\"\n")
        XCTAssertThrowsError(try HostSettingsFile.choose("/a/notes.txt", home: home).get())
        let unreadable = Data([0xFF, 0xFE, 0xC0])
        try unreadable.write(to: URL(fileURLWithPath: file))
        XCTAssertThrowsError(try HostSettingsFile.choose("/a/one.toml", home: home).get())
        XCTAssertEqual(try Data(contentsOf: URL(fileURLWithPath: file)), unreadable, "a file that cannot be read is never written over")
    }

    func testTheSettingsFileSaysWhatIsWrong() {
        func problem(_ path: String?, _ found: Bool?, _ why: String? = nil, _ file: String? = nil) -> (word: String, text: String)? {
            CLIVersionReport(schemaVersion: 2, version: "x", configPath: path, configFound: found, configError: why, configErrorFile: file).settingsProblem
        }
        XCTAssertNil(problem("/etc/minihost.toml", true))
        XCTAssertNil(problem(nil, nil), "an older CLI does not say it")
        XCTAssertEqual(problem("/etc/minihost.toml", false, "missing")?.text, "minihost.toml is not in /etc. Setup and checks wait for it, jobs still run.")
        XCTAssertEqual(["missing", "not_readable", "not_valid", "pointer"].map { problem("/etc/minihost.toml", false, $0)?.word }, ["Missing", "Not readable", "Not valid", "Not valid"])
        XCTAssertEqual(problem("/etc/minihost.toml", false, "not_valid", "/etc/host-tools.toml")?.text.hasPrefix("host-tools.toml in /etc has a mistake in it."), true)
        XCTAssertEqual(problem("", false, "pointer")?.text.hasPrefix("~/.config/minihost/config.toml cannot be used."), true)
    }

    /// Answers `version` like the CLI: from config.toml in the home folder, or from --config.
    private struct FileCLI: CommandRunning {
        var knowsKeys = ["manifest_path", "state_dir"]
        func run(_: String, args: [String], home: String, timeout _: TimeInterval) -> CommandOutput {
            guard args.contains("version") else { return CommandOutput(exitCode: 2, stdout: "", stderr: "no") }
            var path = "/default/minihost.toml", why = "missing", keys: [String] = []
            for line in ((try? String(contentsOfFile: "\(home)/.config/minihost/config.toml", encoding: .utf8)) ?? "").split(separator: "\n") {
                let parts = line.split(separator: "=", maxSplits: 1).map { $0.trimmingCharacters(in: CharacterSet(charactersIn: " \"")) }
                keys.append(parts[0])
                if parts[0] == "manifest_path" { path = parts[1] }
            }
            if let index = args.firstIndex(of: "--config") { path = args[index + 1] }
            if !keys.allSatisfy(knowsKeys.contains) || Set(keys).count < keys.count { (path, why) = ("", "pointer") }
            if path.contains("bad") { why = "not_valid" }
            let found = path.contains("good")
            return CommandOutput(exitCode: 0, stdout: #"{"schema_version":2,"version":"x","config_path":"\#(path)","config_found":\#(found),"config_error":"\#(found ? "" : why)"}"#, stderr: "")
        }
    }

    @MainActor
    private func choose(_ path: String, config: String?, fixed: String? = nil) async throws -> (store: HostStore, config: String?) {
        let home = try home(), file = "\(home)/.config/minihost/config.toml"
        if let config {
            try FileManager.default.createDirectory(atPath: "\(home)/.config/minihost", withIntermediateDirectories: true)
            try config.write(toFile: file, atomically: true, encoding: .utf8)
        }
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: fixed, home: home, runner: FileCLI()), preferences: try preferences())
        store.chooseSettingsFile(path)
        for _ in 0 ..< 500 where store.isChoosingFile || store.isRefreshing { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertFalse(store.isChoosingFile)
        return (store, try? String(contentsOfFile: file, encoding: .utf8))
    }

    @MainActor
    func testAChoiceHoldsOnlyWhenTheCLITakesIt() async throws {
        let good = try await choose("/a/good.toml", config: "\"manifest_path\" = \"/a/old.toml\"\nstate_dir = \"/s\"\n")
        XCTAssertEqual(good.config, "manifest_path = \"/a/good.toml\"\nstate_dir = \"/s\"\n", "the quoted key is the same key")
        XCTAssertNil(good.store.settingsFileNote)
        XCTAssertEqual(good.store.cliVersion?.configPath, "/a/good.toml")

        let unknown = "color = \"blue\"\n"
        let refused = try await choose("/a/good.toml", config: unknown)
        XCTAssertEqual(refused.config, unknown, "the old file is back")
        XCTAssertEqual(refused.store.settingsFileNote, "~/.config/minihost/config.toml cannot be used. Nothing was changed.")

        let bad = try await choose("/a/bad.toml", config: nil)
        XCTAssertNil(bad.config, "there was no file before")
        XCTAssertEqual(bad.store.settingsFileNote, "bad.toml in /a has a mistake in it. Nothing was changed.")
        XCTAssertEqual(bad.store.cliVersion?.configPath, "/default/minihost.toml", "the page shows what the CLI reads now")

        let noTOML = try await choose("/a/notes.txt", config: nil)
        XCTAssertEqual(noTOML.store.settingsFileNote, "That is not a .toml file.", "the row says it, not a line on another page")
        XCTAssertNil(noTOML.store.notice)
    }

    @MainActor
    func testAFixedPathCannotBeChosen() async throws {
        let fixed = try await choose("/a/good.toml", config: nil, fixed: "/b/other.toml")
        XCTAssertTrue(fixed.store.isSettingsFileFixed)
        XCTAssertNil(fixed.config, "nothing is written when MINIHOST_CONFIG_PATH is stronger")
        let other = CLIVersionReport(schemaVersion: 2, version: "x", configPath: "/b/good.toml", configFound: true)
        XCTAssertEqual(HostSettingsFile.refusal(other, chosen: "/a/good.toml"), "The command line tool still reads another file.")
        XCTAssertNotNil(HostSettingsFile.refusal(nil, chosen: "/a/good.toml"))
    }

    func testPutBackLeavesTheWorkOfOthersAlone() throws {
        let home = try home(), file = "\(home)/.config/minihost/config.toml"
        let old = try HostSettingsFile.choose("/a/one.toml", home: home).get()
        try "state_dir = \"/new\"\n".write(toFile: file, atomically: true, encoding: .utf8)
        XCTAssertFalse(old.putBack())
        XCTAssertEqual(try String(contentsOfFile: file, encoding: .utf8), "state_dir = \"/new\"\n")
    }

    @MainActor
    func testTheLastVersionReadWins() async throws {
        let cli = HeldCLI()
        defer { cli.releaseAll() }
        func until(_ what: String, _ done: () -> Bool) async {
            for _ in 0 ..< 500 where !done() { try? await Task.sleep(nanoseconds: 10_000_000) }
            XCTAssertTrue(done(), what)
        }
        func answer(_ version: String) -> String { #"{"schema_version":2,"version":"\#(version)"}"# }
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), preferences: try preferences())
        store.readCLIVersion()
        await until("the first") { cli.count("version") == 1 }
        store.readCLIVersion()
        await until("the second") { cli.count("version") == 2 }
        cli.answer("version", nth: 1, answer("new"))
        await until("the new answer") { store.cliVersion?.version == "new" }
        cli.answer("version", nth: 0, answer("old"))
        try await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertEqual(store.cliVersion?.version, "new")
    }

    @MainActor
    func testARefreshReadsAMissingVersion() async throws {
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: try home(), runner: FileCLI()), preferences: try preferences())
        store.refreshAll()
        for _ in 0 ..< 500 where store.cliVersion == nil { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertEqual(store.cliVersion?.version, "x")
    }

    @MainActor
    func testTheLoginItemIsReadAgainInFront() throws {
        let store = HostStore(preferences: try preferences())
        store.loginState = .needsApproval
        store.readLogin = { .on }
        NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: nil)
        XCTAssertEqual(store.loginState, .on)
        XCTAssertEqual(LoginItem.text(.needsApproval, problem: "macOS said no: x"), "macOS waits for you to allow it. macOS said no: x")
        XCTAssertEqual(LoginItem.text(.on, problem: ""), "")
    }

    @MainActor
    func testTheArrowKeysGoOverEveryPage() throws {
        let store = HostStore(preferences: try preferences())
        store.selectedSection = .needsYou
        store.stepPage(1)
        XCTAssertEqual(store.footPage, .settings)
        store.stepPage(1)
        store.stepPage(1)
        XCTAssertEqual(store.footPage, .about, "it stops at the end")
        store.stepPage(-1)
        store.stepPage(-1)
        XCTAssertNil(store.footPage)
        XCTAssertEqual(store.selectedSection, .needsYou)
    }

    @MainActor
    func testCopyDetailsLeavesNoLineOnAnotherPage() throws {
        let store = HostStore(preferences: try preferences())
        store.pasteboard = NSPasteboard.withUniqueName()
        defer { store.pasteboard.releaseGlobally() }
        store.copyCommand("report", says: nil)
        XCTAssertEqual(store.pasteboard.string(forType: .string), "report")
        XCTAssertNil(store.notice)
    }

    func testTheNameOfTheMac() {
        XCTAssertEqual(["Mac mini (2024)", "MacBook Air (13-inch, M4, 2025)", "", nil].map(ThisMac.shortName), ["Mac mini", "MacBook Air", "This Mac", "This Mac"])
    }

    func testTheReportHasNoWordsOfTheErrors() {
        let error = CLIError("cannot read /Users/noa/secret at 100.1.2.3", exitCode: 4, kind: .badData)
        let text = ProblemReport.text(app: "1.0 (3)", cli: "x", system: "27.3.0", chip: "M4 Pro", errors: [.topology: error], silentProbes: 2)
        XCTAssertEqual(text, "Mini Host 1.0 (3)\nminihost x\nmacOS 27.3.0, M4 Pro\ntopology: badData, exit 4\n2 probes did not answer.")
        XCTAssertTrue(ProblemReport.text(app: "", cli: "", system: "", chip: "", errors: [:], silentProbes: 0).hasSuffix("No read failed."))
    }

    @MainActor
    func testAPageOfTheMacClosesSettings() throws {
        let store = HostStore(preferences: try preferences())
        store.footPage = .settings
        store.selectedSection = store.selectedSection
        XCTAssertNil(store.footPage, "a click on the page that was open before closes Settings too")
    }
}
