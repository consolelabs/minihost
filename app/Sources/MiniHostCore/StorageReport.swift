import Foundation

/// The answer of `minihost storage --json`: what is kept of the last measurements, with the free space of now.
public struct CLIStorageReport: CLIReport {
    public struct Before: Codable, Sendable {
        let daysAgo: Int, free: Int64
        enum CodingKeys: String, CodingKey { case daysAgo = "days_ago", free = "free_bytes" }
    }
    public struct Group: Codable, Sendable {
        let id, name, by, kind: String, maker: String?
        let bytes: Int64, change: Int64?
        /// 0 or missing: one whole.
        let copies: Int?
        /// Missing when nobody could ask which folders are open.
        let inUse: Int?, unused: Int64?
        let paths: [String]?
        enum CodingKeys: String, CodingKey { case id, name, by, kind, maker, bytes, copies, change = "change_bytes", unused = "unused_bytes", inUse = "in_use", paths = "unused_paths" }
    }
    public struct Rest: Codable, Sendable {
        let bytes: Int64, change: Int64?, groups: Int, under: Int64
        enum CodingKeys: String, CodingKey { case bytes, groups, change = "change_bytes", under = "under_bytes" }
    }
    public struct Unread: Codable, Sendable {
        let name, by, why: String, maker: String?, last: Int64?, lastAt: String?, limit: Int?
        /// It gets more time at the next try. After 8 minutes there is no more.
        var getsMore: Bool { why == "time" && (limit ?? 60) < 480 }
        enum CodingKeys: String, CodingKey { case name, by, why, maker, limit = "limit_seconds", last = "last_bytes", lastAt = "last_at" }
    }

    /// What a clean-up can take now. The largest thing first.
    public struct Clean: Codable, Sendable {
        public struct Thing: Codable, Sendable { let name: String, copies: Int?, paths: [String] }
        let bytes: Int64, things: [Thing], hasGit: Bool
        /// A list looked into the folders today. Before that nobody knows if one of them has unsaved work.
        let isChecked: Bool?
        enum CodingKeys: String, CodingKey { case bytes, things, hasGit = "has_git", isChecked = "is_checked" }
    }

    let total, free: Int64, before: [Before], done, of: Int, clean: Clean?
    public let isRunning: Bool
    let nextAt: String, isUseKnown: Bool, groups: [Group], rest: Rest, notMeasured: [Unread]
    enum CodingKeys: String, CodingKey {
        case before, groups, rest, clean, total = "total_bytes", free = "free_bytes", done = "places_done", of = "places", isRunning = "is_running", nextAt = "next_at", isUseKnown = "is_use_known", notMeasured = "not_measured"
    }

    var next: Date? { JobRunFormatting.parseDate(nextAt) }
    /// The one measurement of a day did not begin yet, or was stopped.
    public func isDue(_ now: Date) -> Bool { !isRunning && next.map { $0 <= now } == true }

    /// As the map or the status says it, else from the free space here. Nil when nobody knows.
    public func isFull(map: CLITopologyDisk?, status: CLIDiskStatus?) -> Bool? {
        if let map, map.hasLevel { return map.isFull }
        // 0% means that `df` gave no number.
        if let status, status.isRead, status.usedPct ?? Int(status.linkText.prefix(while: \.isNumber)) ?? 0 > 0 { return !status.ok }
        return total > 0 ? Double(total &- free) / Double(total) >= 0.8 : nil
    }
}

/// The card Storage of Setup, option B of docs/design/storage: the whole disk in one bar, then each colour as a list.
public struct StorageCard: Sendable {
    public enum Mark: String, Sendable { case again, costly, only, rest, unread, free }
    public enum Sign: Sendable { case job, bot, you, app(String), rest, unread }
    public struct Row: Sendable, Identifiable {
        public let id: String, sign: Sign, name, detail: String
        public var use = "", isUsed = false
        public let value: String
        public var small = ""
        public var spoken: String { [name, detail, use, value, small].filter { !$0.isEmpty }.joined(separator: ", ") }
    }
    /// The box above the first rows. `folder` holds the largest thing. Without it there is nothing to clean right now.
    public struct Step: Equatable, Sendable { public let title, text: String, folder: String? }
    public struct Part: Sendable, Identifiable {
        public let title: String, mark: Mark?, sum: String, rows: [Row]
        public var step: Step?
        public var id: String { title }
    }
    public struct Piece: Sendable { public let mark: Mark, bytes: Int64 }
    public let title, text: String
    /// How much of the first look is done, from 0 to 1. Then there is no bar yet.
    public let progress: Double?
    public let bar: [Piece], parts: [Part]

    /// `isFull`: the disk needs a look, so there is a next step. Nil: nobody knows, and then the card does not say that all is fine.
    public init(_ report: CLIStorageReport, isFull: Bool?, now: Date) {
        let free = "\(Self.gb(report.free)) free of \(Self.gb(report.total))"
        let isFirst = report.before.isEmpty
        guard !isFirst || report.of > 0 && report.done >= report.of else {
            title = report.of == 0 ? free : "\(report.done) of \(HomeWords.many(report.of, "place is", "places are")) measured"
            text = (report.of == 0 ? "Nothing is measured yet." : "\(Self.gb(report.free)) of \(Self.gb(report.total)) are free.") + " The first look takes about 10 minutes, and you can keep working."
            progress = Double(report.done) / Double(max(1, report.of))
            bar = []
            let ready = report.groups.map { Row(id: $0.id, sign: Self.sign($0.by, $0.maker), name: $0.name.tidy(60), detail: "\(Self.made($0.by, $0.maker)) \u{b7} \(Self.names[$0.kind] ?? Self.only)", value: Self.gb($0.bytes)) }
            parts = (ready.isEmpty ? [] : [Part(title: "Ready now", mark: nil, sum: "", rows: ready)])
                + [Part(title: "Next", mark: nil, sum: "", rows: [Row(id: "next", sign: .unread, name: "What grew", detail: "Shows tomorrow, after the second look", value: "")])]
            return
        }
        (title, progress) = (free, nil)
        text = isFirst ? "This is the first measurement. What grew shows tomorrow." : isFull == true ? Self.less(report) : Self.more(report) + (isFull == false ? " Nothing to do." : "")

        // The one next step is to clean up.
        let step = isFull == true && report.isUseKnown ? Self.step(report) : nil
        var bar: [Piece] = [], parts: [Part] = []
        for mark in [Mark.again, .costly, .only] {
            let groups = report.groups.filter { (Mark(rawValue: $0.kind) ?? .only) == mark }
            guard !groups.isEmpty || mark == .again && step != nil else { continue }
            bar += groups.map { Piece(mark: mark, bytes: $0.bytes) }
            // The sum of what the rows say, so that it adds up.
            parts.append(Part(title: Self.names[mark.rawValue] ?? "", mark: mark, sum: groups.isEmpty ? "" : "\(groups.reduce(0) { $0 + Self.round($1.bytes) }) GB", rows: groups.map { Self.row($0, isUseKnown: report.isUseKnown) }, step: mark == .again ? step : nil))
        }
        let rest = report.rest, under = Self.gb(rest.under)
        parts.append(Part(title: "All the rest", mark: .rest, sum: "", rows: [Row(
            id: "rest", sign: .rest, name: rest.groups == 0 ? "macOS and what has no name here" : "macOS and \(HomeWords.many(rest.groups, "smaller group", "smaller groups"))",
            detail: rest.groups == 0 ? "" : rest.groups == 1 ? "It is under \(under)" : "Each group is under \(under)", value: Self.gb(rest.bytes), small: Self.grew(rest.change))]))
        let last = report.notMeasured.reduce(0) { $0 &+ ($1.last ?? 0) } // a damaged file must not stop the app
        if !report.notMeasured.isEmpty {
            let isLate = report.notMeasured.allSatisfy(\.getsMore)
            parts.append(Part(title: isLate ? "Gets more time tonight" : "Not measured", mark: .unread, sum: "", rows: Self.unread(report, now: now)))
        }
        bar += [Piece(mark: .rest, bytes: rest.bytes), Piece(mark: .unread, bytes: last), Piece(mark: .free, bytes: report.free)].filter { $0.bytes > 0 }
        (self.bar, self.parts) = (bar, parts)
    }

    private static let only = "Only copy"
    private static let names = [Mark.again.rawValue: "Can be made again", Mark.costly.rawValue: "Costly to get back", Mark.only.rawValue: only]

    private static func round(_ bytes: Int64) -> Int { Int((Double(bytes) / 1e9).rounded()) }
    static func gb(_ bytes: Int64) -> String { round(bytes) == 0 && bytes > 0 ? "under 1 GB" : "\(round(bytes)) GB" }
    private static func grew(_ bytes: Int64?) -> String { bytes.map { round($0) == 0 ? "No change" : "\(round($0) > 0 ? "+" : "")\(round($0)) GB" } ?? "" }
    private static func upper(_ text: String) -> String { text.prefix(1).uppercased() + text.dropFirst() }

    /// "38 GB less than yesterday, 51 GB less than 7 days ago."
    private static func less(_ report: CLIStorageReport) -> String {
        upper(report.before.map { before in
            let gone = round(before.free &- report.free), day = before.daysAgo == 1 ? "yesterday" : "\(before.daysAgo) days ago"
            return gone == 0 ? "as much as \(day)" : "\(abs(gone)) GB \(gone > 0 ? "less" : "more") than \(day)"
        }.joined(separator: ", ")) + "."
    }

    /// "2 GB more in use since yesterday, 11 GB more in 7 days."
    private static func more(_ report: CLIStorageReport) -> String {
        upper(report.before.enumerated().map { index, before in
            let more = round(before.free &- report.free), day = before.daysAgo == 1 ? "since yesterday" : "in \(before.daysAgo) days"
            return (more == 0 ? "no change" : "\(abs(more)) GB \(more > 0 ? "more" : "less")\(index == 0 ? " in use" : "")") + " \(day)"
        }.joined(separator: ", ")) + "."
    }

    /// "71 GB can be cleaned now", or why nothing can. Nil when nobody measured something that a program makes again.
    private static func step(_ report: CLIStorageReport) -> Step? {
        guard let clean = report.clean else { return nil }
        if round(clean.bytes) > 0, let first = clean.things.first {
            let name = first.name.tidy(60), count = first.copies ?? 0, others = clean.things.count - 1
            let isChecked = clean.isChecked == true, many = "\(count) \(name.prefix(1).lowercased())\(name.dropFirst())", more = others == 0 ? "" : ", and \(HomeWords.many(others, "smaller thing", "smaller things"))"
            let what = !isChecked ? count > 1 ? many : name : count > 1 ? many + " that nobody uses" : name + ", which nobody uses"
            // Only the folder around them, and nothing in it is marked: a person could delete what is marked.
            return Step(title: "\(isChecked ? "" : "Up to ")\(gb(clean.bytes)) can be cleaned\(isChecked ? " now" : "")", text: "\(what)\(more). \(isChecked ? "Programs make all of it again when they need it." : "Clean Up checks each thing first.")", folder: first.paths.first.map { ($0 as NSString).deletingLastPathComponent } ?? "/")
        }
        let groups = report.groups.filter { $0.kind == Mark.again.rawValue }, makers = groups.compactMap { $0.maker?.tidy(40) }.filter { !$0.isEmpty }
        guard !groups.isEmpty else { return nil }
        let who = makers.isEmpty || makers.count < groups.count ? "nobody uses it" : makers.count == 1 ? "\(makers[0]) is done with it" : "\(makers.dropLast().joined(separator: ", ")) and \(makers[makers.count - 1]) are done with it"
        let isUsed = groups.allSatisfy { ($0.inUse ?? 0) >= max(1, $0.copies ?? 0) }
        return Step(title: "Nothing to clean right now", text: isUsed ? "All of this is in use. It can be cleaned when \(who)." : clean.hasGit ? "What nobody uses here has work in git that is saved nowhere else." : "What nobody uses here is not something that Clean Up takes.", folder: nil)
    }

    static func sign(_ by: String, _ maker: String?) -> Sign { by == "job" ? .job : by == "bot" ? .bot : by == "app" ? .app(maker ?? "") : .you }
    private static func made(_ by: String, _ maker: String?) -> String {
        guard let maker, !maker.isEmpty else { return by == "app" ? "Many apps" : "You" }
        return "\(upper(by)): \(maker.tidy(40))"
    }

    private static func row(_ group: CLIStorageReport.Group, isUseKnown: Bool) -> Row {
        let copies = group.copies ?? 0, inUse = isUseKnown ? group.inUse : nil
        let use = inUse.map { $0 == 0 ? "" : copies == 0 ? "In use" : "\($0) of \(copies) in use" } ?? "Use not checked"
        return Row(id: group.id, sign: sign(group.by, group.maker), name: group.name.tidy(60), detail: made(group.by, group.maker), use: use, isUsed: (inUse ?? 0) > 0, value: gb(group.bytes), small: grew(group.change))
    }

    private static func unread(_ report: CLIStorageReport, now: Date) -> [Row] {
        let next = report.next.map { $0 <= now ? "next try soon" : "next try \(HumanNaming.clock($0))" } ?? ""
        func row(_ name: String, _ one: CLIStorageReport.Unread, sizes: String = "its size") -> Row {
            let limit = one.limit ?? 60, time = limit <= 60 ? "60 seconds" : "\(limit / 60) minutes"
            let why = switch one.why {
            case "time": "Needs more than \(time)" + (one.getsMore ? ", \(next)" : "")
            case "no_access": "No access. Full Disk Access for Mini Host shows \(sizes)"
            case "closed": "No access"
            case "link": "It is a link to another place"
            default: "It gave no answer, \(next)"
            }
            var small = "no size yet"
            if let last = one.last, let at = JobRunFormatting.parseDate(one.lastAt) {
                let days = Calendar.current.dateComponents([.day], from: Calendar.current.startOfDay(for: at), to: Calendar.current.startOfDay(for: now)).day ?? 0
                small = "\(gb(last)) \(days <= 0 ? "today" : days == 1 ? "yesterday" : "\(days) days ago")"
            }
            return Row(id: "unread:\(one.name)@\(one.maker ?? "")", sign: .unread, name: name, detail: why, value: "Not measured", small: small)
        }
        // macOS closes many places at once, and they all say the same.
        func isClosed(_ one: CLIStorageReport.Unread) -> Bool { one.why == "no_access" && one.lastAt == nil }
        let closed = report.notMeasured.filter(isClosed)
        let others = report.notMeasured.filter { closed.count < 3 || !isClosed($0) }.map { row($0.name.tidy(60), $0) }
        guard closed.count >= 3 else { return others }
        return others + [row("\(closed[0].name.tidy(40)), \(closed[1].name.tidy(40)) and \(closed.count - 2) more", closed[0], sizes: "their sizes")]
    }
}
