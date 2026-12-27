import Foundation

/// How the read of one part goes, and the time of its last good answer.
public struct ThingsTrack: Equatable, Sendable {
    public private(set) var track: ReadTrack
    public private(set) var at: Date?
    private var startedAt: Date?
    /// The Mac slept while it was read.
    private(set) var hasSlept = false
    /// The person stopped it, and the command has not ended yet.
    private(set) var isStopped = false
    /// Seconds between two reads.
    public var every: TimeInterval

    public init(kept at: Date? = nil, every: TimeInterval = 5 * 60) {
        (track, self.at, self.every) = (ReadTrack(hasValue: at != nil), at, every)
    }

    /// False when a read runs already.
    public mutating func start(at now: Date? = nil) -> Bool {
        guard track.start() else { return false }
        (startedAt, isStopped) = (now, false)
        return true
    }

    public mutating func end(_ error: CLIError) { (_, hasSlept) = (track.end(error), false) }
    public mutating func end(at time: Date) { (_, at, hasSlept) = (track.end(nil), time, false) }

    var lastTry: Date? { [at, startedAt].compactMap { $0 }.max() }
    mutating func sleeps() { hasSlept = track.isReading }
    mutating func stops() { isStopped = track.isReading }
    /// It counts as a try, or the reader would want its turn again at once.
    mutating func stopsWaiting(at now: Date) { (_, startedAt) = (track.end(ReadPace.stopped), now) }
    /// As if the read never ran.
    mutating func drop() { (_, startedAt, hasSlept) = (track.drop(), nil, false) }

    /// Call it with each look at the clock. After the clock was set back, an answer of the future counts from now, for one limit.
    mutating func clockIs(_ now: Date) { (at, startedAt) = (at.map { min($0, now) }, startedAt.map { min($0, now) }) }

    /// The same limit as `HostReads.maxAge`.
    func isGood(now: Date) -> Bool {
        guard let at, track.error == nil else { return false }
        return now.timeIntervalSince(at) <= max(15 * 60, 3 * every)
    }
}

extension ThingsHome {
    /// The name of this Mac, when a reader told one. The sidebar and every page say the same.
    public var macName: String? {
        let name = things.first { $0.id == Thing.thisMac }?.shown.name
        return name == "This machine" || name == "No name" ? nil : name
    }

    /// `take`, `next` and the load of the kept answers do this themselves.
    public mutating func clockIs(_ now: Date) {
        for part in tracks.keys { tracks[part]?.clockIs(now) }
        for id in seen.keys where seen[id]!.at > now { seen[id]?.at = now }
        onBattery = onBattery.mapValues { min($0, now) }
        quietUntil = min(quietUntil, now + ReadPace.afterWake)
    }

    /// Why the needed reads failed, in the words of the line above a page today.
    public func reason(_ needs: [HomePart]) -> String { HostReads.reason(Set(needs.compactMap { tracks[$0]?.track.error?.kind })) }
}

/// What a page shows. It is computed each time from the parts that the page needs, and never stored.
public enum PageState: Equatable, Sendable {
    case invite, noHelper
    case firstScan(waiting: [HomePart])
    case noAnswer(CLIError)
    /// `at` is the oldest time of the answers that count. In `partial` that leaves out the failed ones, which are older.
    case old(at: Date, isReading: Bool)
    case partial(at: Date, failed: [HomePart])
    case onlyThisMac(at: Date)
    case fresh(at: Date)

    public static let homeNeeds: [HomePart] = [.found, .ports, .inside, .map], machinesNeeds: [HomePart] = [.inside, .found, .copies]
    public static let networkNeeds: [HomePart] = [.ports, .map], reportsNeeds: [HomePart] = [.use], updatesNeeds: [HomePart] = [.copies]
    /// Nobody reads `use` with a closed window.
    public static let menuNeeds: [HomePart] = [.ports, .found, .inside, .copies, .map]

    /// The first rule that fits wins, in the order of the table in BUILD-PLAN.md, part 2. `asked`: the person pressed Look Around once.
    public static func of(needs: [HomePart], home: ThingsHome, asked: Bool, now: Date) -> PageState {
        let tracks = needs.map { (part: $0, its: home.tracks[$0] ?? ThingsTrack()) }
        let errors = tracks.compactMap(\.its.track.error), good = tracks.filter { $0.its.isGood(now: now) }
        func oldest(_ list: [(part: HomePart, its: ThingsTrack)]) -> Date? { list.compactMap(\.its.at).min().map { min($0, now) } }

        let kept = oldest(tracks)
        if kept == nil, errors.contains(where: { $0.kind == .missing }) { return .noHelper }
        if kept == nil, !asked { return .invite }
        // One that failed before is a first scan again only when there is nothing else to show.
        let waiting = tracks.filter { $0.its.at == nil && ($0.its.track.isReading || home.wanted.contains($0.part)) && ($0.its.track.error == nil || kept == nil) }
        if !waiting.isEmpty { return .firstScan(waiting: waiting.map(\.part)) }
        guard let kept else { return errors.first.map { .noAnswer($0) } ?? .invite }
        guard let at = oldest(good) else { return .old(at: kept, isReading: tracks.contains { $0.its.track.isReading }) }
        if good.count < tracks.count { return .partial(at: at, failed: tracks.filter { !$0.its.isGood(now: now) }.map(\.part)) }
        return needs.contains(.found) && home.isMaybeHeldBack ? .onlyThisMac(at: at) : .fresh(at: at)
    }
}
