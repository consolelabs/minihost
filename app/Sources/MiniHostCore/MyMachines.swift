import Foundation

/// A machine of the person: a row of the sidebar, a card on Overview and a page.
public struct MyMachine: Equatable, Sendable, Identifiable {
    public enum Source: Equatable, Sendable {
        case thisMac
        /// Of the settings of this host, read as it always was.
        case node(String)
        /// Read with a key of its own, see `minihost add`.
        case added(String)
        /// The person called it theirs, or it says what it is. Nothing reads its inside.
        case seen
    }
    public let id, name, detail, word: String
    public let tone: MachineRow.Tone, sign: DeviceShape.Sign, isPale: Bool, source: Source
    public let load: MachineLoad?
    /// Why there are no numbers.
    public let note: String

    public static func added(_ id: String) -> String { "added:\(id)" }
    public var isThisMac: Bool { source == .thisMac }
    public var canConnect: Bool { source == .seen && [.any, .mini, .book, .pc, .ai, .vps, .lab].contains(sign) }
    public var spoken: String { [name, word, detail].filter { !$0.isEmpty }.joined(separator: ", ") }
}

/// A machine that answers and that nobody called theirs, or the other way round.
public struct NearbyMachine: Equatable, Sendable, Identifiable {
    public let id, name, detail: String, sign: DeviceShape.Sign
    static let noName = "New machine"
    /// Only its address is known, so it looks like many others.
    public var isNameless: Bool { name == Self.noName || detail == "Answers at \(name)" }
}

public struct MyMachines: Equatable, Sendable {
    public let mine: [MyMachine]
    /// It answers at home, and nobody said yet whose it is.
    public let new: [NearbyMachine]
    /// "Not mine": the person hid it.
    public let hidden: [NearbyMachine]

    public init(home: ThingsHome, told: ThingsTold, nodes: NodeJobs, apps: CLIApps?, added: CLIAdded?, disk: Double?, now: Date) {
        let all = Machine.all(home, told, now: now).sorted { ($0.rank, $0.name, $0.thing.id) < ($1.rank, $1.name, $1.thing.id) }
        let asked = all.filter { $0.isAsked(told) }
        new = asked.map { NearbyMachine(id: $0.thing.id, name: $0.isNew ? NearbyMachine.noName : $0.name, detail: MachinesPage.clean($0.thing.text("address").map { "Answers at \($0)" } ?? "", 80), sign: $0.sign) }
        hidden = home.things.filter { told.things[$0.id]?.isMine == false }.map { NearbyMachine(id: $0.id, name: MachinesPage.name($0.name, 60), detail: $0.text("address") ?? "", sign: .any) }

        var out: [MyMachine] = [], left = added?.machines ?? []
        if !all.contains(where: \.isThisMac) { out.append(Self.thisMac(nil, apps, disk, nodes)) }
        // A power supply runs nothing. It stays on the map of Network.
        for machine in all where !machine.isAsked(told) && machine.sign != .ups && machine.thing.kind != "ups" {
            if machine.isThisMac { out.append(Self.thisMac(machine, apps, disk, nodes)); continue }
            let names = Set([machine.name, machine.thing.name, machine.thing.text("host_name") ?? "", machine.near?.text("host_name") ?? "", machine.thing.text("address") ?? ""].map(Self.short).filter { !$0.isEmpty })
            if let at = left.firstIndex(where: { names.contains(Self.short(Self.host($0.target))) || names.contains(Self.short($0.name)) }) { out.append(Self.read(left.remove(at: at), machine)); continue }
            let row = machine.row(jobs: nil), id = machine.thing.id, node = machine.isOurs ? nodes.others.first { "machine:\($0.id)" == id } : nil
            let load = node?.record.disks?.map(\.usedPct).max().map { MachineLoad(diskUsedPct: Double($0)) }
            let note = node.map { $0.access == .liveness ? "Up or down only" : $0.isCurrent ? "Jobs and disk" : $0.troubleText ?? "Not read lately" } ?? (["nas", "hub", "ups"].contains(machine.thing.kind) || [.nas, .hub, .ups].contains(machine.sign) ? "Up or down only" : "Not connected")
            out.append(MyMachine(id: id, name: row.name, detail: row.detail, word: row.word, tone: row.tone, sign: row.sign, isPale: row.isPale, source: node.map { .node($0.id) } ?? .seen, load: load, note: note))
        }
        // A node of the settings that no reader of the home saw.
        for node in nodes.others where !out.contains(where: { $0.id == "machine:\(node.id)" }) {
            let tone: MachineRow.Tone = switch node.kind { case .down: .err; case .warn: .warn; case .quiet: node.isUp ? .ok : .muted }
            let load = node.record.disks?.map(\.usedPct).max().map { MachineLoad(diskUsedPct: Double($0)) }
            out.append(MyMachine(id: "machine:\(node.id)", name: node.name, detail: nodes.overviewText(node, now: now), word: node.stateWord, tone: tone, sign: node.access == .liveness ? .vps : .any, isPale: !node.isCurrent, source: .node(node.id), load: load, note: node.access == .liveness ? "Up or down only" : "Jobs and disk"))
        }
        out += left.map { Self.read($0, nil) }
        mine = out
    }

    /// The line below the name of this Mac. A host can say it in its own words.
    static var about: String { HostNames.current.say["page.overview"] ?? "\(ThisMac.name), \(ThisMac.chip)" }

    private static func thisMac(_ machine: Machine?, _ apps: CLIApps?, _ disk: Double?, _ nodes: NodeJobs) -> MyMachine {
        var load = apps?.machine ?? MachineLoad()
        if let disk { load.diskUsedPct = disk }
        let status = machine.map { $0.status }
        return MyMachine(id: Thing.thisMac, name: machine?.name ?? ThisMac.name, detail: Self.about, word: status?.word == "Up" || status == nil ? "This Mac" : status!.word, tone: status?.tone ?? .ok,
                         sign: machine?.sign ?? ThisMac.sign, isPale: false, source: .thisMac, load: load == MachineLoad() ? nil : load, note: "")
    }

    private static func read(_ added: CLIAdded.Machine, _ machine: Machine?) -> MyMachine {
        let sign = machine?.sign ?? (added.kind == "linux" ? .vps : added.name.lowercased().contains("book") ? .book : .mini)
        let tone: MachineRow.Tone = added.isUp ? .ok : added.reason == "no_answer" || added.reason == nil ? .muted : .warn
        let word = added.isUp ? "Up" : added.reason == "no_answer" ? "No answer" : added.reason == nil ? "Not read" : "Needs a look"
        return MyMachine(id: MyMachine.added(added.id), name: added.name, detail: added.os ?? (added.kind == "linux" ? "Linux" : "Mac"), word: word, tone: tone, sign: sign, isPale: !added.isUp, source: .added(added.id), load: added.machine, note: added.trouble ?? "")
    }

    private static func host(_ target: String) -> String { target.split(separator: "@").last.map(String.init) ?? target }
    private static func short(_ name: String) -> String { name.lowercased().split(separator: ".").first.map(String.init)?.replacingOccurrences(of: " ", with: "-").replacingOccurrences(of: "'", with: "") ?? "" }

    public func machine(_ id: String?) -> MyMachine? { mine.first { $0.id == id } }
}

extension Machine {
    /// Nobody said yet whose it is. What the person says is stronger than what the readers know.
    func isAsked(_ told: ThingsTold) -> Bool { (isUnknown || isNew) && told.things[thing.id]?.isMine != true }
}

extension ThingsTold {
    /// The map draws only the machines of the person: what nobody knows is on the page Nearby devices.
    public func withoutUnknown(_ home: ThingsHome, now: Date) -> ThingsTold {
        var all = self
        for machine in Machine.all(home, self, now: now) where machine.isAsked(self) { all.things[machine.thing.id, default: Word()].isMine = false }
        return all
    }
}

extension HostReads {
    /// How full the inside disk is, from the newest answer that says it.
    public var insideDisk: Double? { (topology?.disks.first { $0.mount == "/" && $0.hasLevel }?.usedPct ?? status?.disks.first { $0.id == "internal" }?.usedPct).map(Double.init) }
}
