import Foundation

/// The steps of one parent that failed in one run go to the agent in one send. Each step keeps its own entry and its own moves in `IssueBook`.
/// This says which steps belong together, and what their one card shows. The table is in section 10 of STATE-MACHINES.md.
public enum IssueSteps {
    /// The pane of a card about several steps.
    public struct Group: Equatable, Sendable {
        /// "2 failed steps", and the name of their parent.
        public let title, parent: String
        /// Their rows are picked together. The pane shows the state of `worst`.
        public let jobs: [String]
        public let worst: String
        public var names: [IssueButton: String] = [:]
        /// "Only Photo check" sends the picked step alone.
        public var only: String?
    }

    struct Run: Hashable { let node, parent: String; let start: Date }

    /// All steps of one run have the start of that run. Nil for a whole job, and when nobody read the start: then nothing is put together.
    static func run(_ row: CLIJobRow) -> Run? {
        guard row.isStage, let slash = row.name.firstIndex(of: "/"), slash != row.name.startIndex, let start = JobRunFormatting.parseDate(row.lastRuns?.last?.start) else { return nil }
        return Run(node: row.node.id, parent: String(row.name[..<slash]), start: start)
    }

    private static func isOpen(_ row: CLIJobRow, _ book: IssueBook) -> Bool {
        switch book.entries[row.id]?.state {
        case nil: row.resultState == .failed
        case .failedAgain, .noNews: true
        default: false
        }
    }

    /// The steps that one question is about: the picked one, or the first open one of its send, and all that failed in the same run.
    static func question(for row: CLIJobRow, in rows: [CLIJobRow], _ book: IssueBook) -> [CLIJobRow] {
        let jobs = book.steps(of: row.id), mine = rows.filter { jobs.contains($0.id) && isOpen($0, book) }
        let first = isOpen(row, book) ? row : mine.first { book.entries[$0.id]?.state == .failedAgain } ?? mine.first ?? row
        guard first.node.allows(.handToAgent), let run = run(first) else { return [first] }
        return rows.filter { $0.id == first.id || (Self.run($0) == run && isOpen($0, book)) }
    }

    /// Steps that failed in the run of the open question, after it was asked. They are not in it.
    static func late(in rows: [CLIJobRow], _ book: IssueBook) -> [CLIJobRow] {
        guard let run = rows.first(where: { book.card(of: $0.id) != nil }).flatMap(Self.run) else { return [] }
        return rows.filter { Self.run($0) == run && isOpen($0, book) && book.card(of: $0.id) == nil }
    }

    /// The step that decides what the card offers, the first one first.
    static let order: [IssueState] = [.sending, .notSent, .failedAgain, .notSure, .noNews, .withAgent, .fixed]

    /// The buttons of a card whose steps are in these states. Send again takes only the steps that are open.
    static func buttons(_ states: Set<IssueState>) -> [IssueButton] {
        switch order.first(where: states.contains) {
        case .sending: [.sending, .cancel]
        case .notSent: [.tryAgain, .cancel]
        case .failedAgain: [.sendAgain, .openOrca]
        case .notSure: [.openOrca, .close]
        case .noNews: [.openOrca, .runAgain, .sendAgain]
        case .withAgent: [.openOrca, .runAgain]
        default: [.openLog]
        }
    }

    private static func list(_ names: [String]) -> String { names.count < 2 ? names.joined() : "\(names.dropLast().joined(separator: ", ")) and \(names.last ?? "")" }

    /// Nil when the card is about one job.
    static func card(of row: CLIJobRow, in rows: [CLIJobRow], _ book: IssueBook, sendError: CLIError?, now: Date) -> IssueCard? {
        let isAsked = book.card(of: row.id) != nil, late = isAsked ? late(in: rows, book) : []
        let jobs = book.steps(of: row.id), steps = rows.filter { jobs.contains($0.id) }, shown = rows.filter { step in jobs.contains(step.id) || late.contains { $0.id == step.id } }
        guard shown.count > 1, let slash = row.name.firstIndex(of: "/") else { return nil }
        let parent = HumanNaming.jobTitle(String(row.name[..<slash])), count = steps.count, all = count == 2 ? "both" : "all \(count)", All = count == 2 ? "Both" : "All \(count)"
        func name(_ step: CLIJobRow) -> String { HumanNaming.jobTitle(step.name) }
        func when(_ date: Date?) -> String { HumanNaming.dayAndTime(date.map { ISO8601DateFormatter().string(from: $0) }, now: now) }
        func clock(_ date: Date?) -> String { date.map { Calendar.current.isDate($0, inSameDayAs: now) ? HumanNaming.clock($0) : when($0).replacingOccurrences(of: "Yesterday", with: "yesterday") } ?? "--:--" }
        func entry(_ step: CLIJobRow) -> IssueEntry? { book.entries[step.id] }
        func state(_ step: CLIJobRow) -> IssueState { entry(step)?.state ?? .none }
        let states = Set(steps.map(state)), isForgotten = { (step: CLIJobRow) in step.resultState != .failed && book.card(of: step.id)?.backTo == nil && entry(step)?.backTo == nil }
        let worst = order.lazy.compactMap { state in steps.first { IssueSteps.state($0, book) == state } }.first ?? row
        var group = Group(title: "\(shown.count) \(states.contains(.fixed) ? "" : "failed ")steps", parent: parent, jobs: shown.map(\.id), worst: isAsked ? row.id : worst.id)
        group.names[.openLog] = "Open Logs"

        if !late.isEmpty {
            return IssueCard(
                title: "\(late.count) more step\(late.count == 1 ? "" : "s") failed", text: "\(list(late.map(name))) failed in the same run, after this card asked. Nothing was sent.", isRed: true,
                buttons: [.askAgain, steps.contains(where: isForgotten) ? .dismiss : .cancel], steps: shown.map { IssueStep(kind: .failed, text: name($0), when: when(IssueBook.endOfRun($0))) }, group: group
            )
        }
        if isAsked || states == [.sending] {
            let again = steps.filter { isAsked ? book.card(of: $0.id)?.backTo != nil : entry($0)?.backTo != nil }
            group.names[.send] = "Send \(all)"
            if isAsked { group.only = "Only \(name(row))" }
            let before = again.isEmpty ? "" : " \(list(again.map { "\(name($0)) was sent before, at \(clock(isAsked ? entry($0)?.sentAt : entry($0)?.firstSentAt))" }))."
            return IssueCard(
                title: again.count == count ? "Send \(all) again?" : "Send \(all) to the agent?", text: "\(All) are steps of \(parent) and failed in the same run.\(before)",
                buttons: isAsked ? [.send, steps.contains(where: isForgotten) ? .dismiss : .cancel] : [.sending, .cancel],
                packet: steps.map { step in
                    let kept = step.resultState == .failed ? nil : book.failure(of: step.id), exit = kept?.exit.map(String.init) ?? step.lastExitText
                    return (name(step), "\(when(kept?.at ?? IssueBook.endOfRun(step)))\(exit.isEmpty || (kept != nil && kept?.exit == nil) ? "" : ", exit \(exit)")")
                } + [("Logs", "Only where they are")],
                group: group
            )
        }

        // What is known of each step. News stands above the line of the send, as in the card of one job.
        var news: [(at: Date, step: IssueStep)] = [], quiet: [IssueStep] = []
        for step in steps {
            guard let its = entry(step) else { continue }
            func add(_ kind: IssueStep.Kind, _ words: String, _ at: Date) { news.append((at, IssueStep(kind: kind, text: "\(name(step)), \(words)", when: when(at)))) }
            switch its.state {
            case .fixed: add(.worked, "worked", its.stateAt)
            case .failedAgain: add(.failed, "failed again", its.stateAt)
            default:
                if let at = its.failedAfterSend { add(.failed, "failed once more", at) } else if let at = its.unclearRun { add(.unclear, "worked near Send", at) } else {
                    quiet.append(IssueStep(kind: .failed, text: name(step), when: when(its.failedAt)))
                }
            }
        }
        let its = entry(worst), isClosed = its?.closedInSend == true, isUnsure = its?.unsure == true, isTaken = its?.taken == true
        let line = states.contains(.notSent) ? IssueStep(kind: .failed, text: "Not sent", when: when(its?.stateAt))
            : isUnsure ? IssueStep(kind: .unclear, text: isClosed ? "Mini Host closed" : "No answer", when: when(its?.sentAt)) : IssueStep(kind: .sent, text: "Sent, \(count) jobs", when: when(its?.sentAt))
        let them = states.count == 1 ? "them" : "it", areForgotten = steps.allSatisfy(isForgotten), noAnswer = isClosed ? "Mini Host closed while it sent this." : "Orca gave no answer in 30 seconds."
        let sent = isUnsure ? "\(noAnswer) Look in Orca first." : isTaken ? "The agent had them since \(clock(its?.sentAt))." : "They were sent at \(clock(its?.sentAt)), and bot watch did not take them."
        let open = question(for: row, in: rows, book), takes = "Send again takes \(open.count == 1 ? "only " : "")\(list(open.map(name)))."
        var buttons = buttons(states)
        if states == [.failedAgain] { buttons = [.sendAgain, .openLog] }
        if states == [.notSent], areForgotten { buttons = [.tryAgain, .dismiss] }

        let (title, text): (String, String) = switch order.first(where: states.contains) {
        case .sending: ("Sending", "Sending \(list(steps.filter { state($0) == .sending }.map(name)))...")
        case .notSent where areForgotten: ("They failed, and were not sent", "The agent did not get them, and macOS forgot the failures. They stay here until each one works, or until you dismiss them.")
        case .notSent: ("Not sent", "The agent did not get \(them). \(sendError?.exitCode == 127 ? "Install Orca, then try again." : "Try again, or cancel.")")
        case .failedAgain: ("\(All) failed again", "\(sent) \(takes)")
        case .notSure: ("Not sure they were sent", "\(noAnswer) The agent may have \(them), so this card does not send \(them) twice.")
        case .noNews: (isUnsure ? "Not sure the agent has them" : "No news for 4 hours", "\(sent) \(states.count == 1 ? "They did not run again, so they count as open." : takes)")
        case .withAgent: (isTaken ? "The agent has \(all) since \(clock(its?.sentAt))" : "Sent at \(clock(its?.sentAt))", "\(isTaken ? "" : "Bot watch did not take \(them) yet. ")Each one changes when it runs again.")
        default: ("\(All) are fixed", "Each one ran again and worked.")
        }
        let words: [IssueState: String] = [.sending: "sending", .notSent: "not sent", .failedAgain: "failed again", .notSure: "not sure", .noNews: isUnsure ? "not sure" : "without news", .withAgent: "with the agent", .fixed: "fixed"]
        let both = order.compactMap { state in words[state].map { (steps.filter { IssueSteps.state($0, book) == state }.count, $0) } }.filter { $0.0 > 0 }.map { "\($0.0) \($0.1)" }.joined(separator: ", ")
        let waiting = steps.filter { [.notSure, .noNews, .failedAgain].contains(state($0)) }
        return IssueCard(
            title: states.count == 1 ? title : both, text: text, isRed: !areForgotten && (states.contains(.notSent) || states.contains(.failedAgain)), errorLine: states.contains(.notSent) ? sendError?.message : nil,
            buttons: buttons, isMainFirst: ![.withAgent, .fixed].contains(state(worst)), steps: news.sorted { $0.at > $1.at }.map(\.step) + [line] + quiet,
            canDismiss: !waiting.isEmpty && waiting.allSatisfy { $0.resultState != .failed }, group: group
        )
    }

    private static func state(_ row: CLIJobRow, _ book: IssueBook) -> IssueState { book.entries[row.id]?.state ?? .none }
}
