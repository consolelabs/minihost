#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import Foundation
import MiniHostCore

extension StateFixture {
    /// The store of things for a picture, nil for a state without them. It takes the scene the way the app takes its kept answers, and no reader runs.
    ///   press    what the person did last: lookAround (it still looks) or stop
    ///   copies, machines...   keys that replace the ones in the answer of that reader, for example a time in the past
    ///   failed   by reader how its last read ended, in the place of its answer: timedOut, stopped, missing, or held, when macOS may hold the network back
    ///   opened   the rows of Setup that are open, for example "safe Homebrew tools"
    @MainActor
    func drawnThings(_ raw: [String: Any]) throws -> ThingsStore? {
        guard let scene = try scene(), let now = JobRunFormatting.parseDate(scene.now) else { return nil }
        // A home of its own, so a picture never reads or changes the files of this user.
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("minihost-picture-\(UUID().uuidString)").path
        defer { try? FileManager.default.removeItem(atPath: home) }
        var read = ThingsHome()
        let failed = raw["failed"] as? [String: String] ?? [:]
        for (name, answer) in scene.answers where failed[name] == nil {
            var object = try JSONSerialization.jsonObject(with: JSONEncoder().encode(answer)) as? [String: Any] ?? [:]
            object.merge(raw[name] as? [String: Any] ?? [:]) { (_: Any, new: Any) in new }
            let changed = try JSONDecoder().decode(ThingsReport.self, from: JSONSerialization.data(withJSONObject: object))
            read.take(.success(CLIResponse(value: changed, exitCode: 0)), of: HomePart(rawValue: name), now: now)
        }
        for (name, end) in failed where end == "held" {
            let text = #"{"schema_version":1,"at":"\#(scene.now)","readers":[{"reader":"\#(name)","ok":true}],"things":[],"gaps":[{"what":"The home network","why":"nothing answered","right":"Local Network"}]}"#
            read.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: HomePart(rawValue: name), now: now)
        }
        if let error = KeptFile<ThingsKept>.things(dir: "\(home)/.local/state/minihost-app").save(ThingsKept(read, told: ThingsTold())) { throw error }
        let things = ThingsStore(client: MinihostCLIClient(binaryPath: "/usr/bin/false", configPath: nil, home: home), clock: { now })
        if raw["press"] != nil { things.lookAround() }
        if raw["press"] as? String == "stop" { things.stop() }
        var after = things.home
        for (name, end) in failed where end != "held" { after.take(.failure(try Self.error(end)), of: HomePart(rawValue: name), now: now) }
        things.draw(after, things.told)
        things.openedUpdates = Set(raw["opened"] as? [String] ?? [])
        return things
    }
}
#endif
