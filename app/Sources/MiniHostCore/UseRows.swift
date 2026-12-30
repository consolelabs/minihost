import Foundation

/// The page Reports: its words, rows and their order. The reader `use` tells the last day, and for the network the last seven days and the last month too, see UseWeek and UseMonth.
public struct UseReport: Equatable, Sendable {
    public enum Part: String, CaseIterable, Sendable {
        case summary, network, protection, use
        public var title: String { self == .use ? "Use of each part" : rawValue.capitalized }
    }
    public enum Span: String, CaseIterable, Sendable {
        case day, week, month
        public var title: String { rawValue.capitalized }
    }
    public enum Press: Equatable, Sendable { case look, stop, says(String), copies(String) }
    public struct Button: Equatable, Sendable { public let title: String, press: Press }
    public enum Sign: Equatable, Sendable { case program, thisMac, device(DeviceShape.Sign), unknown, none }
    /// `level` is the part of all that was measured. An old page draws no level, and what nobody measured has a dashed line.
    /// `change` is the part of the largest one beside it, not of all.
    public enum Bar: Equatable, Sendable {
        case level(Double), change(Double), old, notMeasured
        public var part: Double { switch self { case .level(let part), .change(let part): part; case .old, .notMeasured: 0 } }
    }
    public enum Tone: Sendable { case fine, warn, muted }
    public struct Row: Equatable, Sendable {
        public let sign: Sign, name, under: String
        public var bar: Bar?, value: String?, state: String?, tone = Tone.muted, button: Button?
        func with(under: String) -> Row { Row(sign: sign, name: name, under: under, bar: bar, value: value, state: state, tone: tone, button: button) }
        /// For VoiceOver: the bar in words too.
        public var words: String {
            let share = if case .level(let part)? = bar, part > 0 { "\(UseReport.percent(part * 100)) of all" } else { "" }
            return [name, under, share, value ?? (bar == .notMeasured ? "Not measured" : ""), state ?? ""].filter { !$0.isEmpty }.joined(separator: ", ")
        }
    }
    public struct Group: Equatable, Sendable {
        public let title: String
        public var detail = "", rows: [Row] = [], note: String?, chart: Chart?
        /// The other Mac that it is about. Two Macs can have the same name, so the words are not enough for the id.
        var node = ""
        public var id: String { "\(title), \(detail), \(node)" }
    }
    /// The line above the groups, amber for a broken read. Or a card with the verdict.
    public struct Line: Equatable, Sendable {
        public var isBroken = false
        public let lead: String
        public var text = "", button: Button?
    }
    public private(set) var subtitle = "Not read yet"
    public private(set) var line: Line?, verdict: Line?, groups: [Group] = []
    public private(set) var hasNoHelper = false, isOld = false
    /// In and out together. Nil: they were not measured.
    private var macData: Double?

    public static func of(_ part: Part, span: Span = .day, home: ThingsHome, nodes: NodeJobs? = nil, told: ThingsTold = ThingsTold(), catalog: SignCatalog, now: Date) -> UseReport {
        var page = UseReport()
        let others = UseOther.all(nodes, home, told: told, now: now)
        // The numbers of another Mac do not wait for those of this one.
        if part == .use, let picked = nodes?.other {
            let other = others.first { $0.node.id == picked.id }
            page.subtitle = other?.subtitle(span, now: now) ?? "Nothing is measured there"
            page.groups = [other.map { page.programs($0, span, catalog, now) } ?? Group(title: jobs, detail: picked.name, rows: [missing(picked.name, "No reader there yet")])]
            return page
        }
        let span = notYet(span, part, home) == nil ? span : .day
        // To open this page is to ask: `use` reads only what Mini Host wrote itself, so it needs no Look Around before.
        let state = PageState.of(needs: PageState.reportsNeeds, home: home, asked: true, now: now), reason = home.reason(PageState.reportsNeeds)
        page.line = measuring(home.sampling)
        switch state {
        case .noHelper: page.hasNoHelper = true
        case .invite: page.line = Line(lead: "Mini Host has not read the use of this Mac yet.", button: Button(title: "Look Around", press: .look))
        case .firstScan: (page.subtitle, page.line) = ("Looking...", Line(lead: "Looking...", button: Button(title: "Stop", press: .stop)))
        case .noAnswer: page.line = Line(isBroken: true, lead: "Mini Host could not read the use of this Mac.", text: UseDay.clean(reason, most: 300), button: Button(title: "Try Again", press: .look))
        case .old(let at, let isReading):
            let iso = ISO8601DateFormatter().string(from: at)
            page.isOld = true
            page.fill(part, span, home, catalog, now)
            page.add(nodes?.picked == nil || part == .network ? others : [], part, span, catalog, now)
            page.subtitle = "\(others.isEmpty || ![.network, .use].contains(part) ? "All of this" : "This Mac") is from the \(span == .day ? "24 hours" : span.rawValue) to \(HumanNaming.dayOrTime(iso, now: now)), \(HumanNaming.ago(iso, now: now).replacingOccurrences(of: "ago", with: "old"))"
            let button = isReading ? Button(title: "Stop", press: .stop) : Button(title: "Look Again", press: .look)
            page.line = Line(isBroken: !reason.isEmpty, lead: isReading ? "Mini Host looks again now." : reason.isEmpty ? "Mini Host did not look since then." : "Mini Host could not look again.", text: UseDay.clean(reason, most: 300), button: button)
        // With one reader no other one can fail beside it, and only Home asks which machines are there.
        case .fresh, .partial, .onlyThisMac:
            page.fill(part, span, home, catalog, now)
            page.add(nodes?.picked == nil || part == .network ? others : [], part, span, catalog, now)
        }
        // This Mac has no numbers at all, and the others can have some.
        if page.groups.isEmpty, !page.hasNoHelper { page.add(nodes?.picked == nil || part == .network ? others : [], part, span, catalog, now) }
        return page
    }
    /// The page Activity: every part of the report, one below the other. A part that has no numbers for the picked time says which time it shows.
    public static func activity(span: Span = .day, home: ThingsHome, nodes: NodeJobs? = nil, told: ThingsTold = ThingsTold(), catalog: SignCatalog, now: Date) -> UseReport {
        var page = of(.summary, span: span, home: home, nodes: nodes, told: told, catalog: catalog, now: now)
        guard !page.hasNoHelper, !page.groups.isEmpty else { return page }
        for part in [Part.network, .use, .protection] {
            let isOther = part != .protection && span != .day && notYet(span, part, home, nodes) != nil
            for var group in of(part, span: span, home: home, nodes: nodes, told: told, catalog: catalog, now: now).groups where !page.groups.contains(where: { $0.id == group.id }) {
                if isOther { group.detail = [group.detail, "the last 24 hours"].filter { !$0.isEmpty }.joined(separator: ", ") }
                page.groups.append(group)
            }
        }
        // First what has numbers, then what nobody measures, and last why there is a gap.
        func place(_ group: Group) -> Int { group.title == gap ? 2 : group.chart == nil && !group.rows.isEmpty && group.rows.allSatisfy { $0.bar == .notMeasured } ? 1 : 0 }
        page.groups = (0 ... 2).flatMap { at in page.groups.filter { place($0) == at } }
        return page
    }
    private static let gap = "Why there is a gap"
    /// Nil when samples come. A state of the page that has a line of its own is more important.
    private static func measuring(_ sampling: UseSampling) -> Line? {
        if !sampling.isOn { return Line(lead: "Mini Host does not measure now.", text: "Turn on \"\(MeasuredUse.title)\" in Settings.") }
        if !sampling.isAsked { return Line(lead: "Mini Host does not measure yet.", text: "It starts when you press Look Around on Home.") }
        return sampling.trouble.map { Line(isBroken: true, lead: "Mini Host could not measure three times in a row.", text: UseDay.clean($0, most: 300)) }
    }
    private mutating func fill(_ part: Part, _ span: Span, _ home: ThingsHome, _ catalog: SignCatalog, _ now: Date) {
        guard let day = UseDay(home, catalog) else { return }
        // Only this Mac counts here. The board of the week says "Through the router", and nobody reads that one yet.
        if span == .week, let week = UseWeek(home) {
            (subtitle, line) = (week.subtitle, line ?? week.line)
            if part == .network { return groups = [byMachine(thisMac(day, week.into, week.out, week.sum))] }
            groups = [Group(title: "Through \(day.mac)", detail: week.sum, chart: week.chart),
                      Group(title: "Who used the most", detail: "\(day.mac), \(week.isFirst ? "since \(week.since)" : "the last 7 days")", rows: rows(day, ["network_in", "network_out"], "Network data", of: "week", all: (week.into + week.out, false), most: 4))]
            return
        }
        if span == .month { return fillMonth(part, day, home) }
        let net = ["network_in", "network_out"], cpu = ["cpu_time"], gpu = ["gpu_time"]
        // Only the counters of the open part count: another one says nothing about these sums.
        let mine = part == .use ? cpu + gpu : part == .protection ? net + cpu + gpu : net, percent = day.percent(mine)
        let head = percent == nil ? "Nothing was measured" : mine.contains { day.total([$0]) == nil } ? "Not all of it was measured" : "Measured \(Self.percent(percent ?? 0)) of the day"
        subtitle = "The last 24 hours, to \(HumanNaming.dayOrTime(day.at, now: now)). \(head)"
        if part == .protection { return protection(day, home, now) }
        if day.percent(net + cpu + gpu) == nil { return notMeasured(day, home.sampling) }
        let isShort = percent.map { $0 < 80 } == true
        if let percent, isShort { verdict = Line(lead: "\(percent < 1 ? "Less than 1%" : "Only \(Self.percent(percent))") of the day was measured.", text: "So the sums are too small, nobody knows by how much.") }
        switch part {
        case .summary:
            // The reason and the dashed line say it.
            let router = Row(sign: .unknown, name: "The internet of your home", under: "Only the router counts it, and nobody reads the router yet", bar: .notMeasured)
            groups = [Group(title: "Through the router", rows: [router]), Group(title: "Who used the most", detail: "\(day.mac), \(Self.together)", rows: rows(day, net, "Network data", most: 4))]
            if isShort {
                let holes = day.holes
                if !holes.isEmpty { groups.append(Group(title: Self.gap, detail: holes.count == 1 ? "1 time" : "\(holes.count) times", rows: Array(holes.prefix(5)))) }
            }
        case .network:
            let isTooLittle = day.total(net)?.used == 0 && (percent ?? 0) < 1
            var mac = Self.missing("Network data", isTooLittle ? Self.tooLittle : day.why("Network data"))
            if !isTooLittle, let into = day.total(["network_in"]), let out = day.total(["network_out"]) { mac = thisMac(day, into.used, out.used, "\(Self.data(into.used)) in, \(Self.data(out.used)) out") }
            groups = [byMachine(mac)]
        case .use, .protection:
            let isGuess = day.total(gpu)?.isGuess == true
            groups = [
                Self.power,
                Group(title: Self.jobs, detail: "\(day.mac), processor time", rows: rows(day, cpu, "Processor time", most: 5)),
                Group(title: "GPU", detail: isGuess ? "\(day.mac), a guess" : day.mac, rows: rows(day, gpu, "GPU time", most: 3)),
            ]
        }
    }
    private static let power = Group(title: "Costs a lot, hardly used", rows: [missing("Power and price of your machines", "No meter and no bill is read here")])
    private static let jobs = "Jobs and programs"
    /// The other Macs below this one. Each has its own numbers.
    private mutating func add(_ others: [UseOther], _ part: Part, _ span: Span, _ catalog: SignCatalog, _ now: Date) {
        guard !others.isEmpty else { return }
        if part == .use {
            let at = groups.lastIndex { $0.title == Self.jobs }.map { $0 + 1 } ?? groups.count
            groups.insert(contentsOf: others.map { programs($0, span, catalog, now) }, at: at)
        } else if part == .network {
            let data = others.map { other -> Double? in other.range(span).flatMap { UseOther.data($0) } }
            // A bar shows how much a Mac used next to the one that used the most, and not a part of a sum.
            let isOld = isOld, most = max(([macData] + data).compactMap { $0 }.max() ?? 0, 1), bar = { (used: Double) in isOld ? Bar.old : .change(used / most) }
            let rows = zip(others, data).map { other, used -> Row in
                if let nothing = other.nothing { return nothing }
                guard let used, let range = other.range(span), let into = range.into, let out = range.out else { return Row(sign: .device(other.sign), name: other.node.name, under: other.range(span)?.into == nil ? "Its network data was not measured" : Self.tooLittle, bar: .notMeasured, value: "Not measured") }
                let words = "\(Self.data(into.used)) in, \(Self.data(out.used)) out. \(other.measured([into, out], span, isOld: isOld, now: now))"
                return Row(sign: .device(other.sign), name: other.node.name, under: words, bar: bar(used), value: Self.data(used))
            }
            guard let at = groups.firstIndex(where: { $0.title == Self.machines }) else { return groups.append(Group(title: Self.machines, detail: Self.together, rows: rows)) }
            if let macData { groups[at].rows[0].bar = bar(macData) }
            groups[at].rows.insert(contentsOf: rows, at: 1)
        }
    }
    private func programs(_ other: UseOther, _ span: Span, _ catalog: SignCatalog, _ now: Date) -> Group {
        var group = its(other, span, catalog, now)
        group.node = other.node.id
        return group
    }
    private func its(_ other: UseOther, _ span: Span, _ catalog: SignCatalog, _ now: Date) -> Group {
        if let nothing = other.nothing { return Group(title: Self.jobs, detail: "\(other.node.name), processor time", rows: [nothing]) }
        guard let range = other.range(span), let cpu = range.cpu else { return Group(title: Self.jobs, detail: "\(other.node.name), processor time", rows: [Self.missing("Processor time", "Nobody measured it there")]) }
        let used = range.programs.map { (UseDay.title($0.name, catalog), $0.cpu / 1000) }
        return Group(title: Self.jobs, detail: "\(other.node.name), processor time", rows: most(used, of: cpu.used / 1000, 5, Self.time), note: other.measured([cpu], span, isOld: isOld, now: now) + ".")
    }
    private static let machines = "By machine"
    private static let together = "home and internet together, counted for each program"
    private mutating func thisMac(_ day: UseDay, _ into: Double, _ out: Double, _ sum: String) -> Row {
        macData = into + out
        return Row(sign: .thisMac, name: day.mac, under: sum, bar: isOld ? .old : .level(into + out > 0 ? 1 : 0), value: Self.data(into + out))
    }
    private func byMachine(_ mac: Row) -> Group {
        Group(title: Self.machines, detail: Self.together, rows: [mac, Self.missing("Your other machines", "No reader there yet")], note: "A network card cannot tell home from internet. Only the router counts the internet alone.")
    }
    private mutating func fillMonth(_ part: Part, _ day: UseDay, _ home: ThingsHome) {
        guard let month = UseMonth(home) else { return }
        if part == .use {
            let percent = UseMonth.percent(home, ["cpu_time"])
            subtitle = month.subtitle(percent)
            if month.isFull, let percent, percent < UseMonth.inPart { verdict = Line(lead: "Only \(Self.percent(percent)) of the month was measured.", text: "So the sums are too small, nobody knows by how much.") }
            let page = self, list = { (counter: String, name: String, most: Int) -> [Row] in
                guard let all = UseMonth.sum(home, counter) else { return [Self.missing(name, "Nobody measured it in this month")] }
                return page.most(day.programs.compactMap { one in UseDay.number(one.fact("\(counter)_month")).map { (day.title(one), $0.used) } }, of: all.used, most) { (all.isGuess ? "about " : "") + Self.time($0) }
            }
            groups = [Self.power, Group(title: Self.jobs, detail: "\(day.mac), processor time", rows: list("cpu_time", "Processor time", 5)), Group(title: "GPU", detail: "\(day.mac), a guess", rows: list("gpu_time", "GPU time", 3))]
            return
        }
        subtitle = month.subtitle(month.percent)
        if part == .network { return groups = [byMachine(thisMac(day, month.into, month.out, month.sum))] }
        (line, verdict) = (line ?? month.line, month.verdict(day.title))
        // Two processes with one proper name are one row, as on the other pages.
        let each = Dictionary(month.programs.map { (day.title($0.name), (now: $0.used, was: $0.before)) }) { one, more in (one.now + more.now, one.was.map { $0 + (more.was ?? 0) }) }
        groups = [Group(title: "Through \(day.mac)", detail: month.sum, note: month.note, chart: month.chart)]
        let changes = each.compactMap { name, used in used.was.map { was in (name: name, now: used.now, was: was, more: Self.shown(used.now) - Self.shown(was)) } }.filter { abs($0.more) >= 1e6 }
        guard month.tellsPrograms else { return }
        guard !changes.isEmpty else {
            let detail = "\(day.mac), \(month.isFull ? "the last \(UseMonth.long) days" : "since \(month.since)")"
            return groups.append(Group(title: "Who used the most", detail: detail, rows: most(each.map { ($0.key, $0.value.now) }, of: month.into + month.out, 4, Self.data)))
        }
        // The four largest changes, and the one that uses the most stands first.
        let first = changes.sorted { (abs($1.more), $0.name) < (abs($0.more), $1.name) }.prefix(4), largest = abs(first[0].more)
        groups.append(Group(title: "What changed", detail: "against the month before", rows: first.sorted { ($1.now, $0.name) < ($0.now, $1.name) }.map {
            Row(sign: .program, name: $0.name, under: "\(Self.data($0.now)), it was \(Self.data($0.was))", bar: isOld ? .old : .change(abs($0.more) / largest), value: "\($0.more < 0 ? "-" : "+")\(Self.data(abs($0.more)))")
        }))
    }
    /// A number as the page writes it, so that "342 GB, it was 210 GB" is "+132 GB" and never 133.
    private static func shown(_ bytes: Double) -> Double { bytes >= 9.95e9 ? (bytes / 1e9).rounded() * 1e9 : bytes }
    /// The programs of a month that used the most. Only the first ones have a number of their own, so the last row is all that is left.
    private func most(_ used: [(String, Double)], of all: Double, _ most: Int, _ words: @escaping (Double) -> String) -> [Row] {
        let first = Dictionary(used, uniquingKeysWith: +).filter { $0.value > 0 }.sorted { ($1.value, $0.key) < ($0.value, $1.key) }.prefix(most)
        let whole = max(all, first.map(\.value).reduce(0, +), 1), rest = whole - first.map(\.value).reduce(0, +)
        let row = { (sign: Sign, name: String, used: Double) in Row(sign: sign, name: name, under: "", bar: self.isOld ? .old : .level(used / whole), value: words(used)) }
        if first.isEmpty, all <= 0 { return [Row(sign: .none, name: "No program used it", under: "", bar: isOld ? .old : .level(0), value: words(0))] }
        return first.map { row(.program, $0.key, $0.value) } + (rest / whole >= 0.001 ? [row(.none, "All other programs", rest)] : [])
    }
    /// The programs that used the most of these counters together, and one row for the rest. All are of this Mac, and the heading names it.
    private func rows(_ day: UseDay, _ counters: [String], _ name: String, of span: String = "day", all: (used: Double, isGuess: Bool)? = nil, most: Int) -> [Row] {
        guard let all = all ?? day.total(counters) else { return [Self.missing(name, day.why(name))] }
        let words = { (used: Double) in
            let text = counters.count == 1 ? Self.time(used) : Self.data(used)
            return all.isGuess ? "about " + text.replacingOccurrences(of: "under 1", with: "0-1") : text
        }
        let each = day.programs.map { (program: Thing) in (day.title(program), counters.compactMap { UseDay.number(program.fact("\($0)_\(span)"))?.used }.reduce(0, +)) } + counters.flatMap { day.others($0, of: span) }
        // "ollama" and "ollama-app" are one program, so they are one row.
        let used = Dictionary(each, uniquingKeysWith: +).map { (name: $0.key, used: $0.value) }.filter { $0.used > 0 }.sorted { ($1.used, $0.name) < ($0.used, $1.name) }
        // The programs together can say more than the sum. Then their sum is all, so that no two have 100%.
        let whole = max(all.used, used.map(\.used).reduce(0, +), 1), bar = { (used: Double) in isOld ? Bar.old : .level(used / whole) }
        if used.isEmpty {
            if all.used == 0, (day.percent(counters) ?? 0) < 1 { return [Self.missing(name, Self.tooLittle)] }
            return [Row(sign: .none, name: all.used > 0 ? "Programs without a name here" : "No program used it", under: "", bar: bar(all.used), value: words(all.used))]
        }
        // One more row takes the place of "1 more program".
        let shown = used.prefix(used.count == most + 1 ? most + 1 : most), rest = used.dropFirst(shown.count).map(\.used)
        return shown.map { Row(sign: .program, name: $0.name, under: "", bar: bar($0.used), value: words($0.used)) }
            + (rest.isEmpty ? [] : [Row(sign: .none, name: "\(rest.count) more programs", under: "", bar: bar(rest.reduce(0, +)), value: words(rest.reduce(0, +)))])
    }
    private mutating func notMeasured(_ day: UseDay, _ sampling: UseSampling) {
        let start = Line(lead: "Mini Host measures from now on.", text: "The first numbers come with the second sample, about \(Int(sampling.every / 60)) minutes after the first.")
        verdict = line == nil && !sampling.hasFailed ? start : Line(lead: "Three things are not measured yet.", text: Self.stay)
        let rows = ["Processor time", "GPU time", "Network data"].map { Row(sign: .unknown, name: "\($0) of each program", under: day.why($0), state: "Not measured") }
        groups = [Group(title: "Not measured", detail: "3", rows: rows)]
    }
    /// The firewall comes from `ports`. Without a fresh answer it is not on and not off.
    private mutating func protection(_ day: UseDay, _ home: ThingsHome, _ now: Date) {
        var open = "an address of your home"
        if case .found(let sites) = home.list("site", from: .ports), let site = sites.first(where: { $0.fact("reach")?.reading == .guess(.text("internet")) }) { open = "https://\(UseDay.clean(site.name))" }
        let outside = Press.says("Turn off Wi-Fi on a phone and open \(open). When a page opens, a stranger can open it too. Mini Host asks no outside service.")
        let never = Group(title: "Not measured", detail: "3", rows: [
            Row(sign: .unknown, name: "What \(day.mac) blocked", under: "macOS keeps this number for the administrator. Little Snitch can give it", state: "Not measured"),
            Row(sign: .unknown, name: "If a stranger can come in", under: "Nothing inside your home can prove it. It takes a try from outside", button: Button(title: "Try from Outside...", press: outside)),
            Row(sign: .unknown, name: "GPU memory of each program on a Mac", under: "macOS gives only the time. There is nothing to connect", state: "Not possible"),
        ])
        guard case .found(let walls) = home.list("firewall", from: .ports), case .sure(.bool(let isOn))? = walls.first?.fact("on")?.reading, home.tracks[.ports]?.isGood(now: now) == true else {
            verdict = Line(lead: "Three things cannot be measured here.", text: Self.stay)
            return groups = [never, Group(title: "What takes its place", rows: [Row(sign: .none, name: "The firewall is on or off", under: "Read from macOS, for this Mac", state: "Not read now")])]
        }
        var wall = Row(sign: .thisMac, name: day.mac, under: "The macOS firewall is \(isOn ? "on" : "off")", state: isOn ? "On" : "Off", tone: isOn ? .fine : .warn)
        if !isOn { wall.button = Button(title: "Show How", press: .says("Open System Settings, Network, Firewall, and turn it on. Mini Host changes nothing by itself.")) }
        groups = [Group(title: "Firewall", detail: "\(isOn ? 1 : 0) of 1 that can be read is on", rows: [wall]), never]
    }
    private static let tooLittle = "Too little was measured to tell", stay = "They stay on this page, so that a missing number is never read as a zero."
    private static func missing(_ name: String, _ under: String) -> Row { Row(sign: .unknown, name: name, under: under, bar: .notMeasured, value: "Not measured") }
    static func form(_ format: String) -> DateFormatter {
        let form = DateFormatter()
        (form.locale, form.dateFormat) = (Locale(identifier: "en_US_POSIX"), format)
        return form
    }
    /// Never rounded up, so 100% is all of the day. Only something that was measured has a part, so it is never 0%.
    static func percent(_ value: Double) -> String { value < 1 ? "less than 1%" : "\(Int(value))%" }
    static func time(_ seconds: Double) -> String {
        if seconds >= 3600 { return "\(short(seconds / 3600)) h" }
        return seconds >= 60 ? "\(Int(seconds / 60)) min" : seconds > 0 ? "under 1 min" : "0 min"
    }
    static func data(_ bytes: Double) -> String {
        if bytes >= 999.5e6 { return "\(short(bytes / 1e9)) GB" }
        return bytes >= 1e6 ? "\(Int((bytes / 1e6).rounded())) MB" : bytes > 0 ? "under 1 MB" : "0 MB"
    }
    private static func short(_ value: Double) -> String {
        if value >= 999.5 { return "\(Int(value.rounded()) / 1000),\(String(format: "%03d", Int(value.rounded()) % 1000))" }
        return String(format: value < 9.95 ? "%.1f" : "%.0f", value).replacingOccurrences(of: ".0", with: "")
    }
}

/// What the answer of `use` says about the last 24 hours.
struct UseDay {
    let at: String, programs: [Thing], mac: String
    private let day: Thing?, ranges: [Thing], gaps: [ThingGap], catalog: SignCatalog

    init?(_ home: ThingsHome, _ catalog: SignCatalog) {
        guard let answer = home.answers[.use] else { return nil }
        (at, gaps, day) = (answer.at, answer.gaps, answer.things.first { $0.id == "use:day" })
        (programs, ranges) = (answer.things.filter { $0.kind == "program" }, answer.things.filter { $0.kind == "use" })
        mac = home.macName ?? "This Mac"
        self.catalog = catalog
    }
    /// The proper name when the catalog knows the program, else its own.
    func title(_ program: Thing) -> String { title(program.name) }
    func title(_ name: String) -> String { Self.title(name, catalog) }
    static func title(_ name: String, _ catalog: SignCatalog) -> String { let own = clean(name); return catalog.title(ofProgram: own) ?? HumanNaming.programTitle(own) }
    /// The programs that used the least have no box of their own. They stand in one list, each with its name and its number.
    func others(_ counter: String, of span: String) -> [(String, Double)] {
        let all: [JSONValue]
        switch ranges.first(where: { $0.id == "use:\(span)" })?.fact("\(counter)_others")?.reading {
        case .sure(.list(let list)), .guess(.list(let list)): all = list
        default: return []
        }
        return all.compactMap { if case .list(let pair) = $0, pair.count == 2, case .text(let name) = pair[0], case .number(let used) = pair[1] { (title(name), used) } else { nil } }
    }
    /// Of the counter that was measured least. Nil: none was.
    func percent(_ counters: [String]) -> Double? { counters.compactMap { Self.number(day?.fact("\($0)_measured"))?.used }.min() }
    static func number(_ fact: ThingFact?) -> (used: Double, isGuess: Bool)? {
        switch fact?.reading {
        case .sure(.number(let value)): return (value, false)
        case .guess(.number(let value)): return (value, true)
        default: return nil
        }
    }
    /// Nil when one of them was not measured: a sum of the others would be too small without a word.
    func total(_ counters: [String]) -> (used: Double, isGuess: Bool)? {
        let all = counters.compactMap { Self.number(day?.fact($0)) }
        return all.count == counters.count ? (all.map(\.used).reduce(0, +), all.contains(where: \.isGuess)) : nil
    }
    /// One gap can be of many counters: "Processor time, GPU time in the last day". Or of all: "Use in the last day".
    var ofTheDay: [ThingGap] { gaps.filter { $0.what.hasSuffix(" in the last day") } }
    func why(_ counter: String) -> String {
        guard let gap = ofTheDay.first(where: { $0.what.contains(counter) }) ?? ofTheDay.first(where: { $0.what.hasPrefix("Use ") }) else { return "Nobody said why" }
        return Self.sentence(gap.why) + (gap.right.flatMap { $0.contains("`") ? nil : ". \(Self.clean($0, most: 200))" } ?? "")
    }
    private static func sentence(_ text: String) -> String { let text = clean(text, most: 200); return text.prefix(1).uppercased() + text.dropFirst() }
    /// The words of others without what nobody sees: control bytes, line ends and marks that turn the text around.
    static func clean(_ text: String, most: Int = 64) -> String {
        let seen = String(String.UnicodeScalarView(text.unicodeScalars.filter { ![.control, .format, .lineSeparator, .paragraphSeparator].contains($0.properties.generalCategory) }))
        return seen.count > most ? seen.prefix(most) + "..." : seen
    }
    /// The times without a sample. The last hour tells its part of a longer one again, from the start of the hour.
    var holes: [UseReport.Row] {
        let hour = JobRunFormatting.parseDate(at).map { UseReport.form("d MMM HH:mm").string(from: $0 - 3600) }
        let all = gaps.map { ($0, $0.what.components(separatedBy: " from "), $0.what.components(separatedBy: " to ").last ?? "") }.filter { $0.1.count == 2 }
        return all.filter { one in !(one.1[1].hasPrefix(hour ?? "-") && all.contains { $0.2 == one.2 && $0.0 != one.0 }) }.map { gap, halves, _ in
            let isAll = ["Processor time", "Network data", "GPU time"].allSatisfy(halves[0].contains)
            return UseReport.Row(sign: .none, name: Self.clean(halves[1]), under: (isAll ? "" : "\(Self.clean(halves[0], most: 200)): ") + Self.sentence(gap.why), state: "Not measured")
        }
    }
}
