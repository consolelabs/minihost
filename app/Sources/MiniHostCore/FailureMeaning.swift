import Foundation

/// What a failure most likely means, from the exit code and the end of the log. It is always a guess, and the app says so.
public struct FailureMeaning: Equatable, Sendable {
    public enum Cause: String, CaseIterable, Sendable { case diskFull, noMemory, portTaken, notAllowed, signIn, noProgram, noNetwork, stopped }
    public let cause: Cause
    /// The line of the log that says it. Nil when only the exit code does.
    public var line: String?
    /// The port that is taken, or the disk in /Volumes that is full.
    public var subject: String?

    /// It stands behind the name of the job: "Nightly backup: the disk is full".
    public var short: String {
        switch cause {
        case .diskFull: "the disk is full"
        case .noMemory: "the memory was full"
        case .portTaken: subject.map { "port \($0) is taken" } ?? "its port is taken"
        case .notAllowed: "it may not read a file"
        case .signIn: "its sign-in was refused"
        case .noProgram: "a program is missing"
        case .noNetwork: "the other side did not answer"
        case .stopped: "something stopped it"
        }
    }

    /// The first cause wins in one line: a full disk also makes other errors.
    private static let words: [(Cause, [String])] = [
        (.diskFull, ["no space left", "enospc", "disk full", "disk is full", "disk quota exceeded"]),
        (.noMemory, ["out of memory", "cannot allocate memory"]),
        (.portTaken, ["address already in use", "eaddrinuse", "port is already allocated"]),
        (.signIn, ["permission denied (publickey", "authentication failed", "invalid credentials", "401 unauthorized", "token has expired", "token expired", "invalid api key"]),
        (.notAllowed, ["operation not permitted", "permission denied"]),
        (.noProgram, ["command not found", "executable file not found"]),
        (.noNetwork, ["could not resolve host", "network is unreachable", "no route to host", "connection refused", "connection timed out", "name resolution"]),
    ]

    /// `ranSince`: when the failed run began. A log that is older says nothing about it.
    public static func guess(exit: Int?, log: LogTail, ranSince: Date?) -> FailureMeaning? {
        let isOld = log.writtenAt.map { written in ranSince.map { written < $0.addingTimeInterval(-2) } ?? false } ?? false
        for line in isOld ? [] : log.lines.reversed() {
            let low = line.lowercased()
            // Such a line tells of a check that was good, or of a try before the last one.
            if [" ok ", "passed", "retrying"].contains(where: low.contains) { continue }
            guard let cause = words.first(where: { $0.1.contains(where: low.contains) })?.0 else { continue }
            return FailureMeaning(cause: cause, line: IssueCard.clean(line), subject: subject(of: cause, in: line))
        }
        switch exit {
        case 127: return FailureMeaning(cause: .noProgram)
        case 126: return FailureMeaning(cause: .notAllowed)
        case 137, 143, -9, -15: return FailureMeaning(cause: .stopped)
        default: return nil
        }
    }

    private static func subject(of cause: Cause, in line: String) -> String? {
        switch cause {
        // After an address, never after a time ("23:05:09") or a place in the source ("server.go:128").
        case .portTaken: IssueCard.clean(line).matches(of: #/(?:(?:^|[\s(\[\]*:]|localhost|\d\.\d{1,3}):|\bport )(\d{2,5})(?!\d|:\d)/#).last.flatMap { Int($0.1) }.flatMap { (10 ... 65535).contains($0) ? "\($0)" : nil }
        case .diskFull: line.firstMatch(of: #/\/Volumes\/([^\/:"']+)/#).map { String($0.1).tidy(40) }
        default: nil
        }
    }
}

/// One step to fix a failure. A button never changes this Mac by itself: it opens a place, or copies a command.
public struct FixStep: Equatable, Sendable {
    public enum Button: Equatable, Sendable {
        case storage, privacy, network, runAgain, openLog
        /// The command goes to the clipboard. `to` says in the menu what it is for.
        case copy(String, to: String)

        public var title: String {
            switch self {
            case .storage: "See What Fills It"
            case .privacy: "Open Settings"
            case .network: "Open Network"
            case .runAgain: "Run Again"
            case .openLog: "Open Log"
            case .copy: "Copy Command"
            }
        }
        /// In the menu nothing stands before it, so it says more.
        public var menuTitle: String {
            switch self {
            case .storage: "See What Fills the Disk"
            case .privacy: "Open Privacy Settings"
            case .network: "Show the Network"
            case .runAgain: "Run It Again..."
            case .openLog: "Open the Log"
            case .copy(_, let to): "Copy the Command to \(to)"
            }
        }
        public var symbol: String {
            switch self {
            case .storage: "internaldrive"
            case .privacy: "hand.raised"
            case .network: "network"
            case .runAgain: "arrow.clockwise"
            case .openLog: "doc.text"
            case .copy: "doc.on.doc"
            }
        }
    }
    public let title, text: String
    public var button: Button?
    /// The last step: the job runs once more.
    public var isRun = false
}

extension FailureMeaning {
    /// What to do about the cause, without the last step, which is to run the job again.
    /// `disks` and `services` are what the map of this Mac knows.
    func step(disks: [CLITopologyDisk], services: [CLIService], job: String) -> FixStep {
        switch cause {
        case .diskFull:
            let disk = subject.map { name in disks.first { $0.mount == "/Volumes/\(name)" } } ?? disks.first { $0.mount == "/" }
            let level = disk.flatMap { $0.isRead ? "It is \($0.usedPct)% full. " : nil } ?? ""
            return FixStep(title: subject.map { "Make room on the disk \($0)" } ?? "Make room on the disk", text: "\(level)Look at what fills it, and delete what you do not need.", button: .storage)
        case .noMemory: return FixStep(title: "Give it more memory", text: "Close a big program, or run the job when less runs.")
        case .portTaken:
            let other = services.first { "\($0.port)" == subject && $0.ownerJob != job }?.shownTitle.tidy(40)
            return FixStep(title: "Stop one of the two, or give one another port", text: other.map { "\($0) uses it." } ?? "The command shows which program uses it.", button: subject.map { .copy("lsof -nP -iTCP:\($0) -sTCP:LISTEN", to: "Find the Program") })
        case .notAllowed: return FixStep(title: "Let it read that place", text: "macOS keeps some folders and disks closed. Add the program of this job to Full Disk Access, or change who owns the file.", button: .privacy)
        case .signIn: return FixStep(title: "Give it a new key or password", text: "The other side refused the one it has.")
        case .noProgram: return FixStep(title: "Install the program, or write its whole path", text: "A job does not look in the folders that your Terminal knows.")
        case .noNetwork: return FixStep(title: "Check that the other side answers", text: "It can be off, or this Mac was offline.", button: .network)
        case .stopped: return FixStep(title: "Look at what ran at that time", text: "macOS, a person or another program ended it.")
        }
    }
}
