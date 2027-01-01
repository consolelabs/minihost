import Foundation

/// The last seven days of Reports, one by one, and which time can be picked. The board is WideReportFirstWeek.
extension UseReport {
    /// Days with two bars each, from 0 to 1 of the scale. A day that nobody measured has none, and that is not 0. A month names each seventh day.
    public struct Chart: Equatable, Sendable {
        public struct Day: Equatable, Sendable { public let name: String, into, out: Double?; public let isOdd: Bool, words: String }
        /// `marks`: the top, the middle and the foot of the scale.
        public let days: [Day], marks: [String], words: String
        public static let week = 7
        /// The numbers of the axis stand before `axis`, and its lines start there.
        public static let axis = 60.0
        /// Where the place of the first day starts. The bars of a week have so much air beside them that it can start before the lines. Those of a month have none.
        public var start: Double { days.count > Self.week ? Self.axis : Self.axis - 10 }
    }

    /// Why this time cannot be picked, nil when it can.
    public static func notYet(_ span: Span, _ part: Part, _ home: ThingsHome, _ nodes: NodeJobs? = nil) -> String? {
        // Another Mac tells the programs of each of the three times.
        if part == .use, nodes?.other != nil { return nil }
        let hasWeek = UseWeek(home) != nil, only = "Mini Host knows only the last \(hasWeek ? "7 days" : "24 hours") so far"
        switch (span, part) {
        case (.day, _): return nil
        case (_, .protection): return "Protection shows how it is now, not over a time"
        case (.week, _) where !hasWeek: return only
        case (.week, .use): return "The time of each program is kept for a day and for a month, not for a week"
        case (.week, _): return nil
        case (.month, _): return UseMonth.isThere(home, part == .use ? "cpu_time" : "network_in") ? nil : only
        }
    }
}

struct UseWeek {
    /// From the oldest to today, by the clock of the Mac that measured. `into` and `out` are nil on a day without a sample.
    let days: [(date: Date, into: Double?, out: Double?)]
    /// Since the first sample, today included. It can be more than seven.
    let watched: Int, since: String, measured: Int
    private static let zone = { () -> Calendar in var all = Calendar(identifier: .gregorian); all.timeZone = TimeZone(identifier: "UTC")!; return all }()

    /// Nil when nobody told the days. The dates are those of the reader, so a trip to another zone moves no bar.
    init?(_ home: ThingsHome) {
        guard let answer = home.answers[.use], let today = Self.day(answer.at), let start = answer.things.first(where: { $0.id == "use:week" })?.text("first_sample"), let first = Self.day(start) else { return nil }
        let count = { (from: Date) in Self.zone.dateComponents([.day], from: from, to: today).day ?? 0 }
        days = (0 ..< 7).reversed().map { back in
            // The name of the day is made once: a real Mac has hundreds of things, and to make a date is slow.
            let date = today - Double(back) * 86400, id = "use:\(Self.text(date, "yyyy-MM-dd"))", its = answer.things.first { $0.id == id }
            return (date, UseDay.number(its?.fact("network_in"))?.used, UseDay.number(its?.fact("network_out"))?.used)
        }
        measured = days.filter { $0.into != nil || $0.out != nil }.count
        guard measured > 0, count(first) >= 0 else { return nil }
        watched = count(first) + 1
        since = "\(Self.text(first, "EEEE")) \(start.dropFirst(11).prefix(5))"
    }

    var isFirst: Bool { watched < 7 }
    var into: Double { days.compactMap(\.into).reduce(0, +) }
    var out: Double { days.compactMap(\.out).reduce(0, +) }
    /// "22 to 23 December. The first 2 days".
    var subtitle: String {
        return "\(Self.dates(days[max(0, 7 - watched)].date, days[6].date)). \(!isFirst ? "Measured on \(measured) of 7 days" : watched == 1 ? "The first day" : "The first \(watched) days")"
    }
    /// "22 to 23 December", "24 November to 23 December".
    static func dates(_ from: Date, _ to: Date) -> String {
        let month = { Self.text($0, "MMMM") }, last = Self.text(to, "d MMMM")
        return from == to ? last : "\(Self.text(from, month(from) == month(to) ? "d" : "d MMMM")) to \(last)"
    }
    var line: UseReport.Line? { isFirst ? .init(lead: "Mini Host has watched for \(HomeWords.many(watched, "day", "days")).", text: "It can say what is usual after 7 days. Until then it only counts.") : nil }
    /// A day without a sample after the first one makes the sum too small.
    var sum: String { "\(measured < min(watched, 7) ? "at least " : "")\(UseReport.data(into)) in, \(UseReport.data(out)) out" }

    // In the first week a later day can need twice as much, so there is room for it, as on the board.
    var chart: UseReport.Chart {
        Self.chart(days.map { let name = Self.text($0.date, "EEE"); return (name, name, $0.into, $0.out, "", false) }, room: isFirst ? 2 : 1)
    }
    /// `part` says that a day was measured only in part.
    static func chart(_ days: [(name: String, mark: String, into: Double?, out: Double?, part: String, isOdd: Bool)], room: Double) -> UseReport.Chart {
        let most = max(days.compactMap { max($0.into ?? 0, $0.out ?? 0) }.max() ?? 0, 1e6) * room, ten = pow(10, floor(log10(most)))
        let top = ([1, 2, 4, 6, 10].first { $0 * ten >= most } ?? 10) * ten, half = UseReport.data(top / 2).split(separator: " "), unit = UseReport.data(top).split(separator: " ")
        var words: [String] = [], empty: [String] = [], bars: [UseReport.Chart.Day] = []
        func close() { if let one = empty.first, let last = empty.last { words.append("\(one == last ? one : "\(one) to \(last)") not measured"); empty = [] } }
        for day in days {
            let isEmpty = day.into == nil && day.out == nil
            let said = isEmpty ? "\(day.name) not measured" : "\(day.name) " + [day.into.map { "\(UseReport.data($0)) in" }, day.out.map { "\(UseReport.data($0)) out" }].compactMap { $0 }.joined(separator: " and ") + day.part
            bars.append(.init(name: day.mark, into: day.into.map { $0 / top }, out: day.out.map { $0 / top }, isOdd: day.isOdd, words: said))
            if isEmpty { empty.append(day.name) } else { close(); words.append(said) }
        }
        close()
        return .init(days: bars, marks: [unit.joined(separator: " "), half[1] == unit[1] ? String(half[0]) : half.joined(separator: " "), "0"], words: words.joined(separator: ", "))
    }

    static func day(_ text: String) -> Date? { form("yyyy-MM-dd").date(from: String(text.prefix(10))) }
    static func text(_ date: Date, _ format: String) -> String { form(format).string(from: date) }
    private static func form(_ format: String) -> DateFormatter {
        let form = UseReport.form(format)
        form.timeZone = zone.timeZone
        return form
    }
}
