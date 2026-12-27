import Foundation
@testable import MiniHostCore
import XCTest

/// Answers of the real CLI on a made-up Mac, see Fixtures/things/record.sh.
enum HomeSample {
    static func text(_ name: String) throws -> String {
        try String(contentsOf: XCTUnwrap(Bundle.module.url(forResource: "Fixtures/things/\(name)", withExtension: "json")), encoding: .utf8)
    }

    /// The whole way of an answer: the command, its exit code, then the client.
    static func read(_ name: String, exit: Int32 = 0, change: (String) -> String = { $0 }) throws -> Result<CLIResponse<ThingsReport>, CLIError> {
        struct Says: CommandRunning {
            let out: CommandOutput
            func run(_: String, args: [String], home _: String, timeout _: TimeInterval) -> CommandOutput {
                XCTAssertEqual(args, ["things", "--only", "found", "--json", "--timeout", "45s"])
                return out
            }
        }
        let out = try CommandOutput(exitCode: exit, stdout: change(text(name)), stderr: "")
        return MinihostCLIClient(binaryPath: "/bin/sh", configPath: nil, home: "/", runner: Says(out: out)).fetchThings(.found)
    }

    static func home(_ parts: [HomePart] = HomePart.readers) throws -> ThingsHome {
        var home = ThingsHome()
        for part in parts { try home.take(read(part.rawValue), of: part) }
        return home
    }
}

extension ThingsHome {
    /// For tests that are not about the clock: no answer is from the future.
    mutating func take(_ result: Result<CLIResponse<ThingsReport>, CLIError>, of part: HomePart) { take(result, of: part, now: .distantFuture) }
}

final class ThingsTests: XCTestCase {
    func testTheMergeGivesWhatTheCLIGivesForAllReadersAtOnce() throws {
        let whole = try HomeSample.read("all").get().value
        func flat(_ things: [Thing]) -> [String] {
            things.flatMap { t in ["\(t.id) \(t.kind) \(t.name) \(t.on ?? "") \(t.needs ?? [])"] + (t.facts ?? []).map { "\(t.id) \($0.name) \($0.value) \($0.sure) \($0.source)" } }
        }
        XCTAssertEqual(try flat(HomeSample.home().things), flat(whole.things))
        XCTAssertGreaterThan(whole.things.count, 8)
    }

    /// Each answer alone brings a `machine:this` with the name "This machine" and no fact. `ports` counts first.
    func testAnEmptyThisMacOfOneAnswerDoesNotTakeTheNameOfAnother() throws {
        let ports = try HomeSample.home([.ports]).things.first { $0.id == Thing.thisMac }
        XCTAssertEqual(ports?.name, "This machine")
        XCTAssertNil(ports?.facts)
        let mac = try XCTUnwrap(HomeSample.home([.ports, .found, .copies]).things.first { $0.id == Thing.thisMac })
        XCTAssertEqual(mac.name, "Studio mini")
        XCTAssertNotNil(mac.fact("this_mac"))
        XCTAssertEqual(try HomeSample.home([.ports, .copies]).things.filter { $0.id == Thing.thisMac }.count, 1)
    }

    func testTheFirstFactWins() throws {
        func answer(_ value: Int) throws -> ThingsReport {
            let text = #"{"schema_version":1,"at":"2026-12-24T07:50:00Z","readers":[],"gaps":[],"things":[{"id":"a","kind":"b","name":"n\#(value)","facts":[{"name":"x","value":\#(value),"sure":"read","source":"s","at":"2026-12-24T07:50:00Z","max_age_ns":0}]}]}"#
            return try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8))
        }
        let thing = try XCTUnwrap(ThingsMerge.join([.use: answer(3), .inside: answer(2), .copies: answer(1)], in: HomePart.readers).first)
        XCTAssertEqual(thing.name, "n2")
        XCTAssertEqual(thing.facts?.map(\.reading), [.sure(.number(2))])
    }

    func testWhatTheAppDoesNotKnowYetDoesNotBreakTheRead() throws {
        let report = try HomeSample.read("inside") {
            $0.replacingOccurrences(of: #""kind":"vm""#, with: #""kind":"new_kind","new":{"a":[1,null]}"#)
                .replacingOccurrences(of: #""readers":["#, with: #""new":[],"readers":[{"reader":"new_reader","ok":true,"new":1},"#)
                .replacingOccurrences(of: #""value":84,"unit":"percent","sure":"read""#, with: #""value":{"a":[84,null,true]},"unit":"new","new":1,"sure":"new_word""#)
        }.get().value
        XCTAssertEqual(report.things.map(\.kind), ["machine", "ups", "new_kind"])
        // How sure the new word is, nobody here knows. So it counts as the weakest one.
        XCTAssertEqual(report.things[1].fact("charge")?.reading, .guess(.object(["a": .list([.number(84), .null, .bool(true)])])))
    }

    func testAGuessStaysAGuess() throws {
        let ups = try XCTUnwrap(HomeSample.home().things.first { $0.kind == "ups" })
        XCTAssertEqual(ups.fact("minutes_left")?.reading, .guess(.number(67)))
        XCTAssertEqual(ups.fact("charge")?.reading, .sure(.number(84)))
        XCTAssertNil(ups.fact("load"), "not read is not 0")
    }

    func testNoneAndNotReadAreTwoAnswers() throws {
        let home = try HomeSample.home([.ports, .inside])
        XCTAssertEqual(home.list("copy", from: .copies), .notRead)
        XCTAssertEqual(home.list("gpu", from: .inside), try .nothing(missed: HomeSample.read("inside").get().value.gaps))
        guard case .found(let vms) = home.list("vm", from: .inside) else { return XCTFail("no vm") }
        XCTAssertEqual(vms.map(\.name), ["work"])
        var failed = ThingsHome()
        try failed.take(HomeSample.read("crashed", exit: 4), of: .ports)
        XCTAssertEqual(failed.list("port", from: .ports), .notRead)
    }

    func testAWarningAboutAStateThatChangesEndsWithItsAge() throws {
        let fact = try XCTUnwrap(HomeSample.home().things.first { $0.kind == "ups" }?.fact("on_battery"))
        let at = try XCTUnwrap(JobRunFormatting.parseDate(fact.at))
        XCTAssertNotNil(fact.look(now: at + 60))
        XCTAssertNil(fact.look(now: at + 61))
        XCTAssertEqual([fact.isOld(now: at + 60), fact.isOld(now: at + 61), fact.isOld(now: at - 120), fact.isOld(now: at - 121)], [false, true, false, true], "a clock can be two minutes off")
    }

    func testDatesWithNineDigitsOfASecond() throws {
        let seen = try XCTUnwrap(HomeSample.home().things.first { $0.name == "Attic" }?.fact("first_seen"))
        guard case .sure(.text(let time)) = seen.reading else { return XCTFail("no time") }
        XCTAssertNotNil(time.range(of: #"\.\d{7,9}Z$"#, options: .regularExpression), time)
        XCTAssertNotNil(JobRunFormatting.parseDate(time))
        let whole = try XCTUnwrap(JobRunFormatting.parseDate("2026-12-24T07:50:00Z")).timeIntervalSince1970
        for (text, more) in [("00.722139019Z", 0.722139019), ("00.5Z", 0.5), ("00.25Z", 0.25), ("00.123Z", 0.123)] {
            XCTAssertEqual(try XCTUnwrap(JobRunFormatting.parseDate("2026-12-24T07:50:\(text)")).timeIntervalSince1970, whole + more, accuracy: 0.00001, text)
        }
        XCTAssertEqual(try XCTUnwrap(JobRunFormatting.parseDate("2026-12-24T08:50:00.000000001+01:00")).timeIntervalSince1970, whole, accuracy: 0.00001)
        XCTAssertNil(JobRunFormatting.parseDate("tomorrow.5"))
    }

    func testAnAnswerCanBeKeptAndReadAgain() throws {
        let report = try HomeSample.read("all").get().value
        XCTAssertEqual(try JSONDecoder().decode(ThingsReport.self, from: JSONEncoder().encode(report)), report)
    }
}
