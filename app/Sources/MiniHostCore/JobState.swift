import Foundation

/// The one word a job gets on every screen. Only a real failure says Failed.
public enum JobState: Equatable, Sendable, CaseIterable {
    case failed, waiting, notLoaded, unknown, notRead, neverRun, running, healthy
    /// Did not run since the Mac started, and did not have to: nobody asked for it, or its time is still to come.
    case idle
    /// The same, but its last known result was a failure, and no newer run has answered it.
    case failedBefore
    /// It failed, and the agent has it for less than four hours.
    case withAgent
    /// The agent had it for four hours, and no new run was seen.
    case noNews
    /// Nobody knows if the agent got it.
    case notSure

    public var label: String {
        switch self {
        case .failed: return "Failed"
        case .waiting: return "Waiting"
        case .notLoaded: return "Not loaded"
        case .unknown: return "Unknown"
        case .notRead: return "Not read"
        case .neverRun: return "Never run"
        case .running: return "Running"
        case .healthy: return "Healthy"
        case .idle: return "Not run yet"
        case .failedBefore: return "Failed before"
        case .withAgent: return "With the agent"
        case .noNews: return "No news"
        case .notSure: return "Not sure"
        }
    }

    /// The job did not fail, and Mini Host cannot say that it is fine.
    public var hasNoResult: Bool { self == .notLoaded || self == .unknown || self == .notRead || self == .neverRun || self == .failedBefore }
    /// The one rule of the counts: a failed job is open, unless an agent has had it for less than four hours.
    public var isOpenFailure: Bool { self == .failed || self == .noNews || self == .notSure }
    /// launchd cannot start a job that is not loaded.
    public var canStart: Bool { self != .notLoaded && self != .unknown && self != .notRead }
    /// Ran well, or runs now. A job that never ran is not ok, and is not a problem when it did not have to run.
    public var isOK: Bool { self == .healthy || self == .running }

    /// What the last run says. `waiting` needs the password scripts, so `JobTable.state` adds it.
    static func of(cliState: String?, running: Bool, exitCode: Int?, exitText: String) -> JobState {
        switch cliState {
        case "failed": return .failed
        case "running": return .running
        case "ok": return .healthy
        case "scheduled": return .neverRun
        case .some: return exitText == "unloaded" ? .notLoaded : exitText == "not read" ? .notRead : .unknown
        case nil: break
        }
        // A CLI that predates the state field.
        if let exitCode, exitCode != 0 { return .failed }
        if running { return .running }
        if exitCode == 0 { return .healthy }
        if exitText == "never" || exitText == "never exited" { return .neverRun }
        return exitText == "unloaded" ? .notLoaded : .unknown
    }
}

/// What the Jobs table shows in place of rows.
public enum JobsTableNote: Equatable, Sendable {
    /// The first read has not ended, so the app does not know if there are jobs.
    case notRead
    case noJobs
    /// Nobody told Mini Host which jobs this Mac has.
    case notSetUp
    /// There are jobs, and not one of their records could be read.
    case noneReadable
    case noMatch(title: String, text: String, button: String)

    /// `groups` are the ones of the picked nodes.
    public static func of(_ status: CLIStatusSnapshot?, groups: [CLISystemGroup]? = nil, shown: Int, query: String, filter: String?) -> JobsTableNote? {
        // The jobs of another node show also when the Mini was never read.
        guard status != nil || groups?.isEmpty == false else { return .notRead }
        let health = groups.map { JobHealth($0.flatMap(\.rows), unreadable: $0.reduce(0) { $0 + $1.unreadable }) } ?? JobHealth(status), total = health.total
        if total == 0, status?.isWithoutSettings == true, status?.errors.isEmpty == false { return .noneReadable }
        if total == 0 { return status?.hasJobs == false ? .notSetUp : .noJobs }
        if health.unreadable == total { return .noneReadable }
        guard shown == 0 else { return nil }
        let still = total == 1 ? "The 1 job is still here." : "All \(total) jobs are still here."
        let words = query.trimmingCharacters(in: .whitespacesAndNewlines)
        if !words.isEmpty { return .noMatch(title: "No job matches \(words)", text: still, button: "Clear search") }
        return .noMatch(title: "No \(filter?.lowercased() ?? "such") jobs", text: still, button: "Show all jobs")
    }
}

/// The pane next to a table. It is open when a row is picked, and closed when none is.
public enum DetailPane {
    /// The picked row after a click: a click on the picked row lets go of it.
    public static func pick(_ id: String, picked: String?) -> String? { id == picked ? nil : id }

    /// The picked row after a new read. A row that is gone closes the pane, and nothing is picked in its place.
    public static func keep(_ picked: String?, in ids: [String]) -> String? { picked.flatMap { ids.contains($0) ? $0 : nil } }
}
