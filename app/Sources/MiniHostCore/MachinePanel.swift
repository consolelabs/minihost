import Foundation

/// The side panel of the page Machines, without its head: that is the row.
public struct MachinePanel: Equatable, Sendable {
    public struct Line: Equatable, Sendable { public let name, value: String }
    public struct Group: Equatable, Sendable {
        public let title: String
        public var lines: [Line] = [], text = ""
        /// Behind "Show All". The last of `lines` counts them.
        public var more: [Line] = []
    }

    /// What is in the memory of this Mac: the virtual machines that run, all else that is in use, and what macOS says is free.
    /// A machine that is asleep takes no memory, and one whose memory nobody read has no part.
    public struct Bar: Equatable, Sendable {
        public enum Ink: Sendable { case first, later, high }
        public struct Part: Equatable, Sendable { public let label: String, share: Double, ink: Ink }
        public let title: String, parts: [Part], free: String?
        /// Of everything together, for VoiceOver. Nil when nobody read what is free.
        public let used: String?
        public var spoken: String { [title, used, free].compactMap { $0 }.joined(separator: ", ") }
    }

    public enum Button: Equatable, Sendable {
        /// With what the CLI says about it.
        case makeRoom(String), tryAgain
    }

    public var sentence = "", bar: Bar?, groups: [Group] = [], button: Button?
    public var isEmpty: Bool { self == MachinePanel() }
}

extension Machine {
    /// All text of others goes out here, so it is made clean here.
    func panel(_ home: ThingsHome) -> MachinePanel {
        func clean(_ text: String) -> String { MachinesPage.clean(text, 300) }
        var panel = read(home)
        panel.sentence = clean(panel.sentence)
        func clean(_ lines: [MachinePanel.Line]) -> [MachinePanel.Line] { lines.map { .init(name: MachinesPage.name($0.name, 20), value: MachinesPage.clean($0.value, 120)) } }
        panel.groups = panel.groups.map { group in
            .init(title: group.title, lines: clean(group.lines), text: clean(group.text), more: clean(group.more))
        }
        if case .makeRoom(let look)? = panel.button { panel.button = .makeRoom(clean(look)) }
        return panel
    }

    private func read(_ home: ThingsHome) -> MachinePanel {
        let backups = MachinePanel.Group(title: "Backups", lines: [.init(name: "Newest", value: newestCopy(home))])
        var panel = MachinePanel()
        if isPale {
            panel.sentence = isOurs ? lastAnswer : "It gave its last answer at \(MachinesPage.when(at, now))."
            return panel
        }
        if isRented { return server() }
        if isThisMac { panel = thisMac(home); if panel.button == nil, let look { panel.sentence = look }; panel.groups.append(backups); return panel }
        if isOurs { panel = other(home); panel.groups.append(backups); return panel }
        if isNew || isUnknown {
            panel.sentence = isNew ? thing.fact("first_seen")?.look ?? "" : "It answers, but it does not say what it is."
            return panel
        }
        switch sign {
        case .ups:
            func line(_ name: String, _ fact: String, _ unit: String) -> MachinePanel.Line { .init(name: name, value: power(fact).map { "\(Int($0))\(unit)" } ?? "Not read") }
            panel.groups = [.init(title: "Battery", lines: [line("Charge", "charge", "%"), line("Minutes left", "minutes_left", ""), line("Load", "load", "%")])]
            if power("minutes_left") != nil { panel.groups.append(.init(title: "How sure", text: "The minutes are a guess of the battery itself.")) }
        case .hub:
            panel.sentence = look ?? HomePanel.hub
            panel.groups = [.init(title: "Rooms", lines: [.init(name: "All rooms", value: "Not read")])]
        default:
            panel.sentence = look ?? model
            panel.groups = (sign == .nas ? [.init(title: "Disks", lines: [.init(name: "Space", value: "Not read")])] : []) + [backups]
        }
        return panel
    }

    /// When it was heard, or why it was not read.
    private var lastAnswer: String { heard.map { "It gave its last answer at \(MachinesPage.when($0, now))." } ?? why.map { $0 + "." } ?? "" }

    private func thisMac(_ home: ThingsHome) -> MachinePanel {
        var panel = MachinePanel(sentence: "It is a Mac.")
        guard isInsideGood else {
            let hadMachines = if case .found = home.list("vm", from: .inside) { true } else { home.answers[.inside] != nil && !home.missesMachines }
            func old(_ wasRead: Bool) -> String { MachinesPage.notRead(since: wasRead ? home.tracks[.inside]?.at : nil, now) }
            panel.groups = [.init(title: "Memory", lines: [.init(name: "All of it", value: old(thing.number("memory_total") != nil))]), .init(title: "", lines: [.init(name: "Virtual machines", value: old(hadMachines))])]
            return panel
        }
        if !vms.isEmpty, canMiss { panel.sentence = "It is a Mac, with \(Self.count(vms.count)) or more machines inside." }
        else if !vms.isEmpty { panel.sentence = "It is a Mac, with \(Self.count(vms.count)) more \(vms.count == 1 ? "machine" : "machines") inside." }
        let running = vms.filter { $0.text("state") == "running" }, asleep = vms.filter { ["stopped", "suspended", "paused"].contains($0.text("state")) }, sizes = running.map { $0.number("memory") ?? 0 }
        // The one that takes more than the others together. It is said only when the memory is full.
        let big = isMemoryFull && running.count > 1 && !sizes.contains(0) ? running.first { ($0.number("memory") ?? 0) * 2 > sizes.reduce(0, +) } : nil
        if let big { panel.sentence = "\(big.name) takes more than the other \(running.count == 2 ? "one" : "\(Self.count(running.count - 1)) together")." }
        let total = thing.number("memory_total")
        func line(_ vm: Thing) -> MachinePanel.Line { .init(name: vm.name, value: guest(vm)) }
        var lines = (running + vms.filter { vm in !(running + asleep).contains { $0.id == vm.id } } + Array(asleep.prefix(3))).map(line)
        let more = asleep.dropFirst(3).map(line)
        if vms.isEmpty { lines = [.init(name: "Virtual machines", value: canMiss ? "Not read" : "None")] }
        else if canMiss { lines.append(.init(name: "Others", value: "Not read")) }
        if !more.isEmpty { lines.append(.init(name: "\(more.count) more", value: "asleep")) }
        panel.groups = [.init(title: "", lines: lines, more: more)]
        if let total, total > 0 {
            var parts = running.compactMap { vm in vm.number("memory").map { (vm: vm, size: $0) } }.enumerated().map { index, one in
                MachinePanel.Bar.Part(label: Self.size(one.size, unit: ""), share: one.size / total, ink: one.vm.id == big?.id ? .high : index < 2 ? .first : .later)
            }
            let sum = parts.reduce(0) { $0 + $1.share } // more than all is possible, macOS can lend the same memory twice
            if sum > 1 { parts = parts.map { .init(label: $0.label, share: $0.share / sum, ink: $0.ink) } }
            let left = (thing.fact("memory_free")?.isOld(now: now) == false ? thing.number("memory_free") : nil).map { $0 / 100 }
            if let left, 1 - sum - left > 0.02 { // macOS and the apps
                let rest = 1 - sum - left
                parts.append(.init(label: Self.size(total * rest, unit: rest < 0.2 ? "" : " used", whole: true), share: rest, ink: .later))
            }
            if left != nil || !running.isEmpty {
                panel.bar = .init(title: "Memory, \(Self.size(total))", parts: parts, free: sum < 0.95 ? left.map { Self.size(total * $0, unit: "", whole: true) + " free" } ?? "Not read" : nil, used: left.map { Self.size(total * (1 - $0), unit: "", whole: true) + " used" })
            } else { panel.groups.insert(.init(title: "Memory", lines: [.init(name: "All of it", value: Self.size(total)), .init(name: "Free", value: "Not read")]), at: 0) }
        } else { panel.groups.insert(.init(title: "Memory", lines: [.init(name: "All of it", value: "Not read")]), at: 0) }

        if let room = thing.fact("memory_room"), !room.isOld(now: now), let left = thing.number("memory_room") {
            let fits = [64.0, 32, 16, 8, 4].first { $0 * Self.gigabyte <= left }
            let hasAll = fits == nil && !sizes.contains(0) && total.map { sizes.reduce(0, +) >= $0 } == true
            let why = hasAll ? " The \(running.count == 1 ? "one" : Self.count(running.count)) \(running.count == 1 ? "has" : "have") it all, and macOS has nothing left for itself." : ""
            panel.groups.append(.init(title: "One more", text: fits.map { "One of \(Int($0)) GB fits, a guess. macOS needs the rest." } ?? "None fits, a guess.\(why)"))
            if let look = room.look(now: now) { panel.button = .makeRoom(look) }
        }
        if vms.contains(where: { $0.isGuess("state") }) { panel.groups.append(.init(title: "How sure", text: "Whether one is running is a guess from its files.")) }
        return panel
    }

    /// A machine that this Mac asks, or that the Hub speaks about.
    private func other(_ home: ThingsHome) -> MachinePanel {
        let isRunner = thing.fact("runner_state") != nil || thing.fact("running_jobs") != nil
        var panel = MachinePanel(sentence: isRunner ? "View only: another team shares this Mac." : "")
        if disagree { panel.sentence = "Two answers disagree. The Hub says it sleeps, but something on the home network answers with its name." }
        else if let look = thing.fact("state")?.look { panel.sentence = look }
        else if status.tone == .warn || heard == nil { panel.sentence = lastAnswer }
        var lines = isRunner
            ? [("Runner", thing.text("runner_state")), ("Running jobs", thing.number("running_jobs").map { "\(Int($0))" }), ("Disk", thing.text("runner_disk").map { $0 == "normal" ? "ok" : $0.replacingOccurrences(of: "_", with: " ") })]
            : [("Disk", thing.number("disk_used").map { "\(Int($0))% full" }), ("Load", thing.number("load").map { String(format: "%.1f", $0) + (thing.number("cores").map { " on \(Int($0)) cores" } ?? "") }), ("Memory", thing.number("memory_free").map { "\(Int($0))% free" }), ("Virtual machines", guests(home))]
        if let heard { lines.append(("Read", MachinesPage.when(heard, now))) }
        panel.groups = [.init(title: isRunner ? "From the Hub" : "Over SSH", lines: lines.map { .init(name: $0.0, value: $0.1 ?? "Not read") })]
        if near != nil { panel.groups.append(.init(title: "How sure", text: "Matched to \(name) on your network by name. A guess.")) }
        if thing.text("state") == "old" { panel.button = .tryAgain }
        return panel
    }

    private func server() -> MachinePanel {
        let last = heard.map { MachinesPage.when($0, now) }
        guard thing.flag("alive") != nil else { return MachinePanel(sentence: lastAnswer) }
        guard thing.flag("alive") == false || isStale else { return MachinePanel(sentence: last.map { "Up or down only, from Watchkeeper, last heard \($0)." } ?? lastAnswer) }
        return MachinePanel(sentence: lastAnswer, groups: [.init(title: "How sure", text: "It is off, or the way to it is broken. From here nobody can tell which.")], button: .tryAgain)
    }

    /// The names that the laptop gave. "None" only when it could look everywhere.
    private func guests(_ home: ThingsHome) -> String? {
        guard case .list(let list)? = thing.fact("virtual_machines")?.value else { return nil }
        let names = list.compactMap { if case .text(let name) = $0 { name } else { nil } }
        let canMiss = home.answers[.machines]?.gaps.contains { $0.what == "The virtual machines of \(thing.name)" } == true
        if names.isEmpty { return canMiss ? nil : "None" }
        let more = names.count > 6 ? " and \(names.count - 5) more" : ""
        return names.prefix(more.isEmpty ? 6 : 5).map { MachinesPage.name($0, 20) }.joined(separator: ", ") + more + (canMiss ? ", others not read" : "")
    }

    /// "2 hours, on itself". "None" needs an answer that worked and missed nothing, and it is said only of this Mac: nobody asks the others.
    private func newestCopy(_ home: ThingsHome) -> String {
        if let own = JobRunFormatting.parseDate(thing.text("last_backup")) { return thing.fact("last_backup")?.isOld(now: now) == true ? MachinesPage.notRead(since: heard, now) : MachinesPage.copyAge(own, now) }
        let copy = newestIn(home), track = home.tracks[.copies]
        return copy == "Not read" || track?.isGood(now: now) == true ? copy : MachinesPage.notRead(since: track?.at, now)
    }

    /// What the last good answer of the reader said, however old it is.
    private func newestIn(_ home: ThingsHome) -> String {
        let all: [Thing]
        switch home.list("copy", from: .copies) {
        case .notRead: return "Not read"
        case .nothing(let missed): return isThisMac && missed.isEmpty ? "None" : "Not read"
        case .found(let list): all = list.filter { $0.text("machine") == thing.id || near != nil && $0.text("machine") == near?.id }
        }
        let dated = all.compactMap { copy in JobRunFormatting.parseDate(copy.text("last_good")).map { (at: $0, copy: copy) } }.filter { $0.at.timeIntervalSince(now) <= 120 } // of a time ahead nobody knows the age
        guard let newest = dated.max(by: { $0.at < $1.at }) else { return "Not read" }
        let place = newest.copy.text("place").map { ", " + (["itself": "on itself", "home": "at home", "far": "far away"][$0] ?? $0) } ?? ""
        return MachinesPage.copyAge(newest.at, now) + place + (newest.copy.isGuess("place") || newest.copy.isGuess("last_good") ? ", a guess" : "")
    }

    private static let gigabyte = 1_073_741_824.0
    static func count(_ number: Int) -> String { number < 10 ? ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"][number] : "\(number)" }
    private static func size(_ bytes: Double, unit: String = " GB", whole: Bool = false) -> String {
        let size = bytes / gigabyte
        return (whole || abs(size - size.rounded()) < 0.05 ? "\(Int(size.rounded()))" : String(format: "%.1f", size)) + unit
    }

    /// The word if it runs is old after a minute. Then it says when that was.
    private func guest(_ vm: Thing) -> String {
        let state = vm.fact("state"), old = state?.isOld(now: now) == true ? JobRunFormatting.parseDate(state?.at).map { " at \(MachinesPage.when($0, now))" } : nil
        let word = vm.text("state").map { ["running": old == nil ? "runs" : "ran", "stopped": "asleep", "suspended": "asleep", "paused": "asleep"][$0] ?? $0 }.map { $0 + (old ?? "") } ?? "not known if it runs"
        return "\(vm.number("memory").map { Self.size($0) } ?? "Memory not read"), \(word)"
    }
}
