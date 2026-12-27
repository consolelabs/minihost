#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import Foundation
import MiniHostCore

extension StateFixture {
    /// The store for a drawn state of Reports, nil for any other page. Its own keys: `part` and `span` as in `UseReport`,
    /// `fleet`, `node` and `status` as in the other states, and `read`: "runs" when `use` is read now, or why it could not be read, "timedOut" or "missing".
    @MainActor
    func reportsStore(in fixtures: String) throws -> HostStore? {
        struct Keys: Decodable { let section: String, now, part, span, read: String? }
        let keys = try JSONDecoder().decode(Keys.self, from: Data(contentsOf: URL(fileURLWithPath: "\(fixtures)/states/\(name).json")))
        guard keys.section == "reports", let scene = try scene(), let read = JobRunFormatting.parseDate(scene.now) else { return nil }
        var home = ThingsHome()
        for (part, answer) in scene.answers { home.take(.success(CLIResponse(value: answer, exitCode: 0)), of: HomePart(rawValue: part), now: read) }
        if keys.read == "runs" { _ = home.tracks[.use, default: ThingsTrack()].start() } else if let why = keys.read {
            guard let kind = ["timedOut": CLIError.Kind.timedOut, "missing": .missing][why] else { throw CLIError("\(name): no read named \(why)") }
            home.take(.failure(CLIError(why, kind: kind)), of: .use, now: read)
        }
        let now = JobRunFormatting.parseDate(keys.now) ?? read, pick = ReportsPick.shared
        home.clockIs(now)
        (pick.part, pick.span, pick.drawn) = (keys.part.flatMap(UseReport.Part.init) ?? .summary, keys.span.flatMap(UseReport.Span.init) ?? .day, (home, now))
        // An empty folder, so that a picture never shows what was read on this Mac.
        let nobody = MinihostCLIClient(configPath: nil, home: NSTemporaryDirectory() + "minihost-drawing")
        let things = ThingsStore(client: nobody)
        things.draw(home, ThingsTold()) // the side reads the name of this Mac from here
        let store = HostStore(client: nobody, things: things)
        (store.fixedNow, store.selectedSection) = (now, .reports)
        if raw["fleet"] != nil {
            store.status = try report("status", base: "status.json")
            store.fleet = try report("fleet", base: "fleet.json")
        }
        store.pickNode(raw["node"] as? String)
        return store
    }
}
#endif
