import Foundation

/// What Mini Host knows of the settings of this Mac. It is computed each time, and never stored.
///
///   from            what happens                                        to
///   neverLooked     Look Around is pressed                              looking
///   looking         an answer says `no_settings`                        noSettings
///   looking         an answer does not say it                           settings
///   looking         the command line tool cannot use the settings file  brokenSettings
///   noSettings      a settings file came, and the next answer read it   settings
///   settings        the file went away or has a mistake                 brokenSettings (gone and named nowhere: noSettings)
///   brokenSettings  the file is good again                              settings
public enum SettingsState: Equatable, Sendable {
    case neverLooked, looking, noSettings, settings, brokenSettings

    /// `failed`: the last read of the status ended with an error, so its numbers are from before and `version` knows better.
    public static func of(isFirst: Bool, status: CLIStatusSnapshot?, failed: Bool, version: CLIVersionReport?) -> SettingsState {
        if isFirst { return .neverLooked }
        if let status, !failed { return status.isWithoutSettings ? .noSettings : .settings }
        if version?.settingsProblem != nil { return .brokenSettings }
        if version?.noSettings == true { return .noSettings }
        return status.map { $0.isWithoutSettings ? .noSettings : .settings } ?? .looking
    }

}

extension CLIStatusSnapshot {
    /// The command line tool works with what it sees of this Mac. That is a normal state, and no error.
    public var isWithoutSettings: Bool { noSettings == true }
    var hasMuchSwap: Bool { metrics.swapUsedMB > 4096 }
    /// The limits of `evalStatus` in the command line tool.
    var isLoaded: Bool { hasMuchSwap || (coreCount > 0 && metrics.load1 > Double(coreCount) * 3) }
    /// The tool warns, and the load or the swap is a reason.
    var isBusy: Bool { status == "amber" && isLoaded }
    /// Nothing at all was read: no job, no disk, and a probe says so.
    var isSilent: Bool { !errors.isEmpty && JobHealth(self).ok + JobHealth(self).failed == 0 && disks.allSatisfy { !$0.isRead || $0.usedPct == nil } }
}
extension CLITopologyReport { public var isWithoutSettings: Bool { noSettings == true } }
extension CLIPlanReport { public var isWithoutSettings: Bool { noSettings == true } }

extension HostReads {
    /// Every page asks this: then it shows no plan, no run, no copy to another Mac, and nothing that the person never set up.
    public var onlyLooks: Bool { settings == .noSettings }
    public var settings: SettingsState { .of(isFirst: false, status: status, failed: errors[.status] != nil, version: version) }

    /// No part gave a number, and nobody reads for the first time any more. The status can end with an error, or answer with nothing but silent probes.
    var isSilent: Bool {
        guard topology?.disks.contains(where: \.hasLevel) != true else { return false }
        if let status { return status.isSilent }
        return topology == nil && [HostPart.status, .topology].allSatisfy { errors[$0]?.kind == .timedOut }
    }
}

/// The words of the boards FirstNone, FirstOverview and FirstFailed. They stand only on a Mac without settings.
public enum OnlyLooks {
    public static let failedTitle = "Your Mac did not answer"
    public static let failedText = "No part could be read in 30 seconds. launchctl and diskutil gave no answer."
    public static let noJobsTitle = "No jobs on this Mac yet"
    public static let noJobs = "None of yours. When macOS starts a program for you by itself, it shows here"
    public static let busyTitle = "This Mac is busy"
    public static let settingsRow = "None. Mini Host only looks at this Mac, and changes nothing by itself."
    public static let nothingWaits = "When something waits for you, for example a full disk, it shows here."
    public static let noAddresses = "When other machines can open something on this Mac, its address shows here."

    /// A start by a person shows the window, the icon in the menu bar is easy to miss. A start at login and one with `--background` show none.
    public static func opensWindow(atLogin: Bool, arguments: [String]) -> Bool { !atLogin && !arguments.contains("--background") }

    /// The first card of Overview. `isWrong`: something other than a job needs a look.
    public static func verdict(_ status: CLIStatusSnapshot, isWrong: Bool, now: Date) -> (title: String?, text: String) {
        let health = JobHealth(status), failed = status.groups.flatMap(\.rows).filter { $0.resultState == .failed }
        let watches = "Mini Host watches", unread = health.notKnown > 0 ? "\(JobHealth.jobs(health.notKnown)) \(health.notKnown == 1 ? "has" : "have") no result." : ""
        func say(_ parts: String...) -> String { parts.filter { !$0.isEmpty }.joined(separator: " ") }
        if let first = failed.first {
            let at = failed.count == 1 ? IssueBook.endOfRun(first).map { " at \(HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: $0), now: now))" } ?? "" : ""
            let names = failed.prefix(2).map { HumanNaming.jobTitle($0.name) } + (failed.count > 2 ? ["\(failed.count - 2) more"] : [])
            return ("\(JobHealth.jobs(failed.count)) \(failed.count == 1 ? "needs" : "need") a look", say("\(HostReads.joined(names)) failed\(at).", unread, isWrong || !unread.isEmpty || !status.errors.isEmpty ? "" : "Everything else works."))
        }
        let title = isWrong || !unread.isEmpty || !status.errors.isEmpty ? nil : status.isBusy ? busyTitle : "Everything works"
        let load = !status.isBusy ? "" : status.hasMuchSwap ? String(format: "It uses %.1f GB of swap.", status.metrics.swapUsedMB / 1024) : String(format: "Its load is %.0f on %d cores.", status.metrics.load1, status.coreCount)
        if health.total == 0 { return (title, status.errors.isEmpty ? say(load, "There are no jobs on this Mac yet. \(watches) the disk and the network.") : "The jobs of this Mac were not read.") }
        return (title, say(load, health.ok > 0 ? "\(JobHealth.jobs(health.ok)) \(health.ok == 1 ? "works" : "work")." : "", unread, "\(watches) \(health.total == 1 ? "it" : "them"), the disk and the network."))
    }

    public struct Row: Equatable, Sendable, Identifiable {
        public let title, detail, word: String, tone: NetRow.Tone
        public var id: String { title }
    }

    /// The group Health of Overview: the jobs, the disk and the network of this Mac.
    public static func health(_ reads: HostReads) -> [Row] {
        [reads.status.map(jobs) ?? Row(title: "Jobs", detail: "", word: "Not read", tone: .muted), disk(reads), network(reads.topology?.network)]
    }

    private static func jobs(_ status: CLIStatusSnapshot) -> Row {
        let health = JobHealth(status)
        guard health.total > 0 else { return status.errors.isEmpty ? Row(title: "Jobs", detail: noJobs, word: "0", tone: .muted) : Row(title: "Jobs", detail: "", word: "Not read", tone: .muted) }
        let rows = status.groups.flatMap(\.rows).map(\.resultState), unread = rows.filter { $0 == .notRead }.count + health.unreadable
        let parts = [(health.ok, "work"), (health.open + health.withAgent, "failed"), (unread, "not read"), (health.notKnown - unread, "without a result")]
        return Row(title: "Jobs", detail: parts.filter { $0.0 > 0 }.map { "\($0.0) \($0.0 == 1 && $0.1 == "work" ? "works" : $0.1)" }.joined(separator: ", "), word: "\(health.ok) of \(health.total) ok", tone: health.open > 0 ? .warn : health.isAllOK ? .ok : .muted)
    }

    private static func disk(_ reads: HostReads) -> Row {
        let used = reads.status?.disks.first { $0.isRead }?.usedPct ?? reads.topology?.disks.first { $0.hasLevel }?.usedPct
        let isFull = reads.topology?.disks.contains(where: \.isFull) == true || reads.status?.disks.contains { $0.isRead && !$0.ok } == true
        return Row(title: "Disk", detail: used == nil ? "" : "The inside disk of this Mac", word: used.map { "\($0)% full" } ?? "Not read", tone: used == nil ? .muted : isFull ? .warn : .ok)
    }

    private static func network(_ network: CLINetworkBlock?) -> Row {
        let router = network?.dns.routerIP ?? ""
        switch network?.internet {
        case .up, .noLink: return Row(title: "Network", detail: router.isEmpty ? "The internet answers" : "Online, through the router at \(router)", word: "Online", tone: .ok)
        case .noAddress: return Row(title: "Network", detail: "The internet answers, but the public address was not read", word: "Online", tone: .ok)
        case .silent: return Row(title: "Network", detail: "Nothing on the internet answers this Mac", word: "No answer", tone: .warn)
        case .notRead, nil: return Row(title: "Network", detail: "", word: "Not read", tone: .muted)
        }
    }
}

extension IssueCard {
    /// On a Mac without settings: what happened, and the log. Nothing starts a job.
    public func withoutRunning() -> IssueCard {
        var card = self
        card.buttons.removeAll { $0 == .runAgain }
        if card.buttons.first != buttons.first { card.isMainFirst = false }
        return card
    }
}
