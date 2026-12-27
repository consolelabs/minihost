import Foundation

/// One system in the Jobs table, on the same columns as its jobs.
public struct JobGroupRow: Identifiable, Sendable, Equatable {
    public let id, title: String
    public let rows: [CLIJobRow]
    /// Also the ones that a search or a filter hides.
    public let allRows: [CLIJobRow]
    public let health: JobHealth

    public var countText: String { JobHealth.jobs(health.total) }
    public var pillText: String { health.pillText }

    /// Rows of a long group that show before the "Show more" line.
    public var shortRows: [CLIJobRow] { rows.count > 20 ? Array(rows.prefix(4)) : rows }

    public func moreText(pending: [CLIPendingScript]) -> String? {
        let hidden = rows.dropFirst(shortRows.count)
        guard !hidden.isEmpty else { return nil }
        let states = hidden.filter(\.node.isCurrent).map { JobTable.state($0, pending: pending) }, old = hidden.count - states.count
        let words: [(String, (JobState) -> Bool)] = [
            ("failed", { $0 == .failed }), ("without news", { $0 == .noNews }), ("not sure", { $0 == .notSure }), ("with the agent", { $0 == .withAgent }), ("waiting", { $0 == .waiting }), ("with no result", \.hasNoResult), ("healthy", \.isOK), ("not run yet", { $0 == .idle }),
        ]
        let parts = (words.map { word, fits in (states.filter(fits).count, word) } + [(old, "from before")]).filter { $0.0 > 0 }
        return "Show " + parts.enumerated().map { "\($1.0) \($0 == 0 ? "more " : "")\($1.1)" }.joined(separator: ", ")
    }
}

public enum JobTable {
    /// Groups with rows left after `keep`: most failed first, then waiting, then no result, then the CLI's order.
    public static func groups(
        _ groups: [CLISystemGroup], pending: [CLIPendingScript], isFiltered: Bool = false, keep: (CLIJobRow) -> Bool = { _ in true }
    ) -> [JobGroupRow] {
        let built = groups.compactMap { group -> JobGroupRow? in
            let rows = worstFirst(group.rows.filter(keep), pending: pending)
            // A filter cannot match a record that was not read, so it does not count there.
            let health = JobHealth(rows, unreadable: isFiltered ? 0 : group.unreadable, pending: pending)
            guard health.total > 0 else { return nil }
            return JobGroupRow(id: group.id, title: HumanNaming.systemTitle(group.title), rows: rows, allRows: group.rows, health: health)
        }
        return built.enumerated().sorted { a, b in
            (b.element.health.open, b.element.health.waiting, b.element.health.notKnown, a.offset) < (a.element.health.open, a.element.health.waiting, a.element.health.notKnown, b.offset)
        }.map(\.element)
    }

    /// The parent of a stage, and how many of its other stages are ok out of all of them.
    public static func parentFacts(for row: CLIJobRow, in allRows: [CLIJobRow]) -> (parent: String, steps: String)? {
        guard row.isStage, let slash = row.name.firstIndex(of: "/") else { return nil }
        let stages = row.neighbours(allRows).filter { $0.isStage && $0.name.hasPrefix(row.name[...slash]) }
        let ok = stages.filter { $0.id != row.id && $0.lastRunState.isOK }.count
        return (HumanNaming.jobTitle(String(row.name[..<slash])), "\(ok) of \(stages.count) ok")
    }

    public static func state(_ row: CLIJobRow, pending: [CLIPendingScript]) -> JobState {
        isWaiting(row, pending: pending) ? .waiting : row.lastRunState
    }

    /// Did not fail, but blocked on a pending password script named after the job.
    public static func isWaiting(_ row: CLIJobRow, pending: [CLIPendingScript]) -> Bool {
        guard row.node.isCurrent else { return false }
        // The password scripts are on the Mini, and another node can have a job with the same name.
        guard row.node == .mini else { return row.lastRunState == .waiting }
        guard !row.isProblem, row.issue != .withAgent else { return false }
        let leaf = HumanNaming.jobTitle(row.name).lowercased()
        return pending.contains { script in
            let key = script.name.replacingOccurrences(of: ".sh", with: "").replacingOccurrences(of: "-apply", with: "").lowercased()
            return !key.isEmpty && (leaf == key || row.name.lowercased().hasSuffix(".\(key)"))
        }
    }

    /// A stage writes into its parent's log when it has none of its own.
    public static func logPath(for row: CLIJobRow, in allRows: [CLIJobRow]) -> String? {
        guard row.node.allows(.readLog) else { return nil }
        if let own = row.logPath { return own }
        guard row.isStage, let slash = row.name.firstIndex(of: "/") else { return nil }
        let parent = String(row.name[..<slash])
        return row.neighbours(allRows).first { !$0.isStage && $0.name == parent }?.logPath
    }

    /// Failed, waiting, no result, running, healthy, not run yet. Rows of one state keep the order of the CLI.
    public static func worstFirst(_ rows: [CLIJobRow], pending: [CLIPendingScript]) -> [CLIJobRow] {
        func rank(_ row: CLIJobRow) -> Int {
            // Rows from before need no look, so they stand with the ones that run or are fine.
            if !row.node.isCurrent { return row.running ? 5 : 6 }
            switch state(row, pending: pending) {
            case .failed: return 0
            case .noNews, .notSure: return 1
            case .waiting: return 2
            case .withAgent: return 3
            case .notLoaded, .unknown, .notRead, .neverRun, .failedBefore: return 4
            case .running: return 5
            case .healthy: return 6
            case .idle: return 7
            }
        }
        return rows.enumerated().sorted { (rank($0.element), $0.offset) < (rank($1.element), $1.offset) }.map(\.element)
    }
}

/// The groups of the Jobs page in reading order: the open ones, then the closed ones that need a look, then the healthy ones.
public struct JobList: Equatable, Sendable {
    public let open, attention, healthy, before: [JobGroupRow]

    public init(_ groups: [JobGroupRow], isOpen: (JobGroupRow) -> Bool) {
        open = groups.filter(isOpen)
        let closed = groups.filter { !isOpen($0) }
        (attention, healthy) = (closed.filter { !$0.health.isHealthy && !$0.health.isFromBefore }, closed.filter(\.health.isHealthy))
        before = closed.filter(\.health.isFromBefore)
    }

    /// Which groups stand open. With nothing wrong none does. Otherwise the first one, and all with trouble when the list is short.
    public static func opens(_ group: JobGroupRow, in shown: [JobGroupRow], isFiltered: Bool, entryJob: String?) -> Bool {
        if isFiltered || group.rows.contains(where: { $0.id == entryJob }) { return true }
        return !group.health.isHealthy && !group.health.isFromBefore && (group.id == shown.first?.id || shown.reduce(0) { $0 + $1.rows.count } <= 12)
    }

    public var attentionTitle: String {
        attention.allSatisfy { $0.health.open + $0.health.waiting > 0 } ? "Failed or waiting" : "Needs a look"
    }
}

/// The lines of the pane of a job. A fact that is not known has no line.
public enum JobFacts {
    public static func rows(for row: CLIJobRow, in allRows: [CLIJobRow], now: Date) -> [(name: String, value: String)] {
        var out = [(name: "Type", value: HumanNaming.jobKind(row))]
        if let last = row.lastRuns?.last {
            let took = JobRunFormatting.formatDuration(row.lastDurationSec)
            out.append(("Last run", HumanNaming.dayAndTime(last.start, now: now) + (took.isEmpty ? "" : ", \(took)")))
        }
        if let next = row.nextRun, !next.isEmpty { out.append(("Next run", HumanNaming.dayAndTime(next, now: now))) }
        if row.lastExitCode != nil || !row.lastExitText.isEmpty { out.append(("Last exit", row.lastExitCode.map(String.init) ?? row.lastExitText)) }
        if let facts = JobTable.parentFacts(for: row, in: allRows) {
            out += [("Parent job", facts.parent), ("Other steps", facts.steps)]
        } else {
            out += (row.packaging.isEmpty ? [] : [("Packaging", row.packaging)]) + [("Domain", row.domain)]
            if let bundle = row.associatedBundleID { out.append(("Bundle ID", bundle)) }
        }
        return out
    }
}

public enum ArrowKeys {
    /// The row an arrow key lands on. It stops at both ends, and starts at the first row when nothing is selected.
    public static func next<ID: Equatable>(in ids: [ID], from current: ID?, by step: Int) -> ID? {
        guard let current, let index = ids.firstIndex(of: current) else { return ids.first }
        return ids[min(max(index + step, 0), ids.count - 1)]
    }
}

public enum RunDotTone: Equatable, Sendable {
    case ok, failed, unknown
}

public enum JobRunFormatting {
    public static func dotTone(for run: CLIJobRunRecord) -> RunDotTone {
        switch run.status?.lowercased() {
        case "ok": return .ok
        case "failed", "fail": return .failed
        case "unknown": return .unknown
        default:
            guard let code = run.exitCode else { return .unknown }
            return code == 0 ? .ok : .failed
        }
    }

    public static func statusLabel(for run: CLIJobRunRecord) -> String {
        if let code = run.exitCode { return "exit \(code)" }
        switch dotTone(for: run) {
        case .ok: return "ok"
        case .failed: return "failed"
        case .unknown: return "unknown"
        }
    }

    public static func formatDuration(_ sec: Int?) -> String {
        guard let sec, sec >= 0 else { return "" }
        if sec < 60 { return "\(sec)s" }
        if sec < 3600 { return "\(sec / 60)m" }
        return "\(sec / 3600)h"
    }

    public static func formatNextRun(_ iso: String?, now: Date = Date()) -> String {
        guard let iso, let date = parseDate(iso) else { return "" }
        let delta = Int(date.timeIntervalSince(now).rounded())
        if delta < 0 { return "overdue" }
        if delta < 3600 { return "in \(max(1, delta / 60))m" }
        if delta < 86_400 { return HumanNaming.shortTimestamp(iso) }
        let f = DateFormatter()
        f.dateFormat = "MM/dd"
        return f.string(from: date)
    }

    public static func formatRunTime(_ iso: String?) -> String {
        guard let date = parseDate(iso) else { return "--" }
        let f = DateFormatter()
        f.dateFormat = "MM/dd HH:mm"
        return f.string(from: date)
    }

    /// One for all: to make it takes longer than to read a time with it, and a page reads thousands of them. It can be used from any thread.
    private static let isoTime = ISO8601DateFormatter()

    public static func parseDate(_ iso: String?) -> Date? {
        guard let iso, !iso.isEmpty else { return nil }
        // The CLI writes one to nine digits of a second. The formatter takes three, so they are read apart.
        guard let part = iso.contains(".") ? iso.range(of: #"\.\d+"#, options: .regularExpression) : nil else { return isoTime.date(from: iso) }
        return isoTime.date(from: iso.replacingCharacters(in: part, with: "")).map { $0 + (Double("0" + iso[part]) ?? 0) }
    }
}
