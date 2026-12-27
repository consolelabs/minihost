@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

final class DayStripTests: XCTestCase {
    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC") ?? .current
        return calendar
    }

    private func at(_ clock: String) -> String { "2026-12-22T\(clock):00Z" }

    private func job(_ name: String, _ runs: [CLIDayRun]? = nil, mode: String = "scheduled", later: [String]? = nil, every: Int? = nil, text: String = "0") -> CLIJobRow {
        var row = CLIJobRow(
            id: name, name: name, domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: text == "0" ? 0 : nil, lastExitText: text, logPath: nil,
            canKickstart: true, packaging: "direct", state: text == "0" ? "ok" : "waiting", startMode: mode
        )
        (row.bootTime, row.dayRuns, row.laterToday, row.intervalSec) = (at("00:00"), runs, later?.map { CLIDueRuns(at: $0) }, every)
        return row
    }

    private func strip(_ rows: [CLIJobRow], read: String = "07:57", now: String = "07:57", old: Bool = false) throws -> DayStrip {
        let text = #"{"schema_version":1,"checked_at":"\#(at(read))","host":"h","status":"green","core_count":1,"groups":[]}"#
        let base = try JSONSerialization.jsonObject(with: Data(contentsOf: Samples.folder.appendingPathComponent("status.json"))) as? [String: Any]
        var object = try XCTUnwrap(base)
        object["checked_at"] = (try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any])?["checked_at"]
        object["groups"] = [["id": "g", "title": "g", "rows": try JSONSerialization.jsonObject(with: JSONEncoder().encode(rows))]]
        let status = try JSONDecoder().decode(CLIStatusSnapshot.self, from: JSONSerialization.data(withJSONObject: object))
        return try XCTUnwrap(DayStrip(status, now: XCTUnwrap(JobRunFormatting.parseDate(at(now))), isOld: old, calendar: calendar))
    }

    func testANormalDay() throws {
        let day = try strip([
            job("com.noa.photo-check", [CLIDayRun(to: "2026-12-21T23:50:00Z", status: "failed"), CLIDayRun(to: at("01:00"), status: "ok", runs: 3), CLIDayRun(to: at("07:34"), status: "failed")], later: [at("12:00"), at("18:00")]),
            job("com.noa.always", [CLIDayRun(to: at("02:00"), status: "ok")], mode: "always_on"),
        ])
        XCTAssertEqual(day.runsText, "4 runs so far, 1 failed", "yesterday and a job that always runs do not count")
        XCTAssertEqual(day.toComeText, "2 more to come")
        XCTAssertEqual(day.marks, [6: .ran, 45: .failed, 72: .toCome, 108: .toCome])
        XCTAssertEqual(day.failedName, "Photo check")
        XCTAssertEqual(day.failedSlot, 45)
        XCTAssertNil(day.readUntil)
    }

    func testRunsThatMayBeFromYesterdayDoNotCount() throws {
        let day = try strip([job("a", [
            CLIDayRun(from: "2026-12-18T01:00:00Z", to: at("07:00"), status: "unknown", runs: 4900), CLIDayRun(from: "2026-12-21T22:00:00Z", to: at("06:00"), status: "failed", runs: 3),
            CLIDayRun(from: "2026-12-21T23:59:00Z", to: at("00:00"), status: "ok"), CLIDayRun(from: at("02:00"), to: at("05:00"), status: "unknown", runs: 30),
        ])])
        XCTAssertEqual(day.runsText, "32 runs so far, 1 failed", "a failure that was seen today is never hidden")
        XCTAssertEqual(day.marks, [0: .ran, 30: .unclear, 36: .failed])
    }

    func testAnEmptyDayAndAnOldCLI() throws {
        let day = try strip([job("a")])
        XCTAssertEqual([day.runsText, day.toComeText], ["no run yet", "nothing planned"])
        XCTAssertEqual(day.marks, [:])
        let url = Samples.folder.appendingPathComponent("status.json")
        let old = try JSONDecoder().decode(CLIStatusSnapshot.self, from: Data(contentsOf: url))
        XCTAssertNil(DayStrip(old, now: Date(), isOld: false), "a CLI that keeps no runs gives no strip, and not an empty day")
    }

    func testManyRunsShareAMark() throws {
        let day = try strip([
            job("com.noa.contacts-copy", [CLIDayRun(to: at("01:01"), status: "failed", runs: 39), CLIDayRun(to: at("07:14"), status: "failed")]),
            job("com.noa.other", [CLIDayRun(to: at("01:02"), status: "ok"), CLIDayRun(to: at("01:09"), status: "unknown")]),
        ])
        XCTAssertEqual(day.marks, [6: .failed, 43: .failed], "a mark is red when one run in it failed")
        XCTAssertEqual(day.failedName, "Contacts copy, 39 more")
        XCTAssertEqual(day.runsText, "42 runs so far, 40 failed")
    }

    func testAJobWithoutFixedTimesCountsFromItsLastRun() throws {
        let day = try strip([job("a", [CLIDayRun(to: at("07:30"), status: "ok")], every: 6 * 3600), job("off")])
        XCTAssertEqual(day.marks, [45: .ran, 81: .toCome, 117: .toCome], "13:30 and 19:30, and nothing for a job without a plan")
    }

    func testAnOldReadLeavesRunsThatNobodySaw() throws {
        let day = try strip([job("a", [CLIDayRun(to: at("05:00"), status: "ok")], later: [at("06:00"), at("09:00")])], read: "05:40", old: true)
        XCTAssertEqual(day.marks, [30: .ran, 36: .notSeen, 54: .toCome])
        XCTAssertEqual(day.toComeText, "2 more to come")
        XCTAssertTrue(day.runsText.hasPrefix("1 run until "))
        XCTAssertEqual(try XCTUnwrap(day.readUntil), 340.0 / 1440, accuracy: 0.0001)
        let fresh = try strip([job("a", later: [at("06:00")])], read: "05:59", now: "06:01")
        XCTAssertEqual(fresh.marks, [:], "a minute between two reads is not old")
    }

    func testARunWinsOverAPlanInTheSamePlace() throws {
        let plan = job("a", later: [at("07:50"), at("08:01")]), runs = job("b", [CLIDayRun(to: at("07:50"), status: "ok"), CLIDayRun(to: at("08:01"), status: "running"), CLIDayRun(to: at("08:02"), status: "ok")])
        for rows in [[plan, runs], [runs, plan]] {
            let day = try strip(rows, read: "07:45", now: "08:05", old: true)
            XCTAssertEqual(day.marks, [47: .ran, 48: .ran], "in any order of the jobs")
        }
        XCTAssertEqual(try strip([job("a", [CLIDayRun(to: at("07:50"), status: "unknown")])]).marks, [47: .unclear], "nobody saw how it ended, so it is not green")
    }

    func testManyTimesComeAsACount() throws {
        var row = job("a")
        row.laterToday = [CLIDueRuns(at: at("08:00"), runs: 10), CLIDueRuns(at: at("08:10"), runs: 10)]
        let day = try strip([row])
        XCTAssertEqual(day.toComeText, "20 more to come")
        XCTAssertEqual(day.marks, [48: .toCome, 49: .toCome])
        XCTAssertEqual(try strip([job("off")]).toComeText, "nothing planned")
    }

    func testTheHoursMoveWithTheClockChange() throws {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = try XCTUnwrap(TimeZone(identifier: "Europe/Berlin"))
        let url = Samples.folder.appendingPathComponent("status.json")
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        for (date, hours, six) in [("2026-03-29", 23.0, 5.0), ("2026-10-25", 25, 7), ("2026-12-22", 24, 6)] {
            let run = try XCTUnwrap(calendar.date(bySettingHour: 6, minute: 1, second: 0, of: XCTUnwrap(JobRunFormatting.parseDate("\(date)T12:00:00Z"))))
            object["groups"] = [["id": "g", "title": "g", "rows": try JSONSerialization.jsonObject(with: JSONEncoder().encode([job("a", [CLIDayRun(to: ISO8601DateFormatter().string(from: run), status: "ok")])]))]]
            let status = try JSONDecoder().decode(CLIStatusSnapshot.self, from: JSONSerialization.data(withJSONObject: object))
            let day = try XCTUnwrap(DayStrip(status, now: XCTUnwrap(JobRunFormatting.parseDate("\(date)T12:00:00Z")), isOld: false, calendar: calendar))
            XCTAssertEqual(day.hours.map(\.text), ["00:00", "06:00", "12:00", "18:00", "24:00"])
            XCTAssertEqual(day.hours[1].place, six / hours, accuracy: 0.0001, date)
            XCTAssertEqual(DayStrip.place(try XCTUnwrap(day.marks.keys.first)), day.hours[1].place, accuracy: 1.0 / 144, "the run of 06:01 stands at 06:00 on \(date)")
        }
    }

    func testTheStripReadsTheCLI() throws {
        let text = #"{"id":"a","name":"a","domain":"d","is_stage":false,"is_root":false,"running":false,"last_exit_code":0,"last_exit_text":"0","can_kickstart":true,"packaging":"direct","state":"ok","boot_time":"2026-12-22T00:00:00Z","later_today":[{"at":"2026-12-22T09:00:00Z","runs":10}],"interval_sec":300,"day_runs":[{"from":"2026-12-22T01:00:00Z","to":"2026-12-22T01:01:00Z","runs":2,"status":"failed","exit_code":1}]}"#
        let row = try JSONDecoder().decode(CLIJobRow.self, from: Data(text.utf8))
        XCTAssertEqual(row.dayRuns, [CLIDayRun(from: "2026-12-22T01:00:00Z", to: "2026-12-22T01:01:00Z", status: "failed", runs: 2)])
        XCTAssertEqual(row.bootTime, "2026-12-22T00:00:00Z")
        XCTAssertEqual(row.laterToday, [CLIDueRuns(at: "2026-12-22T09:00:00Z", runs: 10)])
        XCTAssertEqual(row.intervalSec, 300)
    }
}
