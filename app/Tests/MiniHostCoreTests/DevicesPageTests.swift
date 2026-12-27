import Foundation
@testable import MiniHostCore
import XCTest

/// "Devices at home", on the made-up home of Noa.
final class DevicesPageTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!
    private var told = ThingsTold()

    private func answer(of file: String = "home-devices", _ change: (inout [String: Any]) -> Void = { _ in }) throws -> CLIHomeDevices {
        var all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("\(file).json"))) as? [String: Any])
        change(&all)
        return try JSONDecoder().decode(CLIHomeDevices.self, from: JSONSerialization.data(withJSONObject: all))
    }

    /// The answer with one device changed.
    private func answer(_ name: String, _ change: (inout [String: Any]) -> Void) throws -> CLIHomeDevices {
        try answer { all in all["devices"] = (all["devices"] as? [[String: Any]] ?? []).map { one in var one = one; if one["name"] as? String == name { change(&one) }; return one } }
    }

    private func read(_ answers: Result<CLIHomeDevices, CLIError>...) -> DevicesRead {
        var read = DevicesRead()
        for answer in answers { read.take(answer, now: now) }
        return read
    }

    private func page(_ answer: CLIHomeDevices, _ look: DevicesLook = DevicesLook(), home: ThingsHome = ThingsHome()) -> DevicesPage { page(read(.success(answer)), look, home: home) }
    private func page(_ read: DevicesRead, _ look: DevicesLook = DevicesLook(), home: ThingsHome = ThingsHome()) -> DevicesPage { DevicesPage(read, told: told, home: home, look: look, now: now) }

    private func row(_ name: String, _ page: DevicesPage) throws -> DeviceRow { try XCTUnwrap(page.groups.flatMap(\.rows).first { $0.name == name }, name) }

    func testThePageHasOneGroupForEachPlace() throws {
        let page = try page(answer())
        XCTAssertEqual(page.subtitle, "38 on Wi-Fi now, 1 by cable, 4 more seen before")
        XCTAssertEqual(page.chips.map { "\($0.title) \($0.count)" }, ["All 39", "Upstairs 13", "Wi-Fi points 25", "Hall 5", "Kitchen 1", "Living Room 5", "Office 14", "By cable 1", "No name 5"])
        XCTAssertEqual(page.groups.map { "\($0.title), \($0.detail), \($0.rows.count)" }, ["Upstairs, Main router, 13", "Hall, Wi-Fi point, 5", "Kitchen, Wi-Fi point, 1", "Living Room, Wi-Fi point, 5", "Office, Wi-Fi point, 14", "By cable, , 1", "Seen before, 4, 4"])
        XCTAssertEqual(page.groups.map(\.isPale), [false, false, false, false, false, false, true])
        let hall = page.groups[1].rows
        XCTAssertEqual(hall.map(\.title), ["Hall iPad", "Hall light", "Hall speaker", "Kids tablet", "No name yet"], "those without a name stand last")
        XCTAssertEqual(hall.map(\.detail), ["Tablet, Apple", "Light, Xiaomi", "Speaker, Sonos", "Tablet, Samsung", "It hides who made it"])
        XCTAssertEqual(hall.map { "\($0.signal?.bars ?? 0) \($0.link)" }, ["3 5 GHz", "4 2.4 GHz", "4 5 GHz", "3 5 GHz", "2 5 GHz"])
        XCTAssertNil(page.panel)
        XCTAssertNil(page.cover)
    }

    func testAFilterAndASearchCutTheListDown() throws {
        let all = try answer()
        XCTAssertEqual(page(all, DevicesLook(place: .points)).groups.map(\.title), ["Hall", "Kitchen", "Living Room", "Office"])
        XCTAssertEqual(page(all, DevicesLook(place: .at("Kitchen"))).groups.map(\.title), ["Kitchen"])
        XCTAssertEqual(page(all, DevicesLook(place: .noName)).groups.flatMap(\.rows).count, 5)
        XCTAssertEqual(page(all, DevicesLook(search: " TV ")).groups.flatMap(\.rows).map(\.name), ["Living Room TV"])
        XCTAssertEqual(page(all, DevicesLook(search: "sonos")).groups.map(\.title), ["Hall", "Seen before"], "by its maker, and what is not here now too")
        XCTAssertEqual(page(all, DevicesLook(search: "zebra")).cover, .nothing("Nothing has this name. Try a kind, such as \"light\"."))
        XCTAssertEqual(page(all, DevicesLook(place: .at("Hall"), search: "x")).chips.count, 9, "the filters stay while the person types")
        XCTAssertEqual(page(all, DevicesLook(place: .at("Attic"))).cover, .nothing("No device is here now."), "a point that is gone")
    }

    func testTheKindIsAGuessFromTheNameAndTheMaker() {
        let cases: [(String, String, DeviceKind)] = [
            ("iPad mini", "Apple", .tablet), ("New mini", "Apple", .mac), ("New mini", "Samsung", .none), ("Stair light 1", "Xiaomi", .light), ("TV light", "", .light), ("Living-Room_TV", "Sony", .tv),
            ("atvremote", "", .none), ("Lampshade", "", .none), ("", "Roborock", .robot), ("", "Espressif", .none), ("", "Sony", .none), ("Fridge plug", "Tuya", .plug), ("Doorbell", "Xiaomi", .camera), ("Kitchen lights", "", .light), ("Ceiling fan", "Tuya", .fan), ("Fan heater", "", .fan), ("Fan light", "", .light), ("Water heater", "", .plug),
        ]
        for (name, maker, kind) in cases { XCTAssertEqual(DeviceKind(name: name, maker: maker), kind, "\(name) of \(maker)") }
        XCTAssertEqual(DeviceKind.allCases.filter { $0.sign == .any }, [.none], "each kind has a drawing")
        XCTAssertEqual([-50, -51, -58, -59, -66, -67].map { WiFiSignal($0).word }, ["Very good", "Good", "Good", "Fair", "Fair", "Weak"])
    }

    // MARK: What a real router says, on made-up devices

    func testAMakerHasAShortName() {
        let cases = [("Beijing Xiaomi Mobile Software Co., Ltd", "Xiaomi"), ("XIAOMI Communications Co Ltd", "Xiaomi"), ("Shanghai Imilab Technology Co., Ltd.", "Imilab"), ("Espressif Inc.", "Espressif"), ("Tuya Smart Inc.", "Tuya"), ("Apple, Inc.", "Apple"),
                     ("Samsung Electronics Co.,Ltd", "Samsung"), ("LG Electronics (Mobile Communications)", "LG"), ("TP-LINK TECHNOLOGIES CO.,LTD.", "TP-Link"), ("ASUSTek COMPUTER INC.", "ASUS"), ("Seiko Epson Corporation", "Epson"), ("Roborock", "Roborock"),
                     ("Hangzhou Noa Garden Technology Co., Ltd.", "Noa Garden"), ("Noa Lamps GmbH", "Noa Lamps"), ("Shenzhen Technology", "Shenzhen Technology"), ("Algebra", "Algebra"), ("", "")]
        for (long, short) in cases { XCTAssertEqual(DeviceMaker.short(long), short, long) }
    }

    func testOnlyTheNameOfAMakerIsNoName() {
        for (name, maker) in [("Beijing Xiaomi Mobile Software", ""), ("Beijing Xiaomi Mobile Softw", ""), ("Xiaomi", "Beijing Xiaomi Mobile Software Co., Ltd"), ("Noa Garden Tech", "Noa Garden Technology"), ("Noa Garden Technology Co., Ltd", ""), ("TP-LINK", ""), ("Samsung Electronics", "")] {
            XCTAssertTrue(DeviceMaker.isOnly(name, maker: maker), name)
        }
        for (name, maker) in [("Xiaomi lamp", "Xiaomi"), ("Samsung TV", "Samsung"), ("Noa", "Noa Garden Technology"), ("Hall iPad", "Apple"), ("Garden", ""), ("Mobile", ""), ("", "Apple"), ("Apple TV", "Apple"), ("Shanghai", "")] {
            XCTAssertFalse(DeviceMaker.isOnly(name, maker: maker), name)
        }
    }

    func testAModelIsNoNameOfAPerson() {
        for name in ["noalight-light-abc1_mibt1234", "noacam_camera_12ab3", "ESP_12AB34", "DESKTOP-AB12CD3", "noarobot-vacuum-a5_miapABCD"] { XCTAssertTrue(DeviceMaker.isModel(name), name) }
        for name in ["Living-Room_TV", "desk-lamp2", "Noas-iPhone", "Noas-MacBook-2019", "Galaxy-S23", "Stair light 1", "kitchen_2", "Room 12ab3", ""] { XCTAssertFalse(DeviceMaker.isModel(name), name) }
    }

    func testRawNamesBecomeWords() throws {
        let page = try page(answer(of: "home-devices-raw")), up = page.groups[0].rows, hall = page.groups[1]
        XCTAssertEqual(up.map { "\($0.title) | \($0.detail)" }, ["Nina's phone | Phone", "Camera | Imilab", "Light 3 | Xiaomi", "Espressif device | No name yet"])
        XCTAssertEqual(hall.rows.map { "\($0.title) | \($0.detail)" }, ["Hall iPad | Tablet, Apple", "Fan | Xiaomi", "Light 1 | Xiaomi", "Light 2 | Xiaomi", "Espressif device | No name yet", "Espressif device | No name yet", "Espressif device | No name yet", "No name yet | Nobody knows who made it", "No name yet | It hides who made it"])
        XCTAssertEqual(hall.more, 6)
        XCTAssertEqual(page.chips.last.map { "\($0.title) \($0.count)" }, "No name 12")
        XCTAssertEqual(hall.rows.map(\.isNameless), [false, false, false, false, true, true, true, true, true])

        var look = DevicesLook()
        look.opened = [hall.id]
        let open = try self.page(answer(of: "home-devices-raw"), look).groups[1]
        XCTAssertEqual([open.rows.count, open.more], [15, 0])
        XCTAssertEqual(open.rows.suffix(6).map(\.title), ["Tuya device", "Tuya device", "Xiaomi device", "Xiaomi device", "Xiaomi device", "Xiaomi device"])
        XCTAssertEqual(try self.page(answer(of: "home-devices-raw"), DevicesLook(search: "xiaomi")).groups[1].more, 0, "a search shows all that it finds")
    }

    func testTheRouterNameStandsInThePanelAndTheSearchFindsIt() throws {
        let all = try answer(of: "home-devices-raw"), light = try row("Light 2", page(all))
        XCTAssertEqual(page(all, DevicesLook(search: "MIBT5678")).groups.flatMap(\.rows).map(\.title), ["Light 2"])
        func routerName(_ row: DeviceRow) throws -> String? { try XCTUnwrap(page(all, DevicesLook(picked: row.id)).panel).lines.first { $0.name == "Name from the router" }?.value }
        XCTAssertEqual(try routerName(light), "noalight-light-abc1_mibt5678")
        XCTAssertNil(try routerName(row("Hall iPad", page(all))), "it is the title")
        XCTAssertEqual(try routerName(XCTUnwrap(page(all).groups[1].rows.first(where: \.isNameless))), "Espressif Inc.")
        told.name(light, "Shelf light")
        XCTAssertEqual(try routerName(row("Shelf light", page(all))), "noalight-light-abc1_mibt5678")
        XCTAssertEqual(try row("Shelf light", page(all)).detail, "Light, Xiaomi")
        XCTAssertEqual(page(all, DevicesLook(search: "mibt5678")).groups.flatMap(\.rows).map(\.title), ["Shelf light"])
    }

    /// A lamp that is switched off at the wall leaves its point. The others keep their number.
    func testANumberStaysTheSame() throws {
        let first = try answer(of: "home-devices-raw"), one = try row("Light 1", page(first)), two = try row("Light 2", page(first)), three = try row("Light 3", page(first))
        let off = try answer(of: "home-devices-raw") { all in all["devices"] = (all["devices"] as? [[String: Any]] ?? []).reversed().map { $0["id"] as? String == one.id ? ["id": one.id, "name": one.raw.name ?? "", "maker": one.raw.maker ?? "", "is_on": false] : $0 } }
        told.name(two, "Shelf light")
        XCTAssertEqual(try row("Light 3", page(off)).id, three.id)
        XCTAssertEqual(page(off).groups.last?.rows.map(\.title), ["Light 1"])
    }

    func testWhoHidesItsMakerSaysSo() throws {
        for (id, says) in [("02:00:5e:00:53:70", "It hides who made it"), ("7e:00:5e:00:53:70", "It hides who made it"), ("00:00:5e:00:53:70", "Nobody knows who made it"), ("a8:00:5e:00:53:70", "Nobody knows who made it")] {
            let one = try answer { $0["devices"] = [["id": id, "point": "Hall", "band": "5", "is_on": true]] }
            XCTAssertEqual(page(one).groups.first?.rows.map(\.detail), [says], id)
        }
    }

    func testThePanelOfOneDevice() throws {
        let all = try answer(), first = page(all), tv = try row("Living Room TV", first)
        let panel = try XCTUnwrap(page(all, DevicesLook(picked: tv.id)).panel)
        XCTAssertEqual([panel.row.title, panel.row.detail, panel.word], ["Living Room TV", "TV, Sony", "On now"])
        XCTAssertEqual(panel.lines.map { "\($0.name): \($0.value)" }, ["Connected to: Living Room", "Signal: Very good, 5 GHz", "Address: \(tv.raw.address ?? "")", "Watched by Mini Host: No, only seen"], "nobody knows when it came")

        let old = try row("Old phone", first), here = try answer("Old phone") { $0["is_on"] = true }, away = try XCTUnwrap(page(read(.success(here), .success(all)), DevicesLook(picked: old.id)).panel)
        XCTAssertEqual([away.word] + away.lines.map { "\($0.name): \($0.value)" }, ["Seen before", "Last here: \(HomeWords.time(now, now: now))", "Watched by Mini Host: No, only seen"])
        XCTAssertEqual(page(all, DevicesLook(picked: old.id)).panel?.lines.first?.value, "Not known", "the router does not say when")
        XCTAssertNil(page(all, DevicesLook(picked: "gone")).panel)
    }

    func testAMachineThatMiniHostReadsIsWatched() throws {
        var home = ThingsHome()
        let found = try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent("noa/found.json")))
        home.take(.success(CLIResponse(value: found, exitCode: 0)), of: .found, now: now)
        let all = try answer(), mini = try row("Studio mini", page(all))
        let lines = try XCTUnwrap(page(all, DevicesLook(picked: mini.id), home: home).panel).lines.map { "\($0.name): \($0.value)" }
        XCTAssertEqual(lines, ["Connected to: A cable", "Address: 192.0.2.10", "First seen: 1 Dec", "Watched by Mini Host: Yes"].map { $0.replacingOccurrences(of: "1 Dec", with: HomeWords.day(JobRunFormatting.parseDate("2026-12-01T19:04:11Z")!, now: now)) })
    }

    func testTheNameOfThePersonWins() throws {
        let all = try answer(), nameless = try XCTUnwrap(page(all, DevicesLook(place: .at("Hall"))).groups.first?.rows.last)
        told.name(nameless, "  Nina's\nphone ")
        let named = try row("Nina's phone", page(all))
        XCTAssertEqual([named.id, named.detail], [nameless.id, "Phone"], "one line, and the kind comes from the new name")
        XCTAssertTrue(named.isTold)
        XCTAssertEqual(page(all).chips.last?.count, 4)
        told.name(named, "")
        XCTAssertTrue(told.devices.isEmpty, "forgotten")

        let light = try row("Hall light", page(all))
        told.isOurs(light, false)
        XCTAssertEqual(page(all).groups.suffix(2).map { "\($0.title) \($0.rows.count)" }, ["Not ours 1", "Seen before 4"])
        told.name(light, "Lamp of a guest")
        told.isOurs(try row("Lamp of a guest", page(all)), true)
        XCTAssertEqual(told.devices[light.id]?.name, "Lamp of a guest", "one word does not take the other away")
    }

    func testALostNameIsOfferedAndNeverTakenByItself() throws {
        let tablet = try row("Kids tablet", page(answer()))
        told.name(tablet, "Tablet of Nina")
        let moved = try answer("Kids tablet") { $0["id"] = "02:00:5e:00:53:77" }
        let new = try row("Kids tablet", page(moved))
        XCTAssertEqual(new.offer?.question, "Is this Tablet of Nina?")
        XCTAssertEqual(page(moved).groups.last?.rows.map(\.name).contains("Tablet of Nina"), true, "the old one stays under Seen before, also when the router forgot it")
        told.take(try XCTUnwrap(new.offer), for: new)
        XCTAssertEqual(try row("Tablet of Nina", page(moved)).id, "02:00:5e:00:53:77")
        XCTAssertEqual(Array(told.devices.keys), ["02:00:5e:00:53:77"])

        told = ThingsTold()
        told.name(tablet, "Tablet of Nina")
        told.isOurs(tablet, false)
        told.take(try XCTUnwrap(new.offer), for: new)
        XCTAssertEqual(told.devices[new.id]?.isOurs, false, "the other word goes with the name")

        // Another place, another maker, or two that fit: nobody asks.
        told = ThingsTold()
        told.name(tablet, "Tablet of Nina")
        for change in [["point": "Office"], ["maker": "Apple"], ["name": "Tablet"]] {
            let other = try answer("Kids tablet") { $0["id"] = "02:00:5e:00:53:77"; $0.merge(change) { $1 } }
            XCTAssertEqual(page(other).groups.flatMap(\.rows).compactMap(\.offer), [], "\(change)")
        }
        let two = try answer("Hall iPad") { $0.merge(["name": "Kids tablet", "maker": "Samsung"]) { $1 } }
        let both = CLIHomeDevices(at: two.at, state: two.state, reason: nil, points: two.points, devices: two.devices.filter { $0.id != tablet.id } + two.devices.filter { $0.id == tablet.id }.map { CLIHomeDevices.Device(id: "02:00:5e:00:53:77", name: $0.name, maker: $0.maker, address: $0.address, band: $0.band, signal: $0.signal, point: $0.point, isOn: true, hidesMaker: true) })
        XCTAssertEqual(page(both).groups.flatMap(\.rows).compactMap(\.offer), [], "two of them")
        XCTAssertEqual(try page(answer()).groups.flatMap(\.rows).compactMap(\.offer), [], "it is still there")
    }

    func testARouterWithoutAnAnswer() throws {
        var first = DevicesRead()
        XCTAssertTrue(first.isLate(now: now) && first.start())
        XCTAssertFalse(first.start(), "one question at a time")
        XCTAssertFalse(first.isLate(now: now))
        XCTAssertEqual(page(first).cover, .asking)
        XCTAssertEqual(page(read(.failure(CLIError("The router gave no answer in time.")))).cover, .failed("The router gave no answer in time.", hint: "Another program may be reading it. It lets one read at a time."))
        for (reason, said) in [("the router refused the login", "The router refused the login."), ("not set up on this host", "Not set up on this host.")] {
            let blind = CLIHomeDevices(at: "", state: "blind", reason: reason, points: [], devices: [])
            XCTAssertEqual(page(blind).cover, .failed(said, hint: "Its login comes from the settings of Mini Host."))
        }
        let again = try read(.success(answer()), .failure(CLIError("x"))), old = page(again)
        XCTAssertTrue(old.isOld && old.groups.allSatisfy(\.isPale))
        XCTAssertEqual(old.subtitle, "The router gave no answer. All of this is from \(HomeWords.time(now, now: now))")
        XCTAssertFalse(again.isLate(now: now + 59))
        XCTAssertTrue(again.isLate(now: now + 60))
        XCTAssertEqual(try page(answer { $0["devices"] = [Any]() }).cover, .nothing("No device is here now."))
    }

    func testAPressOnTheRouterOrOnAPointOpensIt() throws {
        var raw = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("topology.json"))) as? [String: Any])
        func home(_ mode: HomeMode = .connections) throws -> HomePage {
            var home = ThingsHome()
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent("noa/found.json"))), exitCode: 0)), of: .found, now: now)
            raw["generated_at"] = "2026-12-23T07:50:00Z"
            return HomePage(home, told: ThingsTold(hasLookedAround: true), map: try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: raw)), mapTrack: nil, look: HomeLook(mode: mode), now: now)
        }
        func opens(_ page: HomePage) -> [DevicesLook.Place?] { page.mapItems.map { page.devices($0)?.place }.filter { $0 != nil } }
        XCTAssertEqual(opens(try home()), [.points, .main])
        XCTAssertEqual(try page(answer(), DevicesLook(place: .main)).groups.map(\.title), ["Upstairs"])
        XCTAssertEqual(opens(try home(.stops)), [], "the map answers another question")
        var network = try XCTUnwrap(raw["network"] as? [String: Any])
        network["mesh"] = try XCTUnwrap(network["mesh"] as? [String: Any]).merging(["state": "blind", "nodes": [Any]()]) { $1 }
        raw["network"] = network
        XCTAssertEqual(opens(try home()), [], "nobody can ask the router")
        let one = try answer { $0["points"] = [["name": "Upstairs", "is_main": true], ["name": "Hall", "is_main": false]] }
        XCTAssertEqual(page(one, DevicesLook(place: .points)).chips.filter { $0.id == .points }.map { "\($0.title) \($0.count)" }, ["Hall 5"], "without those of a point that is not in the list")
    }

    // MARK: What stays on this Mac

    func testTheNamesAreInOneFileThatAnOlderAppDoesNotChange() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("told-\(UUID().uuidString)").path, file = KeptFile<ThingsTold>.told(dir: dir)
        defer { try? FileManager.default.removeItem(atPath: dir) }
        func form() throws -> Int? { try (JSONSerialization.jsonObject(with: Data(contentsOf: URL(fileURLWithPath: file.path))) as? [String: Any])?["schema_version"] as? Int }
        told.hasLookedAround = true
        XCTAssertNil(file.save(told))
        XCTAssertEqual(try form(), 1, "without a name an older app still reads it")
        let tablet = try row("Kids tablet", page(answer()))
        told.name(tablet, "Tablet of Nina")
        XCTAssertNil(file.save(told))
        XCTAssertEqual(try form(), 2)
        XCTAssertEqual(file.load(), .content(told))
        let old = #"{"content":{"hasLookedAround":true,"things":{}},"schema_version":1}"#
        try Data(old.utf8).write(to: URL(fileURLWithPath: file.path))
        XCTAssertEqual(file.load(), .content(ThingsTold(hasLookedAround: true)), "a file of the app before")
    }

    /// Reports, "Hand to agent", the menu and the files of the app never see the answer of the router. "All groups" on Home shows only how many and which kinds.
    func testOnlyThePageUsesTheAnswer() throws {
        let sources = folder.appendingPathComponent("../../../Sources").standardizedFileURL
        let users = try FileManager.default.subpathsOfDirectory(atPath: sources.path).filter { $0.hasSuffix(".swift") }.filter {
            let text = try String(contentsOf: sources.appendingPathComponent($0), encoding: .utf8)
            return ["CLIHomeDevices", "DevicesRead", "fetchHomeDevices", "things.devices.", "things.devices,"].contains { text.contains($0) }
        }
        XCTAssertEqual(Set(users.compactMap { $0.split(separator: "/").last }), ["DevicesPage.swift", "MinihostCLIClient.swift", "ThingsStore.swift", "DevicesView.swift", "HomeSamples.swift", "HomeGroups.swift", "HomeView.swift"])
    }

    func testAFailureNamesNoDevice() {
        struct Broken: CommandRunning {
            let answer: CommandOutput
            func run(_: String, args _: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { answer }
        }
        for answer in [CommandOutput(exitCode: 2, stdout: #"{"schema_version":1,"devices":[{"name":"Private-Phone-Test"#, stderr: ""), CommandOutput(exitCode: 0, stdout: #"{"schema_version":1,"devices":["Private-Phone-Test"]}"#, stderr: ""), CommandOutput(exitCode: 2, stdout: "", stderr: "Private-Phone-Test")] {
            guard case .failure(let error) = MinihostCLIClient(binaryPath: "/usr/bin/false", configPath: nil, home: "/", runner: Broken(answer: answer)).fetchHomeDevices() else { return XCTFail("it was read") }
            XCTAssertEqual(error.message, "The answer of the router could not be read.")
        }
    }
}
