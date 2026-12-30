import Foundation
@testable import MiniHostCore
import XCTest

/// The page Reports, on the made-up home of Noa.
final class UseRowsTests: UTCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa")
    private let catalog = SignCatalog.read(URL(fileURLWithPath: #filePath).appendingPathComponent("../../../docs/design/signs").standardizedFileURL)
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!, late = CLIError("x", kind: .timedOut), missing = CLIError("x", kind: .missing)

    private func home(_ files: [HomePart: String], change: (String) -> String = { $0 }) throws -> ThingsHome {
        var home = ThingsHome()
        for (part, file) in files {
            let text = try change(String(contentsOf: folder.appendingPathComponent("\(file).json"), encoding: .utf8))
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: part, now: now)
        }
        return home
    }
    private func calm() throws -> ThingsHome { try home([.use: "use", .found: "found", .ports: "ports"]) }
    private func page(_ part: UseReport.Part, _ home: ThingsHome, after: TimeInterval = 0) -> UseReport { .of(part, home: home, catalog: catalog, now: now + after) }
    private func rows(_ title: String, _ page: UseReport) throws -> [UseReport.Row] { try XCTUnwrap(page.groups.first { $0.title == title }, title).rows }
    /// Puts more gaps before those of the sample.
    private func add(_ gaps: String) -> (String) -> String { { $0.replacingOccurrences(of: #""gaps":["#, with: #""gaps":["# + gaps + ",") } }

    func testADay() throws {
        let use = try page(.use, calm()), jobs = try rows("Jobs and programs", use)
        XCTAssertEqual(use.subtitle, "The last 24 hours, to \(HumanNaming.clock(now)). Measured 94% of the day")
        XCTAssertEqual(use.groups.map(\.title), ["Costs a lot, hardly used", "Jobs and programs", "GPU"])
        XCTAssertEqual(jobs.map { "\($0.name) \($0.value ?? "")" }, ["Photos 5 h", "restic 31 min", "Home Assistant 13 min", "Ollama 7 min"])
        XCTAssertEqual(jobs[0].words, "Photos, 85% of all, 5 h", "the heading names the machine")
        XCTAssertEqual(use.groups[1].detail, "Studio mini, processor time")
        XCTAssertEqual([use.groups[2].detail, use.groups[2].rows[0].value], ["Studio mini, a guess", "about 2.8 h"], "a guess says that it is one")
        XCTAssertNil(use.verdict ?? use.line)
        XCTAssertEqual(try rows("Who used the most", page(.summary, calm())).map(\.value), ["2.3 GB", "995 MB", "369 MB", "284 MB"])
        XCTAssertEqual(try rows("By machine", page(.network, calm())).map(\.words), ["Studio mini, 3 GB in, 883 MB out, 100% of all, 3.9 GB", "Your other machines, No reader there yet, Not measured"])
    }
    /// A real Mac has hundreds of programs, and the sample has a few. Reports works out its week several times for each click.
    func testManyProgramsDoNotSlowTheWeek() throws {
        let program = #"{"id":"program:p%d","kind":"program","name":"p%d","on":"machine:this","facts":[]}"#
        let many = (0 ..< 3000).map { program.replacingOccurrences(of: "%d", with: "\($0)") }.joined(separator: ",")
        let home = try home([.use: "use.first-week"]) { $0.replacingOccurrences(of: #""things":["#, with: #""things":["# + many + ",") }
        XCTAssertGreaterThan(try XCTUnwrap(home.answers[.use]).things.count, 3000)
        let clock = ContinuousClock()
        // The best of three, because the Mac can be busy with something else.
        let best = try XCTUnwrap((0 ..< 3).map { _ in clock.measure { XCTAssertNotNil(UseWeek(home)) } }.min())
        XCTAssertLessThan(best, .milliseconds(200))
    }
    /// The CLI gives a box to the 100 programs that used the most, and puts the others in a list. The page says the same for both.
    func testAProgramInTheListOfTheOthersCountsTheSame() throws {
        let boxes = try calm()
        let lists = try home([.use: "use", .found: "found", .ports: "ports"]) { text in
            guard var all = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any], var things = all["things"] as? [[String: Any]], things.contains(where: { $0["id"] as? String == "use:day" }) else { return text }
            for span in ["day", "week"] {
                for counter in ["cpu_time", "network_in", "network_out", "gpu_time"] {
                    var others: [[Any]] = [], shape: [String: Any]?
                    for index in things.indices where things[index]["kind"] as? String == "program" && things[index]["name"] as? String != "photos" {
                        guard var facts = things[index]["facts"] as? [[String: Any]], let at = facts.firstIndex(where: { $0["name"] as? String == "\(counter)_\(span)" }) else { continue }
                        let fact = facts.remove(at: at)
                        others.append([things[index]["name"]!, fact["value"]!])
                        (shape, things[index]["facts"]) = (fact, facts)
                    }
                    guard var fact = shape, let range = things.firstIndex(where: { $0["id"] as? String == "use:\(span)" }) else { continue }
                    (fact["name"], fact["value"]) = ("\(counter)_others", others)
                    things[range]["facts"] = (things[range]["facts"] as? [[String: Any]] ?? []) + [fact]
                }
            }
            all["things"] = things
            return (try? JSONSerialization.data(withJSONObject: all)).map { String(decoding: $0, as: UTF8.self) } ?? text
        }
        XCTAssertNotEqual(lists.answers[.use]?.things, boxes.answers[.use]?.things)
        for part in UseReport.Part.allCases {
            XCTAssertEqual(page(part, lists), page(part, boxes), part.rawValue)
            XCTAssertEqual(UseReport.of(part, span: .week, home: lists, catalog: catalog, now: now), .of(part, span: .week, home: boxes, catalog: catalog, now: now), part.rawValue)
        }
    }
    func testAProgramHasItsProperName() throws {
        let names = ["hass": "Home Assistant", "photos": "Photos", "postgres": "PostgreSQL", "cloudflared": "Cloudflare", "brew": "Homebrew", "restic": "restic"]
        for (own, proper) in names { XCTAssertEqual(catalog.title(ofProgram: own), proper) }
        XCTAssertNil(catalog.title(ofProgram: "photoanalysisd"), "an unknown one keeps its own")
        XCTAssertNil(catalog.title(ofProgram: "backup"), "only the title of a job")
        // Two processes of one program are one row with their sum.
        let two = try home([.use: "use"]) { $0.replacingOccurrences(of: #""name":"hass""#, with: #""name":"ollama-app""#) }
        XCTAssertEqual(try rows("Jobs and programs", page(.use, two)).map { "\($0.name) \($0.value ?? "")" }, ["Photos 5 h", "restic 31 min", "Ollama 20 min"])
    }
    func testTheSummarySaysEachThingOnce() throws {
        let page = try page(.summary, calm()), router = page.groups[0], who = page.groups[1]
        XCTAssertEqual([router.detail, router.rows[0].under], ["", "Only the router counts it, and nobody reads the router yet"])
        XCTAssertEqual([router.rows[0].bar == .notMeasured, router.rows[0].value == nil], [true, true], "the dashed line stays, and no number looks like a zero")
        XCTAssertTrue(router.rows[0].words.hasSuffix("Not measured"), "VoiceOver sees no line")
        XCTAssertEqual(who.detail, "Studio mini, home and internet together, counted for each program")
        XCTAssertFalse(who.rows.contains { $0.words.contains("Studio mini") })
    }
    func testAPartOfTheDay() throws {
        // The last hour tells the end of a longer gap again.
        let page = try page(.summary, home([.use: "use.gap"], change: add(#"{"what":"GPU time from \#(UseReport.form("d MMM HH:mm").string(from: now - 3600)) to 22 Dec 20:08","why":"x"},{"what":"GPU time from 23 Dec 01:00 to 23 Dec 02:00","why":"x"}"#)))
        XCTAssertEqual(page.verdict?.lead, "Only 48% of the day was measured.")
        XCTAssertEqual(page.groups.map(\.title), ["Through the router", "Who used the most", "Why there is a gap"])
        XCTAssertEqual(page.groups[2].rows.map(\.name), ["23 Dec 01:00 to 23 Dec 02:00", "22 Dec 07:50 to 22 Dec 20:08"])
        XCTAssertEqual([page.groups[1].detail, page.groups[2].rows[0].under], ["This Mac, home and internet together, counted for each program", "GPU time: X"])
    }
    func testNothingWasMeasured() throws {
        var home = try home([.use: "use.none"])
        for page in [page(.summary, home), page(.network, home), page(.use, home)] {
            XCTAssertEqual(page.groups[0].rows.map(\.under), Array(repeating: "No sample was taken in this time", count: 3))
            XCTAssertEqual([page.verdict?.lead, page.verdict?.text], ["Mini Host measures from now on.", "The first numbers come with the second sample, about 5 minutes after the first."])
            XCTAssertEqual([page.line == nil, page.groups.count == 1, "\(page)".contains("things sample")], [true, true, false], "no command to copy")
            XCTAssertFalse(page.groups.flatMap(\.rows).contains { $0.value != nil || $0.bar != nil }, "a missing number is not a 0")
        }
        _ = home.sampling.ends(.failure(late))
        XCTAssertEqual(page(.use, home).verdict?.lead, "Three things are not measured yet.", "no promise after a sample that failed")
        let first = try page(.use, self.home([.use: "use.none"]) { $0.replacingOccurrences(of: "Use in the last day", with: "Processor time, Network data that came in, GPU time in the last day") })
        XCTAssertEqual(first.groups[0].rows.map(\.under), Array(repeating: "No sample was taken in this time", count: 3))
    }
    func testNotMeasuredIsNotZero() throws {
        let gone = try home([.use: "use"]) { add(#"{"what":"GPU time in the last day","why":"no two answers"}"#)($0.replacingOccurrences(of: #""name":"gpu_time""#, with: #""name":"x""#)) }
        XCTAssertEqual(try rows("GPU", page(.use, gone)).map(\.words), ["GPU time, No two answers, Not measured"])
        XCTAssertEqual([page(.use, gone), page(.network, gone)].map { $0.subtitle.components(separatedBy: ". ")[1] }, ["Not all of it was measured", "Measured 94% of the day"])
        let zero = try home([.use: "use"]) { $0.replacingOccurrences(of: #""name":"gpu_time(_day)?","value":\d+"#, with: #""name":"gpu_time$1","value":0"#, options: .regularExpression) }
        XCTAssertEqual(try rows("GPU", page(.use, zero)).map(\.value), ["about 0 min"])
        let start = try home([.use: "use"]) { $0.replacingOccurrences(of: #""name":"([a-z_]+)","value":[\d.]+"#, with: #""name":"$1","value":0"#, options: .regularExpression) }
        XCTAssertEqual(try [page(.use, start).verdict?.lead] + rows("Jobs and programs", page(.use, start)).map(\.value), ["Less than 1% of the day was measured.", "Not measured"], "two samples say nothing about the programs")
        XCTAssertEqual(try rows("By machine", page(.network, start))[0].words, "Network data, Too little was measured to tell, Not measured")
        let none = try page(.network, home([.use: "use"]) { $0.replacingOccurrences(of: #""name":"(network_[a-z_]+)","value":\d+,"#, with: #""name":"$1","value":0,"#, options: .regularExpression) })
        XCTAssertEqual(try rows("By machine", none)[0].words, "This Mac, 0 MB in, 0 MB out, 0 MB", "0 is no share")
        let unnamed = try home([.use: "use"]) { $0.replacingOccurrences(of: "cpu_time_day", with: "x") }
        XCTAssertEqual(try rows("Jobs and programs", page(.use, unnamed)).map(\.words), ["Programs without a name here, 100% of all, 5.9 h"])
    }
    func testProtection() throws {
        XCTAssertEqual(try rows("Firewall", page(.protection, calm())).map(\.state), ["On"])
        let off = try home([.use: "use.none", .ports: "ports"]) { $0.replacingOccurrences(of: #""name":"on","value":true"#, with: #""name":"on","value":false"#) }
        XCTAssertEqual(try rows("Firewall", page(.protection, off)).map(\.tone), [.warn])
        XCTAssertEqual(try page(.protection, home([.use: "use"])).groups.map(\.title), ["Not measured", "What takes its place"], "nobody read it: not on and not off")
        XCTAssertTrue(try "\(rows("Not measured", page(.protection, calm())).map(\.button))".contains("https://photos.noa.home"), "the address of this home")
    }
    /// The eight states of BUILD-PLAN.md, part 2. With one reader there is no "one failed", and "only this Mac" is of Home.
    func testTheStates() throws {
        func says(_ home: ThingsHome, _ hours: Double = 0) -> [String?] { let page = page(.summary, home, after: hours * 3600); return [page.subtitle, page.line?.lead, page.line?.text, page.line?.button?.title] }
        var none = ThingsHome(), good = try calm()
        XCTAssertEqual(says(none), ["Not read yet", "Mini Host has not read the use of this Mac yet.", "", "Look Around"])
        none.want([.use])
        XCTAssertEqual(says(none), ["Looking...", "Looking...", "", "Stop"])
        none = ThingsHome()
        none.take(.failure(late), of: .use, now: now)
        XCTAssertEqual(says(none), ["Not read yet", "Mini Host could not read the use of this Mac.", "The latest check timed out.", "Try Again"])
        none.take(.failure(missing), of: .use, now: now)
        XCTAssertTrue(page(.summary, none).hasNoHelper)
        XCTAssertEqual(says(good, 3), ["All of this is from the 24 hours to \(HumanNaming.clock(now)), 3 hours old", "Mini Host did not look since then.", "", "Look Again"])
        for part in [UseReport.Part.network, .use] { XCTAssertTrue(page(part, good, after: 3 * 3600).subtitle.contains("24 hours"), "the numbers are of one day") }
        XCTAssertEqual(try rows("Who used the most", page(.summary, good, after: 3 * 3600)).map(\.bar), Array(repeating: .old, count: 4), "no levels")
        good.take(.failure(missing), of: .use, now: now)
        XCTAssertEqual(says(good), ["All of this is from the 24 hours to \(HumanNaming.clock(now)), just now", "Mini Host could not look again.", "Mini Host cannot find its helper.", "Look Again"])
        _ = good.tracks[.use]?.start()
        XCTAssertEqual(says(good)[3], "Stop")
    }
    func testNumbersAndTheRest() throws {
        XCTAssertEqual([0, 20, 3599, 3600, 36000, 111_600].map(UseReport.time), ["0 min", "under 1 min", "59 min", "1 h", "10 h", "31 h"])
        XCTAssertEqual([0, 5000, 412e6, 999.6e6, 9e9, 96.4e9, 1027e9].map(UseReport.data), ["0 MB", "under 1 MB", "412 MB", "1 GB", "9 GB", "96 GB", "1,027 GB"])
        XCTAssertEqual([0.4, 99.9, 100].map(UseReport.percent), ["less than 1%", "99%", "100%"])
        let one = #"{"id":"program:p#","kind":"program","name":"p#","facts":[{"name":"cpu_time_day","value":60,"sure":"read","source":"s","at":"2026-12-23T07:48:00Z","max_age_ns":0}]},"#
        let many = (1 ... 45).map { one.replacingOccurrences(of: "#", with: "\($0)") }.joined()
        let home = try home([.use: "use"]) { $0.replacingOccurrences(of: #""things":["#, with: #""things":["# + many) }
        XCTAssertEqual(try rows("Jobs and programs", page(.use, home)).map(\.name).suffix(2), ["p1", "44 more programs"])
        let odd = try self.home([.use: "use"]) { $0.replacingOccurrences(of: #""name":"photos""#, with: #""name":"p\u202Eh\n\u0007\#(String(repeating: "o", count: 90))""#).replacingOccurrences(of: #"("gpu_time_day","value":)\d+"#, with: "$120", options: .regularExpression) }
        XCTAssertEqual(try [rows("Jobs and programs", page(.use, odd))[0].name, rows("GPU", page(.use, odd))[0].value], ["ph" + String(repeating: "o", count: 62) + "...", "about 0-1 min"])
        let over = try self.home([.use: "use"]) { $0.replacingOccurrences(of: #""name":"cpu_time","value":\d+"#, with: #""name":"cpu_time","value":10"#, options: .regularExpression) }
        XCTAssertTrue(try rows("Jobs and programs", page(.use, over))[0].words.contains("85% of all"), "the parts together are never more than all")
    }

    // MARK: - the first week

    private func week(_ home: ThingsHome, after: TimeInterval = 0) -> UseReport { .of(.summary, span: .week, home: home, catalog: catalog, now: now + after) }
    func testTheFirstWeek() throws {
        let page = try week(home([.use: "use.first-week", .found: "found"])), chart = try XCTUnwrap(page.groups[0].chart)
        XCTAssertEqual(page.subtitle, "22 to 23 December. The first 2 days")
        XCTAssertEqual([page.line?.lead, page.line?.text], ["Mini Host has watched for 2 days.", "It can say what is usual after 7 days. Until then it only counts."])
        XCTAssertEqual(page.groups.map { "\($0.title): \($0.detail)" }, ["Through Studio mini: 50 GB in, 16 GB out", "Who used the most: Studio mini, since Tuesday 09:12"])
        XCTAssertEqual(chart.days.map(\.name), ["Thu", "Fri", "Sat", "Sun", "Mon", "Tue", "Wed"])
        XCTAssertEqual(chart.days.map { $0.into == nil && $0.out == nil }, [true, true, true, true, true, false, false], "a day that nobody measured is no 0")
        XCTAssertEqual(chart.marks, ["60 GB", "30", "0"])
        XCTAssertEqual(chart.days[5].into ?? 0, 28 / 60, accuracy: 0.01)
        XCTAssertEqual(chart.words, "Thu to Mon not measured, Tue 28 GB in and 8.7 GB out, Wed 22 GB in and 7.3 GB out")
        XCTAssertEqual(page.groups[1].rows.map { "\($0.name) \($0.value ?? "")" }, ["Photos 52 GB", "restic 14 GB"])
        XCTAssertNil(page.verdict)
    }
    func testAWeekLater() throws {
        let since = { (day: String) in try self.home([.use: "use.first-week"]) { $0.replacingOccurrences(of: #""value":"2026-12-22T09:12:00Z""#, with: #""value":"\#(day)""#) } }
        let full = try week(since("2026-11-30T00:00:00Z"))
        XCTAssertNil(full.line, "seven days are over")
        XCTAssertEqual(full.subtitle, "17 to 23 December. Measured on 2 of 7 days")
        XCTAssertEqual(full.groups[0].detail, "at least 50 GB in, 16 GB out", "five days are missing in the sum")
        XCTAssertEqual(full.groups[1].detail, "This Mac, the last 7 days")
        XCTAssertEqual(full.groups[0].chart?.marks, ["40 GB", "20", "0"])
        XCTAssertEqual(try week(since("2026-12-23T08:00:00Z")).subtitle, "23 December. The first day")
    }
    func testWhichTimeCanBePicked() throws {
        let good = try home([.use: "use.first-week"]), before = try home([.use: "use.none"])
        func can(_ part: UseReport.Part, _ home: ThingsHome) -> [Bool] { UseReport.Span.allCases.map { UseReport.notYet($0, part, home) == nil } }
        XCTAssertEqual(UseReport.Part.allCases.map { can($0, good) }, [[true, true, true], [true, true, true], [true, false, false], [true, false, true]], "a week has no time of a program")
        XCTAssertEqual(can(.summary, before), [true, false, false], "no sample, no week")
        XCTAssertEqual(UseReport.notYet(.month, .summary, before), "Mini Host knows only the last 24 hours so far")
        XCTAssertEqual(UseReport.notYet(.week, .summary, before), "Mini Host knows only the last 24 hours so far")
        XCTAssertEqual(UseReport.of(.use, span: .week, home: good, catalog: catalog, now: now), page(.use, good), "without a week the page stays with the day")
        XCTAssertEqual(UseReport.of(.network, span: .week, home: good, catalog: catalog, now: now).groups[0].rows[0].words, "This Mac, 50 GB in, 16 GB out, 100% of all, 66 GB")
        XCTAssertTrue(week(good, after: 20 * 3600).subtitle.hasPrefix("All of this is from the week to "), "an old one says so")
        XCTAssertEqual(week(good, after: 20 * 3600).groups[1].rows.map(\.bar), [.old, .old])
    }
}
