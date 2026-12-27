import Foundation

public enum IssueButton: String, Equatable, Sendable {
    case hand = "Let an Agent Fix It", runAgain = "Run again", send = "Send", sending = "Sending...", cancel = "Cancel", tryAgain = "Try again", openOrca = "Open Orca"
    /// On a Mac that sends to no bot: the text goes to the agent that the person has.
    case ask = "Ask an agent", claude = "Open in Claude Code", copyText = "Copy for Any Agent"
    case close = "Close", sendAgain = "Send again", openLog = "Open Log", dismiss = "Dismiss", askAgain = "Ask again"

    fileprivate var sends: Bool { self == .askAgain || self == .hand || self == .send || self == .sendAgain || self == .tryAgain }
}

/// One line of what happened, newest first.
public struct IssueStep: Equatable, Sendable {
    public enum Kind: Equatable, Sendable { case worked, failed, sent, unclear }
    public let kind: Kind
    public let text, when: String
}

/// The card of a failed job, in every state. Boards IssueFlow and Hand* draw the same words.
public struct IssueCard: Equatable, Sendable {
    public var title, text: String
    /// Red only for a failure, never for a send that may have worked.
    public var isRed = false
    /// Who says what the title says, or how the job ended.
    public var source: String?
    /// How to fix it, each with its button.
    public var fixes: [FixStep] = []
    /// The last line of the log that names an error, or why the send failed.
    public var errorLine: String?
    /// The first one is blue when `isMainFirst`. With three, the first one has a line of its own.
    public var buttons: [IssueButton] = []
    public var isMainFirst = true
    /// What goes to the agent, in place of the steps.
    public var packet: [(name: String, value: String)]?
    public var steps: [IssueStep] = []
    /// launchd forgot the failure, and only the owner can let go of it.
    public var canDismiss = false
    /// Only when the card is about several steps. Boards HandTwo and HandTwoSent.
    public var group: IssueSteps.Group?
    public func title(of button: IssueButton) -> String { group?.names[button] ?? (button == .ask ? IssueButton.hand : button).rawValue }

    /// The card that asks: Return sends, and Escape is Cancel. Only a click lets a failure go.
    public var isAsking: Bool { buttons.contains(.send) || buttons.contains(.askAgain) || buttons.contains(.copyText) }
    public var escape: IssueButton? { isAsking && buttons.contains(.cancel) ? .cancel : nil }

    /// Off in a copy of the app that may not change the notes. An open card has changed nothing yet, so it can always be left.
    public func isBlocked(_ button: IssueButton) -> Bool { button.sends || (!isAsking && [.cancel, .close, .dismiss].contains(button)) }
    public var hasBlocked: Bool { canDismiss || buttons.contains(where: isBlocked) }

    /// `mayRun`: the job can start from here. `maySend`: this copy of the app may change the notes.
    public func isOff(_ button: IssueButton, on node: JobNode, mayRun: Bool, hasLog: Bool, maySend: Bool) -> Bool {
        if button != .sending, buttons.contains(.sending) { return true }
        if isBlocked(button), !maySend { return true }
        if button.sends { return !node.allows(.handToAgent) }
        return (button == .runAgain && !(mayRun && node.allows(.runJob))) || (button == .openLog && !(hasLog && node.allows(.readLog)))
    }

    /// The card on a host without an automation: nothing that sends is there, and the other buttons keep their look.
    public func withoutSending() -> IssueCard {
        var card = self
        card.buttons.removeAll(where: \.sends)
        card.group?.only = nil
        if card.buttons.first != buttons.first { card.isMainFirst = false }
        return card
    }

    /// What VoiceOver says when the card of the same job changed. Nil for the card of another job.
    public static func news(from old: (job: String, card: IssueCard), to new: (job: String, card: IssueCard)) -> String? {
        guard old.job == new.job, (old.card.title, old.card.text, old.card.buttons) != (new.card.title, new.card.text, new.card.buttons) else { return nil }
        return [new.card.buttons.contains(.sending) ? "Sending" : new.card.title, new.card.source, new.card.errorLine, new.card.text].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ". ")
    }

    public static func == (a: IssueCard, b: IssueCard) -> Bool {
        (a.title, a.text, a.isRed, a.errorLine, a.buttons, a.isMainFirst) == (b.title, b.text, b.isRed, b.errorLine, b.buttons, b.isMainFirst)
            && a.source == b.source && a.fixes == b.fixes && a.steps == b.steps && a.canDismiss == b.canDismiss && a.group == b.group && a.packet?.map { [$0.name, $0.value] } == b.packet?.map { [$0.name, $0.value] }
    }

    /// Nil for a job without a failure and without an entry.
    /// `sendError`: why the last send failed, as Orca or macOS said it. It is never saved.
    /// `rows`: every job, to find the other steps of the same parent. Without them the card is about this job alone.
    public static func of(_ row: CLIJobRow, in book: IssueBook, among rows: [CLIJobRow] = [], errorLine: String? = nil, sendError: CLIError? = nil, now: Date) -> IssueCard? {
        if row.node.allows(.handToAgent), let card = IssueSteps.card(of: row, in: rows, book, sendError: sendError, now: now) { return card }
        let state = book.state(row.id), entry = book.entries[row.id], failsNow = row.resultState == .failed
        func when(_ date: Date?) -> String { HumanNaming.dayAndTime(date.map(iso), now: now) }
        func clock(_ date: Date?) -> String { date.map { Calendar.current.isDate($0, inSameDayAs: now) ? HumanNaming.clock($0) : when($0).replacingOccurrences(of: "Yesterday", with: "yesterday") } ?? "--:--" }
        let runs = Self.runs(row)
        /// Only what is known: Orca gave no answer, bot watch never took it, or the agent has it.
        func sentWords(_ verb: String) -> String {
            guard let entry else { return "" }
            if entry.unsure { return entry.closedInSend == true ? "Mini Host closed while it sent this at \(clock(entry.sentAt))." : "It was sent at \(clock(entry.sentAt)), and Orca gave no answer." }
            return entry.taken ? "The agent \(verb) it since \(clock(entry.sentAt))." : "It was sent at \(clock(entry.sentAt)), and bot watch did not take it."
        }
        func before(_ date: Date?, _ count: Int) -> [IssueStep] {
            runs.filter { run in date.map { run.at < $0 } ?? true }.prefix(count).map { IssueStep(kind: $0.failed ? .failed : .worked, text: $0.failed ? "Failed" : "Worked", when: when($0.at)) }
        }
        let failed = IssueStep(kind: .failed, text: "Failed", when: when(entry?.failedAt)), sent = IssueStep(kind: .sent, text: "Sent to the agent", when: when(entry?.sentAt))
        let exit = "exit \(row.lastExitText)", isClosed = entry?.closedInSend == true
        let noAnswer = IssueStep(kind: .unclear, text: isClosed ? "Mini Host closed" : "No answer", when: when(entry?.sentAt))
        let unclear = entry?.unclearRun.map { end in
            (text: "A run worked at about \(clock(end)), close to Send. Nobody can say which came first, so this card waits for the next run.", step: IssueStep(kind: .unclear, text: "Worked near Send", when: when(end)))
        }
        // What the packet says, also when launchd forgot the failure.
        let kept = failsNow ? nil : book.failure(of: row.id)
        let packet = [("Job", "\(HumanNaming.jobTitle(row.name)), on this Mac"), ("Failed", "\(when(kept?.at ?? IssueBook.endOfRun(row) ?? entry?.failedAt))\(failsNow ? ", \(exit)" : kept?.exit.map { ", exit \($0)" } ?? "")"), ("Log", "Only where it is")]

        // Whatever the notes say: a failure on a node that may only be viewed is shown, and nothing on its card works.
        if !row.node.allows(.handToAgent) {
            guard failsNow else { return nil }
            return IssueCard(
                title: row.lastExitText.isEmpty ? "It does not run" : "Stopped with \(exit)", text: row.node.access == .runnerpool ? row.node.viewOnlyText ?? "" : "Mini Host can only look at \(row.node.name). You can fix it, on \(row.node.name) itself.",
                isRed: row.node.isCurrent, buttons: [.hand, .runAgain], steps: before(nil, 3)
            )
        }

        switch state {
        case .none:
            guard failsNow else { return nil }
            let earlier = runs.dropFirst().first(where: \.failed)
            return IssueCard(
                title: row.failure == "crash_loop" ? "It starts again and again" : "Stopped with \(exit)", text: earlier.map { "It also failed \(when($0.at))." } ?? "", isRed: true, errorLine: errorLine,
                buttons: [.hand, .runAgain], steps: before(nil, 3)
            )
        case .asking where book.card?.backTo != nil:
            var again = packet
            again[1].0 = "Failed again"
            again.insert(("Sent before", when(entry?.sentAt)), at: 2)
            if book.card?.backTo == .noNews { again[1].0 = "Failed" }
            return IssueCard(title: "Send this again?", text: "\(sentWords("had"))\(book.firstPacket(for: row.id) == nil ? "" : " The new packet names the first one.")", buttons: [.send, .cancel], packet: again)
        case .asking, .sending:
            return IssueCard(title: "Let an agent fix this?", text: "It goes to bot watch. You find the answer in Orca.", buttons: [state == .asking ? .send : .sending, state == .asking && !failsNow ? .dismiss : .cancel], packet: packet)
        case .notSent:
            let notSent = IssueStep(kind: .failed, text: "Not sent", when: when(entry?.stateAt))
            guard failsNow || entry?.backTo != nil else {
                let restart = JobRunFormatting.parseDate(row.bootTime).flatMap { boot in entry.map { boot > $0.stateAt } == true ? IssueStep(kind: .unclear, text: "Mac restarted", when: when(boot)) : nil }
                return IssueCard(
                    title: restart == nil ? "It failed, and was not sent" : "It failed before the Mac restarted",
                    text: "The agent did not get it, and macOS forgot the failure. It stays here until the job works, or until you dismiss it.",
                    buttons: [.tryAgain, .dismiss], steps: [restart, notSent, failed].compactMap { $0 }
                )
            }
            let help = sendError?.exitCode == 127 ? "Install Orca, then try again." : "Try again, or cancel."
            return IssueCard(title: "Not sent", text: "The agent did not get it. \(help)", isRed: true, errorLine: sendError?.message, buttons: [.tryAgain, .cancel], steps: [notSent, failed] + before(entry?.failedAt, 1))
        case .notSure:
            return IssueCard(
                title: "Not sure it was sent", text: "\(isClosed ? "Mini Host closed while it sent this." : "Orca gave no answer in 30 seconds.") The agent may have it, so this card does not send it twice.", buttons: [.openOrca, .close],
                steps: [noAnswer, failed] + before(entry?.failedAt, 1), canDismiss: !failsNow
            )
        case .withAgent:
            let isTaken = entry?.taken == true
            let failedOnce = entry?.failedAfterSend.map { "It failed once more at \(clock($0)). \(isTaken ? "The agent still has it." : "Bot watch did not take it yet.")" }
            return IssueCard(
                title: isTaken ? "The agent has it since \(clock(entry?.sentAt))" : "Sent at \(clock(entry?.sentAt))",
                text: failedOnce ?? (isTaken ? unclear?.text ?? "You can keep working. This card changes when the job runs again." : "Bot watch did not take it yet. \(unclear?.text ?? "This card changes when it does.")"),
                buttons: [.openOrca, .runAgain], isMainFirst: false, steps: [unclear?.step, sent, failed].compactMap { $0 } + before(entry?.failedAt, 1)
            )
        case .noNews:
            let isUnsure = entry?.unsure == true
            return IssueCard(
                title: isUnsure ? "Not sure the agent has it" : unclear == nil ? "No news for 4 hours" : "No clear news for 4 hours",
                text: isUnsure ? "\(isClosed ? "Mini Host closed while it sent this at \(clock(entry?.sentAt)). Look in Orca" : "Orca gave no answer at \(clock(entry?.sentAt)). Look there") before you send it again. \(unclear?.text ?? "The job counts as open.")"
                    : "\(sentWords("has")) \(unclear?.text ?? "The job did not run again, so it counts as open.")",
                buttons: [.openOrca, .runAgain, .sendAgain], steps: [unclear?.step, isUnsure ? noAnswer : sent, failed].compactMap { $0 }, canDismiss: !failsNow
            )
        case .failedAgain:
            return IssueCard(
                title: "It failed again at \(clock(entry?.stateAt))", text: "\(sentWords("had")) Send it again with the new run.", isRed: true, buttons: [.sendAgain, .openLog],
                steps: [IssueStep(kind: .failed, text: "Failed again", when: when(entry?.stateAt)), sent, failed], canDismiss: !failsNow
            )
        case .fixed:
            return IssueCard(
                title: "Fixed at \(clock(entry?.stateAt))", text: "The job ran again and worked\(entry.flatMap(Self.took).map { ", \($0) after it failed" } ?? "").",
                buttons: [.openLog], isMainFirst: false, steps: [IssueStep(kind: .worked, text: "Worked", when: when(entry?.stateAt)), sent, failed]
            )
        }
    }

    /// The last line of a log that names an error, without its time and its level.
    public static func errorLine(in log: [String]) -> String? {
        guard let line = log.last(where: { $0.contains("[err]") || $0.lowercased().contains("error") }) else { return nil }
        return clean(line)
    }
    static func clean(_ line: String) -> String {
        let words = line.replacing(#/^[0-9:.,TZ+\-\/ ]*(\[[A-Za-z]+\])?\s*/#, with: "")
        return String((words.isEmpty ? line : String(words)).prefix(200))
    }

    /// With what the failure means, who is on it and how to fix it. A card about a send keeps its words, unless an agent wrote something.
    /// `givesText`: no bot takes the job here, so the person copies the text.
    /// `isNew`: nobody sent it anywhere yet.
    public func with(_ story: JobStory, isNew: Bool, givesText: Bool, now: Date) -> IssueCard {
        guard !isAsking, (isNew && group == nil) || story.note != nil else { return self }
        var card = self
        if let cause = story.title { card.title = cause }
        if story.note != nil {
            card.text = story.who(hasAgent: true, now: now) + "."
            card.steps = story.happened(now: now).reversed().map { IssueStep(kind: $0.when == "Now" ? .unclear : $0.text == "It failed" ? .failed : .sent, text: $0.text, when: $0.when) }
        }
        card.source = [story.source, story.title == nil ? nil : title].compactMap { $0 }.joined(separator: ". ") + "."
        card.errorLine = story.line
        card.fixes = story.steps
        // Run again stands at its step, and what an agent has is not given away twice.
        if card.fixes.contains(where: \.isRun) { card.buttons.removeAll { $0 == .runAgain } }
        if story.note != nil { card.buttons = (givesText ? [] : [.openOrca]) + card.buttons.filter { $0 != .hand && $0 != .openOrca } }
        else if givesText { card.buttons.insert(.ask, at: 0) }
        card.isMainFirst = false
        return card
    }

    /// The question on a Mac that sends to no bot. `hasClaude`: Claude Code opens its links here.
    public static func give(_ row: CLIJobRow, story: JobStory, lines: Int, hasClaude: Bool, now: Date) -> IssueCard {
        let failed = story.failedAt.map { HumanNaming.dayAndTime(iso($0), now: now) }, exit = row.lastExitText.isEmpty ? nil : "exit \(row.lastExitText)"
        return IssueCard(
            title: "Let an agent fix this?", text: "It is asked to find the cause and to show you the change before it makes it.", buttons: (hasClaude ? [.claude] : []) + [.copyText, .cancel], isMainFirst: false,
            packet: [
                ("Job", "\(HumanNaming.jobTitle(row.name)), on this Mac"), ("Failed", [failed, exit].compactMap { $0 }.joined(separator: ", ")),
                ("Log", lines == 0 ? "None" : "The last \(lines) lines, known passwords hidden"), ("Asks for", "The cause, a fix and one run"),
            ]
        )
    }

    /// "38 minutes", from the failure to the run that worked.
    static func took(_ entry: IssueEntry) -> String? {
        guard let failed = entry.failedAt, entry.stateAt > failed else { return nil }
        let minutes = max(1, Int(entry.stateAt.timeIntervalSince(failed) / 60))
        let (count, word) = minutes < 120 ? (minutes, "minute") : minutes < 2880 ? (minutes / 60, "hour") : (minutes / 1440, "day")
        return "\(count) \(word)\(count == 1 ? "" : "s")"
    }

    private static func iso(_ date: Date) -> String { ISO8601DateFormatter().string(from: date) }

    /// The runs that ended with a known result, newest first.
    private static func runs(_ row: CLIJobRow) -> [(at: Date, failed: Bool)] {
        if let steps = row.lastRuns, !steps.isEmpty {
            return steps.reversed().compactMap { run in
                let tone = JobRunFormatting.dotTone(for: run)
                return tone == .unknown ? nil : JobRunFormatting.parseDate(run.start).map { ($0, tone == .failed) }
            }
        }
        let day = (row.dayRuns ?? []).reversed().filter { $0.status == "ok" || $0.status == "failed" }.compactMap { run in JobRunFormatting.parseDate(run.to).map { ($0, run.status == "failed") } }
        if !day.isEmpty { return day }
        return row.lastResult.flatMap { last in JobRunFormatting.parseDate(last.seenAt).map { [($0, last.status == "failed")] } } ?? []
    }
}

/// A job on Overview that failed, that the agent has, or that was fixed today.
public struct IssueLine: Identifiable, Equatable, Sendable {
    public let id, title, subtitle, word: String
    public let state: JobState
    /// The owner has to look. The others stand under With the agent.
    public let isOpen: Bool
    public var isFixed = false
    /// The job alone, for its sign.
    public var name = ""

    static func of(_ row: CLIJobRow, system: String, entry: IssueEntry?, story: JobStory? = nil, now: Date) -> IssueLine? {
        let name = HumanNaming.jobTitle(row.name), state = row.lastRunState
        func clock(_ date: Date?) -> String { HumanNaming.dayOrTime(date.map { ISO8601DateFormatter().string(from: $0) }, now: now) }
        func line(_ title: String, _ subtitle: String, _ word: String? = nil, isOpen: Bool = true, isFixed: Bool = false) -> IssueLine {
            IssueLine(id: row.id, title: title, subtitle: subtitle, word: word ?? state.label, state: state, isOpen: isOpen, isFixed: isFixed, name: name)
        }
        // What an agent wrote is newer than what the app remembers, and the cause says more than the exit code.
        // A send that went wrong or has no answer keeps its own words.
        if row.isProblem || story?.waits == true, let story, story.note != nil || (row.issue == .none && story.cause != nil) {
            let who = story.waits ? "waits for you" : story.note == nil ? "exit \(row.lastExitText)" : story.who(hasAgent: true, now: now)
            return line(story.cause.map { "\(name): \($0)" } ?? "\(name) failed", system.isEmpty ? who : "\(system), \(who)")
        }
        switch row.issue {
        case .withAgent: return line("\(name) failed", "With the agent since \(clock(entry?.sentAt))", isOpen: false)
        case .noNews where row.isIssueUnsure: return line("\(name) failed", "Not sure the agent has it")
        case .noNews where entry?.unclearRun != nil: return line("\(name), no clear news", "It worked close to Send, before or after it")
        case .noNews: return line("\(name), no news", entry?.taken == true ? "The agent has it since \(clock(entry?.sentAt))" : "Sent at \(clock(entry?.sentAt)), and bot watch did not take it")
        case .failedAgain: return line("\(name) failed again", "\(system), at \(clock(entry?.stateAt)), exit \(row.lastExitText)")
        case .fixed: return line("\(name), fixed at \(clock(entry?.stateAt))", entry.flatMap(IssueCard.took).map { "It worked \($0) after it failed" } ?? system, "Fixed", isOpen: false, isFixed: true)
        default: return row.isProblem ? line("\(name) failed", row.lastExitText.isEmpty ? system : "\(system), exit \(row.lastExitText)") : nil
        }
    }
}
