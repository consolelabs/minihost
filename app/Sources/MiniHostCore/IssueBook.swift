import Foundation

/// The newest run that was known when the packet was sent. Any other run is a new one.
public struct RunMark: Codable, Equatable, Sendable {
    public var runStart: String?
    public var runCount: Int?
    public var boot: String?
    enum CodingKeys: String, CodingKey { case runStart = "run_start", runCount = "run_count", boot }

    public init(_ row: CLIJobRow) { (runStart, runCount, boot) = (row.lastRuns?.last?.start, row.runCount, row.bootTime) }
    public init(runStart: String? = nil, runCount: Int? = nil, boot: String? = nil) { (self.runStart, self.runCount, self.boot) = (runStart, runCount, boot) }
}

/// A packet between the first and the newest one.
public struct SentPacket: Codable, Equatable, Sendable {
    public let packet: String
    public let sentAt: Date
    public fileprivate(set) var taken: Bool
    enum CodingKeys: String, CodingKey { case packet, sentAt = "sent_at", taken }
}

/// What the app remembers about one failed job that was sent. Job facts and file names only: no log, no packet text, no words of an error.
public struct IssueEntry: Codable, Equatable, Sendable {
    public internal(set) var job: String
    public var state: IssueState
    /// The 15 minutes, the four hours, and the one day of a fixed job, count from here.
    public var stateAt: Date
    public var backTo: IssueState?
    public var failedAt: Date?
    public var exit: Int?
    public var sentAt: Date?
    public var firstPacket, packet: String?
    public var firstSentAt: Date?
    public var tries: Int
    public var olderPackets: [SentPacket] = []
    /// Bot watch took the first packet. `taken` is about the newest one.
    public var firstTaken = false
    public var taken: Bool
    /// Orca gave no answer, and nothing since then says that the agent has it.
    public var unsure = false
    /// `unsure`, because Mini Host closed while it sent, and not because Orca gave no answer.
    public var closedInSend: Bool?
    /// The end of a good run that may have been before Send or after it. The card waits for the next run, and says so.
    public var unclearRun: Date?
    /// The end of the newest failed run of the first 15 minutes after Send. The card stays with the agent until they are over.
    public var failedAfterSend: Date?
    /// The send of several steps that this one was in, after it forgot the packet. Then its card still stands with the others.
    public var leftSend: String?
    public var mark: RunMark

    enum CodingKeys: String, CodingKey {
        case job, state, stateAt = "state_at", backTo = "back_to", failedAt = "failed_at", exit, sentAt = "sent_at"
        case firstPacket = "first_packet", packet, firstSentAt = "first_sent_at", tries = "try", olderPackets = "older_packets", firstTaken = "first_taken", taken, unsure, closedInSend = "closed_in_send", unclearRun = "unclear_run", failedAfterSend = "failed_after_send", leftSend = "left_send", mark
    }

    /// The steps of one send have the same one.
    var send: String? { leftSend ?? packet }

    /// Every packet that names this job.
    public var packets: Set<String> { Set([packet, firstPacket].compactMap { $0 } + olderPackets.map(\.packet)) }

    /// Bot watch has this packet.
    mutating func noteTaken(_ name: String) {
        if packet == name { taken = true }
        if firstPacket == name { firstTaken = true }
        for index in olderPackets.indices where olderPackets[index].packet == name { olderPackets[index].taken = true }
    }

    /// Every packet that was sent, the oldest first.
    private(set) var sent: [SentPacket] {
        get {
            var all = olderPackets
            if let firstPacket, firstPacket != packet { all.insert(SentPacket(packet: firstPacket, sentAt: firstSentAt ?? sentAt ?? stateAt, taken: firstTaken), at: 0) }
            if let packet { all.append(SentPacket(packet: packet, sentAt: sentAt ?? stateAt, taken: taken)) }
            return all
        }
        set {
            (firstPacket, firstTaken) = (newValue.first?.packet, newValue.first?.taken ?? false)
            (packet, taken) = (newValue.last?.packet, newValue.last?.taken ?? false)
            // With no packet left the card still says when the last one was sent.
            if let first = newValue.first, let last = newValue.last { (firstSentAt, sentAt) = (first.sentAt, last.sentAt) }
            (olderPackets, tries) = (Array(newValue.dropFirst().dropLast()), max(1, newValue.count))
        }
    }

    /// The job works, so the entry forgets every packet that nobody took. Returns the names that stay and the ones that go.
    mutating func keepTaken() -> (stay: [String], go: [String]) {
        let all = sent
        sent = all.filter(\.taken)
        return (sent.map(\.packet), all.filter { !$0.taken }.map(\.packet))
    }

    /// Puts a packet in its place by the time of its send. True when it is the newest one now.
    mutating func add(_ new: SentPacket) -> Bool {
        let all = sent, place = all.firstIndex { $0.sentAt > new.sentAt } ?? all.count
        sent = all[..<place] + [new] + all[place...]
        return place == all.count
    }

    /// The newest packet was never sent, so the one before it counts again.
    mutating func withdraw() {
        if packet == firstPacket { (firstPacket, firstTaken) = (nil, false) }
        if let last = olderPackets.popLast() {
            (packet, sentAt, taken) = (last.packet, last.sentAt, last.taken)
        } else if firstPacket != nil {
            (packet, sentAt, taken) = (firstPacket, firstSentAt, firstTaken)
        } else {
            (packet, taken) = (nil, false)
        }
        if tries > 1 { tries -= 1 }
    }
}

/// Every failed job that was sent, and the card that is open. Time and reads come in, moves and file names go out.
public struct IssueBook: Equatable, Sendable {
    public static let quietAfter: TimeInterval = 4 * 3600
    /// An agent has had no time to repair anything before that, so a failure is only noted.
    public static let earlyFor: TimeInterval = 15 * 60
    public static let fixedFor: TimeInterval = 24 * 3600
    /// An always-on job works when the same run is up for so long.
    static let upFor: TimeInterval = 5 * 60

    /// What a packet says about a failure.
    public struct Failure: Equatable, Sendable {
        public let at: Date?
        public let exit: Int?
        /// The start of the run, as the CLI wrote it.
        public let run: String?
    }

    /// The card that asks before a send. It is never saved, because nothing was sent.
    public struct Card: Equatable, Sendable {
        public let job: String
        public fileprivate(set) var backTo: IssueState?
        /// The failure that the card was opened for. launchd can forget it while the card is open.
        fileprivate(set) var failure: Failure?
        /// The run that the card shows, when the job has no entry yet.
        fileprivate var mark: RunMark?
    }

    /// A packet that nobody needs any more.
    public enum OldFile: Equatable, Hashable, Sendable {
        /// It leaves the folder that bot watch reads. When bot watch has it already, nothing happens.
        case unsent(String)
        /// No entry names it now, so it goes from both folders.
        case everywhere(String)
    }

    public private(set) var entries: [String: IssueEntry] = [:]
    /// The open question. Several steps of one parent have a card each, and one send.
    public private(set) var cards: [Card] = []
    public var card: Card? { cards.first }
    func card(of job: String) -> Card? { cards.first { $0.job == job } }
    /// Files to delete after the entries are saved.
    public private(set) var oldFiles: [OldFile] = []
    /// Packets that nobody took yet and that have to be written again: a job in it failed once more, or one of its steps left.
    public private(set) var rewrites: [String] = []
    /// Jobs that went away with their entry. One line says so.
    public private(set) var gone: [String] = []
    private var missing: [String: Int] = [:]
    /// The run of an always-on job, the time between reads that both saw it, and the last of them.
    private var up: [String: (count: Int, boot: String?, seconds: TimeInterval, seen: Date)] = [:]

    public static func == (a: IssueBook, b: IssueBook) -> Bool { a.entries == b.entries && a.cards == b.cards && a.oldFiles == b.oldFiles && a.gone == b.gone && a.rewrites == b.rewrites }

    /// `isGone`: the packet with this name is in neither folder.
    public init(_ saved: [IssueEntry] = [], now: Date = Date(), isGone: (String) -> Bool = { _ in false }) {
        for var entry in saved {
            var facts = IssueFacts()
            (facts.savedState, facts.isTaken, facts.isPacketGone) = (entry.state, entry.taken, entry.packet.map(isGone) ?? false)
            guard let to = IssueMachine.move(.none, .resume, facts)?.to, to != .none else { continue }
            // The app died during the send, so nobody knows if Orca got it. A packet that was never written was not sent.
            // When bot watch has the packet, that is known, whatever Orca would have said.
            if to != entry.state { (entry.state, entry.stateAt, entry.unsure) = (to, min(entry.sentAt ?? entry.stateAt, now), to == .notSure) }
            if facts.savedState == .sending, to == .notSure { entry.closedInSend = true }
            if to == .withAgent { entry.backTo = nil }
            entries[entry.job] = entry
        }
    }

    /// The entries as they are, for a picture of a send in progress.
    public init(drawing entries: [IssueEntry]) { self.entries = Dictionary(entries.map { ($0.job, $0) }) { first, _ in first } }

    public func state(_ job: String) -> IssueState { card(of: job) != nil ? .asking : entries[job]?.state ?? .none }

    /// The one rule: a failed job is open, unless an agent has had it for less than four hours.
    public static func isOpen(_ state: IssueState, failed: Bool) -> Bool {
        switch state {
        case .none: return failed
        case .withAgent, .fixed: return false
        default: return true
        }
    }

    public func isOpen(_ row: CLIJobRow) -> Bool { Self.isOpen(state(row.id), failed: row.resultState == .failed) }

    public mutating func takeOldFiles() -> [OldFile] { defer { oldFiles = [] }; return oldFiles }
    public mutating func takeRewrites() -> [String] { defer { rewrites = [] }; return rewrites }
    /// A step of the packet was not read, so it is written after a later read.
    public mutating func rewriteLater(_ name: String) { rewrites.append(name) }
    /// After a start: a packet that nobody took can still name a step that left it, when the app was closed before it was written again.
    public mutating func findRewrites(_ notes: [PacketFolder.Note]) {
        for (file, notes) in Dictionary(grouping: notes.filter { !$0.isTaken }, by: \.file) {
            let jobs = entries.values.filter { $0.packet == file && !$0.taken }.map(\.job)
            if !jobs.isEmpty, !notes.allSatisfy({ note in jobs.contains { $0.hasSuffix(":\(note.label)") } }) { rewriteLater(file) }
        }
    }
    public mutating func takeGone() -> [String] { defer { gone = [] }; return gone }

    // MARK: - what the owner does

    /// Hand to agent, Send again, Cancel, Close, Dismiss. `row` is nil when the last read did not have the job.
    @discardableResult
    public mutating func press(_ event: IssueEvent, _ job: String, row: CLIJobRow?, now: Date) -> IssueMove? {
        var facts = IssueFacts()
        facts.looksFailed = row?.resultState == .failed
        facts.maySend = row?.node.allows(.handToAgent) ?? true
        return apply(event, job, facts, row: row, now: now)
    }

    /// Send or Try again. The entry has the name of the file before the file is there, so a crash in between is not forgotten.
    public mutating func send(_ row: CLIJobRow, packet: String, now: Date) -> IssueEntry? {
        let from = state(row.id), back = card(of: row.id)?.backTo
        guard row.node.allows(.handToAgent), let move = IssueMachine.move(from, .confirm), move.to == .sending else { return nil }
        if entries[row.id] == nil { forgetReads(row.id) }
        var entry = entries[row.id] ?? IssueEntry(job: row.id, state: .sending, stateAt: now, tries: 0, taken: false, mark: RunMark(row))
        if from == .asking {
            entry.backTo = back
            if let last = entry.packet, let sentAt = entry.sentAt, last != entry.firstPacket { entry.olderPackets.append(SentPacket(packet: last, sentAt: sentAt, taken: entry.taken)) }
            if entry.packet == entry.firstPacket { entry.firstTaken = entry.taken }
            entry.tries = entry.firstPacket == nil ? 1 : entry.tries + 1
            // After Failed again the last failure is the one in `stateAt`.
            let failure = failure(row, row.id)
            (entry.failedAt, entry.exit) = (failure?.at ?? (back == .failedAgain ? entry.stateAt : entry.failedAt) ?? now, failure?.exit)
            (entry.packet, entry.leftSend) = (packet, nil)
        }
        if entry.firstPacket == nil { (entry.firstPacket, entry.firstSentAt) = (entry.packet, now) }
        if entry.tries == 1 { entry.firstSentAt = now }
        (entry.state, entry.stateAt, entry.sentAt, entry.taken, entry.unsure, entry.unclearRun, entry.mark) = (.sending, now, now, false, false, nil, RunMark(row))
        (entry.closedInSend, entry.failedAfterSend) = (nil, nil)
        // Try again on one job leaves the open card of another one.
        cards.removeAll { $0.job == row.id }
        entries[row.id] = entry
        return entry
    }

    // MARK: - several steps in one send

    /// Every job that the card of this one is about: the open question, or the send that it was in.
    public func steps(of job: String) -> [String] {
        if card(of: job) != nil { return cards.map(\.job) }
        guard let send = entries[job]?.send else { return [job] }
        return entries.values.filter { $0.send == send }.map(\.job).sorted()
    }

    /// A button of the card. Hand to agent, Send again and Ask again open one question for every step of the run. The others go to each step of the card.
    @discardableResult
    public mutating func pressCard(_ event: IssueEvent, _ row: CLIJobRow, in rows: [CLIJobRow], now: Date) -> Bool {
        if event == .request {
            let open = cards
            var asked: [Card] = []
            for step in IssueSteps.question(for: row, in: rows, self) {
                if let card = open.first(where: { $0.job == step.id }) { asked.append(card) } else if press(.request, step.id, row: step, now: now)?.to == .asking { asked += cards }
            }
            if !asked.isEmpty { cards = asked }
            return !asked.isEmpty
        }
        let byID = Dictionary((rows + [row]).map { ($0.id, $0) }) { first, _ in first }
        var moved = false
        for job in steps(of: row.id) {
            // Dismiss on a question lets go only of what launchd forgot. The rest is as before.
            let isCancel = event == .dismiss && card(of: job).map { $0.backTo != nil || byID[job]?.resultState == .failed } == true
            moved = press(isCancel ? .cancel : event, job, row: byID[job], now: now) != nil || moved
        }
        return moved
    }

    /// Send, Try again, or the one step alone. All steps get the same packet, so it is one send. Nothing is sent when a step of it was not read.
    public mutating func sendCard(_ row: CLIJobRow, only: Bool = false, in rows: [CLIJobRow], packet: String, now: Date) -> [CLIJobRow] {
        let from = state(row.id)
        guard !only || from == .asking else { return [] }
        let jobs = only ? [row.id] : steps(of: row.id).filter { state($0) == from }
        let steps = jobs == [row.id] ? [row] : rows.filter { jobs.contains($0.id) }
        guard steps.count == jobs.count, only || from != .asking || IssueSteps.late(in: rows, self).isEmpty else { return [] }
        let sent = steps.filter { send($0, packet: packet, now: now) != nil }
        if from == .asking, !sent.isEmpty { cards = [] }
        return sent
    }

    /// A packet that was not sent is about one run. A step that failed in a newer one leaves it, as if somebody pressed Cancel for it, and gets its own question.
    private mutating func leaveOlderRun(_ rows: [CLIJobRow], now: Date) {
        let waiting = rows.filter { entries[$0.id]?.state == .notSent && entries[$0.id]?.packet != nil }
        for steps in Dictionary(grouping: waiting, by: { entries[$0.id]?.packet }).values where steps.count > 1 {
            // A step that lost its run time has the one that was saved.
            guard let oldest = steps.compactMap({ IssueSteps.run($0)?.start ?? JobRunFormatting.parseDate(entries[$0.id]?.mark.runStart) }).min() else { continue }
            for row in steps where row.resultState == .failed && IssueSteps.run(row).map({ $0.start > oldest }) == true { press(.cancel, row.id, row: row, now: now) }
        }
    }

    /// How the send ended. `isTaken`: bot watch has the packet already, whatever Orca said. `rows`: the last read, because a step can have failed again during the send.
    @discardableResult
    public mutating func sendEnded(_ event: IssueEvent, _ job: String, isTaken: Bool, in rows: [CLIJobRow] = [], now: Date) -> IssueMove? {
        defer { leaveOlderRun(rows, now: now) }
        var facts = IssueFacts()
        // A read during the send may have seen it in taken/ already.
        facts.isTaken = isTaken || entries[job]?.taken == true
        if facts.isTaken { entries[job]?.taken = true }
        return apply(event, job, facts, row: nil, now: now)
    }

    // MARK: - what a read says

    /// `isWhole`: no probe was silent, so a job that is not there is really missing. `every`: the seconds between two reads.
    public mutating func read(_ rows: [CLIJobRow], isWhole: Bool, every: TimeInterval, now: Date) {
        let byID = Dictionary(rows.map { ($0.id, $0) }) { first, _ in first }
        for job in Set(entries.keys).union(cards.map(\.job)) {
            var facts = IssueFacts()
            facts.backTo = card(of: job).map(\.backTo) ?? entries[job]?.backTo
            // Only the time of one load counts, and nobody knows what happened while the job was away.
            if byID[job]?.resultState != .running { up[job] = nil }
            guard let row = byID[job] else {
                if isWhole { missing[job, default: 0] += 1 }
                facts.isReadWhole = isWhole && missing[job, default: 0] >= 2
                apply(.jobGone, job, facts, row: nil, now: now)
                continue
            }
            missing[job] = nil
            facts.looksFailed = row.resultState == .failed
            if let (event, isNew) = newRun(row, tick: Self.tick(of: row, in: rows), every: every, now: now) {
                facts.isRunNew = isNew
                if let entry = entries[job] { facts.isRunEarly = (Self.endOfRun(row) ?? now).timeIntervalSince(entry.stateAt) < Self.earlyFor }
                apply(event, job, facts, row: row, now: now)
            }
            passTime(job, now: now)
        }
        leaveOlderRun(rows, now: now)
        // One question is about one run. A step that is in another run now, or was not read, leaves it.
        let read = cards.filter { byID[$0.job] != nil }, newest = read.compactMap { byID[$0.job].flatMap(IssueSteps.run) }.max { $0.start < $1.start }
        if cards.count > 1, let first = read.first { cards = newest == nil ? [first] : read.filter { byID[$0.job].flatMap(IssueSteps.run) == newest } }
    }

    /// The names of the packets in `handoff/taken/`.
    public mutating func packetsTaken(_ names: Set<String>, now: Date) {
        for (job, entry) in entries {
            var facts = IssueFacts()
            for older in entry.olderPackets where names.contains(older.packet) { entries[job]?.noteTaken(older.packet) }
            if let first = entry.firstPacket, first != entry.packet, !entry.firstTaken, names.contains(first) {
                entries[job]?.firstTaken = true
                facts.isFirstTaken = true
                apply(.packetTaken, job, facts, row: nil, now: now)
            }
            guard !entry.taken, let packet = entry.packet, names.contains(packet) else { continue }
            entries[job]?.taken = true
            entries[job]?.unsure = false
            facts.isFirstTaken = false
            apply(.packetTaken, job, facts, row: nil, now: now)
        }
    }

    private mutating func passTime(_ job: String, now: Date) {
        guard let entry = entries[job], card(of: job) == nil else { return }
        let limit: TimeInterval
        switch entry.state {
        case .withAgent where entry.failedAfterSend != nil: limit = Self.earlyFor
        case .withAgent, .notSure: limit = Self.quietAfter
        case .fixed: limit = Self.fixedFor
        default: return
        }
        var facts = IssueFacts()
        facts.backTo = entry.backTo
        facts.isClockOK = entry.stateAt <= now
        facts.isFailureNoted = entry.failedAfterSend != nil
        if !facts.isClockOK || now.timeIntervalSince(entry.stateAt) >= limit { apply(.timeUp, job, facts, row: nil, now: now) }
    }

    /// A run that is not the marked one, or the news that the failure is gone and no run was seen. Nil when there is nothing new.
    private mutating func newRun(_ row: CLIJobRow, tick: TimeInterval, every: TimeInterval, now: Date) -> (IssueEvent, isNew: Bool)? {
        let entry = entries[row.id], state = row.resultState, isFirstCard = card(of: row.id) != nil && entry == nil
        // It worked, and now it does not: that is a new failure also when the counter started again or was not read. A step has times.
        if entry?.state == .fixed, state == .failed, !row.isStage || row.lastRuns?.last == nil { return (.runFailed, true) }
        guard let mark = isFirstCard ? card(of: row.id)?.mark : entry?.mark else { return nil }
        let noRun: (IssueEvent, Bool)? = state == .failed || state == .running ? nil : (.okWithoutRun, true)
        if row.isStage { return newRunOfAStep(row, mark: mark, sentAt: entry?.sentAt, tick: tick) ?? noRun }
        guard let count = row.runCount else { return noRun }
        if mark.runCount == nil {
            // The counter was not read at Send, so nobody knows which runs are newer than that. From here on it is known.
            var known = RunMark(row)
            if Self.isUp(row) { known.runCount = 0 }
            if isFirstCard { change(row.id) { $0.mark = known } } else { entries[row.id]?.mark = known }
            if !Self.isUp(row) { return noRun }
        }
        // After a restart of the Mac, and after a new load, the counter starts again.
        guard count > 0, row.bootTime != mark.boot || count != mark.runCount else { return noRun }
        if Self.isUp(row) {
            let last = up[row.id].flatMap { $0.count == count && $0.boot == row.bootTime ? $0 : nil }, gap = last.map { now.timeIntervalSince($0.seen) } ?? 0
            // After a sleep nobody knows what happened in between.
            let seconds = (last?.seconds ?? 0) + (gap > 0 && gap <= 3 * every ? gap : 0)
            up[row.id] = (count, row.bootTime, seconds, now)
            return seconds >= Self.upFor ? (.runOK, true) : nil
        }
        up[row.id] = nil
        return state == .failed ? (.runFailed, true) : (state == .healthy ? (.runOK, true) : nil)
    }

    /// An always-on job that runs now. It has nothing else to prove than to stay up, whatever its counter was at Send.
    private static func isUp(_ row: CLIJobRow) -> Bool { row.startMode == "always_on" && row.resultState == .running }

    /// The longest that a step can have waited for the ones before it: all steps of its parent, one after the other.
    private static func tick(of row: CLIJobRow, in rows: [CLIJobRow]) -> TimeInterval {
        guard row.isStage, let slash = row.name.firstIndex(of: "/") else { return 0 }
        return rows.filter { $0.isStage && $0.id != row.id && $0.name.hasPrefix(row.name[...slash]) }.reduce(0) { sum, step in
            let run = step.lastRuns?.last, start = JobRunFormatting.parseDate(run?.start), end = JobRunFormatting.parseDate(run?.end)
            return sum + (run?.durationSec.map(TimeInterval.init) ?? start.flatMap { start in end.map { max(0, $0.timeIntervalSince(start)) } } ?? 0)
        }
    }

    /// A good run has to end at or after Send, and a failed one has to start then: a failure that was on its way says nothing about the agent.
    private mutating func newRunOfAStep(_ row: CLIJobRow, mark: RunMark, sentAt: Date?, tick: TimeInterval) -> (IssueEvent, isNew: Bool)? {
        guard let run = row.lastRuns?.last, run.start != mark.runStart else { return nil }
        let start = JobRunFormatting.parseDate(run.start), end = JobRunFormatting.parseDate(run.end)
        // A run from before the marked one is old, also when it ended after Send.
        if let start, let marked = JobRunFormatting.parseDate(mark.runStart), start <= marked { return nil }
        switch JobRunFormatting.dotTone(for: run) {
        case .ok:
            // Nothing was sent yet: then it has to be newer than the run on the card.
            guard let end, let since = sentAt ?? JobRunFormatting.parseDate(mark.runStart) else { return nil }
            if end >= since { return (.runOK, true) }
            // The start of a step is the start of its whole tick, so it can have ended later than this says.
            if end.addingTimeInterval(tick) >= since { entries[row.id]?.unclearRun = end }
            return nil
        case .failed: return (.runFailed, start.map { start in sentAt.map { start >= $0 } ?? true } ?? false)
        case .unknown: return nil
        }
    }

    private mutating func change(_ job: String, _ edit: (inout Card) -> Void) {
        if let index = cards.firstIndex(where: { $0.job == job }) { edit(&cards[index]) }
    }

    /// What the next packet, or one that was not sent yet, says about the first one. Nil on a first try.
    public func firstPacket(for job: String) -> (packet: String, sentAt: Date, tries: Int)? {
        guard let entry = entries[job], let first = entry.firstPacket, let sentAt = entry.firstSentAt else { return nil }
        if card(of: job) != nil { return (first, sentAt, entry.tries + 1) }
        return entry.packet == first ? nil : (first, sentAt, entry.tries)
    }

    /// The failure that a send is about. The row can have forgotten it, after a restart of the Mac or a new load.
    public func failure(of job: String) -> Failure? {
        if let card = card(of: job) { return card.failure }
        return entries[job].map { Failure(at: $0.state == .failedAgain ? $0.stateAt : $0.failedAt, exit: $0.exit, run: $0.mark.runStart) }
    }

    private func failure(_ row: CLIJobRow?, _ job: String) -> Failure? {
        guard let row, row.resultState == .failed else { return failure(of: job) }
        return Failure(at: Self.endOfRun(row), exit: row.lastExitCode, run: row.lastRuns?.last?.start)
    }

    // MARK: - one move

    @discardableResult
    private mutating func apply(_ event: IssueEvent, _ job: String, _ given: IssueFacts, row: CLIJobRow?, now: Date) -> IssueMove? {
        var facts = given
        let from = state(job)
        facts.backTo = from == .asking ? card(of: job)?.backTo : entries[job]?.backTo
        guard let move = IssueMachine.move(from, event, facts) else { return nil }
        let old = entries[job]

        if event == .request, move.to == .asking {
            cards = [Card(job: job, backTo: from == .none ? nil : from, failure: failure(row, job), mark: row.map(RunMark.init))]
            if old == nil { forgetReads(job) }
            return move
        }
        // A run from before Send says nothing about a second try either.
        if from == .asking, event == .runFailed, facts.backTo != nil, !facts.isRunNew { return move }
        if from == .asking {
            if move.to != .asking { cards.removeAll { $0.job == job } }
            // Cancel changes nothing: the entry under the card is as it was.
            if event == .cancel {
                if move.to == .none { forgetReads(job) }
                return move
            }
            if event == .runFailed {
                let failure = failure(row, job)
                change(job) { card in
                    if card.backTo != nil { card.backTo = .failedAgain }
                    card.failure = failure
                    if old == nil { card.mark = row.map(RunMark.init) }
                }
            }
        }
        if move.to == .none {
            drop(job)
            if event == .jobGone { gone.append(job) }
            return move
        }
        guard var entry = old else { return move }
        let isRun = event == .runOK || event == .runFailed
        if move.action == "wait_for_the_answer" || move.action == "old_run_proves_nothing" { return move }
        if isRun, let row { entry.mark = RunMark(row) }

        if move.action.hasPrefix("release_file"), let packet = entry.packet {
            if usedPackets(except: job).contains(packet) { rewrites.append(packet) } else { oldFiles.append(.unsent(packet)) }
            entry.withdraw()
        }
        if move.to == .fixed, entry.state != .fixed {
            // Nobody has to work on it any more. A packet that bot watch took stays until the entry goes. The others are forgotten,
            // so they go from taken/ too, when bot watch takes one right now.
            let used = usedPackets(except: job), (stay, go) = entry.keepTaken()
            rewrites += go.filter(used.contains)
            if let send = old?.packet, send != entry.packet, used.contains(send) { entry.leftSend = send }
            oldFiles += stay.filter { !used.contains($0) }.map(OldFile.unsent) + go.filter { !used.contains($0) }.map(OldFile.everywhere)
        }
        // Under a second card the entry itself fails again.
        let to = from == .asking && event == .runFailed ? .failedAgain : move.to
        if event == .runFailed {
            entry.exit = row?.lastExitCode
            let end = row.flatMap(Self.endOfRun) ?? now
            switch to {
            case .failedAgain: entry.stateAt = end
            // `failedAt` stays the failure that was sent.
            case .withAgent: (entry.failedAfterSend, entry.unclearRun) = (end, nil)
            default: entry.failedAt = end
            }
            if to == .notSent, entry.backTo != nil, facts.isRunNew { entry.backTo = .failedAgain }
        }
        if move.action == "start_the_time_again" {
            entry.stateAt = now
            entry.failedAfterSend = entry.failedAfterSend.map { min($0, now) }
        } else if to != entry.state, to != .asking {
            entry.state = to
            switch to {
            case .notSure: (entry.stateAt, entry.unsure) = (now, true)
            case .withAgent: entry.stateAt = event == .sendOK ? now : min(entry.sentAt ?? now, now)
            case .fixed: entry.stateAt = Self.fixedAt(row, sentAt: entry.sentAt, now: now)
            case .failedAgain: if event != .runFailed { entry.stateAt = entry.failedAfterSend ?? entry.failedAt ?? now }
            default: entry.stateAt = now
            }
            if to != .notSent, to != .notSure { entry.backTo = nil }
            if to != .withAgent { entry.failedAfterSend = nil }
            if to == .failedAgain || to == .fixed { entry.unclearRun = nil }
            if to == .withAgent || to == .failedAgain || to == .fixed { entry.unsure = false }
        }
        if move.action == "write_file_again_from_new_run" { rewrites += [entry.packet].compactMap { $0 } }
        entries[job] = entry
        return move
    }

    private func usedPackets(except job: String) -> Set<String> { entries.values.filter { $0.job != job }.reduce(into: []) { $0.formUnion($1.packets) } }

    /// How often a job was missing, and how long it was up, is about one card or one entry only.
    private mutating func forgetReads(_ job: String) { (missing[job], up[job]) = (nil, nil) }

    private mutating func drop(_ job: String) {
        forgetReads(job)
        guard let entry = entries.removeValue(forKey: job) else { return }
        let used = usedPackets(except: job)
        if let packet = entry.packet, !entry.taken, used.contains(packet) { rewrites.append(packet) }
        oldFiles += entry.packets.subtracting(used).sorted().map(OldFile.everywhere)
    }

    /// When the good run ended. `last_result` of a whole job can still be the old failure, and then it is the time the app saw it well.
    private static func fixedAt(_ row: CLIJobRow?, sentAt: Date?, now: Date) -> Date {
        guard let row, row.isStage || row.lastResult?.status == "ok", let end = endOfRun(row), end <= now, sentAt.map({ end >= $0 }) ?? true else { return now }
        return end
    }

    /// When the last run ended, or the first read that saw it.
    static func endOfRun(_ row: CLIJobRow) -> Date? {
        JobRunFormatting.parseDate(row.lastRuns?.last.map { $0.end ?? $0.start } ?? row.lastResult?.seenAt)
    }

    /// A job that only a packet still knows. It may be with the agent, so it counts as open.
    public mutating func addFromPacket(_ job: String, packet: String, sentAt: Date, isTaken: Bool, row: CLIJobRow?, now: Date) {
        var facts = IssueFacts()
        facts.isPacketFound = true
        // The same file in both folders was taken.
        if entries[job]?.packets.contains(packet) == true {
            if isTaken { entries[job]?.noteTaken(packet) }
            return
        }
        guard var entry = entries[job] else {
            guard let to = IssueMachine.move(.none, .resume, facts)?.to else { return }
            forgetReads(job)
            entries[job] = IssueEntry(
                job: job, state: to, stateAt: now, sentAt: sentAt, firstPacket: packet, packet: packet, firstSentAt: sentAt, tries: 1, firstTaken: isTaken, taken: isTaken,
                mark: Self.mark(row, before: sentAt)
            )
            return
        }
        if entry.add(SentPacket(packet: packet, sentAt: sentAt, taken: isTaken)) { entry.mark = Self.mark(row, before: sentAt) }
        entries[job] = entry
    }

    /// The newest run of a step that had ended at Send. A later one is news. A whole job has only a counter, without a time.
    private static func mark(_ row: CLIJobRow?, before sentAt: Date) -> RunMark {
        guard let row else { return RunMark() }
        let known = row.lastRuns?.last { run in JobRunFormatting.parseDate(run.end).map { $0 < sentAt } ?? false }
        return RunMark(runStart: known?.start, runCount: isUp(row) ? 0 : row.runCount, boot: row.bootTime)
    }
}
