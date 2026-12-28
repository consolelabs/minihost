import Foundation

/// The part "This Mac" of Setup: each card is one closed row with its state. What needs a look stands first.
public struct SetupRow: Equatable, Sendable, Identifiable {
    public enum Card: String, CaseIterable, Sendable { case plan, storage, tailnets, doctor, checks }
    public let card: Card, title, text: String, needsLook: Bool
    public var id: Card { card }
    /// For VoiceOver.
    public var spoken: String { [title, text, needsLook ? "needs a look" : ""].filter { !$0.isEmpty }.joined(separator: ", ") }

    typealias State = (text: String, needsLook: Bool)

    /// `hasOthers`: the app shows other machines too, so a title says that its card is about the Mini, as today.
    /// `storage`: the card about what fills the inside disk is open, and this row is its head.
    public static func all(_ reads: HostReads, dryRun: CLIApplyResult?, change: ChangeState, hasOthers: Bool, storage isHead: Bool = false, now: Date) -> [SetupRow] {
        // Each source has its own sentence, and its own time when it is old.
        func row(_ card: Card, _ title: String, _ place: String, _ said: [(part: HostPart, state: State?)]) -> SetupRow {
            let words = said.map { (part: HostPart, state: State?) -> String in
                let failed = reads.errors[part] != nil
                guard let state else { return failed ? "Mini Host could not read it" : "Not read yet" }
                let at = part == .status ? reads.status?.at(card == .storage ? [.disks] : card == .tailnets ? [.tailnet] : card == .checks ? [.checks] : []) : reads.readAt(part)
                let from = !reads.isOld(part, now: now) ? "" : JobRunFormatting.parseDate(at) == nil ? ", from an earlier read" : ", from \(HumanNaming.dayOrTime(at, now: now))"
                // The row has only a dot for it, so the words say why.
                return state.text + from + (failed ? ", and the last read failed" : "")
            }
            return SetupRow(card: card, title: title + (hasOthers ? place : ""), text: words.joined(separator: ". "), needsLook: said.contains { (part: HostPart, state: State?) in state?.needsLook == true || reads.errors[part] != nil })
        }
        func row(_ card: Card, _ title: String, _ place: String, _ part: HostPart, _ state: State?) -> SetupRow { row(card, title, place, [(part, state)]) }
        let rows = [
            row(.plan, "Plan and apply", ", Mini only", .plan, plan(reads.plan, dryRun, change)),
            row(.storage, "Storage", ", Mini", isHead ? head(storage(reads)) : storage(reads)),
            row(.tailnets, "Tailnet names", " of the Mini", .status, reads.status.map(tailnets)),
            row(.doctor, "Doctor findings", "", .doctor, reads.doctor.map { doctor($0) }),
            row(.checks, "Host checks and signatures", "", .status, reads.status.map { $0.hasChecks ? checks($0.checks) : (NotSetUp.word, false) }),
        ]
        // Without settings there is no plan, no name and no check that somebody could have set up.
        if reads.onlyLooks { return rows.filter { $0.card == .storage } }
        return rows.filter(\.needsLook) + rows.filter { !$0.needsLook }
    }

    private static func plan(_ plan: CLIPlanReport?, _ dryRun: CLIApplyResult?, _ change: ChangeState) -> State? {
        if change.isLocked { return ("Another run is changing this Mac", true) }
        if let open = change.change { return (open.title, true) }
        let waiting = (dryRun?.steps ?? plan?.steps ?? []).filter { $0.privilege == "human_gate" }.count
        let gate: State = (waiting > 1 ? "\(waiting) steps wait for you" : "One step waits for you", true)
        switch PlanCardState.of(plan: plan, dryRun: dryRun) {
        case .unread: return nil
        case .matches:
            let notes = plan?.shownNotes.count ?? 0
            return ("This Mac matches the plan" + (notes == 0 ? "" : ", \(HomeWords.many(notes, "note", "notes"))"), false)
        case .blocked(let why): return dryRun?.humanGate != nil ? gate : ("The plan cannot run: \(why.shown(max: 110))", true)
        case .steps(let count): return waiting > 0 ? gate : (count == 1 ? "1 step is ready to apply" : "\(count) steps are ready to apply", true)
        }
    }

    /// The map knows how full a disk is. The status knows that only of the inside disk, and of the others that they are connected.
    /// It also says which read each of its words is from.
    private static func storage(_ reads: HostReads) -> [(part: HostPart, state: State?)] {
        let map = reads.topology?.disks ?? [], plain = reads.status?.disks
        // The CLI always asks for the inside disk. When it is not there, or 0% full, `df` gave no number.
        let silent = "the inside disk was not read"
        guard !map.isEmpty else {
            guard let plain else { return [(.topology, reads.topology == nil ? nil : ("No disk was read", true))] }
            if plain.isEmpty { return [(.status, ("No disk was read", true))] }
            let inside = plain.first { $0.id == "internal" }.flatMap { Int($0.linkText.prefix(while: \.isNumber)) } ?? 0
            let bad = plain.compactMap { disk -> String? in
                let name = name(disk.id, disk.volume)
                if !disk.isRead { return "\(name) was not read" }
                if !disk.mounted { return "\(name) is not connected" }
                if disk.id == "internal", inside > 0, !disk.ok { return "\(name) is \(inside)% full" }
                return disk.ok ? nil : "\(name) needs a look"
            } + (inside == 0 ? [silent] : [])
            if !bad.isEmpty { return [(.status, (some(bad), true))] }
            if plain.count == 1 { return [(.status, ("The inside disk is \(inside)% full", false))] }
            return [(.status, ("\(plain.count) disks are connected, how full is not read", reads.topology != nil || reads.errors[.topology] != nil))]
        }
        let isNewer = (JobRunFormatting.parseDate(reads.status?.at([.disks])) ?? .distantPast) > (JobRunFormatting.parseDate(reads.readAt(.topology)) ?? .distantFuture)
        let newer = isNewer ? plain ?? [] : []
        let trouble = map.sorted { ($1.usedPct, $0.volume) < ($0.usedPct, $1.volume) }.compactMap { (disk: CLITopologyDisk) -> (part: HostPart, text: String)? in
            let name = name(disk.id, disk.volume), late = newer.first { $0.id == disk.id }
            if let late, !late.isRead { return (.status, "\(name) was not read") }
            if late?.mounted == false { return (.status, "\(name) is not connected") }
            if disk.isGone { return (.topology, "\(name) is not connected") }
            if disk.isFull { return (.topology, "\(name) is \(disk.usedPct)% full") }
            if disk.backupLate != nil { return (.topology, "\(name) has no new backup") }
            if late?.ok == false { return (.status, "\(name) needs a look") }
            if !disk.isRead { return (.topology, "\(name) was not read") }
            return disk.ok ? nil : (.topology, "\(name) needs a look")
        }
        let isSilent = !map.contains { isInside($0.id, $0.volume) && $0.hasLevel }
        let bad = trouble + (isSilent ? [(.topology, silent)] : [])
        if !bad.isEmpty {
            return [HostPart.status, .topology].compactMap { (part: HostPart) in
                let its = bad.filter { $0.part == part }.map(\.text)
                return its.isEmpty ? nil : (part, (some(its), true))
            }
        }
        let most = map.map(\.usedPct).max() ?? 0, unread = map.filter { !$0.hasLevel }.map { name($0.id, $0.volume) }
        if map.count == 1 { return [(.topology, ("The inside disk is \(most)% full", false))] }
        return [(.topology, ("\(map.count) disks, the fullest is \(most)% full" + (unread.isEmpty ? "" : ", but how full \(some(unread)) is, is not known"), false))]
    }
    /// "Internal SSD, 91% full", when nothing else is to say.
    private static func head(_ said: [(part: HostPart, state: State?)]) -> [(part: HostPart, state: State?)] {
        guard said.count == 1, let state = said[0].state, let level = state.text.wholeMatch(of: #/The inside disk is (\d+% full)/#)?.1 else { return said }
        return [(said[0].part, ("Internal SSD, \(level)", state.needsLook))]
    }
    private static func isInside(_ id: String, _ volume: String) -> Bool { id == "internal" || volume == "/" }
    private static func name(_ id: String, _ volume: String) -> String { isInside(id, volume) ? "the inside disk" : name(volume) }
    /// A name that somebody else gave.
    private static func name(_ text: String) -> String { MachinesPage.name(text, 40) }

    static func tailnets(_ status: CLIStatusSnapshot) -> State {
        // After this error the answer has no node, or one that looks down.
        if status.errors.contains(where: { $0.contains("mini-tailnet-doctor") }) { return ("The tailnets gave no answer", true) }
        if !status.hasTailnet { return (NotSetUp.word, false) }
        let nodes = status.tailnet, bad = nodes.filter { !$0.running || $0.acceptRoutes }.map { "\(name($0.name)) \($0.running ? "takes the routes of others" : "is down")" }
        if !bad.isEmpty { return (some(bad), true) }
        return (nodes.isEmpty ? "No tailnet name was read" : nodes.count == 1 ? "\(name(nodes[0].name)) is up" : "\(nodes.count) names are up", false)
    }

    private static func doctor(_ report: CLIDoctorReport) -> State {
        let sum = report.summary, silent = report.errors.count
        let bad = [(sum.fail, "failure", "failures"), (sum.warn, "warning", "warnings")].filter { $0.0 > 0 }.map { HomeWords.many($0.0, $0.1, $0.2) }
        if sum.pass + sum.fail + sum.warn == 0 { return ("Nothing was checked", true) }
        let said = [bad.joined(separator: " and "), silent == 0 ? "" : HomeWords.many(silent, "probe", "probes") + " did not answer"].filter { !$0.isEmpty }
        if !said.isEmpty { return (said.joined(separator: ", "), true) }
        return ("No failure and no warning" + (sum.skip > 0 ? ", \(sum.skip) skipped" : ""), false)
    }

    private static func checks(_ checks: CLIChecksResult) -> State {
        let all = checks.passes.count + checks.failures.count
        if !checks.isRead { return ("The host checks did not answer", true) }
        return checks.failures.isEmpty ? (all == 1 ? "The one check passed" : "All \(all) checks passed", false) : ("\(checks.failures.count) of \(HomeWords.many(all, "check", "checks")) failed", true)
    }

    /// Two of them by name, and how many more.
    private static func some(_ bad: [String]) -> String { upper(HostReads.joined(bad.count > 2 ? Array(bad.prefix(2)) + ["\(bad.count - 2) more"] : bad)) }
    /// The name of a disk or a node stays as it is.
    private static func upper(_ text: String) -> String { text.hasPrefix("the ") ? "T" + text.dropFirst() : text }
}

/// The row of Overview for the names of this Mac on Tailscale. Without a name it says what Setup says, and an empty list is never "Connected".
public struct TailnetRow: Equatable, Sendable {
    public let title, detail, word: String
    public let isUp, needsLook: Bool

    public init(_ status: CLIStatusSnapshot?) {
        let nodes = status?.tailnet ?? [], setup = status.map(SetupRow.tailnets)
        title = nodes.count == 2 ? "Two tailnet names" : "Names of this Mac on Tailscale"
        needsLook = setup?.needsLook ?? false
        isUp = !nodes.isEmpty && !needsLook
        word = status?.hasTailnet == false ? NotSetUp.word : nodes.isEmpty ? "Not read" : isUp ? "Connected" : "Check"
        detail = !nodes.isEmpty ? nodes.map { "\($0.name) (\($0.ip))" }.joined(separator: " and ") : status?.hasTailnet == false ? "No tailnet names reported" : setup?.text ?? "Not read yet"
    }
}
