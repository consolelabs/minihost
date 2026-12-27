#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import Foundation
import MiniHostCore

/// The store of things for a drawn state of Network: the answers of its scene, as if they were kept. No reader runs.
///   wide   `ports` takes the place of that answer, `at` is the time that all were read, `looked` Look Around was pressed once, `looks` it was pressed now, `opensPorts` "Ports on this Mac" is open, `opensMore` "More about this network"
///          `newPorts` ports that came after the first look, `fine` the person called them fine
@MainActor
enum WideSample {
    static func store(_ scene: (now: String, answers: [String: ThingsReport])?, changes: Any?) throws -> ThingsStore? {
        let changes = changes as? [String: Any] ?? [:]
        (NetworkWide.opensPorts, NetworkWide.opensMore) = (changes["opensPorts"] != nil, changes["opensMore"] != nil)
        guard let scene, let now = JobRunFormatting.parseDate(scene.now) else { return nil }
        var answers = scene.answers, home = ThingsHome()
        if let ports = changes["ports"] { answers["ports"] = try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: ports)) }
        let before = answers["ports"]
        if let new = changes["newPorts"] as? [Any], let ports = before {
            var object = try JSONSerialization.jsonObject(with: JSONEncoder().encode(ports)) as? [String: Any] ?? [:]
            object["things"] = (object["things"] as? [Any] ?? []) + new
            answers["ports"] = try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: object))
        }
        for (name, answer) in answers {
            let text = String(decoding: try JSONEncoder().encode(answer), as: UTF8.self).replacingOccurrences(of: scene.now, with: changes["at"] as? String ?? scene.now)
            let value = try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8))
            home.take(.success(CLIResponse(value: value, exitCode: 0)), of: HomePart(rawValue: name), now: now)
        }
        var book = PortBook(), first = ThingsHome()
        if let before { first.take(.success(CLIResponse(value: before, exitCode: 0)), of: .ports, now: now) }
        for seen in [first, home] { book.look(seen, now: now) }
        if changes["fine"] != nil { for port in book.ports { book.say(isFine: true, port.id) } }
        let folder = NSTemporaryDirectory() + "minihost-wide-\(UUID().uuidString)", dir = folder + "/.local/state/minihost-app"
        defer { try? FileManager.default.removeItem(atPath: folder) }
        let told = ThingsTold(hasLookedAround: changes["looked"] != nil)
        if let error = KeptFile.things(dir: dir).save(ThingsKept(home, told: told)) ?? KeptFile.told(dir: dir).save(told) ?? KeptFile.ports(dir: dir).save(book) { throw error }
        let store = ThingsStore(client: MinihostCLIClient(configPath: nil, home: folder), clock: { now })
        if changes["looks"] != nil { store.lookAround() }
        return store
    }
}
#endif
