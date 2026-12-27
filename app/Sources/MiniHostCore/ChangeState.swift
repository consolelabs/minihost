import Foundation

/// A change that did not end: it failed and was not undone, or it was cut off. No plan can run until it has ended.
public struct OpenChange: Equatable, Sendable {
    /// The one command that ends it, as the CLI prints it. Nil when the CLI gave none.
    public let command: String?
    public let wasCutOff: Bool
    /// What the CLI says about it, in one line.
    public let reason: String

    /// Rollback Latest runs the same command. With `--ack-reset` the CLI wants a person to look at the Mac first.
    public var canRollBack: Bool { command.map { !$0.contains("--ack-reset") } ?? false }
    public var title: String { !canRollBack ? "A change is stuck" : (wasCutOff ? "A change was cut off" : "A change stopped halfway") }
    public var text: String {
        if command == nil { return "No plan can run until it is closed. \(reason)" }
        return canRollBack ? "No plan can run until it is undone. Use Rollback Latest, or this command." : "Put this Mac back by hand. Then close the change with this command."
    }

    /// The first word of a command for Terminal.
    static func name(of helper: String?) -> String { helper.map(HostActions.shellQuoted) ?? "minihost" }

    /// `helper`: the CLI of this app. The command that the CLI prints starts with `minihost`, which Terminal may not find.
    init?(code: String?, error: String?, helper: String? = nil) {
        guard code == "unfinished_tx_exists" else { return nil }
        let words = error ?? ""
        reason = SheetEnd.detail(words.split(whereSeparator: \.isNewline).first.map(String.init), code: code)
        command = words.range(of: "run: minihost rollback ").map { start in
            let line = words[words.index(start.lowerBound, offsetBy: 5)...].prefix { !$0.isNewline }.trimmingCharacters(in: .whitespaces)
            return Self.name(of: helper) + line.dropFirst("minihost".count)
        }
        wasCutOff = !words.contains("partial_failed")
    }
}

/// What the CLI says about changes on this Mac. It looks at the lock and at open changes before it reads the plan, so any
/// other answer of the apply preview means that there is none.
public enum ChangeState: Equatable, Sendable {
    case unread
    case none
    /// Another run of minihost is busy. The text says which one and since when.
    case locked(String)
    case open(OpenChange)

    public static func of(_ preview: CLIApplyResult?, helper: String? = nil) -> ChangeState {
        guard let preview else { return .unread }
        if preview.errorCode == lockCode { return .locked(lockText(preview.error)) }
        return OpenChange(code: preview.errorCode, error: preview.error, helper: helper).map(ChangeState.open) ?? .none
    }

    public var change: OpenChange? {
        if case .open(let change) = self { return change }
        return nil
    }

    public var isLocked: Bool {
        if case .locked = self { return true }
        return false
    }

    /// Why Rollback Latest is off. Nil when it can run.
    public var noRollbackReason: String? {
        switch self {
        case .unread: return "The plan is not read yet."
        case .none: return "There is nothing to undo."
        case .locked(let text): return text
        case .open(let change):
            if change.canRollBack { return nil }
            return change.command == nil ? change.reason : "Only the command on Needs You ends this change."
        }
    }

    public static let lockCode = "apply_lock_held"

    static func lockText(_ error: String?) -> String {
        let why = BlockReason.of(code: lockCode, error: error)
        return "\(why.lead) \(why.text)"
    }
}

/// Why Apply or Rollback cannot run, in words, with the one next step. Board SheetReasons has the same list.
public struct BlockReason: Equatable, Sendable {
    public enum Step: Equatable, Sendable {
        case readAgain, rollback, needsYou
        public var title: String {
            switch self {
            case .readAgain: return "Try again"
            case .rollback: return "Rollback Latest..."
            case .needsYou: return "Open Needs You"
            }
        }
    }

    public let lead, text: String
    public var step = Step.readAgain

    private static let known: [String: (lead: String, text: String?)] = [
        "brew_lock_held": ("Homebrew is busy.", "Wait until it ends."), "disk_missing": ("A disk is not there.", nil), "disk_usb_fallback": ("A disk is on the wrong cable.", nil),
        "disk_links_not_read": ("The cables of the disks could not be read.", "They may be fine. Read again before you change this Mac."),
        "tailnet_down": ("The tailnet does not answer.", "Open Tailscale."), "duplicate_root_slot": ("Two jobs want the same place.", "Change one name in minihost.toml."),
        "estate_root_missing_verb": ("The root helper is too old.", "Update estate-root first."),
    ]

    public static func of(code: String, error: String?) -> BlockReason {
        if code == ChangeState.lockCode {
            let found = error?.firstMatch(of: #/minihost ([a-z ]+) since (\S+)/#)
            let since = found.flatMap { JobRunFormatting.parseDate(String($0.2)) }.map { " since \(HumanNaming.clock($0))" } ?? ""
            return BlockReason(lead: "Another run is changing this Mac.", text: found.map { "minihost \($0.1) runs\(since)." } ?? "Wait until it ends.")
        }
        // Without a command the words of the CLI say more than ours.
        if let change = OpenChange(code: code, error: error), change.command != nil {
            return BlockReason(lead: "\(change.title).", text: change.canRollBack ? "Undo it first." : change.text, step: change.canRollBack ? .rollback : .needsYou)
        }
        if code == "human_gate_required" { return BlockReason(lead: "A step needs your hand.", text: "It stands on Needs You with its command.", step: .needsYou) }
        if let (lead, text) = known[code] { return BlockReason(lead: lead, text: text ?? SheetEnd.detail(error, code: code)) }
        return BlockReason(lead: "This cannot run now.", text: SheetEnd.detail(error, code: code))
    }
}

extension SheetEnd {
    /// The same words as one text, after "Nothing ran." and on the plan card.
    static func reason(_ error: String?, code: String?) -> String {
        guard let code else { return detail(error) }
        let why = BlockReason.of(code: code, error: error)
        return why.lead == "This cannot run now." ? why.text : "\(why.lead) \(why.text)"
    }
}
