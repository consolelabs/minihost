#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import Foundation
import MiniHostCore

/// The home of one state in Fixtures/states, nil for another page. Its key `home` holds what the scene does not:
///   pick, list   the open thing, and the list instead of the map
///   groups   the page "All groups" instead of the map. The answer of `devices` is then only read, and its page stays closed
///   only   the tile or the row that the list is cut down to
///   lost   things that the last scan did not see any more, and when they were seen
///   more   things that were read too: a site by the reader of the ports, a program by the reader of the links, all others by the scan. Its key `reader` names another one
///   open   the address that is open in the panel
///   mode   the question that is picked, in the words of the switch
///   devices   the page "Devices at home": place (main, points, or the name of a point), search, picked, and what the router said: answer (a file of Fixtures), then error.
///             told is a device with another hardware address that had this name: like, name
///   network   the ID of the private network that is picked
///   placed   the place of a machine by its ID, empty is Home. told is what a machine is, by its ID
///   places, moved   the order of the machines on the map, and the name of the one that the person moved last
///   press   look or stop, as if the person pressed it
@MainActor
enum HomeSamples {
    static func things(of state: StateFixture, _ raw: [String: Any]) throws -> ThingsStore? {
        guard raw["section"] as? String == "home", let scene = try state.scene(), let now = JobRunFormatting.parseDate(raw["now"] as? String ?? scene.now) else { return nil }
        let words = raw["home"] as? [String: Any] ?? [:]
        let lost = words["lost"] as? [String: String] ?? [:], more = words["more"] as? [[String: Any]] ?? []
        var home = ThingsHome()
        var answers = scene.answers
        if more.contains(where: { partOf($0) == "links" }), let found = answers["found"] {
            let empty = try JSONSerialization.data(withJSONObject: ["schema_version": found.schemaVersion, "at": found.at, "readers": [["reader": "links", "ok": true]], "things": [Any](), "gaps": [Any]()])
            answers["links"] = try JSONDecoder().decode(ThingsReport.self, from: empty)
        }
        for (name, answer) in answers {
            let part = HomePart(rawValue: name), more = more.filter { partOf($0) == name }
            if part == .found, !lost.isEmpty || !more.isEmpty {
                for (id, at) in lost { try take(answer, of: part, at: at, into: &home, now: now) { $0.filter { $0["id"] as? String == id } } }
                try take(answer, of: part, at: answer.at, into: &home, now: now) { $0.filter { lost[$0["id"] as? String ?? ""] == nil } + more }
            } else if !more.isEmpty {
                try take(answer, of: part, at: answer.at, into: &home, now: now) { $0 + more }
            } else {
                home.take(.success(CLIResponse(value: answer, exitCode: 0)), of: part, now: now)
            }
        }
        // Through the files of the app, so a picture shows only what the app can keep. The store is never started, so nothing is read.
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("minihost-state-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: folder) }
        let dir = "\(folder.path)/.local/state/minihost-app", places = words["places"] as? [String]
        var told = ThingsTold(hasLookedAround: !scene.answers.isEmpty)
        (told.places, told.placed) = (places, words["placed"] as? [String: String])
        for (id, kind) in words["told"] as? [String: String] ?? [:] { told.things[id] = ThingsTold.Word(kind: kind, isMine: true) }
        if let error = KeptFile<ThingsKept>.things(dir: dir).save(ThingsKept(home, told: told)) { throw error }
        if let error = KeptFile<ThingsTold>.told(dir: dir).save(told) { throw error }
        let store = ThingsStore(client: MinihostCLIClient(binaryPath: "/usr/bin/false", configPath: nil, home: folder.path), clock: { now })
        store.homeLook = HomeLook(picked: words["pick"] as? String, showsList: words["list"] as? Bool ?? false, showsGroups: words["groups"] as? Bool ?? false, mode: (words["mode"] as? String).flatMap(HomeMode.init) ?? .connections, only: words["only"] as? String, opened: words["open"] as? String)
        store.homeLook.network = words["network"] as? String
        if let devices = words["devices"] as? [String: Any] { try draw(devices, of: state.fixtures, in: store, now: now) }
        if store.homeLook.showsGroups { store.devicesLook = nil }
        if let name = words["moved"] as? String, let places { store.homeLook.move(name, to: places, &told) }
        for press in words["press"] as? [String] ?? [] { press == "look" ? store.lookAround() : store.stop() }
        return store
    }

    private static func draw(_ words: [String: Any], of fixtures: URL, in store: ThingsStore, now: Date) throws {
        var read = DevicesRead(), told = store.told
        if let name = words["answer"] as? String {
            let answer = try JSONDecoder().decode(CLIHomeDevices.self, from: Data(contentsOf: fixtures.appendingPathComponent(name)))
            read.take(.success(answer), now: now)
            if let lost = words["told"] as? [String: String], let like = answer.devices.first(where: { $0.name == lost["like"] }) { told.lost(like, name: lost["name"] ?? "") }
        }
        if let error = words["error"] as? String { read.take(.failure(CLIError(error)), now: now) }
        let place: DevicesLook.Place = switch words["place"] as? String { case nil: .all; case "main": .main; case "points": .points; case let name?: .at(name) }
        store.draw(store.home, told)
        store.draw(read, DevicesLook(place: place, search: words["search"] as? String ?? "", picked: words["picked"] as? String))
    }

    private static func partOf(_ thing: [String: Any]) -> String { thing["reader"] as? String ?? ["site": "ports", "program": "links"][thing["kind"] as? String ?? ""] ?? "found" }

    /// The answer as if it came at another time, with other things.
    private static func take(_ answer: ThingsReport, of part: HomePart, at: String, into home: inout ThingsHome, now: Date, change: ([[String: Any]]) -> [[String: Any]]) throws {
        var all = try JSONSerialization.jsonObject(with: JSONEncoder().encode(answer)) as? [String: Any] ?? [:]
        all["at"] = at
        all["things"] = change(all["things"] as? [[String: Any]] ?? [])
        let changed = try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: all))
        home.take(.success(CLIResponse(value: changed, exitCode: 0)), of: part, now: now)
    }
}
#endif
