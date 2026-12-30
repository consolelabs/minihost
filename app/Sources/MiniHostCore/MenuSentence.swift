import Foundation

/// The words of the board WideFirst. The second sentence is a decision of the lead, see PENDING.md.
public enum FirstWords {
    public static let title = "This is your Mac. Let's look around it."
    public static let text = "Mini Host reads this Mac, measures what its programs use and looks for the devices on your home network. It changes nothing by itself."
    public static let button = "Look Around"
    /// When it is shown again, nothing starts and nothing is lost.
    public static let done = "Back to Mini Host"
    public static let again = "Your settings and machines stay as they are"
    public static let note = "macOS asks once about your local network"
}

/// The one line of the menu bar that is read every day, board WideMenu.
/// "Everything at home is fine" stands only when every reader but `use` is fresh and whole, and nothing asks for a look.
public struct MenuSentence: Equatable, Sendable {
    /// `quiet`: nothing is wrong, and nobody may say yet that all is fine.
    public enum Lamp: Equatable, Sendable { case fine, look, quiet }

    public let lamp: Lamp
    public let text: String
    /// When it was read, and what is wrong with that read. VoiceOver says it whole.
    public let detail: String?
    /// The ring in front. Also next to "Everything at home is fine".
    public var progress: JobProgress?
    /// A press opens the jobs.
    public var isAboutJobs: Bool { progress != nil && (lamp != .fine || progress?.text == text) }
    /// `detail` in the few words that fit at the end of the line.
    public var note: String? {
        [("A guess. Checked ", "A guess, "), ("A guess. ", "A guess, "), ("Old numbers, last read ", "Old, "), ("The last check is not complete", "Not complete")].reduce(detail) { $0?.replacingOccurrences(of: $1.0, with: $1.1) }
    }

    public static func of(
        home: ThingsHome, told: ThingsTold, reads: HostReads, reading: Set<HostPart> = [], today: MenuPresentation,
        needsYou: NeedsYouList, network: NetworkAttentionSummary, nodes: NodeJobs, offlineSince: String? = nil, waiting: (jobs: Int, others: Int) = (0, 0), working: Int = 0, now: Date
    ) -> MenuSentence {
        let progress = JobProgress(nodes.health, waiting: waiting.jobs, working: working)
        let all = home.with(reads, reading: reading, now: now)
        let needs = HomeUnread.parts(home)
        let good = needs.filter { all.tracks[$0]?.isGood(now: now) == true }
        // The jobs are good by the time of their answer, but the time to show is the one of its oldest part.
        func at(_ part: HomePart) -> Date? { part == .jobs ? JobRunFormatting.parseDate(reads.readAt(.status, on: .overview)) : all.tracks[part]?.at }
        let checked = (good.map(at) + [reads.isOld(.devices, now: now) ? nil : JobRunFormatting.parseDate(reads.readAt(.devices))]).compactMap { $0 }.min().map { "Checked \(HumanNaming.clock(min($0, now)))" }
        var state = PageState.of(needs: needs, home: all, asked: told.hasLookedAround, now: now)
        // The jobs of a person who had the app before are read, and nobody asked for the home yet. So nothing failed.
        if !told.hasLookedAround, home.answers.isEmpty, good.count == 3, case .partial(let at, _) = state { state = .onlyThisMac(at: at) }
        let isComplete = today.notKnownText == nil && reads.topology?.errors.isEmpty == true && needsYou.knowsScripts && needsYou.knowsSteps
        // A look that is too old to be told is no trouble of now, but nobody read that it ended.
        let lapsed = facts(all, good, told).filter { $0.fact.look != nil && $0.fact.look(now: now) == nil }.compactMap { JobRunFormatting.parseDate($0.fact.at) }.min()
        let unread = HomeUnread(all, good, needs, told: told, reads: reads, nodes: nodes, today: today, needsYou: needsYou, now: now).groups, isWhole = unread.isEmpty
        // On a Mac without settings a job of macOS can need an administrator to be read. That is no trouble, and it is not "fine".
        let isOnlyJobs = reads.onlyLooks && today.areChecksRead && today.health.notKnown > 0 && reads.topology?.errors.isEmpty == true && needsYou.knowsScripts && needsYou.knowsSteps && unread.keys.allSatisfy { $0 == .jobs }
        let gap = isOnlyJobs ? today.notKnownText.map { MenuSentence(lamp: .quiet, text: progress?.text ?? "Nothing failed, \($0)", detail: checked, progress: progress) } : nil
        var plain = plain(state, at, isComplete: isComplete, isWhole: isWhole, progress: progress, gap: gap, lapsed: lapsed, checked: checked, now: now)

        // An agent can have a job that failed. Then the ring is not full, and the words say so too.
        if plain.lamp == .fine { plain = MenuSentence(lamp: .fine, text: progress.flatMap { $0.good < $0.all ? $0.text : nil } ?? plain.text, detail: plain.detail, progress: progress) }

        // What was read long ago makes no trouble of today, so only the good parts count.
        var troubles = looks(all, good, told, now)
        var host: [Trouble] = []
        if good.contains(.map), let line = NetworkTrouble.line(topology: reads.topology, status: reads.status, offlineSince: offlineSince, now: now) {
            host.append(Trouble(rank: 1, text: line.lead))
        }
        // An agent that waits for the owner is the first thing to say about the jobs.
        let asks = waiting.jobs > 0 && good.contains(.jobs) ? "\(JobHealth.jobs(waiting.jobs)) \(waiting.jobs == 1 ? "waits" : "wait") for you" : nil
        // What works comes first. A machine that is down or a failed check has no row below the line, so then the line says that.
        let isOnlyHere = today.isOnlyInLine || nodes.others.contains { $0.kind == .down }
        let onlyJobs = good.contains(.jobs) && (today.hasAlert || asks != nil) && !isOnlyHere ? progress.flatMap { $0.good < $0.all ? $0 : nil } : nil
        if let onlyJobs { host.append(Trouble(rank: 1, text: onlyJobs.text)) } else {
            let head = good.contains(.jobs) && today.hasAlert ? today.statusHeadline : nil
            host += (isOnlyHere ? [head, asks] : [asks, head]).compactMap { $0 }.map { Trouble(rank: 1, text: $0) }
        }
        let looks = (good.contains(.map) ? network.issueCount - network.newPorts : 0) + (good.contains(.ports) ? network.newPorts : 0)
        if looks > 0 { host.append(Trouble(rank: 2, text: "Network, \(looks) to look at")) }
        if let text = nodes.silentText { host.append(Trouble(rank: 3, text: text)) }
        if needsYou.count > 0, good.contains(.jobs) || good.contains(.plan) { host.append(Trouble(rank: 4, text: "Needs You, \(needsYou.count) to look at")) }
        troubles += host

        guard let first = troubles.enumerated().min(by: { ($0.element.rank, $0.offset) < ($1.element.rank, $1.offset) })?.element else { return plain }
        var isPart = lapsed != nil
        if case .partial = state { isPart = true }
        if let asks, first.text == asks, waiting.others > 0, !isPart { return MenuSentence(lamp: .look, text: asks, detail: "\(waiting.others) more \(waiting.others == 1 ? "needs" : "need") a look", progress: progress) }
        let below = (isPart ? plain.text : checked).map { first.isGuess ? "A guess. \($0)" : $0 }
        if let onlyJobs, first.text == onlyJobs.text { return MenuSentence(lamp: .look, text: first.text, detail: below, progress: onlyJobs) }
        return MenuSentence(lamp: .look, text: oneLine(first.text.hasSuffix(".") ? String(first.text.dropLast()) : first.text, atMost: 160), detail: below)
    }

    /// The sentence when nothing asks for a look, one for each state of a page. The words are those of today and of the boards.
    private static func plain(_ state: PageState, _ at: (HomePart) -> Date?, isComplete: Bool, isWhole: Bool, progress: JobProgress?, gap: MenuSentence?, lapsed: Date?, checked: String?, now: Date) -> MenuSentence {
        func old(_ at: Date) -> MenuSentence {
            MenuSentence(lamp: .look, text: "Old numbers, last read \(HumanNaming.dayOrTime(ISO8601DateFormatter().string(from: min(at, now)), now: now))", detail: nil)
        }
        let cut = MenuSentence(lamp: .look, text: "The last check is not complete", detail: checked)
        switch state {
        case .invite: return MenuSentence(lamp: .quiet, text: "Nothing is read yet", detail: nil)
        case .noHelper: return MenuSentence(lamp: .look, text: "Mini Host cannot find its helper", detail: nil)
        case .firstScan: return MenuSentence(lamp: .quiet, text: "Looking...", detail: nil)
        case .noAnswer: return MenuSentence(lamp: .look, text: "Mini Host could not read this Mac", detail: nil)
        case .old(let kept, _): return old(min(kept, at(.jobs) ?? kept))
        case .partial(_, let failed): return (failed.map(at) + [lapsed]).compactMap { $0 }.min().map(old) ?? cut
        case .onlyThisMac: return lapsed.map(old) ?? (isComplete ? MenuSentence(lamp: .quiet, text: progress?.text ?? "Only this Mac so far", detail: checked, progress: progress) : gap ?? cut)
        case .fresh: return lapsed.map(old) ?? (isComplete && isWhole ? MenuSentence(lamp: .fine, text: "Everything at home is fine", detail: checked) : gap ?? cut)
        }
    }

    struct Trouble {
        /// The lowest is told: the power (its minutes run out), the internet and the jobs, the rest, what waits for the person, a new thing.
        let rank: Int
        let text: String
        var isGuess = false
        /// What the look is about. Nil for a trouble of the host.
        var thing: Thing?
        /// Somebody has to say whose it is. Nothing broke.
        var isNew: Bool { rank == 5 }
    }

    /// Every fact of a good part, but not of a thing that is not the person's, and not "new here" once the person said whose it is.
    static func facts(_ all: ThingsHome, _ good: [HomePart], _ told: ThingsTold) -> [(thing: Thing, fact: ThingFact)] {
        good.flatMap { all.answers[$0]?.things ?? [] }.flatMap { thing -> [(thing: Thing, fact: ThingFact)] in
            let word = told.things[thing.id]
            if word?.isMine == false { return [] }
            return (thing.facts ?? []).filter { !($0.name == "first_seen" && word != nil) }.map { (thing, $0) }
        }
    }

    /// The first sentence of each look. The name stands before it when it does not tell what it is about.
    static func looks(_ all: ThingsHome, _ good: [HomePart], _ told: ThingsTold, _ now: Date) -> [Trouble] {
        let names = Dictionary(uniqueKeysWithValues: all.things.map { ($0.id, $0.name) })
        return facts(all, good, told).compactMap { thing, fact in
            guard let look = fact.look(now: now) else { return nil }
            // A name can have ". " in it, so the sentence is split while a mark stands in its place.
            let name = oneLine(names[thing.id] ?? thing.name), short = oneLine(name, atMost: 40), mark = "\u{0}"
            let first = oneLine(look).replacingOccurrences(of: name, with: mark).components(separatedBy: ". ")[0]
            let text = first.contains(mark) || name.isEmpty ? first.replacingOccurrences(of: mark, with: short) : "\(short): \(first)"
            let rank = fact.name == "on_battery" ? 0 : fact.name == "first_seen" ? 5 : 3
            var isGuess = false
            if case .guess = fact.reading { isGuess = true }
            return Trouble(rank: rank, text: text, isGuess: isGuess, thing: thing)
        }
    }

    /// Words of other machines as one clean line: no control bytes, no marks that turn the text around, as `clean` in the CLI.
    private static func oneLine(_ text: String, atMost: Int = .max) -> String {
        let kept = text.unicodeScalars.filter { $0.properties.generalCategory != .format }.map { (scalar: Unicode.Scalar) -> Character in
            [.control, .lineSeparator, .paragraphSeparator].contains(scalar.properties.generalCategory) ? " " : Character(scalar)
        }
        let line = String(kept).split(separator: " ").joined(separator: " ")
        return line.count > atMost ? line.prefix(atMost) + "..." : line
    }
}

/// How far the jobs are from all fine. Rows of a machine that did not answer are left out: nobody knows them now.
public struct JobProgress: Equatable, Sendable {
    public let good, all, waiting, working: Int
    /// Without a result. They did not fail.
    public let unknown: Int

    /// Nil when there is no job to tell about.
    init?(_ health: JobHealth, waiting: Int = 0, working: Int = 0) {
        (good, all) = (health.ok, health.total - health.old)
        guard all > 0 else { return nil }
        self.waiting = min(waiting, all - good)
        self.working = min(working, all - good - self.waiting)
        unknown = min(health.notKnown, all - good - self.waiting - self.working)
    }

    /// "All 30 jobs are fine", "27 of 30 jobs are fine, 1 is being fixed". What waits for the owner is told before what somebody else does.
    public var text: String {
        func are(_ count: Int) -> String { count == 1 ? "is" : "are" }
        if good == all { return all == 1 ? "1 of 1 job is fine" : "All \(all) jobs are fine" }
        let lead = good == 0 && unknown < all ? "\(JobHealth.jobs(all - unknown)) \(all - unknown == 1 ? "needs" : "need") a fix" : "\(good) of \(JobHealth.jobs(all)) \(are(good)) fine"
        if waiting > 0 { return "\(lead), \(waiting) \(waiting == 1 ? "waits" : "wait") for you" }
        if working > 0 { return "\(lead), \(working) \(are(working)) being fixed" }
        return unknown > 0 && good + unknown == all ? "\(lead), \(unknown) not known" : lead
    }
}

extension HomePart {
    /// Reads of the app itself, not of `minihost things`.
    static let jobs = Self(rawValue: "app.jobs"), plan = Self(rawValue: "app.plan")
}

extension ThingsHome {
    /// With the reads that the app of today makes, so that one rule says what is fresh.
    func with(_ reads: HostReads, reading: Set<HostPart>, now: Date) -> ThingsHome {
        var all = self
        for (part, name) in [(HostPart.topology, HomePart.map), (.status, .jobs), (.plan, .plan)] {
            var track = ThingsTrack(kept: JobRunFormatting.parseDate(reads.readAt(part)), every: reads.maxAge(part) / 3)
            if let error = reads.errors[part] { track.end(error) } else if reads.isOld(part, now: now) { track.end(CLIError("Too old")) }
            if reading.contains(part) { _ = track.start() }
            all.tracks[name] = track
        }
        return all
    }
}
