import Foundation

/// The five answers a full refresh reads. The scan of login items runs only on a click, so it stands apart.
public enum HostPart: CaseIterable, Sendable {
    case status, topology, devices, plan, doctor
}

/// What the app knows about one answer. A failed read keeps the old value, and says that it is old.
public struct ReadTrack: Equatable, Sendable {
    public enum Phase: Equatable, Sendable { case empty, loading, fresh, refreshing, stale }

    public private(set) var hasValue: Bool
    public private(set) var isReading = false
    /// Why the last read failed. It stays while the next read runs, so old numbers never look new in between.
    public private(set) var error: CLIError?

    public init(hasValue: Bool = false, error: CLIError? = nil) {
        self.hasValue = hasValue
        self.error = error
    }

    public var phase: Phase {
        if isReading { return hasValue ? .refreshing : .loading }
        if !hasValue { return .empty }
        return error == nil ? .fresh : .stale
    }

    /// False when a read runs already.
    public mutating func start() -> Bool {
        if isReading { return false }
        isReading = true
        return true
    }

    /// A value from another read, for example a speed test. A read that runs goes on.
    public mutating func gotValue() {
        (hasValue, error) = (true, nil)
    }

    /// Ends a read that does not count.
    mutating func drop() { isReading = false }

    public mutating func end(_ error: CLIError?) {
        isReading = false
        self.error = error
        if error == nil { hasValue = true }
    }
}

/// The one line above the content of a page: something is old or could not be read, with one next step.
public struct PageLine: Equatable, Sendable {
    /// Old numbers show a clock, a read that broke a warning sign, a network fault a plug.
    public enum Kind: Equatable, Sendable { case old, broken, unplugged }
    public let kind: Kind
    public let lead, text: String

    /// For a page that shows the jobs of other nodes too.
    public var aboutTheMini: PageLine { PageLine(kind: kind, lead: lead.replacingOccurrences(of: "could not read jobs.", with: "could not read the jobs of the Mini."), text: text) }
}

extension HostReads {
    /// Status is read each minute and the rest each five minutes. Older than this, the numbers are old even with no error.
    /// With a longer time between two reads they may miss two of them, too.
    /// With no window open the map and the plan are read once an hour, see `HostPace`. When it opens, the limit is the short one at once.
    public func maxAge(_ part: HostPart) -> TimeInterval {
        let late = !isWindowOpen && [.topology, .plan].contains(part) ? HostPace.closed * 60 : 0
        return max(part == .status ? 5 * 60 : 15 * 60 + late, 3 * readEvery)
    }

    func readAt(_ part: HostPart) -> String? {
        switch part {
        case .status: return status?.checkedAt
        case .topology: return topology?.generatedAt
        case .devices: return devices?.checkedAt
        case .plan: return plan?.generatedAt
        case .doctor: return doctor?.checkedAt
        }
    }

    /// The time of the oldest fact that a section shows from this answer.
    func readAt(_ part: HostPart, on section: AppSection) -> String? {
        guard part == .status, let status else { return readAt(part) }
        switch section {
        case .overview: return status.at([.disks, .tailnet, .jobSystems, .steps, .checks])
        case .jobs: return status.at([.jobSystems, .steps])
        case .setup: return status.at([.disks, .tailnet, .checks])
        case .network: return status.at([.tailnet])
        case .home, .machines, .reports, .needsYou, .apps, .nearby: return status.checkedAt
        }
    }

    /// The part a section stands on comes first.
    static func parts(of section: AppSection) -> [HostPart] {
        switch section {
        case .home, .machines, .reports, .apps, .nearby: return []
        case .jobs: return [.status]
        case .overview: return [.status, .topology, .plan]
        case .setup: return [.plan, .doctor, .topology, .status]
        case .needsYou: return [.status, .topology, .plan]
        case .network: return [.topology, .status, .devices]
        }
    }

    public func isOld(_ part: HostPart, now: Date) -> Bool {
        if errors[part] != nil { return true }
        guard let date = JobRunFormatting.parseDate(readAt(part)) else { return false }
        return now.timeIntervalSince(date) > maxAge(part)
    }

    /// Nil when every number on the page is new, and during the first read.
    public func line(for section: AppSection, now: Date) -> PageLine? {
        let parts = Self.parts(of: section)
        let old = parts.filter { isOld($0, now: now) }
        guard !old.isEmpty else { return partLine(parts) }
        let failures = old.compactMap { errors[$0] }
        let dated = old.filter { JobRunFormatting.parseDate(readAt($0)) != nil }
        let time = dated.compactMap { readAt($0, on: section) }.min { JobRunFormatting.parseDate($0)! < JobRunFormatting.parseDate($1)! }

        if let wrong = failures.first(where: { $0.kind == .wrongVersion }) {
            return PageLine(kind: .broken, lead: wrong.message, text: time.map { "These numbers are from \(HumanNaming.dayOrTime($0, now: now))." } ?? "")
        }
        let kinds = Set(failures.map(\.kind))
        let never = old.filter { !dated.contains($0) }
        guard let time else {
            return PageLine(kind: .broken, lead: "Mini Host could not read \(section == .overview && never.contains(.status) ? "this Mac" : Self.names(never, on: section)).", text: Self.sentence([Self.reason(kinds), upToDate(section, old: old)]))
        }
        let names = Self.names(dated, on: section), when = HumanNaming.dayOrTime(time, now: now)
        let isOne = dated.count == 1 && ["the plan", "the device list"].contains(names)
        if kinds == [.badData], never.isEmpty {
            return PageLine(
                kind: .broken, lead: "Mini Host could not read the latest \(names.replacingOccurrences(of: "the ", with: "").replacingOccurrences(of: "these ", with: "")).",
                text: "\(isOne ? "This one is" : "These are") from \(when). Update Mini Host if it happens again."
            )
        }
        let subject = names.prefix(1).uppercased() + names.dropFirst()
        let works = section == .jobs ? "You can still open logs." : (section == .overview ? "Logs and buttons still work." : upToDate(section, old: old))
        let gone = never.isEmpty ? "" : "Mini Host could not read \(Self.names(never, on: section))."
        return PageLine(
            kind: kinds == [.stopped] || kinds == [.missing] ? .broken : .old, lead: "\(subject) \(isOne ? "is" : "are") from \(when), \(HumanNaming.ago(time, now: now)).",
            text: Self.sentence([section == .jobs ? "" : Self.reason(kinds), gone, works])
        )
    }

    /// The CLI answered, but some of its probes did not, for example on a very busy Mac. The plan says this on its own card.
    private func partLine(_ parts: [HostPart]) -> PageLine? {
        let silent = Set(parts.flatMap { part -> [String] in
            switch part {
            case .status: return status?.errors ?? []
            case .topology: return topology?.errors ?? []
            case .devices: return devices?.errors ?? []
            case .doctor: return doctor?.errors ?? []
            case .plan: return []
            }
        }).count
        if silent == 0 { return nil }
        return PageLine(kind: .broken, lead: "The last check is not complete.", text: "\(silent) \(silent == 1 ? "probe" : "probes") did not answer, so numbers here can be missing or wrong.")
    }

    private static func sentence(_ parts: [String]) -> String { parts.filter { !$0.isEmpty }.joined(separator: " ") }

    static func reason(_ kinds: Set<CLIError.Kind>) -> String {
        if kinds.isEmpty { return "" }
        if kinds == [.timedOut] { return "The latest check timed out." }
        if kinds == [.stopped] { return "The last read stopped early." }
        if kinds == [.missing] { return "Mini Host cannot find its helper." }
        return "The latest check failed."
    }

    private static func names(_ parts: [HostPart], on section: AppSection) -> String {
        if section == .overview, parts.contains(.status) { return "these numbers" }
        return joined(parts.map { part in
            switch (part, section) {
            case (.status, .setup): return "the tailnets"
            case (.status, .needsYou): return "the scripts"
            case (.status, _): return "jobs"
            case (.topology, .network): return "network numbers"
            case (.topology, _): return "the disks"
            case (.devices, _): return "the device list"
            case (.plan, .needsYou): return "the manual steps"
            case (.plan, _): return "the plan"
            case (.doctor, _): return "the checks"
            }
        })
    }

    /// The parts of the page that are new, so the reader knows what to trust.
    private func upToDate(_ section: AppSection, old: [HostPart]) -> String {
        let fresh = Self.parts(of: section).filter { !old.contains($0) && $0 != .devices && $0 != .plan && readAt($0) != nil }
        guard !fresh.isEmpty else { return "" }
        let words = Self.names(fresh, on: section).replacingOccurrences(of: "the ", with: "")
        return "\(words.prefix(1).uppercased())\(words.dropFirst()) are up to date."
    }

    static func joined(_ words: [String]) -> String {
        words.count < 2 ? words.first ?? "" : words.dropLast().joined(separator: ", ") + " and " + words.last!
    }
}
