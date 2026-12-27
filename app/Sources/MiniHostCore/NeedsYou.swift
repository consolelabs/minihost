import Foundation

/// One thing only the owner can do. The badge, the page, the menu and Overview all read `NeedsYouList`.
public struct NeedsYouItem: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case script(CLIPendingScript)
        /// A step of the plan that Mini Host may not run.
        case manual(command: String?)
        /// A change that did not end. No plan can run until it has.
        case change(command: String?)
        /// A disk that is too full or not ok, and no plan step says so.
        case disk
        /// A node, or Watchkeeper, that does not let Mini Host read.
        case refused(command: String?)
        /// Steps of the plan that an agent chose. Only Apply in Setup can run them.
        case prepared
    }

    public let id: String
    public let kind: Kind
    public let title, subtitle: String
    /// The disk this is about, so Overview can say how full it is.
    public var disk: CLITopologyDisk?
    /// Nil for the Mac that Mini Host runs on.
    public var machine: String?
    /// The job or the kind of work that gives its sign. Nil: no sign.
    public var signName: String? {
        if case .script(let script) = kind { return script.title }
        return disk == nil ? nil : "Disk"
    }

    var menuHint: String {
        switch kind {
        case .script: return "Show the script"
        case .prepared: return "Show the steps"
        case .manual, .change, .disk, .refused: return "Show what to do"
        }
    }

    /// The outer nil: this is no step for Terminal. The inner nil: it is one, and there is no command for it.
    public var commandToCopy: String?? {
        switch kind {
        case .manual(let command), .change(let command), .refused(let command): return .some(command)
        case .script, .disk, .prepared: return .none
        }
    }
}

public struct NeedsYouList: Equatable, Sendable {
    /// A change that did not end. It comes first, because no plan can run before it has.
    public private(set) var changes: [NeedsYouItem] = []
    /// One for each node that refused, and one for Watchkeeper. A node that sleeps or gave no answer needs nobody.
    public private(set) var refused: [NeedsYouItem] = []
    public private(set) var scripts: [NeedsYouItem] = []
    public private(set) var steps: [NeedsYouItem] = []
    /// One at most: a new one takes the place of the last one.
    public private(set) var prepared: [NeedsYouItem] = []
    /// Every report behind this part was read once. Without that, an empty part does not mean that nothing waits.
    public private(set) var knowsScripts = false
    public private(set) var knowsSteps = false

    public var items: [NeedsYouItem] { changes + refused + scripts + steps + prepared }
    public var count: Int { changes.count + refused.count + scripts.count + steps.count + prepared.count }

    public init() {}

    public init(status: CLIStatusSnapshot?, plan: CLIPlanReport?, applyDryRun: CLIApplyResult?, topology: CLITopologyReport?, change: OpenChange? = nil, nodes: [FleetNode] = [], agentChange: AgentChange? = nil) {
        prepared = agentChange.flatMap { $0.isOver(plan) ? nil : [$0.item] } ?? []
        refused = Self.refused(nodes)
        knowsScripts = status != nil
        knowsSteps = plan != nil && (applyDryRun != nil || plan?.isWithoutSettings == true) && topology != nil
        scripts = (status?.pendingScripts ?? []).map(NeedsYouItem.of)
        // The plan and the apply preview are two reads. A step that only one of them has still needs a hand.
        let fullDisks = (topology?.disks ?? []).filter { $0.needsAttention }
        var seen: Set<String> = []
        let gates = ((plan?.steps ?? []) + (applyDryRun?.steps ?? [])).filter { $0.privilege == "human_gate" && seen.insert("\($0.action)|\($0.subject)").inserted }
        steps = gates.map { step in NeedsYouItem.of(step, disk: fullDisks.first { $0.isNamed(step.subject) }) }
        if gates.isEmpty, let gate = applyDryRun?.humanGate {
            steps.append(NeedsYouItem(id: "gate:\(gate.code)", kind: .manual(command: gate.command.flatMap { $0.isEmpty ? nil : $0 }), title: NeedsYouItem.waits, subtitle: gate.reason))
        }
        changes = change.map { [NeedsYouItem(id: "change", kind: .change(command: $0.command), title: $0.title, subtitle: $0.text)] } ?? []
        steps += fullDisks.filter { disk in !gates.contains { disk.isNamed($0.subject) } }.map { disk in
            NeedsYouItem(id: "disk:\(disk.id)", kind: .disk, title: disk.volume == "/" ? disk.attentionTitle.replacingOccurrences(of: "Internal SSD", with: "The disk of this Mac") : disk.attentionTitle, subtitle: disk.attentionWhy, disk: disk)
        }
    }

    /// Only what another node needs. The rest of the list is about the Mini.
    public init(only node: FleetNode) { (refused, knowsScripts, knowsSteps) = (Self.refused([node]), true, true) }

    private static func refused(_ nodes: [FleetNode]) -> [NeedsYouItem] {
        var titles: Set<String> = []
        return nodes.compactMap { node in
            guard node.isRefused, let line = node.line, titles.insert(line.lead).inserted else { return nil }
            return NeedsYouItem(id: "node:\(node.id)", kind: .refused(command: node.command), title: String(line.lead.dropLast()), subtitle: line.text, machine: node.name)
        }
    }

    /// `failed`: a read behind the list ended with an error, so nothing is being read any more.
    public func subtitle(failed: Bool = false, onlyLooks: Bool = false) -> String {
        if onlyLooks, knowsScripts, knowsSteps { return count == 0 ? "Nothing waits for you" : "\(count) to look at" }
        let first = knowsScripts ? "\(scripts.count) password \(scripts.count == 1 ? "script" : "scripts")" : "password scripts not read"
        // Steps that one of the reads found count, also when another read is missing.
        let second = knowsSteps || !steps.isEmpty ? "\(steps.count) manual \(steps.count == 1 ? "step" : "steps")" : "manual steps not read"
        return knowsScripts || knowsSteps || count > 0 ? "\(changes.isEmpty ? "" : "\(changes.count) stuck change, ")\(refused.isEmpty ? "" : "\(refused.count) refused, ")\(prepared.isEmpty ? "" : "\(prepared.count) from an agent, ")\(first), \(second)" : (failed ? "Not read" : "Reading...")
    }
}

extension CLITopologyDisk {
    public var needsAttention: Bool { isFull || backupLate != nil || !ok }
    public var attentionTitle: String {
        let name = volume == "/" ? "Internal SSD" : volume
        return isGone ? "\(name) is not connected" : isFull ? "\(name) is \(usedPct)% full" : backupLate != nil ? "\(name) has no new backup" : isRead ? "\(name) needs a look" : "\(name) was not read"
    }
    /// shortcut: 0 stands for "nobody read it", so a disk under 0.5% says "Not read" too. Give used_pct a null when that matters.
    public var hasLevel: Bool { usedPct > 0 }
    public var levelText: String { isGone ? "Not connected" : hasLevel ? "\(usedPct)%" : DiskLink.notRead }
    public var levelSentence: String { isGone || !hasLevel ? "\(attentionTitle)." : "\(volume == "/" ? "Internal SSD" : volume) is at \(usedPct)%." }

    /// Why it matters and the next step, for a disk that no step of the plan is about.
    var attentionWhy: String {
        if isGone { return "Jobs that use it fail. Connect it, then check again." }
        if isFull { return "A full disk stops backups and jobs. \((volume == "/" ? HostNames.current.say["note.disk"] : nil) ?? "Make room on it.")" }
        if let backupLate { return "\(backupLate.hasSuffix(".") ? backupLate : backupLate + ".") Open Time Machine in System Settings." }
        return isRead ? "Its connection or its settings are not as planned. Look at Storage on Setup." : "Nobody knows how full it is. Check again."
    }

    func isNamed(_ subject: String) -> Bool { [id, volume, mount].contains(subject) }
}
