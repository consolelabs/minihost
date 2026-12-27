import Foundation

/// The last 30 days of Reports. The board is WideReportMonth.
///
/// The rule for "usual": a day is odd when more than 5 GB came in or went out, and that is more than three times the middle value of the
/// other days. A day counts for the middle value when at least 3 hours of it were measured and it is over, because a laptop sleeps. With fewer than 7 such days
/// nothing is called usual or odd. More than 3 odd days are no usual month.
struct UseMonth {
    struct Day { let date: Date; let into, out: Double?; let measured: Double }
    struct Odd: Equatable { let date: Date, isOut: Bool, used, usual: Double }
    static let times = 3.0, least = 5e9, needed = 7, enough = 12.5, inPart = 80.0, long = 30, patience = 30
    /// From the oldest to today, by the clock of the Mac that measured.
    let days: [Day]
    let first: Date, watched: Int
    /// How much of the 30 days was measured, in percent, from the counted time.
    let percent: Double?
    /// What each program used, in and out together, and in the 30 days before when enough of them was measured.
    let programs: [(name: String, used: Double, before: Double?)]
    let odd: [Odd]
    /// A day had more than three times the usual, but too little to be odd.
    let hasSmallPeak: Bool
    /// Days that can say what is usual.
    let good: Int
    /// False: an older helper, which does not tell the programs of a month. An empty list of a new one says that no program used it.
    let tellsPrograms: Bool
    /// In and out of a day come with its second sample. Half an hour after midnight that is late, and then today was not measured.
    private let isLate: Bool
    private let tops: [String: (name: String, used: Double)], disk: (from: Date, more: Double)?
    private var today: Date { days[days.count - 1].date }

    static func isThere(_ home: ThingsHome, _ counter: String = "network_in") -> Bool { !list(month(home), "\(counter)_days").isEmpty }
    private static func month(_ home: ThingsHome) -> Thing? { home.answers[.use]?.things.first { $0.id == "use:month" } }
    private static func list(_ thing: Thing?, _ name: String) -> [[String: JSONValue]] {
        guard case .list(let all)? = thing?.fact(name)?.value else { return [] }
        return all.compactMap { if case .object(let one) = $0 { one } else { nil } }
    }

    init?(_ home: ThingsHome) {
        guard let answer = home.answers[.use], let today = UseWeek.day(answer.at), let month = Self.month(home) else { return nil }
        let text = { (value: JSONValue?) -> String in if case .text(let text)? = value { text } else { "" } }
        let number = { (value: JSONValue?) -> Double? in if case .number(let number)? = value { number } else { nil } }
        let read = { (name: String) in Dictionary(Self.list(month, name).map { (text($0["day"]), $0) }, uniquingKeysWith: { $1 }) }
        let into = read("network_in_days"), out = read("network_out_days")
        let days = (0 ..< Self.long).reversed().map { (back: Int) -> Day in
            let date = today - Double(back) * 86400, key = UseWeek.text(date, "yyyy-MM-dd")
            return Day(date: date, into: number(into[key]?["used"]), out: number(out[key]?["used"]), measured: [into[key], out[key]].compactMap { number($0?["measured"]) }.min() ?? 0)
        }
        // Use of each part needs no network data.
        let cpu = read("cpu_time_days")
        guard let oldest = days.first(where: { $0.into != nil || $0.out != nil || cpu[UseWeek.text($0.date, "yyyy-MM-dd")] != nil })?.date else { return nil }
        self.days = days
        tellsPrograms = month.fact("network_programs") != nil
        isLate = Self.minutes(answer.at).map { $0 > Self.patience } == true
        first = min(oldest, answer.things.first { $0.id == "use:week" }?.text("first_sample").flatMap(UseWeek.day) ?? oldest)
        watched = Int((today.timeIntervalSince(first) / 86400).rounded()) + 1
        percent = Self.percent(month, ["network_in", "network_out"])
        let isFair = [percent, UseDay.number(month.fact("network_before_measured"))?.used].allSatisfy { ($0 ?? 0) >= Self.inPart }
        programs = Self.list(month, "network_programs").map { (text($0["program"]), number($0["used"]) ?? 0, isFair ? number($0["before"]) : nil) }
        var tops: [String: (String, Double)] = [:]
        for (name, way) in [("network_in_top", "in"), ("network_out_top", "out")] {
            for one in Self.list(month, name) { tops["\(text(one["day"])) \(way)"] = (text(one["program"]), number(one["used"]) ?? 0) }
        }
        self.tops = tops
        // Today is not over, so it says nothing about the others. But it can be odd already.
        let over = days.dropLast().filter { $0.measured >= Self.enough }
        good = over.count
        let peaks = good < Self.needed ? [] : days.flatMap { (day: Day) -> [Odd] in
            [(true, \Day.out), (false, \Day.into)].compactMap { isOut, way in
                let others = over.filter { $0.date != day.date }.compactMap { $0[keyPath: way] }.sorted()
                guard let used = day[keyPath: way], !others.isEmpty else { return nil }
                let usual = (others[(others.count - 1) / 2] + others[others.count / 2]) / 2
                return used > Self.times * usual ? Odd(date: day.date, isOut: isOut, used: used, usual: usual) : nil
            }
        }
        odd = peaks.filter { $0.used > Self.least }
        hasSmallPeak = peaks.count > odd.count
        let levels = Self.list(answer.things.first { $0.id == "volume:/System/Volumes/Data" }, "disk_days")
        disk = levels.first.flatMap { one in
            guard let from = UseWeek.day(text(one["day"])), let was = number(one["used"]), let now = number(levels.last?["used"]), now - was >= 1e9 else { return nil }
            return (from, now - was)
        }
    }
    /// Of the counter that was measured least, in percent of the 30 days.
    static func percent(_ month: Thing?, _ counters: [String]) -> Double? { counters.compactMap { UseDay.number(month?.fact("\($0)_measured"))?.used }.min() }
    static func percent(_ home: ThingsHome, _ counters: [String]) -> Double? { percent(month(home), counters) }
    /// What all programs used of one counter, also those that have no box.
    static func sum(_ home: ThingsHome, _ counter: String) -> (used: Double, isGuess: Bool)? {
        guard isThere(home, counter) else { return nil }
        let used = list(month(home), "\(counter)_days").compactMap { if case .number(let used)? = $0["used"] { used } else { nil } }
        let isGuess = if case .guess? = month(home)?.fact("\(counter)_days")?.reading { true } else { false }
        return (used.reduce(0, +), isGuess)
    }

    var into: Double { days.compactMap(\.into).reduce(0, +) }
    var out: Double { days.compactMap(\.out).reduce(0, +) }
    var isFull: Bool { watched >= Self.long }
    private var seen: [Day] { days.filter { $0.date >= first } }
    /// Today only when its first sample is late.
    private var empty: Int { (isLate ? seen : seen.dropLast()).filter { $0.into == nil && $0.out == nil }.count }
    /// Since midnight, by the clock of the Mac that measured: "2026-12-23T07:50:00+01:00" is 470.
    private static func minutes(_ at: String) -> Int? {
        let clock = at.dropFirst(11).prefix(5).split(separator: ":").compactMap { Int($0) }
        return clock.count == 2 ? clock[0] * 60 + clock[1] : nil
    }
    /// The first day and today are always a part of a day, so they are not counted.
    private var parts: Int { seen.dropLast().filter { $0.date != first && ($0.into != nil || $0.out != nil) && $0.measured < Self.inPart }.count }
    var sum: String { "\(empty + parts > 0 ? "at least " : "")\(UseReport.data(into)) in, \(UseReport.data(out)) out" }
    /// "24 November to 23 December. Measured 97% of the month".
    func subtitle(_ percent: Double?) -> String {
        // Nil: an older helper does not tell it, so nobody says it here.
        let part = isFull ? percent.map { "Measured \(UseReport.percent($0)) of the month" } : watched == 1 ? "The first day" : "The first \(watched) days"
        return UseWeek.dates(max(first, days[0].date), today) + (part.map { ". \($0)" } ?? "")
    }
    var since: String { UseWeek.text(first, UseWeek.text(first, "yyyy") == UseWeek.text(today, "yyyy") ? "d MMMM" : "d MMMM yyyy") }
    var line: UseReport.Line? {
        good >= Self.needed ? nil : .init(lead: "Mini Host measures since \(since).", text: "It can say what is usual after \(Self.needed) measured days, and it has \(good). Until then it only counts.")
    }
    func verdict(_ title: (String) -> String) -> UseReport.Line? {
        guard good >= Self.needed else { return nil }
        let count = Set(odd.map(\.date)).count, month = isFull ? "month" : "month so far", isShort = isFull && (percent ?? 100) < Self.inPart
        let lead = switch count {
        case 0: "A usual \(month)\(isShort ? ", as far as it was measured" : "")."
        case 1: "A usual \(month), with one odd day."
        case 2, 3: "A usual \(month), with \(Machine.count(count)) odd days."
        default: "A \(month) with \(count) odd days."
        }
        var text = [odd.max { $0.used < $1.used }.map { says($0, title) } ?? "No day had more than three times the usual\(hasSmallPeak ? ", except small ones below \(UseReport.data(Self.least))" : "")."]
        if isShort { text.append("\(empty == 0 ? "Some hours" : HomeWords.many(empty, "day", "days")) \(empty == 1 ? "has" : "have") no numbers, so the sums are too small.") }
        if let disk { text.append("The inside disk filled by \(UseReport.data(disk.more))\(disk.from > days[0].date ? " since \(UseWeek.text(disk.from, "d MMMM"))" : "").") }
        return .init(lead: lead, text: text.joined(separator: " "))
    }
    /// The program is named as the one that did it only when nearly all of the day was its own.
    private func says(_ odd: Odd, _ title: (String) -> String) -> String {
        let often = odd.usual > 0 ? odd.used / odd.usual : .infinity
        let much = "\(UseWeek.text(odd.date, "d MMMM")), \(often < 100 ? "\(Machine.count(Int(often))) times" : "far more than") the usual."
        let top = tops["\(UseWeek.text(odd.date, "yyyy-MM-dd")) \(odd.isOut ? "out" : "in")"], part = (top?.used ?? 0) / odd.used
        if let top, part >= 0.9, top.used > Self.least, top.used / odd.usual >= often.rounded(.down) {
            return "\(title(top.name)) \(odd.isOut ? "sent" : "got") \(UseReport.data(top.used)) \(odd.isOut ? "out" : "in") on \(much)"
        }
        return "\(UseReport.data(odd.used)) \(odd.isOut ? "went out" : "came in") on \(much)" + (top.map { part >= 0.5 ? " \(title($0.name)) \(odd.isOut ? "sent" : "got") \(UseReport.data($0.used)) of it." : "" } ?? "")
    }
    var note: String? {
        let count = { (days: Int) in HomeWords.many(days, "day", "days") }, was = { $0 == 1 ? "was" : "were" }
        let gone = empty > 0 ? "\(count(empty)) \(was(empty)) not measured" : nil, part = parts > 0 ? "\(count(parts)) \(was(parts)) measured only in part" : nil
        let text = [gone, part].compactMap { $0 }.joined(separator: ", ")
        return text.isEmpty ? nil : text + "."
    }
    var chart: UseReport.Chart {
        let ends = days.indices.map { days[$0].date == today }
        return UseWeek.chart(zip(days.indices, days).map { index, day in
            let name = UseWeek.text(day.date, "d MMM"), isPart = (day.into != nil || day.out != nil) && day.measured < Self.inPart
            let part = ends[index] ? " so far" : isPart ? ", measured only \(UseReport.percent(day.measured))" : ""
            return (name, index % 7 == 0 ? name : "", day.into, day.out, part, odd.contains { $0.isOut && $0.date == day.date })
        }, room: 1)
    }
}
