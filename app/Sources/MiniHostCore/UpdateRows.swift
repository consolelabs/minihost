import Foundation

/// What Setup says about updates, of the board WideUpdates: the words, the three groups and the commands. The view only draws it.
public struct UpdateRows: Equatable, Sendable {
    /// The names of `group` in the CLI. It is a guess from the version number, and the title above the groups says so.
    public enum Group: String, CaseIterable, Sendable {
        case safe, readFirst = "read_first", restart

        public var title: String { [.safe: "Safe now", .readFirst: "Read first", .restart: "Needs a restart"][self]! }
        /// The board also says "you can go back". The app cannot do that yet.
        public var words: String { [.safe: "Small versions", .readFirst: "Something changes", .restart: "The machine is away for minutes"][self]! }
    }

    public enum Sign: Equatable, Sendable { case letter(String), tools, macOS }

    public struct Row: Equatable, Identifiable, Sendable {
        public let id, title, words: String, sign: Sign
        /// What stands behind a row for many, else empty.
        public var names: [String] = []
        /// The name of the package without its version, for the picture. Empty for macOS.
        public var package = ""

        /// What the open row lists. The rest is a number, and `copied` has them all.
        public var listed: [String] { Array(names.prefix(12)) }
        public var more: String? { names.count > 12 ? "and \(names.count - 12) more" : nil }
        /// One line without a line break, so nothing runs by itself when a person pastes it into Terminal.
        public var copied: String { names.map { $0.components(separatedBy: .newlines.union(.controlCharacters)).joined(separator: " ") }.joined(separator: ", ") }
    }

    public struct Column: Equatable, Sendable {
        public let group: Group, rows: [Row]
        /// "None" only when every source of this group was read.
        public let emptyWord: String
    }

    public struct Leftover: Equatable, Identifiable, Sendable { public let id, path, words: String }

    public enum Press: String, Sendable { case lookAround = "Look Around", tryAgain = "Try Again", lookAgain = "Look Again", stop = "Stop" }

    /// The card or the line above the groups.
    public struct Notice: Equatable, Sendable {
        public enum Kind: Sendable { case ask, looks, nothing, old, trouble }
        public let kind: Kind, lead, text: String, press: Press
    }

    /// The words under "Setup".
    public let headline: String
    public var notice: Notice?
    /// Empty when there is no answer, or nothing to update.
    public var columns: [Column] = []
    public var isOld = false
    /// For Terminal, only for the group Safe now. Mini Host does not run them.
    public var commands: [String] = []
    /// Safe ones whose name is not plain enough for a command.
    public var leftOut = 0
    public var missed: [ThingGap] = []
    /// Of `doctor`, which has its own read. So they are there in every state.
    public let leftovers: [Leftover]

    public init(home: ThingsHome, told: ThingsTold, doctor: CLIDoctorReport?, now: Date) {
        leftovers = Self.leftovers(doctor, told)
        let left = leftovers.isEmpty ? "" : ", \(leftovers.count) leftover\(leftovers.count == 1 ? "" : "s")"
        let looks = home.wanted.contains(.copies) || home.tracks[.copies]?.track.isReading == true, reason = home.reason([.copies])
        let time = { (at: Date) in HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: at), now: now) }
        switch PageState.of(needs: PageState.updatesNeeds, home: home, asked: told.hasLookedAround, now: now) {
        case .invite:
            headline = "Updates are not read yet\(left)"
            notice = Notice(kind: .ask, lead: "Updates are not read yet.", text: "Look Around asks Homebrew and macOS, and looks at your home network. It changes nothing.", press: .lookAround)
        case .firstScan:
            headline = "Looking around. Nothing is changed"
            notice = Notice(kind: .looks, lead: "Looking...", text: "Homebrew and macOS say what is new. Nothing is changed.", press: .stop)
        case .noHelper, .noAnswer:
            headline = "Updates are not read\(left)"
            let error = home.tracks[.copies]?.track.error, why = error?.kind == .wrongVersion ? error?.message ?? reason : reason
            notice = Notice(kind: .trouble, lead: "Mini Host could not read the updates.", text: why, press: .tryAgain)
        case .old(let at, _):
            let ago = HumanNaming.ago(ISO8601DateFormatter().string(from: at), now: now)
            headline = "The updates are from \(time(at))\(ago.hasSuffix(" ago") ? ", \(ago.dropLast(4)) old" : "")\(left)"
            isOld = true
            notice = looks ? Notice(kind: .old, lead: "Mini Host looks again now.", text: "", press: .stop)
                : Notice(kind: .old, lead: reason.isEmpty ? "Mini Host did not look since then." : reason, text: "", press: .lookAgain)
            fill(home)
        case .fresh(let at), .partial(let at, _), .onlyThisMac(let at):
            let count = Self.updates(home).count, isPart = !Self.gaps(home, Self.losses).isEmpty
            let some = "\(isPart ? "At least " : "")\(count) update\(count == 1 ? "" : "s")"
            headline = "\(count > 0 ? some : isPart ? "Not every update could be read" : "No update found")\(left). Looked at \(time(at))"
            fill(home)
            if columns.isEmpty {
                let isPinned = !Self.gaps(home, ["Pinned in Homebrew"]).isEmpty // Homebrew knows of these
                let old = Self.gaps(home, ["How old the list of "]), hasBrew = old.isEmpty || old.contains { $0.what.contains("Homebrew") }
                notice = Notice(kind: .nothing, lead: "No update was found.", text: "\(isPinned ? "" : hasBrew ? "Homebrew and macOS know of none. " : "macOS knows of none. ")Looked at \(time(at)).", press: looks ? .stop : .lookAgain)
            }
        }
    }

    /// Gaps of the reader `copies` that are about updates, by their first words. After the first kind some updates may be missing.
    static let losses = ["Updates of Homebrew", "Updates of macOS", "Homebrew entries that could not be read", "macOS updates that could not be read"]
    static let lessKnown = ["Version of macOS now"]
    /// True on every Mac, so they are said only when the page would else look as if all were fine.
    static let always = ["How old the list of ", "New versions of container images", "Pinned in Homebrew"]

    private static func gaps(_ home: ThingsHome, _ words: [String]) -> [ThingGap] {
        (home.answers[.copies]?.gaps ?? []).filter { gap in words.contains { gap.what.hasPrefix($0) } }
    }

    private static func updates(_ home: ThingsHome) -> [Thing] {
        guard case .found(let things) = home.list("update", from: .copies) else { return [] }
        return things
    }

    private mutating func fill(_ home: ThingsHome) {
        let updates = Self.updates(home), lost = Self.gaps(home, Self.losses)
        missed = Self.gaps(home, Self.losses + Self.lessKnown + (updates.isEmpty ? Self.always : []))
        if updates.isEmpty, lost.isEmpty { return }
        let mac = home.things.first { $0.id == Thing.thisMac }?.name ?? ""
        // A group that this app does not know, or none: the person reads first.
        let grouped = Dictionary(grouping: updates) { Self.text($0, "group").flatMap(Group.init) ?? .readFirst }
        columns = Group.allCases.map { group in
            // Only Homebrew has small versions, and only macOS a restart.
            let sources = [.safe: ["Homebrew"], .readFirst: ["Homebrew", "macOS"], .restart: ["macOS"]][group]!
            let isLost = lost.contains { gap in sources.contains { gap.what.contains($0) } }
            return Column(group: group, rows: Self.rows(grouped[group] ?? [], mac: ["", "This machine"].contains(mac) ? "This Mac" : mac), emptyWord: isLost ? "Not read" : "None")
        }
        (commands, leftOut) = Self.commands(grouped[.safe] ?? [])
    }

    private static func text(_ thing: Thing, _ name: String) -> String? {
        switch thing.fact(name)?.reading {
        case .sure(.text(let word)), .guess(.text(let word)): return word.isEmpty ? nil : word
        default: return nil
        }
    }

    private enum Source { case formula, cask, macOS }
    private static func source(_ thing: Thing) -> Source { thing.id.hasPrefix("update:brew:") ? .formula : thing.id.hasPrefix("update:cask:") ? .cask : .macOS }

    /// These have a picture on the boards, so each has its own row. All others of Homebrew share one, or 155 of them would fill the page.
    private static let known = [
        "caddy": "Caddy", "restic": "restic", "ollama": "Ollama", "ollama-app": "Ollama", "docker": "Docker", "docker-desktop": "Docker", "postgresql": "PostgreSQL", "syncthing": "Syncthing",
        "tailscale": "Tailscale", "tailscale-app": "Tailscale", "cloudflared": "Cloudflared", "1password": "1Password", "claude": "Claude", "claude-code": "Claude Code",
    ]

    private static func rows(_ updates: [Thing], mac: String) -> [Row] {
        var rows: [Row] = [], tools: [Thing] = [], apps: [Thing] = []
        for update in updates {
            let parts = update.name.split(separator: "@", maxSplits: 1).map(String.init), source = source(update)
            let name = parts.first.flatMap { known[$0] }.map { ([$0] + parts.dropFirst()).joined(separator: " ") } // "PostgreSQL 17"
            switch source {
            case .macOS: rows.append(Row(id: update.id, title: [update.name, text(update, "to")].compactMap { $0 }.joined(separator: " "), words: mac, sign: update.name.hasPrefix("macOS") ? .macOS : letter(update.name)))
            case .formula where name == nil: tools.append(update)
            case .cask where name == nil: apps.append(update)
            case .formula, .cask: rows.append(one(update, name ?? update.name))
            }
        }
        for (title, many) in [("Homebrew tools", tools), ("Homebrew apps", apps)] {
            if many.count == 1 { rows.append(one(many[0], many[0].name)) }
            if many.count > 1 { rows.append(Row(id: title, title: title, words: "\(many.count) of them", sign: .tools, names: many.map(\.name).sorted { $0.lowercased() < $1.lowercased() }, package: "Homebrew")) }
        }
        return rows.sorted { ($0.title.lowercased(), $0.id) < ($1.title.lowercased(), $1.id) }
    }

    private static func one(_ update: Thing, _ title: String) -> Row {
        let to = text(update, "to").map { "to \($0)" }, words = [text(update, "from").map { "from \($0)" }, to].compactMap { $0 }.joined(separator: " ")
        return Row(id: update.id, title: title, words: words.prefix(1).uppercased() + words.dropFirst(), sign: letter(title), package: update.name.split(separator: "@").first.map(String.init) ?? "")
    }

    private static func letter(_ name: String) -> Sign { .letter(name.prefix(1).uppercased()) }

    /// The name goes into a command that a person pastes, so only letters, digits and a few marks that no shell reads, and never an option. A name of a tap has two "/".
    static func isPlain(_ name: String) -> Bool {
        name.count <= 80 && !name.contains("..") && name.range(of: #"\A[a-z0-9][a-z0-9@+._-]*(/[a-z0-9][a-z0-9@+._-]*){0,2}\z"#, options: .regularExpression) != nil
    }

    private static func commands(_ updates: [Thing]) -> ([String], leftOut: Int) {
        let names = { (from: Source) in updates.filter { source($0) == from }.map(\.name) }
        let sets = [("--formula", names(.formula)), ("--cask", names(.cask))]
        let lines = sets.compactMap { option, all -> String? in
            let plain = all.filter(isPlain).sorted()
            return plain.isEmpty ? nil : "brew upgrade \(option) \(plain.joined(separator: " "))"
        }
        return (lines, sets.reduce(0) { $0 + $1.1.filter { !isPlain($0) }.count })
    }

    /// Leave It writes this into `told.json`.
    public static func leave(_ leftover: Leftover, in told: inout ThingsTold) { told.things[leftover.id, default: .init()].isMine = true }

    private static func leftovers(_ doctor: CLIDoctorReport?, _ told: ThingsTold) -> [Leftover] {
        (doctor?.findings ?? []).filter { $0.code == "stale_plist_leftover" && $0.message.hasPrefix("/") }.compactMap { finding in
            let id = "leftover:\(finding.message)", file = finding.message as NSString
            return told.things[id]?.isMine == true ? nil : Leftover(id: id, path: finding.message, words: "\(file.lastPathComponent) in \(file.deletingLastPathComponent)")
        }
    }
}
