import Foundation

/// The one answer to "is everything healthy", for a system and for the whole Mac. Jobs, Topology, Overview and the menu
/// read it, and none of them counts rows itself. A job Mini Host knows nothing about is never healthy.
public struct JobHealth: Equatable, Sendable {
    public private(set) var failed = 0
    public private(set) var waiting = 0
    /// Failed, and the agent has them.
    public private(set) var withAgent = 0
    /// Failed, sent, and nothing was heard for four hours.
    public private(set) var noNews = 0
    /// Failed, and nobody knows if the agent got them.
    public private(set) var notSure = 0
    /// Never run, not loaded, failed before the restart and not run since, or with a result that launchd does not give.
    public private(set) var noResult = 0
    /// Records that could not be read at all.
    public private(set) var unreadable = 0
    /// From a node that did not answer the last read. They are no failure and no good news, whatever they say.
    public private(set) var old = 0
    /// Ran well, runs now, or did not have to run yet.
    public private(set) var ok = 0

    public init() {}

    public init(_ rows: [CLIJobRow], unreadable: Int = 0, pending: [CLIPendingScript] = []) {
        self.unreadable = unreadable
        for row in rows {
            guard row.node.isCurrent else { old += 1; continue }
            let state = JobTable.state(row, pending: pending)
            switch state {
            case .failed: failed += 1
            case .withAgent: withAgent += 1
            case .noNews: noNews += 1
            case .notSure: notSure += 1
            case .waiting: waiting += 1
            case .neverRun, .notLoaded, .unknown, .notRead, .failedBefore: noResult += 1
            case .running, .healthy, .idle: ok += 1
            }
        }
    }

    public init(_ group: CLISystemGroup, pending: [CLIPendingScript] = []) {
        self.init(group.rows, unreadable: group.unreadable, pending: pending)
    }

    public init(_ status: CLIStatusSnapshot?) {
        for group in status?.groups ?? [] {
            let one = JobHealth(group, pending: status?.pendingScripts ?? [])
            failed += one.failed; waiting += one.waiting; noResult += one.noResult; withAgent += one.withAgent; noNews += one.noNews; notSure += one.notSure; unreadable += one.unreadable; ok += one.ok
        }
    }

    public var total: Int { old + failed + waiting + withAgent + noNews + notSure + noResult + unreadable + ok }
    /// What the sidebar, Overview and the menu bar count.
    public var open: Int { failed + noNews + notSure }
    /// They did not fail, and nobody can say that they are fine.
    public var notKnown: Int { noResult + unreadable }
    /// Not one row of it is from now.
    public var isFromBefore: Bool { old > 0 && old == total }
    /// One row from before does not count against its system: the line above the list says that its node did not answer.
    public var isHealthy: Bool { ok + old == total && !isFromBefore }

    /// On Overview. Rows from before stand apart, because nobody knows if they are still fine.
    public var okText: String { "\(ok) / \(total - old) ok\(old > 0 ? ", \(old) old" : "")" }

    /// Green on Overview. No job at all is no good news.
    public var isAllOK: Bool { isHealthy && old == 0 && ok > 0 }

    /// The word of a system in the Jobs table. The worst comes first.
    public var pillText: String {
        if isFromBefore { return "From before" }
        if failed > 0 { return "\(failed) failed" }
        if noNews > 0 { return "\(noNews) without news" }
        if notSure > 0 { return "\(notSure) not sure" }
        if waiting > 0 { return "\(waiting) waiting" }
        if withAgent > 0 { return "\(withAgent) with the agent" }
        if noResult > 0 { return "\(noResult) no result" }
        return unreadable > 0 ? "\(unreadable) not read" : JobState.healthy.label
    }

    /// How a system or the Mac looks: like its worst job.
    public var state: JobState {
        if isFromBefore { return .unknown }
        if failed > 0 { return .failed }
        if noNews > 0 { return .noNews }
        if notSure > 0 { return .notSure }
        if waiting > 0 { return .waiting }
        if withAgent > 0 { return .withAgent }
        return notKnown > 0 ? .notLoaded : .healthy
    }

    public static func jobs(_ count: Int) -> String { "\(count) \(count == 1 ? "job" : "jobs")" }
}
