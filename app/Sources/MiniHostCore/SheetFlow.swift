import Foundation

/// A line in a sheet, or above a page after a sheet closed.
public struct SheetNotice: Equatable, Sendable {
    public enum Tone: Equatable, Sendable { case info, ok, warn, err }
    public let tone: Tone
    public let lead, text: String
    /// The steps that get a Failed pill.
    public var failedSteps: [String] = []

    public init(tone: Tone, lead: String, text: String, failedSteps: [String] = []) {
        self.tone = tone; self.lead = lead; self.text = text; self.failedSteps = failedSteps
    }
}

/// How a run of Apply or Rollback ended. Only `done` closes the sheet.
public enum SheetEnd: Equatable, Sendable {
    case done(SheetNotice)
    /// Nothing ran. The sheet reads the plan again and shows why.
    case refused(SheetNotice)
    /// Something ran and stopped, or nobody knows. The sheet stays on what it showed.
    case failed(SheetNotice)
}

/// The Apply and the Rollback sheet: which phase it is in, and the line it shows.
public struct SheetFlow: Equatable, Sendable {
    public enum Phase: Equatable, Sendable { case closed, reading, ready, blocked, running, failed }
    public private(set) var phase: Phase = .closed
    public private(set) var notice: SheetNotice?

    public init() {}
    public var isOpen: Bool { phase != .closed }

    /// `canRun` is nil when there is no preview yet.
    public mutating func open(canRun: Bool?) {
        guard phase == .closed else { return }
        notice = nil
        phase = canRun.map { $0 ? .ready : .blocked } ?? .reading
    }

    public mutating func previewEnded(canRun: Bool) {
        guard phase == .reading else { return }
        phase = canRun ? .ready : .blocked
    }

    /// False when the sheet may not run now.
    public mutating func confirm(running: SheetNotice) -> Bool {
        guard phase == .ready else { return false }
        (phase, notice) = (.running, running)
        return true
    }

    public mutating func ended(_ end: SheetEnd) {
        guard phase == .running else { return }
        switch end {
        case .done: (phase, notice) = (.closed, nil)
        case .refused(let why): (phase, notice) = (.reading, why)
        case .failed(let why): (phase, notice) = (.failed, why)
        }
    }

    /// Try again reads the plan first. It never runs the old one a second time. A blocked sheet can read again too,
    /// for example when another run has ended.
    public mutating func again() {
        guard phase == .failed || phase == .blocked else { return }
        (phase, notice) = (.reading, nil)
    }

    public mutating func cancel() {
        guard phase != .running else { return }
        (phase, notice) = (.closed, nil)
    }
}

extension SheetEnd {
    private static func steps(_ count: Int) -> String { "\(count) \(count == 1 ? "step" : "steps")" }

    public static func running(steps count: Int, undo: Bool) -> SheetNotice {
        SheetNotice(tone: .info, lead: "\(undo ? "Undoing" : "Applying") \(steps(count)).", text: "This can take up to 90 seconds.")
    }

    public static func apply(_ result: Result<CLIResponse<CLIApplyResult>, CLIError>, now: Date) -> SheetEnd {
        guard case .success(let answer) = result else { return noAnswer(result) }
        let run = answer.value
        if answer.exitCode == 0, run.errorCode == nil {
            return .done(SheetNotice(
                tone: .ok, lead: "Applied \(steps(run.applied.count)) at \(HumanNaming.clock(now)).",
                text: run.applied.isEmpty ? "This Mac matched the plan already." : "This Mac matches the plan now."
            ))
        }
        if let refused = refusal(code: run.errorCode, exitCode: answer.exitCode, error: run.error) { return refused }
        let failed = failedStep(run)
        let ranAll = run.steps.allSatisfy { run.applied.contains($0.id) }
        let lead = failed.map { "Apply stopped at step \($0.id)." } ?? (ranAll ? "Apply ran every step, but the check after it failed." : "Apply stopped.")
        let what = failed.map { $0.action == "restart_job" ? "\($0.subject) did not restart." : "\($0.action) on \($0.subject) failed." } ?? detail(run.error, code: run.errorCode)
        let kept = run.steps.filter { run.applied.contains($0.id) && run.notReverted?.contains($0.id) == true }.map(\.id)
        let rest = run.finalState != "rolled_back" ? "Some steps could not be undone. Use Rollback Latest."
            : kept.isEmpty ? "Nothing else changed." : "\(kept.count == 1 ? "Step" : "Steps") \(kept.joined(separator: ", ")) cannot be undone and \(kept.count == 1 ? "stays" : "stay")."
        return .failed(SheetNotice(tone: .err, lead: lead, text: "\(what) \(rest) Read its log, then try again.", failedSteps: failed.map { [$0.id] } ?? []))
    }

    /// The CLI runs the steps in order. `applied` holds the ones that worked, also after they were undone, so the step that
    /// failed is the first one not in it. When every step was undone and that one was not even tried, no step failed: the
    /// CLI stopped between two steps, for example because it could not write its journal.
    private static func failedStep(_ run: CLIApplyResult) -> CLIPlanStep? {
        guard let next = run.steps.first(where: { !run.applied.contains($0.id) }) else { return nil }
        let tried = run.reverted.contains(next.id) || run.notReverted?.contains(next.id) == true
        return tried || run.finalState != "rolled_back" ? next : nil
    }

    public static func rollback(_ result: Result<CLIResponse<CLIRollbackResult>, CLIError>, now: Date) -> SheetEnd {
        guard case .success(let answer) = result else { return noAnswer(result) }
        let run = answer.value
        if answer.exitCode == 0, run.errorCode == nil {
            return .done(SheetNotice(
                tone: .ok, lead: "Undid \(steps(run.reverted.count)) at \(HumanNaming.clock(now)).", text: "The plan below is back to where it was."
            ))
        }
        if let refused = refusal(code: run.errorCode, exitCode: answer.exitCode, error: run.error) { return refused }
        let left = (run.steps ?? []).filter { !run.reverted.contains($0.id) }
        let names = left.map(\.subject).joined(separator: ", ")
        let what = left.isEmpty ? detail(run.error, code: run.errorCode) : "\(names) still \(left.count == 1 ? "has" : "have") the new settings."
        let rest = run.reverted.isEmpty ? "" : " The other \(steps(run.reverted.count)) \(run.reverted.count == 1 ? "is" : "are") undone."
        return .failed(SheetNotice(
            tone: .err, lead: "Rollback did not finish.", text: "\(what)\(rest) Read its log, then try again.", failedSteps: left.map(\.id)
        ))
    }

    /// Exit 2, 3 and 5: the CLI stopped before the first step.
    private static func refusal(code: String?, exitCode: Int32, error: String?) -> SheetEnd? {
        guard [2, 3, 5].contains(exitCode) else { return nil }
        if code == "plan_id_mismatch" {
            return .refused(SheetNotice(tone: .warn, lead: "The plan changed, so nothing ran.", text: "Check the new steps below."))
        }
        return .refused(SheetNotice(tone: .warn, lead: "Nothing ran.", text: reason(error, code: code)))
    }

    /// A time out or a broken answer comes after the start, so steps may have run.
    private static func noAnswer<T>(_ result: Result<CLIResponse<T>, CLIError>) -> SheetEnd {
        guard case .failure(let error) = result else { return .failed(SheetNotice(tone: .err, lead: "", text: "")) }
        // Exit 2 is a usage or config error, before the first step. A Go panic has the same code, and can come later.
        let panicked = error.message.contains("goroutine ") || error.message.contains("panic:") || error.message.contains("fatal error:")
        if error.kind == .missing || ([2, 3, 5].contains(error.exitCode) && error.kind == .stopped && !panicked) {
            return .refused(SheetNotice(tone: .warn, lead: "Nothing ran.", text: detail(error.message)))
        }
        let why = error.kind == .timedOut ? "The CLI gave no answer in 90 seconds." : detail(error.message)
        return .failed(SheetNotice(tone: .err, lead: "Mini Host does not know what ran.", text: "\(why) Try again reads the plan first."))
    }

    static func detail(_ text: String?, code: String? = nil) -> String {
        guard let text = text?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty else {
            return code.map { "The CLI says \($0)." } ?? "The CLI gave no reason."
        }
        let upper = text.prefix(1).uppercased() + text.dropFirst()
        return upper.hasSuffix(".") ? upper : "\(upper)."
    }
}

/// Which of several overlapping reads may be shown: only the one that started last.
public struct ReadTurns: Equatable, Sendable {
    private var last = 0
    public init() {}

    public mutating func begin() -> Int {
        last += 1
        return last
    }

    public func isLast(_ turn: Int) -> Bool { turn == last }
}

/// The plan card on Setup. Only a plan with no steps, no gate and no error matches this Mac.
public enum PlanCardState: Equatable, Sendable {
    case unread
    case matches
    /// The words of the gate or of the error.
    case blocked(String)
    case steps(Int)

    public static func of(plan: CLIPlanReport?, dryRun: CLIApplyResult?) -> PlanCardState {
        guard plan != nil || dryRun != nil else { return .unread }
        if let gate = dryRun?.humanGate { return .blocked("Human gate: \(gate.reason)") }
        if let code = dryRun?.errorCode { return .blocked(SheetEnd.reason(dryRun?.error, code: code)) }
        if let error = plan?.errors.first { return .blocked(SheetEnd.detail(error, code: plan?.refusalCode)) }
        if let code = plan?.refusalCode { return .blocked(SheetEnd.detail(nil, code: code)) }
        let count = (dryRun?.steps ?? plan?.steps ?? []).count
        return count == 0 ? .matches : .steps(count)
    }
}
