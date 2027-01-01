import Foundation
@testable import MiniHostCore
import XCTest

/// The page Apps, my machines and the words of the sheet Add Machine.
final class AppsTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!

    private func read<T: Decodable>(_ name: String, _ change: (inout [String: Any]) -> Void = { _ in }) throws -> T {
        var whole = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any])
        change(&whole)
        return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole))
    }

    private func home(_ file: String = "found.json") throws -> ThingsHome {
        var home = ThingsHome()
        home.take(.success(CLIResponse(value: try read("noa/" + file) as ThingsReport, exitCode: 0)), of: .found, now: now)
        return home
    }

    private func page(_ added: CLIAdded? = nil, newPorts: Set<Int> = [], failed: Bool = false) throws -> AppsPage {
        let status: CLIStatusSnapshot = try read("status.json")
        return AppsPage(try read("apps.json") as CLIApps, added: added, jobs: status.groups.flatMap(\.rows), newPorts: newPorts, macName: "Studio mini", now: now)
    }

    // MARK: - the page Apps

    func testTheAnswerOfTheCommandFillsThePage() throws {
        let page = try page()
        XCTAssertEqual(page.rows.count, 9)
        XCTAssertEqual(page.subtitle, "9 apps on Studio mini")
        XCTAssertEqual(Set(page.rows.map(\.id)).count, 9)
        let ollama = try XCTUnwrap(page.rows.first { $0.name == "Ollama" })
        XCTAssertEqual(ollama.port?.isAtHome, true)
        XCTAssertEqual(ollama.word, "Running")
        XCTAssertFalse(ollama.children.isEmpty, "its programs")
    }

    func testANewPortAsksForALook() throws {
        XCTAssertEqual(try page().needLook, [])
        let look = try page(newPorts: [11434, 2342]).needLook
        XCTAssertEqual(look.map(\.name), ["Ollama"], "port 2342 answers only on this Mac")
        XCTAssertEqual(look.first?.word, "New open port")
    }

    /// The owner's own scripts choose what `status` lists, so `apps` can name a job that the app does not know.
    func testAJobThatNobodyKnowsBreaksNothing() throws {
        let apps: CLIApps = try read("apps.json") { whole in
            var all = whole["apps"] as? [[String: Any]] ?? []
            all[0]["jobs"] = ["user:nobody.knows"]
            whole["apps"] = all
        }
        let page = AppsPage(apps, added: nil, jobs: [], macName: "Mac", now: now)
        XCTAssertEqual(page.rows.count, 9)
        XCTAssertFalse(page.rows[0].children.contains { if case .job = $0.kind { true } else { false } })
    }

    func testTheLargestStandsFirstAndTheNameGoesByTheAlphabet() throws {
        let rows = try page().rows
        XCTAssertEqual(AppsPage.sorted(rows, by: .memory).first?.name, "Ollama")
        XCTAssertEqual(AppsPage.sorted(rows, by: .cpu).first?.name, "Runnerpool")
        let names = AppsPage.sorted(rows, by: .name).map(\.name)
        XCTAssertEqual(names, names.sorted { $0.localizedStandardCompare($1) == .orderedAscending })
        for order in AppsPage.Order.allCases { XCTAssertEqual(AppsPage.sorted(rows, by: order).count, rows.count) }
    }

    /// The Go test of `minihost added` writes this file, so the app reads what the tool really says.
    func testTheAnswerOfTheToolIsRead() throws {
        let added: CLIAdded = try read("added-tool.json")
        XCTAssertEqual(added.machines.map(\.name), ["Noa's MacBook Air", "Osaka"])
        XCTAssertTrue(added.machines.allSatisfy { (machine: CLIAdded.Machine) in machine.isUp && machine.trouble == nil })
        XCTAssertEqual(added.machines.map { AddMachine.found($0) }, ["1 app, 1 job, disk 52% full", "1 app, 1 job, disk 38% full"])
        XCTAssertEqual(added.machines.flatMap { $0.jobs ?? [] }.map(\.shownName), ["Photo sync", "Backup receiver"])
        XCTAssertEqual(added.machines.first?.machine?.cores, 8)
        XCTAssertEqual(try page(added).machines.count, 3)
    }

    func testAnotherMachineHasItsOwnGroup() throws {
        let page = try page(try read("added.json") as CLIAdded)
        XCTAssertEqual(page.machines.map(\.name), ["Studio mini", "home-hub"])
        XCTAssertTrue(page.subtitle.hasSuffix("on 2 machines"))
    }

    // MARK: - my machines

    private func machines(_ told: ThingsTold = ThingsTold(hasLookedAround: true), added: CLIAdded? = nil, file: String = "found.json") throws -> MyMachines {
        MyMachines(home: try home(file), told: told, nodes: NodeJobs(nil, nil, now: now), apps: try read("apps.json"), added: added, disk: 88, now: now)
    }

    func testThisMacIsAlwaysThere() throws {
        let none = MyMachines(home: ThingsHome(), told: ThingsTold(), nodes: NodeJobs(nil, nil, now: now), apps: nil, added: nil, disk: nil, now: now)
        XCTAssertEqual(none.mine.map(\.id), [Thing.thisMac])
        let mine = try machines().mine
        XCTAssertTrue(try XCTUnwrap(mine.first).isThisMac)
        XCTAssertEqual(mine.first?.load?.diskUsedPct, 88)
    }

    func testAnUnknownComputerIsNotMineUntilThePersonSaysIt() throws {
        let before = try machines(), new = try XCTUnwrap(before.new.first)
        XCTAssertFalse(before.mine.contains { $0.id == new.id })
        var told = ThingsTold(hasLookedAround: true)
        told.things[new.id] = .init(isMine: true)
        XCTAssertTrue(try machines(told).mine.contains { $0.id == new.id })
        told.things[new.id] = .init(isMine: false)
        let after = try machines(told)
        XCTAssertEqual(after.hidden.map(\.id), [new.id])
        XCTAssertFalse(after.mine.contains { $0.id == new.id } || after.new.contains { $0.id == new.id })
    }

    /// It was seen at home, and it was added: one machine, so one row.
    func testAnAddedMachineStandsOnlyOnce() throws {
        let seen = try XCTUnwrap(machines().mine.first { !$0.isThisMac && $0.canConnect })
        let added: CLIAdded = try read("added.json") { whole in
            var all = whole["machines"] as? [[String: Any]] ?? []
            all[0]["name"] = seen.name
            whole["machines"] = all
        }
        let mine = try machines(added: added).mine
        XCTAssertEqual(mine.filter { $0.name == seen.name }.map(\.source), [.added("home-hub")])
        XCTAssertEqual(mine.count, try machines().mine.count)
    }

    func testAPowerSupplyIsNoMachine() throws {
        for file in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/noa") where file.hasPrefix("found") {
            XCTAssertFalse(try machines(file: file).mine.contains { $0.sign == .ups }, file)
        }
    }

    // MARK: - Add Machine

    /// The command goes to a shell and to ssh. Nothing that a person types may become an option or a second command.
    func testOnlyAPlainAddressBecomesACommand() {
        for good in ["noa@kitchen-mac", "kitchen.local", "noa@192.0.2.10:2222", "server.example", "noa_2@host", "noa@[::1]:22"] { XCTAssertTrue(AddMachine.isPlain(good), good) }
        for bad in ["", "-oProxyCommand=x", "noa@-oProxyCommand=x", "a b", "a;b", "$(id)", "`id`", "a'b", "a\nb", "@host", "noa@", "a|b", String(repeating: "a", count: 300)] { XCTAssertFalse(AddMachine.isPlain(bad), bad) }
        XCTAssertEqual(AddMachine.target(user: "noa", host: "sam@host"), "sam@host", "a name in the address counts")
        XCTAssertEqual(AddMachine.command("noa@host", name: "Sam's $(id)", helper: nil), #"minihost add 'noa@host' --name 'Sam'\''s $(id)'"#)
        XCTAssertFalse(AddMachine.command("noa@host", name: "", helper: nil).contains("--name"))
    }

    func testEveryStateOfTheCommandHasWords() {
        for state in ["other", "no_name", "no_answer", "no_ssh", "barred", "no_key", "refused", "host_changed", "script_gone", "script_changed", "script_old", "not_held", "of a newer command"] {
            let trouble = AddMachine.trouble(CLIAddAnswer(state: state), name: "kitchen")
            if state == "other" { continue }
            XCTAssertFalse(trouble?.title.isEmpty ?? true, state)
            XCTAssertFalse(trouble?.text.isEmpty ?? true, state)
        }
        XCTAssertNil(AddMachine.trouble(CLIAddAnswer(state: "ready"), name: "kitchen"))
        XCTAssertEqual(AddMachine.trouble(CLIAddAnswer(state: "host_changed"), name: "kitchen")?.showsCommand, false, "never told to add it again blindly")
    }

    func testWhatWasFoundIsOneLine() throws {
        let added: CLIAdded = try read("added.json")
        XCTAssertEqual(AddMachine.found(added.machines.first), "2 apps, 1 job, disk 61% full")
        XCTAssertEqual(AddMachine.found(nil), "")
    }
}
