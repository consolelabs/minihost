import Foundation

/// Some runs of one job between two reads. A whole job has a counter and no start: they began after `from`, the read before,
/// and `to` is the read that first saw them. The first read of all counts from the start of the Mac.
public struct CLIDayRun: Codable, Sendable, Equatable {
    public let from, to, status: String
    public let runs: Int
    public init(from: String? = nil, to: String, status: String, runs: Int = 1) { (self.from, self.to, self.status, self.runs) = (from ?? to, to, status, runs) }
}

/// How often a job is due in one ten minutes, from the first time on.
public struct CLIDueRuns: Codable, Sendable, Equatable {
    public let at: String
    public let runs: Int
    public init(at: String, runs: Int = 1) { (self.at, self.runs) = (at, runs) }
}

/// Every run of today on one line, above the list of jobs. A mark stands for ten minutes, and a place is a part of the day, 0 to 1.
public struct DayStrip: Equatable, Sendable {
    public enum Mark: Equatable, Sendable {
        case ran, failed, toCome
        /// It ran, and nobody saw how it ended, or it still runs. That is not a good result.
        case unclear
        /// It was due after the last read, so it may have run or not.
        case notSeen
    }

    public private(set) var marks: [Int: Mark] = [:]
    /// The job behind a mark: the one that failed, else the first one.
    public private(set) var jobs: [Int: String] = [:]
    public private(set) var runs = 0
    public private(set) var failed = 0
    /// The CLI does not have every run of today.
    public private(set) var isCut = false
    public private(set) var toCome = 0
    /// The name of the job that failed last, with the number of the other failures.
    public private(set) var failedName = ""
    public private(set) var failedSlot: Int?
    public let now: Double
    /// The last good read, when it is old.
    public private(set) var readUntil: Double?
    private var readClock = ""
    /// The hours under the line. On a day of 23 or 25 hours they are not at a quarter, a half and three quarters.
    public let hours: [(text: String, place: Double)]

    public static func == (a: DayStrip, b: DayStrip) -> Bool {
        (a.marks, a.runs, a.failed, a.toCome, a.failedName, a.failedSlot) == (b.marks, b.runs, b.failed, b.toCome, b.failedName, b.failedSlot) && a.now == b.now && a.isCut == b.isCut && a.readUntil == b.readUntil
    }

    public static let slots = 144
    public static func place(_ slot: Int) -> Double { (Double(slot) + 0.5) / Double(slots) }

    /// The job of the mark under the pointer, or of the nearest one beside it.
    public func job(at place: Double) -> String? {
        let slot = Int((place * Double(Self.slots)).rounded(.down))
        return jobs.keys.filter { abs($0 - slot) <= 2 }.min { (abs($0 - slot), marks[$0] == .failed ? 0 : 1) < (abs($1 - slot), marks[$1] == .failed ? 0 : 1) }.flatMap { jobs[$0] }
    }

    public var runsText: String {
        let until = readUntil == nil ? "" : " until \(readClock)"
        guard runs > 0 else { return isCut ? "not every run is known\(until)" : readUntil == nil ? "no run yet" : "no run\(until)" }
        return "\(isCut ? "at least " : "")\(runs) \(runs == 1 ? "run" : "runs")\(readUntil == nil ? " so far" : until)" + (failed > 0 ? ", \(failed) failed" : "")
    }

    public var toComeText: String { toCome == 0 ? "nothing planned" : "\(toCome) more to come" }

    /// Where the word "Now" and the name of the failed job start on a line of `width`. The name never lies over the word or the line of now.
    public static func words(mark: Double, now: Double, word: Double, name: Double, width: Double) -> (now: Double, name: Double, nameWidth: Double) {
        let its = now + 5 + word <= width ? now + 5 : now - 5 - word
        let left = min(now, its) - 5, right = max(now, its + word) + 5
        for start in [mark - 7 - name, mark + 5] where start >= 0 && start + name <= width && (start + name <= left || start >= right) { return (its, start, name) }
        if name <= left { return (its, left - name, name) }
        if name <= width - right { return (its, right, name) }
        return left > width - right ? (its, 0, max(0, left)) : (its, right, max(0, width - right))
    }

    /// Nil when the CLI is from before it kept the runs of a day.
    public init?(_ status: CLIStatusSnapshot, now: Date, isOld: Bool, calendar: Calendar = .current) {
        self.init(status.groups.flatMap(\.rows), readAt: status.at([.steps]), now: now, isOld: isOld, calendar: calendar)
    }

    public init?(_ rows: [CLIJobRow], readAt: String?, now: Date, isOld: Bool, calendar: Calendar = .current) {
        guard rows.contains(where: { $0.bootTime != nil || $0.dayRuns != nil }) else { return nil }
        let start = calendar.startOfDay(for: now)
        guard let end = calendar.date(byAdding: .day, value: 1, to: start) else { return nil }
        // The day has 23 or 25 hours when the clock changes.
        let length = end.timeIntervalSince(start)
        func slot(_ date: Date) -> Int { min(max(Int(date.timeIntervalSince(start) / length * Double(Self.slots)), 0), Self.slots - 1) }
        self.now = now.timeIntervalSince(start) / length
        hours = [0, 6, 12, 18, 24].map { hour in
            let date = hour == 24 ? end : calendar.date(bySettingHour: hour, minute: 0, second: 0, of: now) ?? start
            return (String(format: "%02d:00", hour), hour == 0 ? 0 : date.timeIntervalSince(start) / length)
        }

        let read = JobRunFormatting.parseDate(readAt) ?? now
        if isOld, read < now {
            readUntil = max(0, read.timeIntervalSince(start) / length)
            readClock = HumanNaming.dayOrTime(readAt, now: now)
        }

        var lastFailure: (at: Date, name: String)?
        for row in rows where row.startMode != "always_on" {
            if row.dayRunsCut == true { isCut = true }
            var last: Date?
            for run in row.dayRuns ?? [] {
                guard let at = JobRunFormatting.parseDate(run.to) else { continue }
                last = max(last ?? at, at)
                guard at >= start, at < end else { continue }
                // Runs from before midnight, up to one mark, still count. With a longer time nobody knows how many were today.
                let isToday = (JobRunFormatting.parseDate(run.from) ?? at) >= start.addingTimeInterval(-length / Double(Self.slots)), place = slot(at)
                if run.status == "failed" {
                    // A failure is never hidden: the one that was seen today counts at least once.
                    let count = isToday ? run.runs : 1
                    runs += count
                    failed += count
                    (marks[place], jobs[place]) = (.failed, row.id)
                    if lastFailure.map({ at >= $0.at }) ?? true { lastFailure = (at, HumanNaming.jobTitle(row.name)) }
                } else if isToday {
                    runs += run.runs
                    if jobs[place] == nil { jobs[place] = row.id }
                    if run.status == "ok", marks[place] != .failed { marks[place] = .ran } else if marks[place] != .failed, marks[place] != .ran { marks[place] = .unclear }
                }
            }
            for due in row.dueToday(after: read, last: last, until: end) where isOld || due.at > now {
                toCome += due.runs
                let place = slot(due.at)
                if jobs[place] == nil { jobs[place] = row.id }
                if marks[place] == nil || marks[place] == .notSeen { marks[place] = due.at > now ? .toCome : .notSeen }
            }
        }
        if let lastFailure {
            failedSlot = slot(lastFailure.at)
            failedName = lastFailure.name + (failed > 1 ? ", \(failed - 1) more" : "")
        }
    }
}

extension CLIStatusSnapshot {
    /// When the steps of the jobs were read, for the day of one job.
    public var stepsAt: String? { at([.steps]) }
}

extension CLIJobRow {
    /// When the job is still due before `end`. A job that runs every few minutes counts from its last run that was seen.
    func dueToday(after read: Date, last: Date?, until end: Date) -> [(at: Date, runs: Int)] {
        // The CLI sends a plan only for a job that is loaded and not off. `nextRun` of a whole job is there in any case, so only a step uses it.
        var due = (laterToday ?? (isStage ? [nextRun].compactMap { $0 }.map { CLIDueRuns(at: $0) } : [])).compactMap { due in JobRunFormatting.parseDate(due.at).map { (at: $0, runs: due.runs) } }
        if let every = intervalSec, every >= 60 {
            let step = TimeInterval(every), anchor = min(last ?? read, read)
            let first = anchor.addingTimeInterval((max(0, read.timeIntervalSince(anchor)) / step).rounded(.down) * step + step)
            due += stride(from: first.timeIntervalSince1970, to: end.timeIntervalSince1970, by: step).map { (Date(timeIntervalSince1970: $0), 1) }
        }
        return due.filter { $0.at > read && $0.at < end }
    }
}
