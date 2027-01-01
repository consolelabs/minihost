import Foundation

/// A row of the card "Also at home": what the map does not draw. There are at most three.
public struct HomeAlso: Equatable, Sendable, Identifiable {
    static let known = "known", nameless = "nameless", machines = "machines"
    public let id: String, title: String, detail: String
    public fileprivate(set) var word = "", light = DeviceShape.Light.off
    /// Nil for what has no drawing.
    public fileprivate(set) var sign: DeviceShape.Sign?
    public let isOld: Bool
    /// The things that the list shows after a press. Without one a press does nothing.
    public fileprivate(set) var holds: [String] = []
    /// The one that is asked about first.
    fileprivate var first: String?

    public var isNameless: Bool { id == Self.nameless }
    public var hasMachines: Bool { id == Self.machines }

    /// What a press opens.
    public func look(_ mode: HomeMode) -> HomeLook { HomeLook(picked: first, showsList: true, mode: mode, only: id) }

    /// `kinds`: what the scan found and no page draws, such as a TV.
    static func rows(_ items: [HomeItem], onMap: [HomeItem], kinds: [String], _ home: ThingsHome, isOld: Bool) -> [HomeAlso] {
        let drawn = Set(onMap.flatMap { [$0.id] + $0.holds }), rest = items.filter { !drawn.contains($0.id) }
        let known = rest.filter { !$0.isNameless }, nameless = rest.filter(\.isNameless)
        var out: [HomeAlso] = []
        if !known.isEmpty || !kinds.isEmpty {
            let count = known.count + kinds.count, words = HomeWords.kinds(kinds)
            var row = HomeAlso(id: Self.known, title: HomeWords.many(count, "other device", "other devices"), detail: (known.map(\.name).reduce(into: [String]()) { if !$0.contains($1) { $0.append($1) } } + (words.isEmpty ? [] : [words])).joined(separator: ", "), isOld: isOld)
            let bad = known.first { $0.light == .warn }
            if let bad { (row.word, row.light) = ("\(bad.name): \(bad.word)", .warn) }
            (row.sign, row.holds) = ((bad ?? known.first)?.sign, known.map(\.id))
            out.append(row)
        }
        if !nameless.isEmpty {
            let new = nameless.filter { $0.ask == .mine }
            var row = HomeAlso(id: Self.nameless, title: HomeWords.many(nameless.count, "device without a name", "devices without a name"), detail: "Nobody said yet what \(nameless.count == 1 ? "it is" : "they are")", isOld: isOld)
            if !new.isEmpty, !isOld { (row.word, row.light) = ("\(new.count) \(new.count == 1 ? "is" : "are") new", .busy) }
            (row.sign, row.holds, row.first) = (.any, nameless.map(\.id), (new.first ?? nameless.first)?.id)
            out.append(row)
        }
        // They are no machines of the map, because they run inside this Mac.
        if case .found(let all) = home.list("vm", from: .inside), !all.isEmpty {
            let running = all.filter { $0.text("state") == "running" }
            var row = HomeAlso(id: Self.machines, title: "\(all.count)\(home.missesMachines ? " or more" : "") virtual machine\(all.count == 1 && !home.missesMachines ? "" : "s")", detail: "They run inside \(items.first { $0.id == Thing.thisMac }?.name ?? ThisMac.name)", isOld: isOld)
            if !running.isEmpty, !isOld { (row.word, row.light) = ("\(running.count) running\(running.contains { $0.isGuess("state") } ? ", a guess" : "")", .up) }
            out.append(row)
        }
        return out
    }
}
