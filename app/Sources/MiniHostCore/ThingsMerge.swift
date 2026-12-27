import Foundation

/// The answer to "which ones are there?". A view has to say "None" and "Not read" apart, so they are two cases.
public enum Known<Value> {
    /// The reader that knows it never gave a good answer.
    case notRead
    /// It looked and found none. `missed` is what it could not read.
    case nothing(missed: [ThingGap])
    case found(Value)
}

extension Known: Equatable where Value: Equatable {}
extension Known: Sendable where Value: Sendable {}

/// Everything known about the home: the last good answer of each reader, and how the reads go.
public struct ThingsHome: Equatable, Sendable {
    public internal(set) var answers: [HomePart: ThingsReport] = [:]
    public var tracks: [HomePart: ThingsTrack] = [:]
    /// The last scan of the home network that saw each thing.
    public internal(set) var seen: [String: SeenThing] = [:]
    /// What the CLI can read, as it says itself.
    public internal(set) var readers = HomePart.readers
    /// What waits for its turn.
    public internal(set) var wanted: [HomePart] = []
    /// Since when each UPS is seen on battery. A pause in the reads can hide that the power came back, so after one it counts from new.
    public internal(set) var onBattery: [String: Date] = [:]
    /// The samples for Reports.
    public var sampling = UseSampling()
    /// No read and no sample starts before this.
    var quietUntil = Date.distantPast
    public var things: [Thing] { ThingsMerge.join(answers, in: readers) }

    public init() {}

    public init(kept: ThingsKept, now: Date) {
        for (name, answer) in kept.answers {
            guard let at = JobRunFormatting.parseDate(answer.at) else { continue }
            answers[HomePart(rawValue: name)] = answer
            tracks[HomePart(rawValue: name)] = ThingsTrack(kept: at)
        }
        (seen, onBattery) = (kept.seen, kept.onBattery ?? [:])
        clockIs(now)
    }

    /// Seen before, and not in the last scan that worked. A device that answered twice and is one thing now, with both host names, is not lost.
    public var lost: [SeenThing] {
        let found = answers[.found]?.things ?? [], there = Set(found.map(\.id))
        func isJoined(_ old: Thing) -> Bool {
            let hosts = Set(HomeRows.hosts(old))
            return !hosts.isEmpty && found.contains { $0.name == old.name && hosts.isStrictSubset(of: HomeRows.hosts($0)) }
        }
        return seen.filter { !there.contains($0) && !isJoined($1.thing) }.values.sorted { $0.thing.id < $1.thing.id }
    }

    /// A failed read keeps the last good answer, and its track says why it failed.
    public mutating func take(_ result: Result<CLIResponse<ThingsReport>, CLIError>, of part: HomePart, now: Date) {
        // The Mac slept in this read, so it runs again, but not after a Stop.
        if let track = tracks[part], track.hasSlept {
            if track.isStopped { return tracks[part]!.end(ReadPace.stopped) }
            tracks[part]?.drop()
            return want([part])
        }
        switch result.flatMap({ answer in answer.value.failure(of: part).map { .failure($0) } ?? .success(answer.value) }) {
        case .failure(let error): tracks[part, default: ThingsTrack()].end(error)
        case .success(let answer):
            let at = JobRunFormatting.parseDate(answer.at) ?? now // `failure` looked at it already
            answers[part] = answer
            if part == .inside {
                let hasPause = tracks[part]?.at.map { at.timeIntervalSince($0) > 15 * 60 } ?? true, before = hasPause ? [:] : onBattery
                onBattery = [:]
                for thing in answer.things where thing.flag("on_battery") == true { onBattery[thing.id] = min(before[thing.id] ?? at, at) }
            }
            tracks[part, default: ThingsTrack()].end(at: at)
            if part == .found { for thing in answer.things where thing.hasSteadyID { seen[thing.id] = SeenThing(thing: thing, at: at) } }
        }
        clockIs(now)
    }

    public func list(_ kind: String, from part: HomePart) -> Known<[Thing]> {
        guard let answer = answers[part] else { return .notRead }
        let ids = Set(answer.things.filter { $0.kind == kind }.map(\.id))
        return ids.isEmpty ? .nothing(missed: answer.gaps) : .found(things.filter { ids.contains($0.id) })
    }

    /// True when the network showed only this Mac and the router, and macOS may hold the rest back. It does not tell that for sure.
    var isMaybeHeldBack: Bool {
        guard let found = answers[.found] else { return false }
        return found.things.allSatisfy { $0.id == Thing.thisMac || $0.kind == "router" } && found.gaps.contains { $0.right?.hasPrefix("Local Network") == true }
    }
}

public enum ThingsMerge {
    /// The same as `join` in the CLI does for one answer of all readers: one thing for each ID, and the first fact wins.
    public static func join(_ answers: [HomePart: ThingsReport], in readers: [HomePart]) -> [Thing] {
        // An answer of a reader that is not in the list counts last.
        let others = answers.keys.filter { !readers.contains($0) }.sorted { $0.rawValue < $1.rawValue }
        let all = (readers + others).flatMap { answers[$0]?.things ?? [] }
        let withFacts = Set(all.filter { $0.facts?.isEmpty == false }.map(\.id))
        var joined: [String: Thing] = [:]
        for thing in all {
            // Each answer alone may add an empty `machine:this` with the name "This machine". It must not hide the true name.
            if thing.kind == "machine", thing.facts?.isEmpty != false, withFacts.contains(thing.id) { continue }
            guard let first = joined[thing.id] else { joined[thing.id] = thing; continue }
            let known = Set((first.facts ?? []).map(\.name))
            joined[thing.id]?.facts = ((first.facts ?? []) + (thing.facts ?? []).filter { !known.contains($0.name) }).sorted { $0.name < $1.name }
        }
        return joined.values.sorted { $0.id < $1.id }
    }
}
