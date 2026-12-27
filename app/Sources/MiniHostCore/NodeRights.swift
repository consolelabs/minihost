/// How much of a node may be read, as `minihost fleet status` says it. An unknown word means nothing.
public enum NodeAccess: String, CaseIterable, Sendable {
    case none, full, jobs, runnerpool, liveness
}

public enum NodeAction: String, CaseIterable, Sendable {
    case seeJobs = "see_jobs", seeRunner = "see_runner", seeAlive = "see_alive", readLog = "read_log", runJob = "run_job"
    case changeHost = "change_host", changeCINode = "change_ci_node", handToAgent = "hand_to_agent", openSSH = "open_ssh", copyCLI = "copy_cli", seeUse = "see_use"
}

/// The same table as `internal/fleet/rights.go`. One file with every pair, `testdata/rights.json`, tests both.
public enum NodeRights {
    public static func allows(_ access: NodeAccess, _ action: NodeAction) -> Bool {
        switch access {
        case .none: return false
        case .full: return [.seeJobs, .readLog, .runJob, .changeHost, .handToAgent].contains(action)
        case .jobs: return [.seeJobs, .openSSH, .copyCLI, .seeUse].contains(action)
        case .runnerpool: return action == .seeRunner
        case .liveness: return action == .seeAlive
        }
    }
}

/// The node a job runs on. A job of `minihost status` is always on the Mini.
public struct JobNode: Equatable, Sendable {
    public let id, name: String
    public let access: NodeAccess
    /// The node answered the last read. Otherwise its rows are from before, and none of them counts as failed or running.
    public let isCurrent: Bool
    public static let mini = JobNode(id: "mini", name: "Mini", access: .full)

    public init(id: String, name: String, access: NodeAccess, isCurrent: Bool = true) {
        (self.id, self.name, self.access, self.isCurrent) = (id, name, access, isCurrent)
    }

    public func allows(_ action: NodeAction) -> Bool { NodeRights.allows(access, action) }

    /// Next to buttons that are off. Nil when they are not.
    public var viewOnlyText: String? {
        if allows(.runJob) { return nil }
        return access == .runnerpool ? "View only. Another team shares this Mac." : "View only for now. Read the log and run the job on \(name) itself."
    }
}
