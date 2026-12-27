import Foundation

/// What the person looks at. It decides how often the readers run.
public enum HomeWindow: Sendable { case closed, open, reports }

/// Every number that says when a reader runs. Change the pace here and nowhere else.
public enum ReadPace {
    /// False: a reader runs only when the person asks. True since its cost was measured on a Mac, see BUILD-PLAN.md, part 3.
    public static let runsByItself = true

    /// Minutes between two reads. Nil: never. A test holds the sum of their cost under the limit, so a new row needs a measurement.
    static let minutes: [HomePart: (open: Double?, closed: Double?, onBattery: Double?)] = [
        .inside: (5, 5, 1), .found: (5, 30, 15), .ports: (5, 30, 15), .copies: (60, 60, 60),
        HomePart(rawValue: "machines"): (5, 5, 15), HomePart(rawValue: "links"): (5, 30, 15),
        .use: (nil, nil, nil), // only while Reports is open, see below
    ]
    /// For a reader that this app does not know: nobody measured it.
    private static let unknown: (open: Double?, closed: Double?, onBattery: Double?) = (60, 60, 60)
    private static let useWithReports = 5.0

    /// Seconds between two samples of the use. The CLI counts two that are up to 20 minutes apart as measured, so stay below that.
    static let sampleEvery = 5.0 * 60, sampleOnBattery = 15.0 * 60

    static let stopped = CLIError("The read was stopped.")
    /// Seconds between two starts, so that the processes do not start together.
    static let apart = 2.0
    /// Seconds after the Mac woke up, because the network needs a moment.
    static let afterWake = 10.0
    /// Seconds a reader gets between stop and kill. It gives what it has in 3.
    public static let grace = 4.0

    /// `readEvery` of the settings is the lowest: no reader runs more often.
    static func seconds(_ part: HomePart, _ window: HomeWindow, onBattery: Bool, readEvery: TimeInterval) -> TimeInterval? {
        let row = minutes[part] ?? unknown
        let pace = part == .use && window == .reports ? useWithReports : onBattery ? row.onBattery : window == .closed ? row.closed : row.open
        return pace.map { max($0 * 60, readEvery) }
    }
}

/// When the app reads the answers of its own pages, by the clock on the wall, so a sleep counts too.
/// The menu needs the jobs, the devices and the nodes. The map and the plan cost most: with no window open they are read once an hour.
/// The status brings the internet and the disks for the menu, and a changed file of the plan brings a new plan at once.
/// The sidebar counts from both on every page, so an open window needs them all the time. Only Setup and Needs You show the doctor.
public struct HostPace: Equatable, Sendable {
    /// Minutes between two reads with no window open, for the map and the plan.
    static let closed = 60.0
    /// When each read started last.
    private var started: [HostPart: Date] = [:]
    /// When each file that the plan depends on was changed.
    private var files: [String: Date] = [:]
    public init() {}

    /// The part is due now.
    public mutating func forget(_ part: HostPart) { started[part] = nil }

    /// The plan is due now when one of its files changed since the last look. A file that is new here has nothing to compare with.
    public mutating func sees(_ files: [String: Date]) {
        if files.contains(where: { path, at in self.files[path].map { $0 != at } ?? false }) { forget(.plan) }
        self.files = files
    }

    /// `inTrouble`: the last read failed or saw a fault, so its end must not wait an hour. Nil: nobody looks at it.
    static func seconds(_ part: HostPart, _ window: HomeWindow, on section: AppSection, inTrouble: Bool = false, readEvery: TimeInterval) -> TimeInterval? {
        let isOpen = window != .closed, minutes: Double
        switch part {
        case .status: minutes = 1
        case .devices: minutes = 5
        case .topology, .plan: minutes = isOpen || inTrouble ? 5 : closed
        case .doctor:
            guard isOpen, [.setup, .needsYou].contains(section) else { return nil }
            minutes = 5
        }
        return max(minutes * 60, readEvery)
    }

    public mutating func starts(_ parts: Set<HostPart>, at now: Date) { for part in parts { started[part] = now } }

    /// What is older than its pace now. A tick can come a moment early, and a start in the future means that the clock went back.
    public func due(_ window: HomeWindow, on section: AppSection, trouble: Set<HostPart> = [], readEvery: TimeInterval, now: Date) -> Set<HostPart> {
        var parts = Set(HostPart.allCases.filter { part in
            guard let pace = Self.seconds(part, window, on: section, inTrouble: trouble.contains(part), readEvery: readEvery) else { return false }
            return started[part].map { now < $0 || now.timeIntervalSince($0) >= pace - 5 } ?? true
        })
        // The nodes are read with the devices, and they need the answer of this Mac.
        if parts.contains(.devices) { parts.insert(.status) }
        return parts
    }
}

extension CLITopologyReport {
    /// Something here makes the menu or the number speak, so its end must not wait an hour. The disks have their news from the status.
    public var hasFault: Bool {
        // A drop that is over needs no new read, only time. So no drop is new here.
        let network = NetworkAttentionSummary.evaluate(topology: self, devices: nil, status: nil, now: .distantFuture)
        return !errors.isEmpty || self.network == nil || network.issueCount > 0
    }
}

extension CLIPlanReport {
    public var hasFault: Bool { !errors.isEmpty || refusalCode != nil || !steps.isEmpty }
}

extension CLIApplyResult {
    /// A held lock, an open change or a step for the person.
    public var hasFault: Bool { errorCode != nil }
}

extension ThingsHome {
    /// The names in an answer of the CLI. So a new reader needs no change here.
    public mutating func learn(_ report: ThingsReport) {
        if !report.readers.isEmpty { readers = report.readers.map { HomePart(rawValue: $0.reader) } }
    }

    /// The person asked for these.
    public mutating func want(_ parts: [HomePart]) {
        for part in parts where !wanted.contains(part) { wanted.append(part) }
    }

    /// Stop, for the parts that wait for their turn. A command that runs is stopped by its `CommandStop`, and its end comes to `take`.
    public mutating func stopWaiting(_ parts: [HomePart], now: Date) {
        for part in parts { tracks[part]?.stops() }
        for part in wanted where parts.contains(part) && tracks[part]?.track.isReading != true { tracks[part, default: ThingsTrack()].stopsWaiting(at: now) }
        wanted.removeAll { parts.contains($0) }
    }

    /// The reader that starts now, or nil. `asked`: Look Around was pressed once, before that no reader runs by itself. Ask every second or two while the app runs: this is also the look at the clock.
    public mutating func next(in window: HomeWindow, readEvery: TimeInterval = 60, asked: Bool, byItself: Bool = ReadPace.runsByItself, now: Date) -> HomePart? {
        clockIs(now)
        for part in readers {
            guard let pace = ReadPace.seconds(part, window, onBattery: isOnBattery, readEvery: readEvery) else { continue }
            tracks[part, default: ThingsTrack()].every = pace
            if byItself, asked, let track = tracks[part], !track.track.isReading, track.lastTry.map({ now.timeIntervalSince($0) >= pace }) ?? true { want([part]) }
        }
        guard now >= quietUntil, !sampling.isRunning, let part = wanted.first(where: { tracks[$0]?.track.isReading != true }) else { return nil }
        wanted.removeAll { $0 == part }
        _ = tracks[part, default: ThingsTrack()].start(at: now)
        quietUntil = now + ReadPace.apart
        return part
    }

    var isOnBattery: Bool { answers[.inside]?.things.contains { $0.fact("on_battery")?.reading == .sure(.bool(true)) } == true }

    /// The Mac goes to sleep. The times in an answer that comes from a read with a sleep in it are not true.
    public mutating func sleeps() {
        for part in tracks.keys { tracks[part]?.sleeps() }
        sampling.sleeps()
    }

    /// Also counts a sleep that nobody told before.
    public mutating func wakes(now: Date) {
        sleeps()
        sampling.wakes()
        quietUntil = now + ReadPace.afterWake
    }
}
