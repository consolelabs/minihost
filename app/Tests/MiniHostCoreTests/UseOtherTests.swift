import Foundation
@testable import MiniHostCore
import XCTest

/// The second Mac on the page Reports, on the made-up home of Noa. The drawn states are the samples.
final class UseOtherTests: UTCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!

    private func home(_ use: String = "use") throws -> ThingsHome {
        var home = ThingsHome()
        for (part, file) in ["use": use, "found": "found", "ports": "ports", "machines": "machines"] {
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent("noa/\(file).json"))), exitCode: 0)), of: HomePart(rawValue: part), now: now)
        }
        return home
    }
    private func nodes(_ state: String, picked: String? = nil, change: (String) -> String = { $0 }) throws -> NodeJobs {
        // The text of the file is changed, because each system writes a number like 41.6 in its own way.
        let file = try String(contentsOf: folder.appendingPathComponent("states/\(state).json"), encoding: .utf8)
        let text = change(file.replacingOccurrences(of: "\": ", with: "\":").replacingOccurrences(of: ", \"", with: ",\""))
        var fleet = try XCTUnwrap((JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any])?["fleet"] as? [String: Any])
        fleet["schema_version"] = 1
        return NodeJobs(nil, try JSONDecoder().decode(CLIFleetReport.self, from: JSONSerialization.data(withJSONObject: fleet)), picked: picked, now: now)
    }
    private func page(_ part: UseReport.Part, _ span: UseReport.Span = .day, _ nodes: NodeJobs, home: ThingsHome? = nil) throws -> UseReport {
        .of(part, span: span, home: try home ?? self.home(), nodes: nodes, catalog: .empty, now: now)
    }
    private func air(_ page: UseReport) throws -> UseReport.Row { try XCTUnwrap(page.groups.first { $0.title == "By machine" }?.rows.first { $0.name == "Air" }) }

    func testEachMacHasItsOwnRowForEachTime() throws {
        let two = try nodes("reports-two-macs"), rows = try page(.network, .week, two).groups[0].rows
        XCTAssertEqual(rows.map(\.name), ["Studio mini", "Air", "Your other machines"])
        XCTAssertEqual(rows[1].under, "21 GB in, 5.6 GB out. Measured 38% of the week, only while it is awake. Last read 3 hours ago")
        XCTAssertEqual([rows[1].value, "\(rows[1].sign)"], ["27 GB", "device(MiniHostCore.DeviceShape.Sign.book)"])
        XCTAssertEqual(try air(page(.network, .day, two)).value, "1.8 GB")
        XCTAssertEqual(try air(page(.network, .month, two, home: home("use.month"))).value, "106 GB")
        // Nothing is a sum of both, also not in the words of the bars.
        let alone = try UseReport.of(.network, span: .week, home: home(), catalog: .empty, now: now)
        XCTAssertEqual(rows[0].value, alone.groups[0].rows[0].value)
        XCTAssertFalse(rows.contains { $0.words.contains("of all") })
        XCTAssertEqual(rows.compactMap { $0.bar?.part }.max(), 1)
        XCTAssertEqual(try page(.network, .week, nodes("reports-two-macs", picked: "air")).groups[0].rows, rows, "the picker does not hide a Mac here")
    }
    /// The age only when it is over 15 minutes, the part only when it is under 80%.
    func testWhatTheRowOfALaptopSays() throws {
        func under(_ at: String, _ percent: String) throws -> String {
            try air(page(.network, .day, nodes("reports-two-macs") { $0.replacingOccurrences(of: "2026-12-23T04:40:00Z", with: at).replacingOccurrences(of: #""measured_percent":41.6"#, with: #""measured_percent":\#(percent)"#) })).under
        }
        let sum = "1.1 GB in, 740 MB out. "
        XCTAssertEqual(try under("2026-12-23T07:35:00Z", "80"), sum + "Measured only while it is awake")
        XCTAssertEqual(try under("2026-12-23T07:34:59Z", "79.9"), sum + "Measured 79% of the day, only while it is awake. Last read 15 minutes ago")
        let little = try air(page(.network, .day, nodes("reports-two-macs") { $0.replacingOccurrences(of: #""used":1100000000,"measured_percent":41.6"#, with: #""used":0,"measured_percent":0.4"#).replacingOccurrences(of: #""used":740000000,"measured_percent":41.6"#, with: #""used":0,"measured_percent":0.4"#) }))
        XCTAssertEqual([little.under, little.value], ["Too little was measured to tell", "Not measured"], "that is not 0")
        XCTAssertEqual(try under("2026-12-23T09:00:00Z", "100"), sum + "Measured only while it is awake. Nobody knows when it was read", "a clock is wrong")
        XCTAssertEqual(try under("?", "100"), sum + "Measured only while it is awake. Nobody knows when it was read")
    }
    func testNotTurnedOnAndTooOld() throws {
        let off = try air(page(.network, .day, nodes("reports-two-macs-off"))), old = try air(page(.network, .day, nodes("reports-two-macs-old-tool")))
        XCTAssertEqual([off.under, off.button?.title], ["Measuring is off there", "Copy command"])
        XCTAssertEqual(off.button?.press, .copies("minihost fleet push air --measure on --apply"))
        XCTAssertEqual([old.under, old.button?.title], ["Its command line tool is too old", "Copy command"])
        XCTAssertEqual(old.button?.press, .copies("minihost fleet push 'air' --apply"))
        for row in [off, old] { XCTAssertEqual([row.bar == .notMeasured, row.value == nil], [true, true], "no number is drawn") }
        // The same version as here is not too old, and a part that is not there or is damaged was not read.
        for (from, to) in [(#""cli_version":"1.3.0""#, #""cli_version":"1.4.0""#), (#""cli_version":"1.3.0""#, #""cli_version":"1.10.0""#), (#""cli_version":"1.3.0","#, ""), (#""use":{"#, #""other":{"#), (#""why":"Not measured there yet""#, #""why":7"#)] {
            let row = try air(page(.network, .day, nodes("reports-two-macs-old-tool") { $0.replacingOccurrences(of: from, with: to) }))
            XCTAssertEqual([row.under, row.value, row.button?.title], ["Its measured use was not read", "Not read", nil], to)
        }
        let late = try air(page(.network, .day, nodes("reports-two-macs-old-tool") { $0.replacingOccurrences(of: "Not measured there yet", with: "The sample did not end in time") }))
        XCTAssertEqual([late.under, late.value], ["The sample did not end in time", "Not measured"])
    }
    func testThePickerChoosesTheMac() throws {
        let all = try page(.use, .day, nodes("reports-two-macs-use")), programs = all.groups.filter { $0.title == "Jobs and programs" }
        XCTAssertEqual(all.groups.map(\.detail), ["", "Studio mini, processor time", "Air, processor time", "Studio mini, a guess"])
        XCTAssertEqual(Set(all.groups.map(\.id)).count, 4, "a view needs a name of its own for each group")
        XCTAssertEqual(programs[1].rows.map { "\($0.name) \($0.value ?? "")" }, ["Safari 2 h", "Photos 1 h", "restic 15 min", "All other programs 45 min"])
        XCTAssertEqual(programs[1].note, "Measured 41% of the day, only while it is awake.")
        let mini = try page(.use, .day, nodes("reports-two-macs-use", picked: "mini")), picked = try nodes("reports-two-macs-use", picked: "air"), air = try page(.use, .day, picked)
        XCTAssertEqual(mini.groups.map(\.detail), ["", "Studio mini, processor time", "Studio mini, a guess"])
        XCTAssertEqual(air.groups, [programs[1]])
        XCTAssertEqual(air.subtitle, "The last 24 hours, to 07:46")
        XCTAssertNil(UseReport.notYet(.week, .use, try home(), picked), "the Air tells its programs of a week")
        XCTAssertNotNil(UseReport.notYet(.week, .use, try home(), try nodes("reports-two-macs-use")))
        XCTAssertEqual(try page(.use, .week, picked).groups[0].rows[0].value, "11 h")
        // Its numbers do not wait for those of this Mac.
        XCTAssertEqual(try page(.use, .day, picked, home: ThingsHome()).groups, air.groups)
    }
    func testNothingWasMeasuredHereButThere() throws {
        let page = try page(.network, .day, nodes("reports-two-macs"), home: home("use.none"))
        XCTAssertEqual(try air(page).value, "1.8 GB")
    }
    func testWhichVersionIsOlder() {
        let isOlder = { FleetNode.isOlder($0, than: $1) }
        XCTAssertEqual([isOlder("1.3.0", "1.4.0"), isOlder("1.4", "1.4.1"), isOlder("1.9.0", "1.10.0")], [true, true, true])
        XCTAssertEqual([isOlder("1.4", "1.4.0"), isOlder("1.4.0", "1.4"), isOlder("1.10.0", "1.4.0"), isOlder("dev", "1.4.0"), isOlder(nil, "1.4.0")], [false, false, false, false, false])
    }
    /// This Mac has no answer at all, or has the name of the other one.
    func testTheOtherMacDoesNotNeedThisOne() throws {
        let page = try page(.network, .day, nodes("reports-two-macs"), home: ThingsHome())
        XCTAssertEqual(page.groups.map(\.title), ["By machine"])
        XCTAssertEqual(try air(page).value, "1.8 GB")
        XCTAssertEqual(try self.page(.use, .day, nodes("reports-two-macs-use"), home: ThingsHome()).groups.map(\.detail), ["Air, processor time"])
        let same = try self.page(.use, .day, nodes("reports-two-macs-use") { $0.replacingOccurrences(of: #""name":"Air""#, with: #""name":"Studio mini""#) })
        XCTAssertEqual(same.groups.filter { $0.detail == "Studio mini, processor time" }.count, 2)
        XCTAssertEqual(Set(same.groups.map(\.id)).count, same.groups.count)
    }
    /// The Mac that used the most has the whole bar, and the other one its part of that.
    func testTheBarsStandNextToEachOther() throws {
        let rows = try page(.network, .week, nodes("reports-two-macs")).groups[0].rows, used = try XCTUnwrap(UseWeek(home()))
        XCTAssertEqual(rows[1].bar, .change(1))
        XCTAssertEqual(try XCTUnwrap(rows[0].bar?.part), (used.into + used.out) / 27e9, accuracy: 0.0001)
    }
    func testAMacWithoutTheRightIsNotShown() throws {
        let ci = try nodes("reports-two-macs", picked: "air") { $0.replacingOccurrences(of: #""access":"jobs""#, with: #""access":"runnerpool""#) }
        XCTAssertEqual(try page(.network, .day, ci).groups[0].rows.map(\.name), ["Studio mini", "Your other machines"])
        XCTAssertEqual(try page(.use, .day, ci).groups.flatMap(\.rows).map(\.words), ["Air, No reader there yet, Not measured"])
    }
    func testSettingsSayWhatIsRead() throws {
        let read = "Air: jobs, load, disk, last backup, free memory, virtual machines"
        XCTAssertEqual(try nodes("settings-two-macs").readText, "\(read), what each program uses.")
        for state in ["reports-two-macs-off", "reports-two-macs-old-tool"] { XCTAssertEqual(try nodes(state).readText, "\(read).", state) }
        XCTAssertNil(NodeJobs(nil, nil, now: now).readText, "with one Mac there is no such line")
        XCTAssertEqual(ReadEvery.allCases.map(\.others), ["Every 5 minutes", "Every 5 minutes", "Every 15 minutes"])
    }
}
