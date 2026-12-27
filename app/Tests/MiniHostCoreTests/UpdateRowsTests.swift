import Foundation
@testable import MiniHostCore
import XCTest

final class UpdateRowsTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!

    private func object(_ path: String) throws -> [String: Any] { try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(path))) as? [String: Any]) }

    private func home(_ changes: [String: Any]? = [:]) throws -> ThingsHome {
        var home = ThingsHome()
        guard let changes else { return home }
        let answer = try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: object("noa/copies.json").merging(changes) { $1 }))
        home.take(.success(CLIResponse(value: answer, exitCode: 0)), of: .copies, now: now)
        return home
    }

    /// The words of one picture: the state file, with the readers of its scene and what was pressed.
    private func page(_ state: String) throws -> UpdateRows {
        let raw = try object("states/\(state).json"), press = raw["press"] as? String
        var home = try home(raw["things"] as? String == "first" ? nil : raw["copies"] as? [String: Any] ?? [:])
        if press != nil { home.want([.copies]) }
        if press == "stop" { home.tracks[.copies, default: ThingsTrack()].end(ReadPace.stopped); home.wanted = [] }
        let doctor = try object("doctor.json").merging(XCTUnwrap(raw["doctor"] as? [String: Any])) { $1 }
        return try UpdateRows(home: home, told: ThingsTold(hasLookedAround: press != nil), doctor: JSONDecoder().decode(CLIDoctorReport.self, from: JSONSerialization.data(withJSONObject: doctor)), now: now)
    }

    private func update(_ id: String, _ name: String, group: String?) -> [String: Any] {
        ["id": "update:\(id):\(name)", "kind": "update", "name": name, "facts": (group.map { [["name": "group", "value": $0, "sure": "guess", "source": "x", "at": "x", "max_age_ns": 0]] } ?? []) as [[String: Any]]]
    }

    private func rows(_ things: [[String: Any]], gaps: [[String: String]] = [], doctor: CLIDoctorReport? = nil) throws -> UpdateRows {
        try UpdateRows(home: home(["things": things, "gaps": gaps]), told: ThingsTold(), doctor: doctor, now: now)
    }

    func testTheThreeGroupsOfNoa() throws {
        let page = try page("setup-updates"), clock = HumanNaming.clock(now)
        XCTAssertEqual(page.headline, "5 updates, 1 leftover. Looked at \(clock)")
        XCTAssertNil(page.notice)
        XCTAssertEqual(page.columns.map(\.group.title), ["Safe now", "Read first", "Needs a restart"])
        XCTAssertEqual(page.columns.map { $0.rows.map { "\($0.title): \($0.words)" } }, [
            ["Caddy: From 2.10.0 to 2.10.2", "restic: From 0.18.0 to 0.18.1"], ["Docker: From 4.54.0 to 4.55.0", "Ollama: From 0.13.5 to 0.14.0"], ["macOS 27.4: This Mac"],
        ])
        XCTAssertEqual(page.commands, ["brew upgrade --formula caddy restic"])
        XCTAssertEqual(page.missed, [], "what is true on every Mac is not said on a full page")
        XCTAssertEqual(page.leftovers.map(\.words), ["com.example.oldvpn.plist.prev in /Library/LaunchDaemons"])
    }

    func testThePackageOfARowIsForItsPicture() throws {
        let page = try rows([update("brew", "postgresql@17", group: nil), update("cask", "claude-code", group: nil), update("macos", "macOS", group: nil), update("brew", "jq", group: nil), update("brew", "fd", group: nil)])
        XCTAssertEqual(page.columns.flatMap(\.rows).map { "\($0.title): \($0.package)" }, ["Claude Code: claude-code", "Homebrew tools: Homebrew", "macOS: ", "PostgreSQL 17: postgresql"])
    }

    func testTheStatesWithoutAFreshList() throws {
        let clock = HumanNaming.clock(now - 3 * 3600)
        let expected: [(String, String, String, UpdateRows.Press)] = [
            ("setup-updates-invite", "Updates are not read yet", "Updates are not read yet.", .lookAround), ("setup-updates-looking", "Looking around. Nothing is changed", "Looking...", .stop),
            ("setup-updates-stopped", "Updates are not read", "Mini Host could not read the updates.", .tryAgain), ("setup-updates-none", "No update found. Looked at \(HumanNaming.clock(now))", "No update was found.", .lookAgain),
            ("setup-updates-old", "The updates are from \(clock), 3 hours old, 1 leftover", "Mini Host looks again now.", .stop),
        ]
        for (state, headline, lead, press) in expected {
            let page = try page(state)
            XCTAssertEqual(page.headline, headline, state)
            XCTAssertEqual(page.notice?.lead, lead, state)
            XCTAssertEqual(page.notice?.press, press, state)
            XCTAssertEqual(page.columns.isEmpty, state != "setup-updates-old", state)
        }
        let none = { (gaps: [[String: String]]) in try self.rows([], gaps: gaps).notice?.text.hasPrefix("Homebrew and macOS know of none.") }
        XCTAssertEqual(try none([]), true)
        XCTAssertEqual(try none([["what": "Pinned in Homebrew: 2", "why": "x"]]), false, "Homebrew knows of the pinned ones")
        XCTAssertEqual(try page("setup-updates-none").missed.count, 3, "none found is not the same as all is new")
        var broken = try home()
        broken.tracks[.copies]?.end(CLIError("x", kind: .timedOut))
        let page = UpdateRows(home: broken, told: ThingsTold(), doctor: nil, now: now)
        XCTAssertTrue(page.isOld)
        XCTAssertEqual(page.notice, .init(kind: .old, lead: "The latest check timed out.", text: "", press: .lookAgain))
        // One reader: a page of updates is never "one of several failed" and never "only this Mac".
        XCTAssertEqual(PageState.updatesNeeds, [.copies])
        broken = ThingsHome()
        broken.tracks[.copies] = ThingsTrack()
        broken.tracks[.copies]?.end(CLIError("x", kind: .missing))
        XCTAssertEqual(UpdateRows(home: broken, told: ThingsTold(), doctor: nil, now: now).notice?.text, "Mini Host cannot find its helper.")
    }

    func testNoneAndNotReadAreTwoThings() throws {
        let page = try page("setup-updates-lost")
        XCTAssertEqual(page.columns.map(\.emptyWord), ["Not read", "Not read", "None"])
        XCTAssertEqual(page.headline, "Not every update could be read. Looked at \(HumanNaming.clock(now))")
        XCTAssertEqual(page.missed.map(\.what), ["Updates of Homebrew"])
        XCTAssertNil(page.notice, "it never says that nothing was found")
        let part = try rows([update("brew", "caddy", group: "safe")], gaps: [["what": "Updates of macOS", "why": "x"]])
        XCTAssertEqual(part.columns.map(\.emptyWord), ["None", "Not read", "Not read"])
        XCTAssertTrue(part.headline.hasPrefix("At least 1 update."), part.headline)
    }

    func testTheGapsAreNamedAsInTheReader() throws {
        let reader = try String(contentsOf: folder.appendingPathComponent("../../../../internal/things/copies/copies.go").standardizedFileURL, encoding: .utf8)
        for words in UpdateRows.losses + UpdateRows.lessKnown + UpdateRows.always { XCTAssertTrue(reader.contains("\"\(words)"), words) }
    }

    func testManyUpdatesStayCalm() throws {
        let many = (1 ... 150).map { update("brew", "tool-\($0)", group: $0 <= 60 ? "safe" : "read_first") }
        let page = try rows(many + [update("brew", "postgresql@17", group: "safe"), update("cask", "drawer", group: "safe"), update("cask", "maps", group: nil), update("cask", "notes", group: "new word"), update("macos", "Safari", group: "read_first")])
        XCTAssertTrue(page.headline.hasPrefix("155 updates."), page.headline)
        XCTAssertEqual(page.columns.map { $0.rows.map(\.title) }, [["drawer", "Homebrew tools", "PostgreSQL 17"], ["Homebrew apps", "Homebrew tools", "Safari"], []], "no group that the app knows: read first")
        XCTAssertEqual(page.columns[1].rows.map(\.words), ["2 of them", "90 of them", "This Mac"])
        XCTAssertEqual(page.columns.flatMap(\.rows).reduce(0) { $0 + max(1, $1.names.count) }, 155, "each one is there, by name")
        XCTAssertEqual(page.commands.map { $0.split(separator: " ").count }, [3 + 61, 3 + 1])
    }

    func testAnOpenRowListsTwelveNamesAndCopiesAll() throws {
        let page = try page("setup-updates-open"), tools = try XCTUnwrap(page.columns[0].rows.first { $0.id == "Homebrew tools" })
        XCTAssertEqual(tools.words, "155 of them")
        XCTAssertEqual(tools.listed, ["abseil", "aom", "ast-grep", "bash", "bat", "boost", "brotli", "btop", "c-ares", "cairo", "certifi", "cmake"])
        XCTAssertEqual(tools.more, "and 143 more")
        XCTAssertEqual(tools.copied.components(separatedBy: ", ").count, 155)
        let opened = try XCTUnwrap(object("states/setup-updates-open.json")["opened"] as? [String])
        XCTAssertEqual(opened, ["\(page.columns[0].group.rawValue) \(tools.id)"], "the picture opens this row")
        XCTAssertEqual(page.columns[1].rows.first { $0.id == "Homebrew tools" }?.words, "3 of them", "the same name in another group is another row")
        let count = { (many: Int) in try self.rows((1 ... many).map { self.update("brew", "tool-\($0)", group: "safe") }).columns[0].rows[0] }
        XCTAssertNil(try count(12).more, "all twelve are listed")
        XCTAssertEqual(try count(13).more, "and 1 more")
        let bad = try rows(["a\nrm -rf x", "b\r\u{2028}c"].map { update("brew", $0, group: "safe") }).columns[0].rows[0]
        XCTAssertNil(bad.copied.rangeOfCharacter(from: .newlines), "a pasted line break would run what stands before it")
    }

    func testACommandHoldsOnlyPlainNames() throws {
        let bad = ["a; rm -rf ~", "$(id)", "`id`", "--force", "-f", "a b", "a\nb", "a\n", "../x", "a/b/c/d", "/a", "a|b", "Größe", "", "a'b", "a..", String(repeating: "a", count: 81)]
        for name in bad { XCTAssertFalse(UpdateRows.isPlain(name), name) }
        for name in ["caddy", "postgresql@17", "gtk+3", "hashicorp/tap/terraform", "font-fira_code.nerd", "7zip"] { XCTAssertTrue(UpdateRows.isPlain(name), name) }
        let page = try rows(["caddy", "a; rm -rf ~", "$(id)"].map { update("brew", $0, group: "safe") } + [update("brew", "ollama", group: "read_first"), update("macos", "macos", group: "safe")])
        XCTAssertEqual(page.commands, ["brew upgrade --formula caddy"])
        XCTAssertEqual(page.leftOut, 2)
    }

    func testLeaveItHidesOnlyThatLeftover() throws {
        let doctor = try JSONDecoder().decode(CLIDoctorReport.self, from: Data(contentsOf: folder.appendingPathComponent("doctor-login-items.json")))
        let both = try rows([], doctor: doctor).leftovers
        XCTAssertEqual(both.count, 2)
        var told = ThingsTold()
        UpdateRows.leave(both[0], in: &told)
        XCTAssertEqual(try UpdateRows(home: home(), told: told, doctor: doctor, now: now).leftovers, [both[1]])
        XCTAssertEqual(try rows([]).leftovers, [], "before doctor answered nothing is claimed")
    }
}
