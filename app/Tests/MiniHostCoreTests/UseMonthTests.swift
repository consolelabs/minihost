import Foundation
@testable import MiniHostCore
import XCTest

/// A month on the page Reports, on the made-up home of Noa.
final class UseMonthTests: UTCTestCase {
    private typealias Day = (into: Double, out: Double, measured: Double)?
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!

    private func home(_ json: Data) throws -> ThingsHome {
        var home = ThingsHome()
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: json), exitCode: 0)), of: .use, now: now)
        return home
    }
    private func home(_ file: String) throws -> ThingsHome { try home(Data(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa/\(file).json"))) }
    private func page(_ home: ThingsHome, _ part: UseReport.Part = .summary) -> UseReport { .of(part, span: .month, home: home, catalog: .empty, now: now) }
    /// Days in GB that end with the day of `at`, the clock of the Mac that measured. Nil: nobody measured it.
    private func month(_ days: [Day], at: String = "2026-12-23T07:50:00Z", facts: [(String, Any)] = [("network_in_measured", 97), ("network_out_measured", 97)]) throws -> UseMonth {
        let last = try XCTUnwrap(UseWeek.day(at)), whole = days.enumerated().compactMap { index, day in day.map { (UseWeek.text(last - Double(days.count - 1 - index) * 86400, "yyyy-MM-dd"), $0) } }
        let lists: [(String, Any)] = [("network_in_days", whole.map { ["day": $0, "used": $1.into * 1e9, "measured": $1.measured] }), ("network_out_days", whole.map { ["day": $0, "used": $1.out * 1e9, "measured": $1.measured] })]
        let all = (lists + facts).map { ["name": $0, "value": $1, "sure": "read", "source": "s", "at": at, "max_age_ns": 0] }
        let answer: [String: Any] = ["schema_version": 1, "at": at, "readers": [["reader": "use", "ok": true, "took_ms": 1]], "gaps": [], "things": [["id": "use:month", "kind": "use", "name": "x", "facts": all]]]
        return try XCTUnwrap(UseMonth(home(JSONSerialization.data(withJSONObject: answer))))
    }
    private func says(_ month: UseMonth) -> String { month.verdict { $0 }.map { "\($0.lead) \($0.text)" } ?? "" }
    private let usual: Day = (20, 8, 100)

    func testAMonthOfNoa() throws {
        let page = try page(home("use.month")), chart = try XCTUnwrap(page.groups[0].chart)
        XCTAssertEqual(page.subtitle, "24 November to 23 December. Measured 96% of the month")
        XCTAssertEqual([page.verdict?.lead, page.verdict?.text], ["A usual month, with one odd day.", "restic sent 38 GB out on 22 December, four times the usual. The inside disk filled by 37 GB."])
        XCTAssertEqual([page.groups[0].title, page.groups[0].detail, page.groups[0].note], ["Through This Mac", "at least 686 GB in, 304 GB out", "1 day was not measured."])
        XCTAssertEqual(chart.days.count, 30)
        XCTAssertEqual(chart.days.map(\.name).filter { !$0.isEmpty }, ["24 Nov", "1 Dec", "8 Dec", "15 Dec", "22 Dec"], "the date under each seventh day")
        XCTAssertEqual([chart.days[25].into, chart.days[25].out], [nil, nil], "19 December is a frame and no 0")
        XCTAssertEqual(chart.days.indices.filter { chart.days[$0].isOdd }, [28])
        XCTAssertEqual([page.groups[1].title, page.groups[1].detail], ["What changed", "against the month before"])
        XCTAssertEqual(page.groups[1].rows.map(\.words), ["Photos, 376 GB, it was 267 GB, +109 GB", "ollama, 265 GB, it was 294 GB, -29 GB", "restic, 242 GB, it was 266 GB, -24 GB", "jellyfin, 93 GB, it was 277 GB, -184 GB"])
        XCTAssertEqual(page.groups[1].rows.map { $0.bar?.part ?? 0 }.max(), 1)
        XCTAssertEqual(try self.page(home("use.month"), .network).groups[0].rows[0].value, "990 GB")
        XCTAssertEqual(try self.page(home("use.month"), .use).verdict?.lead, "Only 3% of the month was measured.")
    }
    /// The bars of a month start behind the numbers of the axis. In a week the air beside the bars is wide enough: 7 places of 95 points at the least, with 56 for the bars.
    func testTheFirstBarStandsClearOfTheNumbers() throws {
        let month = try XCTUnwrap(page(home("use.month")).groups[0].chart), week = try XCTUnwrap(UseReport.of(.summary, span: .week, home: home("use"), catalog: .empty, now: now).groups[0].chart)
        XCTAssertEqual([month.days.count, week.days.count], [30, 7])
        XCTAssertGreaterThanOrEqual(month.start, UseReport.Chart.axis)
        XCTAssertGreaterThanOrEqual(week.start + (95 - 56) / 2, UseReport.Chart.axis)
    }
    func testAMacThatWasOffForTwoWeeks() throws {
        let page = try page(home("use.month-off"))
        XCTAssertEqual([page.subtitle, page.verdict?.lead], ["24 November to 23 December. Measured 52% of the month", "A usual month, as far as it was measured."])
        XCTAssertEqual(page.verdict?.text.contains("14 days have no numbers, so the sums are too small."), true)
        XCTAssertEqual([page.groups[1].title, page.groups[1].detail], ["Who used the most", "This Mac, the last 30 days"], "half a month is not compared with a whole one")
        XCTAssertEqual(page.groups[1].rows.last?.name, "All other programs")
    }
    /// Odd: more than 5 GB, and more than three times the middle value of the other days.
    func testWhatIsOdd() throws {
        func odd(_ days: [Day]) throws -> [Double] { try month(days).odd.map { $0.used / 1e9 } }
        let calm = Array(repeating: usual, count: 28), small = Array(repeating: (1.0, 1.0, 100.0) as Day, count: 28)
        XCTAssertEqual(try odd(calm + [(20, 24, 100), usual]), [], "three times is not more than three times")
        XCTAssertEqual(try odd(calm + [(61, 24.1, 100), usual]), [24.1, 61], "out and in")
        XCTAssertEqual(try odd(small + [(5, 5, 100), usual]), [8, 20], "5 GB is not more than 5 GB")
        XCTAssertEqual(try odd(calm + [(20, 30, 10), usual]), [30], "a day in part can have too much already")
        XCTAssertEqual(try odd(calm + [(20, 8, 100), (1, 40, 33)]), [40], "and so can today")
        XCTAssertEqual(try odd(Array(repeating: (0.1, 0.1, 10) as Day, count: 20) + Array(repeating: usual, count: 10)), [], "days with little measured do not make the others odd")
        XCTAssertEqual(try says(month(calm + [(20, 40, 100), usual])), "A usual month, with one odd day. 40 GB went out on 22 December, five times the usual.")
        XCTAssertEqual(try says(month(calm + [usual, usual])), "A usual month. No day had more than three times the usual.")
        XCTAssertTrue(try says(month(Array(repeating: usual, count: 26) + Array(repeating: (20, 40, 100), count: 4))).hasPrefix("A month with 4 odd days."))
        let nothing = Array(repeating: (0.0, 0.0, 100.0) as Day, count: 28)
        XCTAssertTrue(try says(month(nothing + [(0, 6, 100), (0, 0, 30)])).hasSuffix("on 22 December, far more than the usual."), "nothing is divided by 0")
    }
    /// A small day can have many times the usual, and it is not odd. The sentence must still be true.
    func testASmallDayOverTheUsual() throws {
        func sentence(_ day: Day, _ others: Day) throws -> String { try says(month(Array(repeating: others, count: 28) + [day, others])) }
        for text in [try sentence((4.5, 0.5, 100), (1, 0.5, 100)), try sentence((0.2, 4.9, 100), (0.2, 0.2, 100)), try sentence((3, 0, 100), (0, 0, 100))] {
            XCTAssertEqual(text, "A usual month. No day had more than three times the usual, except small ones below 5 GB.")
        }
        XCTAssertEqual(try sentence((3, 0.5, 100), (1, 0.5, 100)), "A usual month. No day had more than three times the usual.")
    }
    func testAMonthWithoutNetworkData() throws {
        let days = (1 ... 23).map { ["day": String(format: "2026-12-%02d", $0), "used": 60, "measured": 90] as [String: Any] }
        let facts = [("cpu_time_days", days as Any), ("cpu_time_measured", 90)].map { ["name": $0, "value": $1, "sure": "read", "source": "s", "at": "2026-12-23T07:50:00Z", "max_age_ns": 0] }
        let answer: [String: Any] = ["schema_version": 1, "at": "2026-12-23T07:50:00Z", "readers": [["reader": "use", "ok": true]], "gaps": [Any](), "things": [["id": "use:month", "kind": "use", "name": "x", "facts": facts]]]
        let home = try home(JSONSerialization.data(withJSONObject: answer)), page = page(home, .use)
        XCTAssertNil(UseReport.notYet(.month, .use, home))
        XCTAssertEqual([page.subtitle, "\(page.groups.count)"], ["1 to 23 December. The first 23 days", "3"])
        XCTAssertNotNil(UseReport.notYet(.month, .summary, home), "but the other parts have nothing to show")
    }
    /// The app can find a helper of an older version, which does not tell how much was measured.
    func testWhatAnOlderHelperDoesNotTellIsLeftOut() throws {
        let old = try month(Array(repeating: usual, count: 30), facts: [])
        XCTAssertEqual([old.subtitle(old.percent), says(old)], ["24 November to 23 December", "A usual month. No day had more than three times the usual."])
    }
    func testJustAfterMidnightTodayIsNotMissing() throws {
        let night = try month(Array(repeating: usual, count: 29) + [nil], at: "2026-12-23T00:02:00Z")
        XCTAssertNil(night.note)
        XCTAssertFalse(night.sum.hasPrefix("at least "))
        for (clock, note) in [("00:30:59Z", nil), ("00:31:00Z", "1 day was not measured."), ("00:31:00+07:00", "1 day was not measured."), ("08:00:00+07:00", "1 day was not measured.")] {
            XCTAssertEqual(try month(Array(repeating: usual, count: 29) + [nil], at: "2026-12-23T\(clock)").note, note, clock)
        }
        XCTAssertNil(try month(Array(repeating: usual, count: 30), at: "2026-12-23T08:00:00Z").note, "it came")
    }
    /// An empty list is an answer. No list is an older helper.
    func testNoProgramUsedTheNetwork() throws {
        func groups(_ programs: Any?) throws -> [UseReport.Group] {
            var json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa/use.month.json"))) as? [String: Any])
            json["things"] = (json["things"] as? [[String: Any]])?.map { thing in
                var thing = thing
                thing["facts"] = (thing["facts"] as? [[String: Any]])?.compactMap { fact -> [String: Any]? in
                    var fact = fact
                    if ["network_in_days", "network_out_days"].contains(fact["name"] as? String), programs != nil { fact["value"] = (fact["value"] as? [[String: Any]])?.map { $0.merging(["used": 0]) { $1 } } }
                    guard fact["name"] as? String == "network_programs" else { return fact }
                    fact["value"] = programs
                    return programs == nil ? nil : fact
                }
                return thing
            }
            return try page(home(JSONSerialization.data(withJSONObject: json))).groups
        }
        XCTAssertEqual(try groups([Any]()).last?.rows.map(\.words), ["No program used it, 0 MB"])
        XCTAssertEqual(try groups([Any]()).last?.title, "Who used the most")
        XCTAssertEqual(try groups(nil).map(\.title), ["Through This Mac"])
    }
    func testWhoDidIt() throws {
        let days: [Day] = Array(repeating: usual, count: 28) + [(20, 40, 100), usual]
        func with(_ used: Double) throws -> String { try says(month(days, facts: [("network_in_measured", 97), ("network_out_top", [["day": "2026-12-22", "program": "restic", "used": used * 1e9]])])) }
        XCTAssertTrue(try with(39.9).contains(" 40 GB went out on 22 December, five times the usual. restic sent 40 GB of it."), "4.99 times is not five")
        XCTAssertTrue(try with(22).hasSuffix("usual. restic sent 22 GB of it."))
        XCTAssertTrue(try with(9).hasSuffix("five times the usual."), "a small part did not do it")
    }
    func testFewerThanSevenMeasuredDaysOnlyCount() throws {
        let six = try month(Array(repeating: usual, count: 5) + [(20, 90, 100), usual]), seven = try month(Array(repeating: usual, count: 6) + [(20, 90, 100), usual])
        XCTAssertEqual([six.good, six.odd.count, seven.good, seven.odd.count], [6, 0, 7, 1])
        XCTAssertNil(six.verdict { $0 })
        XCTAssertEqual([six.line?.lead, six.line?.text], ["Mini Host measures since 17 December.", "It can say what is usual after 7 measured days, and it has 6. Until then it only counts."])
        XCTAssertNil(seven.line)
        XCTAssertEqual(says(seven).components(separatedBy: ". ")[0], "A usual month so far, with one odd day")
        XCTAssertEqual(seven.subtitle(97), "16 to 23 December. The first 8 days")
    }
    /// A laptop sleeps for most of the day. 3 hours are 12.5% of it.
    func testADayWithThreeHoursCounts() throws {
        func good(_ measured: Double) throws -> Int { try month(Array(repeating: (20, 8, measured), count: 29) + [usual]).good }
        XCTAssertEqual([try good(12.5), try good(24), try good(12.4)], [29, 29, 0])
    }
    func testADayInPartSaysSo() throws {
        let part = try month(Array(repeating: usual, count: 27) + [(3, 1, 17), nil, (2, 1, 33)])
        XCTAssertEqual(part.note, "1 day was not measured, 1 day was measured only in part.")
        XCTAssertEqual(part.chart.days.suffix(3).map(\.words), ["21 Dec 3 GB in and 1 GB out, measured only 17%", "22 Dec not measured", "23 Dec 2 GB in and 1 GB out so far"])
        XCTAssertTrue(part.sum.hasPrefix("at least "))
        XCTAssertNil(try month(Array(repeating: usual, count: 30)).note)
    }
    /// The days are those of the reader, so neither the zone of this Mac nor summer time moves a bar.
    func testTheCalendar() throws {
        func dates(_ at: String) throws -> [String] { let month = try month(Array(repeating: usual, count: 30), at: at); return [month.subtitle(97), month.chart.days[0].name, month.chart.days[28].name, "\(month.days.filter { $0.out == nil }.count)"] }
        XCTAssertEqual(try dates("2027-01-01T00:05:00+07:00"), ["3 December to 1 January. Measured 97% of the month", "3 Dec", "31 Dec", "0"])
        XCTAssertEqual(try dates("2027-03-01T08:00:00-08:00"), ["31 January to 1 March. Measured 97% of the month", "31 Jan", "28 Feb", "0"], "28 days")
        XCTAssertEqual(try dates("2028-03-01T08:00:00Z"), ["1 February to 1 March. Measured 97% of the month", "1 Feb", "29 Feb", "0"], "29 days")
        XCTAssertEqual(try dates("2027-04-10T23:59:00+02:00")[3], "0", "28 March has 23 hours")
        XCTAssertEqual(try dates("2026-11-01T12:00:00+01:00")[0], "3 October to 1 November. Measured 97% of the month", "25 October has 25 hours")
    }
}
