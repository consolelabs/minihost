import Foundation

/// How Clean Up removes, a setting of the app.
public enum CleanUpWay: String, CaseIterable, Identifiable, Sendable {
    case remove, trash
    public var id: String { rawValue }
    public var title: String { self == .remove ? "Remove at once" : "Move to the Trash" }
    public var text: String { self == .remove ? "The space is free at once. There is no undo." : "Finder can put it back. The space comes when you empty the Trash." }

    /// No value is the default. A value that is not known means the Trash, because that can be undone.
    public static func of(_ stored: String?) -> CleanUpWay { stored.map { CleanUpWay(rawValue: $0) ?? .trash } ?? .remove }
    /// The program that moves to the Trash is new in macOS 15.
    public static let hasTrash = FileManager.default.isExecutableFile(atPath: "/usr/bin/trash")
}

/// The answer of `minihost storage clean --json`: a list, and later what a run did with it.
public struct CLIClean: CLIReport {
    public struct Thing: Codable, Sendable { let id, name, by, next: String, maker: String?, copies: Bool }
    public struct Folder: Codable, Sendable {
        let thing, path, state: String, bytes, used: Int64, late, checked: Bool?
        /// Its old place, when it could not go back there. Then the state is "apart".
        let from: String?
        var isGone: Bool { state == "removed" || state == "trashed" }
        /// It should be gone and is not. After the end of a run nothing is under way any more.
        var isRefused: Bool { state == "refused" || state == "left" || state == "moving" }
        /// A program needs it, or nobody could say that none does.
        var isInUse: Bool { state == "open" || state == "used" || state == "unsure" }
    }

    public let id: String
    let way: String, things: [Thing], folders: [Folder], total, before, after: Int64, ended: Bool
    /// So many folders of a run that broke off are at their old place again.
    let back: Int?
    enum CodingKeys: String, CodingKey { case back = "put_back", way, things, folders, ended, id = "plan_id", total = "total_bytes", before = "free_before", after = "free_after" }

    func folders(of thing: Thing, _ isIt: (Folder) -> Bool) -> [Folder] { folders.filter { $0.thing == thing.id && isIt($0) } }

    /// The run of this list in the record. One from Terminal can be newer.
    public static func run(of list: String, in record: Data?) -> CLIClean? {
        struct Record: Decodable { let schema_version: Int?, runs: [CLIClean]? }
        guard let record, let all = try? JSONDecoder().decode(Record.self, from: record), all.schema_version == schema else { return nil }
        return all.runs?.first { $0.id == list }
    }
}

/// The sheet of Clean Up, from the first check to the result. Nothing is removed before `confirm`.
public struct CleanUpFlow: Sendable {
    public enum Phase: Equatable, Sendable { case closed, reading, list, working, done, failed(String) }
    public private(set) var phase = Phase.closed
    public private(set) var way = CleanUpWay.remove
    public private(set) var answer: CLIClean?
    /// The things that go.
    public private(set) var picked: Set<String> = []
    public private(set) var isStopping = false
    /// The app waits for the folder on its way out, and then it quits.
    public private(set) var isQuitting = false
    /// The screen has shown at least one row that can go. Before that nothing can start.
    public private(set) var isSeen = false
    /// The things whose folders are shown.
    public var opened: Set<String> = []

    public init() {}
    public var isOpen: Bool { phase != .closed }

    /// False while a run is under way.
    public mutating func open(_ way: CleanUpWay) -> Bool {
        guard phase != .working, phase != .reading else { return false }
        self = CleanUpFlow()
        (phase, self.way) = (.reading, way)
        return true
    }

    /// With nothing to take or to say the sheet closes, and the card says why.
    public mutating func listed(_ result: Result<CLIClean, CLIError>) {
        guard phase == .reading else { return }
        switch result {
        case .failure(let error): phase = .failed(Self.reason(error))
        case .success(let list):
            answer = list
            picked = Set(list.folders.filter { $0.state == "ready" }.map(\.thing))
            phase = picked.isEmpty && (list.back ?? 0) == 0 && !list.folders.contains { $0.state == "apart" } ? .closed : .list
        }
    }

    public mutating func saw() { if phase == .list { isSeen = true } }

    public mutating func toggle(_ thing: String) { if phase == .list { picked.formSymmetricDifference([thing]) } }

    /// The list and what of it goes. Nil when nothing may start now.
    public mutating func confirm() -> (id: String, only: [String])? {
        guard phase == .list, isSeen, let answer, !picked.isEmpty else { return nil }
        phase = .working
        return (answer.id, picked.sorted())
    }

    /// What the record says while the run goes on.
    public mutating func goesOn(_ run: CLIClean?) { if phase == .working, let run { answer = run } }
    public mutating func stop(quits: Bool = false) { if phase == .working { (isStopping, isQuitting) = (true, isQuitting || quits) } }

    /// The record says what happened, also when the command gave no answer.
    public mutating func ended(_ run: CLIClean?, error: CLIError?) {
        guard phase == .working else { return }
        if let run { (answer, phase) = (run, .done) } else { phase = .failed(error.map(Self.reason) ?? "Clean Up ended, but its record cannot be read. Check Again shows what is there now.") }
    }

    public mutating func close() { if phase != .working { phase = .closed } }

    /// "minihost: nothing was changed: this list is too old" -> "Nothing was changed: this list is too old."
    private static func reason(_ error: CLIError) -> String {
        let text = error.message.replacingOccurrences(of: "minihost: ", with: "").trimmingCharacters(in: .whitespacesAndNewlines).tidy(300)
        return text.prefix(1).uppercased() + text.dropFirst() + (text.hasSuffix(".") ? "" : ".")
    }
}

/// Every word of the sheet, for each phase.
public struct CleanUpSheet: Sendable {
    public enum Mark: Sendable { case removed, removing, waiting }
    public struct Row: Sendable, Identifiable {
        public let id: String, sign: StorageCard.Sign, name, by: String
        public var text = "", value = ""
        public var isPicked: Bool?
        public var mark: Mark?, state = ""
        /// Behind "12 copies": the folders that go. Behind Show in Finder: those that could not go.
        public var paths: [String] = [], showsInFinder = false
    }
    public struct Part: Sendable, Identifiable {
        public let title: String, sum: String, rows: [Row]
        public var hint = ""
        public var id: String { title }
    }
    /// The whole disk: what is used, what this run freed, what was free before.
    public struct Bar: Sendable { public let used, freed, free: Int64, full: String }

    public private(set) var title = "Clean up", text = "", parts: [Part] = []
    public private(set) var progress: Double?, progressText = "", bar: Bar?, button = ""
    public private(set) var opensTrash = false

    public init(_ flow: CleanUpFlow, now: Date) {
        guard let answer = flow.answer else {
            text = if case .failed(let why) = flow.phase { why } else { "Each folder is checked. Nothing is removed yet." }
            return
        }
        switch flow.phase {
        case .closed, .reading: break
        case .failed(let why): text = why
        case .list: list(answer, flow, now)
        case .working: working(answer, flow)
        case .done: done(answer, flow, now)
        }
    }

    // MARK: the list

    private mutating func list(_ answer: CLIClean, _ flow: CleanUpFlow, _ now: Date) {
        text = "Programs make all of it again. Uncheck what you want to keep."
        let ready = rows(answer) { $0.state == "ready" } text: { thing, _ in thing.next }
        if ready.isEmpty { text = "Nothing can be cleaned right now." }
        if let back = answer.back, back > 0 { text += "\nPut back: \(HomeWords.many(back, "folder", "folders")) from a run that broke off." }
        parts = ready.isEmpty ? [] : [Part(title: "Ready to clean", sum: "\(flow.picked.count) of \(ready.count)", rows: ready.map { row in
            var row = row
            row.isPicked = flow.picked.contains(row.id)
            return row
        })]
        let stays = rows(answer) { $0.state != "ready" } text: { thing, folders in Self.why(thing, folders, now) }
        if !stays.isEmpty { parts.append(Part(title: answer.folders.contains { ["git", "env", "apart"].contains($0.state) } ? "Stays" : "Stays, because it is in use", sum: Self.sum(stays), rows: stays)) }
        guard !ready.isEmpty else { return }
        parts[parts.count - 1].hint = "Photos, session logs and AI models are never on this list."
        let size = Self.sum(ready.filter { flow.picked.contains($0.id) })
        button = flow.way == .remove ? "Remove \(size)" : "Move \(size) to Trash"
    }

    /// The things that have such folders. The largest comes first, and the order is the same in each part and phase.
    private func rows(_ answer: CLIClean, _ isIt: (CLIClean.Folder) -> Bool, text: (CLIClean.Thing, [CLIClean.Folder]) -> String) -> [Row] {
        func bytes(_ folders: [CLIClean.Folder]) -> Int64 { folders.reduce(0) { $0 &+ $1.bytes } }
        let all = answer.things.map { (thing: $0, bytes: bytes(answer.folders(of: $0) { _ in true })) }.sorted { $0.bytes > $1.bytes }
        return all.compactMap { thing, _ in
            let folders = answer.folders(of: thing, isIt)
            let apart = folders.filter { $0.state == "apart" }.map(\.path)
            return folders.isEmpty ? nil : Row(id: thing.id, sign: StorageCard.sign(thing.by, thing.maker), name: thing.name.tidy(60), by: Self.by(thing, folders.count), text: text(thing, folders).tidy(200), value: StorageCard.gb(bytes(folders)), paths: apart.isEmpty ? folders.map(\.path) : apart, showsInFinder: !apart.isEmpty)
        }
    }

    /// Copies are counted. A whole has its maker, when the name does not say it already.
    private static func by(_ thing: CLIClean.Thing, _ count: Int) -> String {
        if thing.copies, thing.by != "app" { return HomeWords.many(count, "copy", "copies") }
        let maker = thing.maker?.tidy(40) ?? ""
        return thing.name.contains(maker) ? "" : maker
    }

    /// The sum of what the rows say, so that it adds up.
    private static func sum(_ rows: [Row]) -> String {
        let whole = rows.reduce(0) { $0 + (Int($1.value.dropLast(3)) ?? 0) }
        return whole == 0 && !rows.isEmpty ? "under 1 GB" : "\(whole) GB"
    }

    /// "One is open now, and one was used at 06:10", or about a single folder "Open now. An idle session counts too".
    private static func why(_ thing: CLIClean.Thing, _ folders: [CLIClean.Folder], _ now: Date) -> String {
        func time(_ folder: CLIClean.Folder) -> String {
            let date = Date(timeIntervalSince1970: TimeInterval(folder.used)), day = HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: date), now: now)
            return (day.contains(":") ? "at " : "on ") + day
        }
        if folders.count == 1 {
            switch folders[0].state {
            case "open": return "Open now. An idle session counts too"
            case "used": return "It was used \(time(folders[0]))"
            case "git": return "It has work in git that is saved nowhere else"
            case "env": return "It has a .env file that nobody can make again"
            case "kept": return "You kept it"
            case "stopped": return "You stopped before it"
            case "ready": return "Clean Up ended before it"
            case "changed": return "It changed after you saw the list"
            case "apart": return "It is whole in ~/.local/state/minihost/cleaning. It could not go back to \(((folders[0].from ?? "its place") as NSString).abbreviatingWithTildeInPath)"
            default: return "Not all of it could be checked, so it counts as in use"
            }
        }
        let words: [String] = ["open", "used", "git", "env", "unsure", "apart", "changed", "kept", "stopped", "ready"].compactMap { state in
            let those = folders.filter { $0.state == state }
            guard let first = those.first else { return nil }
            let isOne = those.count == 1, some = isOne ? "one" : "\(those.count)"
            return switch state {
            case "open": "\(some) \(isOne ? "is" : "are") open now"
            case "used": isOne ? "one was used \(time(first))" : "\(some) were used lately"
            case "git": "\(some) \(isOne ? "has" : "have") work in git that is saved nowhere else"
            case "env": "\(some) \(isOne ? "has" : "have") a .env file that nobody can make again"
            case "apart": "\(some) \(isOne ? "is" : "are") whole in ~/.local/state/minihost/cleaning and could not go back"
            case "changed": "\(some) changed after you saw the list"
            case "kept": "you kept \(some)"
            case "stopped": "you stopped before \(some)"
            case "ready": "Clean Up ended before \(some)"
            default: "\(some) could not be checked"
            }
        }
        let text = words.count < 2 ? words.joined() : words.dropLast().joined(separator: ", ") + ", and " + (words.last ?? "")
        return text.prefix(1).uppercased() + text.dropFirst()
    }

    // MARK: the run

    private mutating func working(_ answer: CLIClean, _ flow: CleanUpFlow) {
        (title, text) = ("Cleaning up", "You can keep working. Each folder is checked once more before it goes.")
        func isMine(_ folder: CLIClean.Folder) -> Bool { flow.picked.contains(folder.thing) && (folder.late == true || folder.isGone || ["ready", "moving"].contains(folder.state)) }
        func waits(_ folder: CLIClean.Folder) -> Bool { folder.state == "ready" || folder.state == "moving" }
        let mine = answer.folders.filter(isMine), over = mine.filter { !waits($0) }.count
        (progress, progressText) = (Double(over) / Double(max(1, mine.count)), "\(over) of \(HomeWords.many(mine.count, "folder", "folders")) done")
        let isTrash = flow.way == .trash
        let shown: [Row] = rows(answer, isMine) { thing, _ in thing.next }.map { row in
            guard let thing = answer.things.first(where: { $0.id == row.id }) else { return row }
            let folders = answer.folders(of: thing, isMine), gone = folders.filter(\.isGone).count, late = folders.filter { $0.late == true }.count
            let isOver = !folders.contains(where: waits), isAtIt = folders.contains { !waits($0) || $0.state == "moving" }
            var shown = Row(id: row.id, sign: row.sign, name: row.name, by: isOver ? Self.by(thing, max(gone, 1)) : row.by, text: row.text)
            if isOver, late > 0 { shown.text = gone == 0 ? "It stays as it is" : "\(late) more came into use, so \(late == 1 ? "it stays" : "they stay")" }
            shown.mark = isOver && gone > 0 ? .removed : isOver || !isAtIt ? .waiting : .removing
            shown.state = isOver ? gone == 0 ? "Left alone" : isTrash ? "Moved" : "Removed" : isAtIt ? isTrash ? "Moving" : "Removing" : "Waiting"
            return shown
        }
        parts = [Part(title: "", sum: "", rows: shown, hint: flow.isQuitting ? "Stops after this folder, then quits." : "Stop finishes the folder it is at. All the others stay as they are.")]
    }

    private mutating func done(_ answer: CLIClean, _ flow: CleanUpFlow, _ now: Date) {
        let isTrash = flow.way == .trash, freed = max(0, answer.after &- answer.before), gb = StorageCard.gb
        let gone = rows(answer, \.isGone) { _, _ in "" }, refused = rows(answer, \.isRefused) { _, folders in
            // Only a folder that passed the last look can be gone in part. One for the Trash goes as a whole.
            guard let folder = folders.first(where: { $0.state != "refused" }) else { return isTrash ? "The Trash did not take it. Nothing in it changed" : "macOS did not allow it. Nothing in it changed" }
            return isTrash ? "It is at its place, or whole in the Trash" : folder.checked == true ? "A part of it is left. The next list shows it" : "It is left as a whole. The next list shows it"
        }
        let isSame = gb(answer.after) == gb(answer.before), after = "\(gb(answer.after)) of \(gb(answer.total)) are free now, measured on the disk."
        title = gone.isEmpty ? "Nothing was removed" : isTrash ? "\(Self.sum(gone)) moved to the Trash" : "\(gb(freed)) freed"
        if gone.isEmpty, answer.folders.contains(where: { $0.state == "left" }) { title = "Not all of it was removed" }
        if !answer.ended { title = "Clean Up ended early" }
        title = title.prefix(1).uppercased() + title.dropFirst() // "Under 1 GB freed"
        if !refused.isEmpty { title += ", \(HomeWords.many(refused.count, "thing is", "things are")) left" }
        text = isTrash && !gone.isEmpty ? "\(gb(answer.after)) are free\(isSame ? ", the same as before" : ""). The space comes back when you empty the Trash." : after + (isSame ? "" : " Before it was \(gb(answer.before)).")
        bar = Bar(used: max(0, answer.total &- max(answer.after, answer.before)), freed: isTrash ? 0 : freed, free: isTrash ? answer.after : min(answer.before, answer.after), full: "\(Int((100 * Double(answer.total &- answer.after) / Double(max(1, answer.total))).rounded()))% full")
        // Only the end of a run measures the disk. Before that the record still has the number of the start.
        if !answer.ended { (text, bar) = ("The disk was not measured after it. The next list shows what is left.", nil) }
        opensTrash = isTrash && !gone.isEmpty
        if !refused.isEmpty {
            let canHelp = answer.folders.contains { $0.state == "refused" }
            parts.append(Part(title: "Not removed", sum: Self.sum(refused), rows: refused.map { row in
                var row = row
                row.paths = answer.folders.filter { $0.thing == row.id && $0.state == "refused" }.map(\.path)
                row.showsInFinder = !row.paths.isEmpty
                return row
            }, hint: canHelp ? "Next: remove it in Finder, which can ask for your password. Or leave it there, all works as before." : ""))
        }
        if !gone.isEmpty {
            let isHidden = answer.folders.contains { $0.isGone && ($0.path as NSString).lastPathComponent.hasPrefix(".") }
            let isLess = answer.ended && !isTrash && freed < answer.folders.filter(\.isGone).reduce(0) { $0 &+ $1.bytes } - 500_000_000 && refused.isEmpty
            parts.append(Part(title: isTrash ? "In the Trash" : "Removed", sum: Self.sum(gone) + (isTrash ? "" : " in the list"), rows: gone, hint: isTrash ? "Finder can put a folder back. Mini Host never empties the Trash.\(isHidden ? " Press Command, Shift and Period in Finder to see names that start with a dot." : "")"
                    : isLess ? "The disk can gain less than the list says: copies can share files, and a Time Machine snapshot can keep some for about a day." : ""))
        }
        let left = rows(answer) { !$0.isGone && !$0.isRefused } text: { thing, folders in
            let late = folders.filter { $0.late == true && ($0.state == "open" || $0.state == "used") }.count
            guard late > 0 else { return Self.why(thing, folders, now) }
            return folders.count == 1 ? "It was opened after you saw the list" : "\(late == 1 ? "One" : "\(late)") of them \(late == 1 ? "was" : "were") opened after you saw the list"
        }
        guard !left.isEmpty else { return }
        // Next to something that needs a look the rest is one line.
        if !refused.isEmpty, left.count > 1, !answer.folders.contains(where: { !$0.isGone && !$0.isRefused && !$0.isInUse }) {
            let names = left.enumerated().map { $0 == 0 ? $1.name : $1.name.prefix(1).lowercased() + $1.name.dropFirst() }
            parts.append(Part(title: "Left alone, because it is in use", sum: Self.sum(left), rows: [Row(id: "left", sign: .rest, name: names.dropLast().joined(separator: ", ") + " and " + (names.last ?? ""), by: "", text: "They can be cleaned when nobody uses them")]))
        } else {
            parts.append(Part(title: "Left alone", sum: Self.sum(left), rows: left))
        }
    }
}
