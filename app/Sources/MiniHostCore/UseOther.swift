import Foundation

/// What the programs of another Mac used, as `minihost fleet status` tells it. See "Measured use of the Air" in FLEET-DESIGN.md.
public struct CLIFleetUse: Codable, Equatable, Sendable {
    /// `measured`: percent of the whole range.
    struct Count: Codable, Equatable, Sendable {
        let used, measured: Double
        enum CodingKeys: String, CodingKey { case used, measured = "measured_percent" }
    }
    struct Program: Codable, Equatable, Sendable {
        let name: String, cpu: Double
        enum CodingKeys: String, CodingKey { case name, cpu = "cpu_ms" }
    }
    struct Range: Codable, Equatable, Sendable {
        let cpu, into, out: Count?, programs: [Program]
        enum CodingKeys: String, CodingKey { case cpu = "cpu_ms", into = "network_in", out = "network_out", programs }
    }
    struct Value: Codable, Equatable, Sendable { let day, week, month: Range }
    let off: Bool?, asOf, why: String?, value: Value?
    enum CodingKeys: String, CodingKey { case off, asOf = "as_of", why, value }

    /// `useNotYet` in internal/fleet/nodeuse.go: the answer of that Mac had no such part.
    static let nothingTold = "Not measured there yet"
    var isOn: Bool { off != true && (value != nil || why != Self.nothingTold) }
}

/// Another Mac on the page Reports. Its numbers stand beside those of this Mac, and nobody adds them up.
struct UseOther {
    let node: FleetNode, sign: DeviceShape.Sign, miniVersion: String?
    private var use: CLIFleetUse? { node.record.use }

    /// The Macs whose use may be shown, in the order of the settings.
    static func all(_ nodes: NodeJobs?, _ home: ThingsHome, told: ThingsTold, now: Date) -> [UseOther] {
        (nodes?.others ?? []).filter { NodeRights.allows($0.access, .seeUse) }.map { UseOther(node: $0, sign: home.face(of: $0.id, told: told, now: now).sign, miniVersion: nodes?.miniVersion) }
    }

    func range(_ span: UseReport.Span) -> CLIFleetUse.Range? { use?.value.map { span == .day ? $0.day : span == .week ? $0.week : $0.month } }

    /// In and out together. Nil: not both were measured, or so little that a 0 says nothing.
    static func data(_ range: CLIFleetUse.Range) -> Double? {
        guard let into = range.into, let out = range.out else { return nil }
        let used = into.used + out.used
        return used == 0 && min(into.measured, out.measured) < 1 ? nil : used
    }

    /// Why there is no number, and the one command that helps. Nil when there are numbers.
    var nothing: UseReport.Row? {
        guard use?.value == nil else { return nil }
        var row = UseReport.Row(sign: .device(sign), name: node.name, under: CLIFleetUse.nothingTold, bar: .notMeasured)
        let copy = { (command: String) in UseReport.Button(title: "Copy command", press: .copies(command)) }
        switch use {
        case nil: (row, row.value) = (row.with(under: "Its measured use was not read"), "Not read")
        case let use? where use.off == true: (row, row.button) = (row.with(under: "Measuring is off there"), copy(node.measureCommand))
        // A version that is not older than the one here tells its use, so then the reason is another one.
        case let use? where !use.isOn && FleetNode.isOlder(node.record.cliVersion, than: miniVersion): (row, row.button) = (row.with(under: "Its command line tool is too old"), copy(node.pushCommand))
        case let use?: (row, row.value) = (row.with(under: use.isOn ? UseDay.clean(use.why ?? "Nobody said why", most: 200) : "Its measured use was not read"), use.isOn ? "Not measured" : "Not read")
        }
        return row
    }

    /// "Measured 45% of the week, only while it is awake. Last read 3 hours ago".
    func measured(_ counts: [CLIFleetUse.Count], _ span: UseReport.Span, isOld: Bool, now: Date) -> String {
        let percent = counts.map(\.measured).min() ?? 0, awake = "only while it is awake"
        let part = percent < UseMonth.inPart ? "Measured \(UseReport.percent(percent)) of the \(span.rawValue), \(awake)" : "Measured \(awake)"
        // Later than now: a clock is wrong, so this is no age.
        guard let at = JobRunFormatting.parseDate(use?.asOf), at.timeIntervalSince(now) <= 5 * 60 else { return "\(part). Nobody knows when it was read" }
        return isOld || now.timeIntervalSince(at) > 15 * 60 ? "\(part). Last read \(HumanNaming.ago(use?.asOf, now: now))" : part
    }

    /// "The last 7 days, to 07:49".
    func subtitle(_ span: UseReport.Span, now: Date) -> String {
        guard use?.value != nil else { return "No numbers of \(node.name) yet" }
        return "The last \(span == .day ? "24 hours" : span == .week ? "7 days" : "\(UseMonth.long) days"), to \(HumanNaming.dayOrTime(use?.asOf, now: now))"
    }
}

extension NodeJobs {
    /// Settings, "Read the other machines": what is read on each Mac that Mini Host asks itself. Nil when there is none.
    public var readText: String? {
        let macs = others.filter { NodeRights.allows($0.access, .seeJobs) }.map { node in
            "\(node.name): jobs, load, disk, last backup, free memory, virtual machines" + (NodeRights.allows(node.access, .seeUse) && node.record.use?.isOn == true ? ", what each program uses" : "")
        }
        return macs.isEmpty ? nil : macs.joined(separator: ". ") + "."
    }
}
