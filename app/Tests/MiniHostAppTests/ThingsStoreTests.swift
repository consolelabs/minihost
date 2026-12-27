import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

@MainActor
final class ThingsStoreTests: XCTestCase {
    private let cli = HeldCLI(), workspace = NotificationCenter()
    private let home = NSTemporaryDirectory() + "home-\(UUID().uuidString)"

    override func tearDown() async throws {
        await MainActor.run { cli.releaseAll() }
        try? FileManager.default.removeItem(atPath: home)
    }

    private func store() -> ThingsStore {
        let cli = cli
        return ThingsStore(client: MinihostCLIClient(configPath: nil, home: home, runner: cli), runner: { _ in cli }, workspace: workspace)
    }

    private func sample(_ name: String) throws -> String { try String(contentsOf: Samples.folder.appendingPathComponent("things/\(name).json"), encoding: .utf8) }

    private func wait(_ what: String, _ isTrue: () -> Bool) async throws {
        for _ in 0 ..< 2000 where !isTrue() { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(isTrue(), what)
    }

    func testThePagesOfTheHomeFitTheSmallestWindow() {
        let store = HostStore(client: MinihostCLIClient(home: home, runner: cli), things: store())
        for section in AppSection.pages {
            store.selectedSection = section
            XCTAssertLessThanOrEqual(NSHostingController(rootView: MainWindowView(store: store)).sizeThatFits(in: NSSize(width: 920, height: 620)).width, 920, section.title)
        }
        store.openRoutes()
        XCTAssertLessThanOrEqual(NSHostingController(rootView: MainWindowView(store: store)).sizeThatFits(in: NSSize(width: 920, height: 620)).width, 920, "All addresses")
    }

    /// HomeGroupsTests holds that there is no goal without a press on Linux too.
    func testTheCardsOfHomeOpenTheirPages() {
        let things = store(), host = HostStore(client: MinihostCLIClient(home: home, runner: cli), things: things)
        let client = MinihostCLIClient(configPath: nil, home: home, runner: cli), copy = CopyStore(client: client), agent = AgentStore(client: client)
        let view = HomeView(host: host, things: things, copy: copy, agent: agent)
        view.go(.copy)
        XCTAssertEqual(copy.place, .make)
        copy.close()
        view.go(.agent)
        XCTAssertTrue(agent.isOpen)
        XCTAssertNil(copy.place)
    }

    func testALinkOpensItsCardOnSetup() {
        let things = store(), wide = HostStore(client: MinihostCLIClient(home: home, runner: cli), things: things)
        XCTAssertTrue(things.openedCards.isEmpty, "closed at first")
        wide.openSetup(.storage)
        XCTAssertEqual(wide.selectedSection, .setup)
        XCTAssertEqual(things.openedCards, [.storage])
        XCTAssertEqual(things.linkedCard, .storage)
    }

    func testTheRoutesListOpensFromNetwork() throws {
        let wide = HostStore(client: MinihostCLIClient(home: home, runner: cli), things: store())
        wide.openRoutes()
        XCTAssertEqual(wide.selectedSection, .network)
        XCTAssertTrue(wide.showsRoutes)
        wide.search = "notes"
        wide.pickNode(nil)
        XCTAssertTrue(wide.showsRoutes, "another node keeps the list")
        wide.fleet = try JSONDecoder().decode(CLIFleetReport.self, from: Data(contentsOf: Samples.folder.appendingPathComponent("fleet.json")))
        wide.pickNode("air")
        XCTAssertEqual(wide.nodeJobs.other?.id, "air")
        XCTAssertEqual(wide.cover(wide.nodeJobs), .reading, "the list is about this Mac, and nobody read it yet")
        wide.tracks[.topology] = ReadTrack(error: CLIError("no answer"))
        XCTAssertEqual(wide.cover(wide.nodeJobs), .nothing, "the read failed, and nothing is there")
        // Back to Network, Open Network in the pane, and Network in the side.
        wide.selectedSection = .network
        XCTAssertFalse(wide.showsRoutes)
        XCTAssertNil(wide.cover(wide.nodeJobs), "a page of another node is not covered")
        XCTAssertEqual(wide.search, "")
        wide.openRoutes()
        wide.selectedSection = .home
        XCTAssertFalse(wide.showsRoutes)
    }

    func testBeforeLookAroundNothingReadsTheHome() async throws {
        let things = store(), store = HostStore(client: MinihostCLIClient(home: home, runner: cli), things: things)
        XCTAssertTrue(store.isBeforeFirstLook)
        store.startAtLaunch()
        try await wait("asks for the names") { cli.count("1ns") == 1 }
        XCTAssertEqual(store.menuSentence(things.home, told: things.told).text, "Nothing is read yet")
        XCTAssertEqual(cli.count(), 1, "no jobs, no map, no reader")

        store.lookAroundFirst()
        XCTAssertFalse(store.isBeforeFirstLook)
        XCTAssertEqual(store.selectedSection, .home)
        try await wait("the jobs, the map and the first reader") { cli.count("status") > 0 && cli.count("topology") > 0 && cli.count("--only") > 0 }
        XCTAssertEqual(store.menuSentence(things.home, told: things.told).text, "Looking...")
    }

    func testAReadRunsOnlyWhenThePersonAsks() async throws {
        let store = store()
        store.start()
        store.window = .open
        try await wait("asks for the names") { cli.count("things") == 1 }
        cli.answer("1ns", nth: 0, exit: 4, try sample("readers").replacingOccurrences(of: #""readers":["#, with: #""readers":[{"reader":"machines","ok":false,"took_ms":0},"#))
        try await wait("knows the new reader") { store.home.readers.first?.rawValue == "machines" }
        try await Task.sleep(nanoseconds: 1_200_000_000)
        XCTAssertEqual(cli.count("things"), 1, "no reader runs before Look Around")

        store.lookAround()
        XCTAssertTrue(store.told.hasLookedAround)
        try await wait("the first reader") { cli.count("--only", "machines") == 1 }
        XCTAssertEqual(cli.count("--only"), 1, "one start at a time")
        store.stop()
        XCTAssertEqual(store.home.wanted, [])
        cli.answer("--only", nth: 0, exit: 4, "{}")
        try await wait("the read has ended") { store.home.tracks[.init(rawValue: "machines")]?.track.isReading == false }
        XCTAssertEqual(cli.count("--only"), 1, "Stop ends what waits too")
    }

    func testOnlyTheOpenPageAsksForTheDevices() async throws {
        let store = store()
        store.start()
        store.window = .open
        try await wait("asks for the names") { cli.count("things") == 1 }
        XCTAssertEqual(cli.count("home-devices"), 0, "nobody opened the page")
        store.openDevices(DevicesLook(place: .points))
        store.readDevices()
        try await wait("asks the router") { cli.count("home-devices") == 1 }
        cli.answer("home-devices", nth: 0, try String(contentsOf: Samples.folder.appendingPathComponent("home-devices.json"), encoding: .utf8))
        try await wait("has the answer") { store.devices.answer != nil }
        store.devicesLook = nil
        store.openDevices(DevicesLook())
        XCTAssertFalse(store.devices.isReading, "one answer is good for a minute")
        XCTAssertEqual(cli.count("home-devices"), 1)

        // No file of the app gets a name that the person did not type.
        store.tell { $0.things["machine:this"] = .init(isMine: true) }
        try await wait("a file is there") { FileManager.default.fileExists(atPath: "\(home)/.local/state/minihost-app/told.json") }
        let files = try FileManager.default.subpathsOfDirectory(atPath: home).compactMap { try? String(contentsOfFile: "\(home)/\($0)", encoding: .utf8) }
        XCTAssertFalse(files.contains { $0.contains("Kids tablet") || $0.contains("00:00:5e:00:53") })
    }

    func testAnotherCopyThatHangsDoesNotFreezeThisOne() async throws {
        let store = store(), dir = home + "/.local/state/minihost-app"
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let other = open(dir + "/told.lock", O_CREAT | O_RDWR, 0o600), start = Date()
        XCTAssertEqual(flock(other, LOCK_EX), 0)
        store.lookAround()
        XCTAssertLessThan(Date().timeIntervalSince(start), 0.5)
        XCTAssertTrue(store.told.hasLookedAround)
        try await wait("the reason") { store.saveError?.message == "told.json cannot be locked" }
        close(other)
        store.tell { $0.things["nas"] = .init(isMine: false) }
        try await wait("the next one is saved") { store.saveError == nil }
        XCTAssertEqual(store.told.things["nas"]?.isMine, false)
    }

    func testAnAnswerIsKeptAndOneWithASleepInItIsNot() async throws {
        let first = store()
        first.start()
        try await wait("asks for the names") { cli.count("1ns") == 1 }
        cli.answer("1ns", nth: 0, exit: 4, try sample("readers").replacingOccurrences(of: #""reader":"(ports|inside|copies|use)""#, with: #""reader":"found""#, options: .regularExpression))
        try await wait("knows its readers") { first.home.readers.allSatisfy { $0 == .found } }
        first.lookAround()
        try await wait("found runs") { cli.count("--only", "found") == 1 }
        workspace.post(name: NSWorkspace.willSleepNotification, object: nil)
        cli.answer("found", nth: 0, try sample("found"))
        try await wait("found has ended") { first.home.tracks[.found]?.track.isReading == false }
        XCTAssertEqual(first.home.things, [])
        try await wait("found runs again") { cli.count("--only", "found") == 2 }
        cli.answer("found", nth: 1, try sample("found"))
        try await wait("the answer is there") { !first.home.things.isEmpty }
        XCTAssertNil(first.saveError)

        let second = store()
        XCTAssertTrue(second.told.hasLookedAround)
        XCTAssertEqual(second.home.things.map(\.name).contains("Attic"), true)

        // Damaged words are told and kept, and a file of a newer app stays.
        let dir = home + "/.local/state/minihost-app", newer = #"{"schema_version":2}"#
        try "{".write(toFile: dir + "/told.json", atomically: true, encoding: .utf8)
        XCTAssertEqual(store().saveError?.message, "told.json was damaged. It is kept as told.json.damaged")
        try newer.write(toFile: dir + "/things.json", atomically: true, encoding: .utf8)
        try "{".write(toFile: dir + "/ports.json", atomically: true, encoding: .utf8)
        let third = store()
        XCTAssertEqual(third.saveError?.message, "things.json is from a newer Mini Host")
        third.start()
        third.lookAround()
        try await wait("found runs once more") { cli.count("--only", "found") == 3 }
        cli.answer("found", nth: 2, try sample("found"))
        try await wait("the third has its answer") { !third.home.things.isEmpty }
        XCTAssertEqual(third.portsProblem, "ports.json was damaged. It is kept as ports.json.damaged", "no save clears it")
        XCTAssertEqual(try String(contentsOfFile: dir + "/things.json", encoding: .utf8), newer)
    }

    func testANewPortIsMarkedAndTheWordOfThePersonIsKept() async throws {
        let cli = cli, late = Date().timeIntervalSince(JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!)
        let make = { ThingsStore(client: MinihostCLIClient(configPath: nil, home: self.home, runner: cli), runner: { _ in cli }, workspace: self.workspace, clock: { Date() - late }) }
        let store = make(), host = HostStore(client: MinihostCLIClient(home: home, runner: cli), things: store)
        let id = PortID(program: "ollama", port: 11434, reach: "home"), all = try String(contentsOf: Samples.folder.appendingPathComponent("noa/ports.json"), encoding: .utf8)
        store.start()
        try await wait("asks for the names") { cli.count("1ns") == 1 }
        cli.answer("1ns", nth: 0, exit: 4, try sample("readers").replacingOccurrences(of: #""reader":"(found|inside|copies|use)""#, with: #""reader":"ports""#, options: .regularExpression))
        try await wait("knows its readers") { store.home.readers.allSatisfy { $0 == .ports } }
        store.measure(false)
        store.lookAround()
        try await wait("ports runs") { cli.count("--only", "ports") == 1 }
        cli.answer("ports", nth: 0, all.replacingOccurrences(of: "\"value\":\"home\"", with: "\"value\":\"this_mac\""))
        try await wait("the first look") { store.ports.hasLooked }
        XCTAssertEqual(host.attention.count(in: .network), 0)
        store.lookAround()
        try await wait("ports runs again") { cli.count("--only", "ports") == 2 }
        cli.answer("ports", nth: 1, all)
        try await wait("it is new") { store.ports.state(of: id) == .new }
        XCTAssertEqual(host.attention.count(in: .network), 2, "caddy too")
        store.changePorts { $0.say(isFine: true, id) }
        XCTAssertEqual(host.attention.count(in: .network), 1, "at once")
        try await wait("it is in the file") { make().ports.state(of: id) == .fine }
    }

    func testTheAppTakesTheSamples() async throws {
        let store = store(), use = MeasuredUse.folder(home: home)
        store.start()
        try await wait("asks for the names") { cli.count("1ns") == 1 }
        cli.answer("1ns", nth: 0, exit: 4, try sample("readers").replacingOccurrences(of: #""reader":"(ports|inside|copies|use)""#, with: #""reader":"found""#, options: .regularExpression))
        try await wait("knows its readers") { store.home.readers.allSatisfy { $0 == .found } }
        XCTAssertEqual(cli.count("sample"), 0, "nothing is measured before Look Around")
        store.lookAround()
        try await wait("found runs") { cli.count("--only", "found") == 1 }
        XCTAssertEqual(cli.count("sample"), 0, "one at a time")
        cli.answer("--only", nth: 0, try sample("found"))
        try await wait("then the first sample") { cli.count("things", "sample") == 1 }
        cli.answer("sample", nth: 0, #"{"schema_version":1,"stored":true,"gaps":[]}"#)
        try await wait("the sample has ended") { !store.home.sampling.isRunning }

        store.measure(false)
        workspace.post(name: NSWorkspace.didWakeNotification, object: nil)
        try FileManager.default.createDirectory(atPath: use, withIntermediateDirectories: true)
        try "x".write(toFile: use + "/2026-12-23.jsonl", atomically: true, encoding: .utf8)
        let error = await store.deleteMeasuredUse()
        XCTAssertNil(error)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: use), ["lock"])
        XCTAssertEqual(cli.count("sample"), 1, "off: no more samples, also after a sleep")
    }

    func testTheSwitchIsKept() throws {
        let name = "mh-test-\(UUID().uuidString)", preferences = AppPreferences(try XCTUnwrap(UserDefaults(suiteName: name)))
        defer { UserDefaults.standard.removePersistentDomain(forName: name) }
        let things = store()
        HostStore(client: MinihostCLIClient(home: home, runner: cli), preferences: preferences, things: things).setMeasuresUse(false)
        XCTAssertFalse(things.home.sampling.isOn)
        let next = store()
        _ = HostStore(client: MinihostCLIClient(home: home, runner: cli), preferences: preferences, things: next)
        XCTAssertFalse(next.home.sampling.isOn)
    }
}
