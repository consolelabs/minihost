import Foundation

/// The page Machines, tab Backups, as plain words. Like the tab All it is computed each time and never stored.
/// "None" needs an answer that worked and could look there. All else is "Not read", and a note says why.
public struct CopyRows: Equatable, Sendable {
    public struct Cell: Equatable, Sendable {
        /// The age of the copy, "None", or why there is no age.
        public let word: String
        /// Behind it, for example "tested".
        public var notes: [String] = []
        public var tone = MachineRow.Tone.muted
        public var isNone: Bool { word == "None" }
        static let notRead = Cell(word: "Not read")
    }

    public struct Row: Equatable, Sendable, Identifiable {
        public let machine: MachineRow, cells: [Cell]
        public var id: String { machine.id }
        /// Nil for a machine that is up: then only its copies count here.
        public var state: String? { machine.tone == .ok ? nil : machine.word }
        public var spoken: String { machine.name + (state.map { ", \($0)" } ?? "") + ". " + zip(CopyRows.places, cells).map { "\($0): \(([$1.word] + $1.notes).joined(separator: ", "))" }.joined(separator: ". ") }
    }

    /// The card above the table. It speaks only of this Mac, because nobody reads the copies of the others.
    public struct Card: Equatable, Sendable {
        public let title, words, button: String, steps: [String]
        /// No copy of this Mac was found.
        var isNone = false
    }
    public struct Note: Equatable, Sendable { public let lead, text: String }

    /// The columns, in the order of the boards.
    public static let places = ["On itself", "At home", "Far away"]
    private static let ids = ["itself", "home", "far"]
    /// The gap of the reader when the settings name no backup job. Time Machine alone was read then.
    private static let unnamed = "Other backup jobs"

    /// Under the title.
    public let words: String
    public let card: Card?, rows: [Row], notes: [Note]

    init(_ page: MachinesPage, machines: [Machine], home: ThingsHome, now: Date) {
        let track = home.tracks[.copies], answer = home.answers[.copies], gaps = answer?.gaps ?? []
        // After the clock was set back nobody knows how old the answer is.
        let at = answer.flatMap { JobRunFormatting.parseDate($0.at) }, isAhead = at.map { Copy.isAhead($0, now) } == true
        let isGood = track?.isGood(now: now) == true && !isAhead
        let all = (answer?.things ?? []).filter { $0.kind == "copy" }

        func cell(_ machine: Machine, _ place: String) -> Cell {
            guard let copy = all.first(where: { thing in machine.owns(thing) && thing.text("place") == place }) else {
                // The same rule as `Empty` in the CLI: what could not be read may be in this place, and so may a copy in a place that this app does not know.
                let canMiss = gaps.contains { $0.what.hasPrefix("Backup ") || $0.what == "Time Machine" && place != "far" || $0.what == Self.unnamed && place != "itself" } || all.contains { $0.text("machine") == nil || machine.owns($0) && !Self.ids.contains($0.text("place") ?? "") }
                return answer == nil || !machine.isThisMac || canMiss ? .notRead : Cell(word: "None")
            }
            return Copy.all(copy)[0].cell(now)
        }
        let every: [Row] = page.atHome.compactMap { (row: MachineRow) -> Row? in
            guard let machine = machines.first(where: { $0.thing.id == row.id }), ![.ups, .hub].contains(row.sign) else { return nil }
            return Row(machine: row, cells: Self.ids.map { place in
                let read = cell(machine, place)
                return isGood || read == .notRead ? read : Cell(word: MachinesPage.notRead(since: isAhead ? nil : at, now))
            })
        }
        // The table holds only what was read. A machine without a row stands in the notes, with its reason.
        rows = every.filter { (row: Row) in !row.cells.allSatisfy { (cell: Cell) in cell == .notRead } }

        switch page.state {
        case .fresh, .partial, .onlyThisMac:
            let unknown = every.filter { (row: Row) in row.machine.sign == .any }.count, count = every.count - unknown
            // A count of 0 would sound like an answer.
            let counts = [count > 0 ? "\(count) \(count == 1 ? "machine keeps" : "machines keep") data" : nil, unknown > 0 ? "\(unknown) not known" : nil].compactMap { $0 }
            words = every.isEmpty ? "No machine \(page.rented.isEmpty ? "" : "at home ")was read." : counts.joined(separator: ", ") + "." + (at.map { isGood ? " Checked \(MachinesPage.when($0, now))" : "" } ?? "")
        default: words = page.words
        }

        var notes: [Note] = [], card: Card?
        if isGood {
            // All that the reader could not read about a backup: a disk, a log or a test file.
            let isUnnamed = gaps.contains { $0.what == Self.unnamed }, missed = gaps.filter { $0.what == "Time Machine" || $0.what.lowercased().contains("backup") }
            let ids = Set(rows.map(\.id)), shown = machines.filter { ids.contains($0.thing.id) }
            for row in every {
                guard let machine = machines.first(where: { $0.thing.id == row.id }) else { continue }
                let its = all.filter { machine.owns($0) }
                if machine.isThisMac { card = Self.card(row, its.flatMap(Copy.all), canMiss: missed.contains { !$0.what.hasPrefix("Test of ") }, isUnnamed: isUnnamed, now) }
                for thing in its where ids.contains(row.id) {
                    for copy in Copy.all(thing) { notes += copy.looks(now).map { Note(lead: "\(row.machine.name)\(Self.place(thing)), \(copy.tool)", text: $0) } }
                }
            }
            // A copy that was read never vanishes, also when its machine has no row.
            for thing in all where !shown.contains(where: { $0.owns(thing) }) {
                let owner = machines.first { (machine: Machine) in machine.owns(thing) }, isAtHome = every.contains { (row: Row) in row.id == owner?.thing.id }
                let missing = !isAtHome ? "Its machine is not \(thing.text("machine") == nil ? "known" : "in the table")." : Self.ids.contains(thing.text("place") ?? "") ? nil : "Its place is not known."
                for copy in Copy.all(thing) {
                    let last = copy.goodAt(now).map { "The last good copy is from \(Self.day($0, now))\(copy.isPartial ? ", and it is not complete" : "")." } ?? (copy.good == nil && copy.failed == nil ? "The time of its last good copy was not read." : nil)
                    notes.append(Note(lead: (owner.map { (machine: Machine) in machine.name + Self.place(thing) + ", " + copy.tool } ?? copy.tool + Self.place(thing)), text: ([last, missing].compactMap { $0 } + copy.looks(now)).joined(separator: " ")))
                }
            }
            notes += missed.map { Note(lead: $0.what, text: $0.why + ".") }
            // With no copy at all the card says it, and a gap has its own reason.
            if let mac = machines.first(where: \.isThisMac), !missed.contains(where: { $0.what == "Time Machine" }) {
                let tools = all.filter { mac.owns($0) }.flatMap(Copy.all).map { $0.tool.lowercased() }
                if !tools.isEmpty, !tools.contains("time machine") { notes.append(Note(lead: "Time Machine", text: "Time Machine is not set up, so it has made no backup of this Mac.")) }
            }
        } else if isAhead {
            notes.append(Note(lead: "The backups", text: Copy.ahead))
        } else if track?.track.error != nil, page.trouble == nil, page.state != .noHelper {
            notes.append(Note(lead: "The backups were not read.", text: home.reason([.copies])))
        } else if answer == nil, page.trouble == nil, let mac = every.first(where: { (row: Row) in row.id == Thing.thisMac }) {
            notes.append(Note(lead: mac.machine.name, text: "Its copies were not read yet."))
        }
        var others: [String] = []
        for row in every where row.id != Thing.thisMac && row.cells.contains(.notRead) {
            if let own = machines.first(where: { $0.thing.id == row.id })?.lastBackup(home) { notes.append(Note(lead: row.machine.name, text: own)) } else { others.append(row.machine.name) }
        }
        if !others.isEmpty { notes.append(Note(lead: others.count > 4 ? "\(others.count) other devices" : HostReads.joined(others), text: "Mini Host sees only the copies that this Mac makes.")) }
        // A broken answer can have thousands of reasons.
        if notes.count > 40 { notes = notes.prefix(40) + [Note(lead: "And \(notes.count - 40) more", text: "Only the first 40 are shown.")] }
        self.notes = notes.map { Note(lead: MachinesPage.clean($0.lead, 200), text: MachinesPage.clean($0.text, 300)) }
        self.card = card
    }

    /// The newest copy that can be trusted. A newer one that left something out does not count as good.
    private static func card(_ row: Row, _ copies: [Copy], canMiss: Bool, isUnnamed: Bool, _ now: Date) -> Card? {
        let dated = copies.filter { $0.goodAt(now) != nil }, whole = dated.filter { !$0.isPartial }
        guard let copy = (whole.isEmpty ? dated : whole).max(by: { $0.good! < $1.good! }), let good = copy.good else {
            guard row.cells.allSatisfy(\.isNone) || isUnnamed && copies.isEmpty && row.cells[0].isNone else { return nil }
            return Card(title: "No copy of \(row.machine.name) was found", words: isUnnamed ? "Mini Host looked only at Time Machine. Its settings name no other backup job." : "Mini Host looked at Time Machine and at the backup jobs in its settings.", button: "Set Up a Backup...", steps: [
                "Connect a disk that is larger than the disk of this Mac.", "Open System Settings, General, Time Machine.", "Press Add Backup Disk and pick the disk. macOS makes the first copy by itself.",
            ], isNone: true)
        }
        let place = "It is \(MachinesPage.copyAge(good, now)) old. " + (inWords[copy.place].map { "It lies \($0)" + (copy.isPlaceGuess ? ", a guess. " : ". ") } ?? "")
        return Card(
            title: whole.isEmpty ? "The newest copy of \(row.machine.name) is from \(day(good, now)), and it is not complete" : "The newest good copy of \(row.machine.name) is from \(day(good, now))",
            words: place + (copy.isTimeGuess ? "Its time is a guess. " : "") + tests(copy, dated, now) + (canMiss ? " Not all was read, so there can be a newer one." : ""), button: "Get Files Back...",
            steps: copy.tool == "Time Machine"
                ? ["Connect the backup disk.", "Open the folder where the file was.", "Open the app Time Machine, pick a day, and press Restore."]
                : ["This copy was made by \(MachinesPage.name(copy.tool, 40)). You need the place of its repository and its password.", "See its copies in Terminal: restic -r REPOSITORY snapshots", "Take the ID of the copy from \(day(good, now)): restic -r REPOSITORY restore ID --target ~/Restored", "It writes into the new folder Restored. Your files of today do not change."]
        )
    }

    private static let inWords = ["itself": "on the machine itself", "home": "at home", "far": "far away"]

    /// The test of the copy on the card. When none is known, the test of another copy is worth more, and it names the copy it speaks of.
    private static func tests(_ copy: Copy, _ all: [Copy], _ now: Date) -> String {
        if let own = copy.testWords(now) { return own }
        guard let best = all.filter({ $0.passed(now) != nil }).max(by: { $0.passed(now)! < $1.passed(now)! }), let at = best.passed(now) else { return "No test of it is known." }
        let isOnly = all.filter { $0.place == best.place }.count == 1
        let which = inWords[best.place].map { "\(isOnly ? "The" : "A") copy \($0)" + (best.isPlaceGuess ? ", a guess," : "") } ?? "Another copy"
        return "\(which) was tested on \(day(at, now, time: false))\(best.isPartial ? ", but it is not complete" : "")."
    }

    private static func place(_ thing: Thing) -> String { ids.firstIndex(of: thing.text("place") ?? "").map { ", " + places[$0].lowercased() } ?? "" }

    /// With the year when it is not this year, so that an old copy does not read like a new one.
    fileprivate static func day(_ at: Date, _ now: Date, time: Bool = true) -> String {
        let out = DateFormatter(), isThisYear = Calendar.current.isDate(at, equalTo: now, toGranularity: .year)
        (out.locale, out.dateFormat) = (Locale(identifier: "en_US_POSIX"), "d MMMM" + (isThisYear ? "" : " yyyy") + (time ? ", HH:mm" : ""))
        return out.string(from: at)
    }
}

extension MachinesPage {
    /// The tab Backups.
    public var copies: CopyRows { CopyRows(self, machines: machines, home: home, now: now) }
}

/// What one backup tool said about its copy in one place.
private struct Copy {
    static let ahead = "Its time is ahead of the clock of this Mac."
    /// The CLI allows a minute or two between two clocks.
    static func isAhead(_ at: Date, _ now: Date) -> Bool { at.timeIntervalSince(now) > 120 }

    let tool, place: String, isPlaceGuess, isTimeGuess: Bool
    let good, failed: Date?, isPartial: Bool, isTooOld: Bool, partialLook, oldLook: String?, test: ThingFact?

    /// The newest is first and has the plain names. The CLI puts the name of the tool before the facts of the others, for example `restic_last_good`.
    static func all(_ thing: Thing) -> [Copy] {
        let ends = ["last_good", "complete", "last_failed", "tested"]
        let others = Set((thing.facts ?? []).compactMap { fact in ends.first { fact.name.hasSuffix("_" + $0) }.map { String(fact.name.dropLast($0.count)) } })
        return ([""] + others.sorted()).map { before in
            func date(_ name: String) -> Date? { JobRunFormatting.parseDate(thing.text(before + name)) }
            return Copy(
                tool: before.isEmpty ? thing.name : before.dropLast().replacingOccurrences(of: "_", with: " "), place: thing.text("place") ?? "", isPlaceGuess: thing.isGuess("place"), isTimeGuess: thing.isGuess(before + "last_good"),
                good: date("last_good"), failed: date("last_failed"), isPartial: thing.flag(before + "complete") == false, isTooOld: thing.fact(before + "last_good")?.look != nil,
                partialLook: thing.fact(before + "complete")?.look, oldLook: thing.fact(before + "last_good")?.look, test: thing.fact(before + "tested")
            )
        }
    }

    func goodAt(_ now: Date) -> Date? { good.flatMap { Self.isAhead($0, now) ? nil : $0 } }

    /// A failure that a later good copy did not repair.
    private func openFailure(_ now: Date) -> Date? { failed.flatMap { at in goodAt(now).map { $0 > at } == true ? nil : at } }

    private enum Test { case none, passed(Date), failed(Date), old(Date) }
    /// A test counts for as long as the CLI says, 90 days. One of the future does not count.
    private func tested(_ now: Date) -> Test {
        guard let test, let at = JobRunFormatting.parseDate(test.at), !Self.isAhead(at, now), case .sure(.bool(let passed)) = test.reading else { return .none }
        return !passed ? .failed(at) : test.isOld(now: now) ? .old(at) : .passed(at)
    }

    func passed(_ now: Date) -> Date? { if case .passed(let at) = tested(now) { at } else { nil } }

    /// Nil when no test is known. Nobody can say that it was never opened: only a test that somebody wrote down is known.
    func testWords(_ now: Date) -> String? {
        switch tested(now) {
        case .none: return nil
        case .passed(let at): return "Its last test passed on \(CopyRows.day(at, now, time: false))."
        case .failed(let at): return "Its last test failed on \(CopyRows.day(at, now, time: false))."
        case .old(let at): return "Its last test was on \(CopyRows.day(at, now, time: false)), and that is too long ago to count."
        }
    }

    func cell(_ now: Date) -> CopyRows.Cell {
        guard let at = goodAt(now) else { return good == nil && failed != nil ? .init(word: "Failed", tone: .warn) : .notRead }
        var notes: [String] = [], isBad = isTooOld
        if isPartial { notes.append("not complete"); isBad = true }
        if openFailure(now) != nil { notes.append("last try failed"); isBad = true }
        switch tested(now) {
        case .none: break
        case .passed: notes.append("tested")
        case .failed: notes.append("test failed"); isBad = true
        case .old: notes.append("test too old")
        }
        if isTimeGuess { notes.append("time is a guess") }
        if isPlaceGuess { notes.append("place is a guess") }
        return .init(word: MachinesPage.copyAge(at, now), notes: notes, tone: isBad ? .warn : .ok)
    }

    /// What needs a look, as the CLI says it. A failure has its time and not its age, because the answer can be some hours old.
    func looks(_ now: Date) -> [String] {
        [
            good.map { Self.isAhead($0, now) } == true ? Self.ahead : oldLook, partialLook,
            openFailure(now).map { Self.isAhead($0, now) ? Self.ahead : "The last backup failed: \(CopyRows.day($0, now)). Open its log to see why." },
            { if case .failed = tested(now) { test?.look } else { nil } }(),
        ].compactMap { $0 }
    }
}

private extension Machine {
    func owns(_ copy: Thing) -> Bool { copy.text("machine").map { [thing.id, near?.id].contains($0) } ?? false }

    /// What the laptop told about its last Time Machine backup, or why it is not known. Always with the time when it told that.
    func lastBackup(_ home: ThingsHome) -> String? {
        guard isOurs else { return nil }
        let fact = thing.fact("last_backup"), asked = JobRunFormatting.parseDate(fact?.at) ?? heard
        if let asked, Copy.isAhead(asked, now) { return "What it said has a time ahead of the clock of this Mac." }
        if let done = JobRunFormatting.parseDate(thing.text("last_backup")), let asked {
            if Copy.isAhead(done, now) { return "The time of its last backup is ahead of the clock of this Mac." }
            return fact?.isOld(now: now) == true ? "Its last backup: \(MachinesPage.notRead(since: asked, now))." : "Last backup \(CopyRows.day(done, now)), as of \(MachinesPage.when(asked, now)). Its place was not read."
        }
        let gap = home.answers[.machines]?.gaps.first { $0.what == "The last backup of \(thing.name)" }?.why
        if let gap, let asked { return now.timeIntervalSince(asked) > 86400 ? "Its last backup: \(MachinesPage.notRead(since: asked, now))." : "\(gap), as of \(MachinesPage.when(asked, now))." }
        return (gap ?? why).map { $0 + "." }
    }
}
