import Foundation

/// The words that only this host has. They come from its config folder with `minihost version --json`, never from the code.
public struct HostNames: Equatable, Sendable {
    /// `[say]` of host-tools.toml. The app reads "page.overview" (the line below the name of this Mac), "system.<name>" (its title), "sign.<word>" (a word of `SystemTile`) and "word.<word>" (how to write it) and "note.disk" (what to do when the disk of this Mac is full).
    let say: [String: String]
    /// job-names.tsv: the new label of a job, and the old one.
    let oldLabels: [String: String]
    /// Nobody named the jobs, so each one has the end of its label, see `HumanNaming.jobTitle`.
    public var showsLabels: Bool

    public init(say: [String: String] = [:], oldLabels: [String: String] = [:], showsLabels: Bool = false) {
        // A person wrote these words, so they are cleaned like text of others. One with nothing left counts as not there.
        self.say = say.mapValues { $0.tidy(200) }.filter { !$0.value.isEmpty }
        (self.oldLabels, self.showsLabels) = (oldLabels, showsLabels)
    }

    private static let lock = NSLock()
    nonisolated(unsafe) private static var held = HostNames()
    /// One app serves one host. It is empty until the CLI answers.
    public static var current: HostNames {
        get { lock.withLock { held } }
        set { lock.withLock { held = newValue } }
    }

    func sign(of title: String) -> String? { say.filter { $0.key.hasPrefix("sign.") && title.contains($0.key.dropFirst(5)) }.min { $0.key < $1.key }?.value }
    /// `label` is this job, under its new or its old name.
    func isJob(_ label: String, _ job: String) -> Bool { label == job || label == oldLabels[job] }
}

/// The colour tile of a system. Amber and red are never a system: they would look like an alert.
public enum SystemTile {
    private static let tiles: [(word: String, symbol: String, colour: AppSection)] = [
        ("household", "house.fill", .jobs), ("runner", "server.rack", .setup), ("backup", "externaldrive.fill", .network), ("upkeep", "wrench.adjustable.fill", .setup),
        ("finance", "banknote.fill", .overview), ("team", "person.2.fill", .jobs), ("network", "globe", .network), ("secret", "key.fill", .setup),
        ("energy", "bolt.fill", .overview), ("monitor", "waveform.path.ecg", .overview), ("feed", "book.fill", .home), ("relationship", "person.crop.circle.fill", .jobs),
        ("chat", "bubble.left.fill", .home), ("sharing", "folder.fill", .network), ("assistant", "bubble.left.and.bubble.right.fill", .home), ("model", "cpu.fill", .setup),
    ]

    public static func of(_ title: String) -> (symbol: String, colour: AppSection) {
        let name = title.lowercased()
        let tile = tiles.first { name.contains($0.word) } ?? HostNames.current.sign(of: name).flatMap { sign in tiles.first { $0.word == sign } }
        return tile.map { ($0.symbol, $0.colour) } ?? ("square.stack.3d.up.fill", .setup)
    }
}
