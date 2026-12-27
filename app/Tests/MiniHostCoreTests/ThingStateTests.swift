import Foundation
@testable import MiniHostCore
import XCTest

final class ThingStateTests: XCTestCase {
    /// Name, first state, "numbers" when they were read, events, last state, last action. "impossible" when the last event cannot come.
    private static let cases = """
    TC-THING-01 | not_seen |  | answers says_what numbers cable | linked | draw_the_cable_only
    TC-THING-02 | not_seen |  | answers silent | not_seen | take_the_pale_shape_away
    TC-THING-03 | known |  | cable | linked | draw_the_cable_only
    TC-THING-04 | known |  | cable numbers | linked | show_the_light_the_word_and_the_level
    TC-THING-05 | read |  | numbers | read | show_the_new_numbers
    TC-THING-06 | linked | numbers | cable_gone | read | take_the_cable_away
    TC-THING-07 | linked |  | cable_gone | known | take_the_cable_away
    TC-THING-08 | known |  | silent | old | make_it_paler_and_say_how_old
    TC-THING-09 | read | numbers | silent | old | make_it_paler_and_say_how_old
    TC-THING-10 | linked | numbers | silent silent | old | say_how_old
    TC-THING-11 | old | numbers | answers | known | keep_its_shape_and_read_again
    TC-THING-12 | old | numbers | answers numbers | read | show_the_light_the_word_and_the_level
    TC-THING-13 | old | numbers | too_long | gone | take_it_off_the_map_and_keep_it_in_the_list
    TC-THING-14 | gone |  | answers | known | keep_its_shape_and_read_again
    TC-THING-15 | gone |  | remove | not_seen | forget_it
    TC-THING-16 | gone |  | remove answers | seen | draw_a_pale_shape_and_its_address
    TC-THING-17 | seen |  | not_mine | not_ours | stop_reading_and_only_count_it
    TC-THING-18 | known |  | not_mine | not_ours | stop_reading_and_only_count_it
    TC-THING-19 | read | numbers | not_mine | not_ours | stop_reading_and_only_count_it
    TC-THING-20 | linked | numbers | not_mine answers | not_ours | only_count_it
    TC-THING-21 | old | numbers | not_mine | not_ours | stop_reading_and_only_count_it
    TC-THING-22 | gone |  | not_mine | not_ours | stop_reading_and_only_count_it
    TC-THING-23 | not_ours |  | mine | seen | draw_a_pale_shape_and_ask_what_it_is
    TC-THING-24 | seen |  | numbers | seen | impossible
    TC-THING-25 | seen |  | cable | seen | impossible
    TC-THING-26 | not_ours |  | numbers | not_ours | impossible
    TC-THING-27 | old | numbers | numbers | old | impossible
    TC-THING-28 | known |  | answers | known | turn_the_light_on
    TC-THING-29 | known |  | cable answers | linked | turn_the_light_on
    TC-THING-30 | seen |  | told | known | draw_what_the_person_said_and_remember_it
    TC-THING-31 | seen |  | told silent answers | known | keep_its_shape_and_read_again
    TC-THING-32 | known |  | told | known | impossible
    """.split(separator: "\n").map(String.init)

    private static func file(_ path: String) throws -> String {
        try String(contentsOf: URL(fileURLWithPath: #filePath).appendingPathComponent("../../../../\(path)").standardizedFileURL, encoding: .utf8)
    }

    private func groups(_ pattern: String, _ text: String) throws -> [[String]] {
        try NSRegularExpression(pattern: pattern, options: .anchorsMatchLines).matches(in: text, range: NSRange(text.startIndex..., in: text)).map { match in
            (1 ..< match.numberOfRanges).map { Range(match.range(at: $0), in: text).map { String(text[$0]) } ?? "" }
        }
    }

    func testTheCasesAreThoseOfTheSimulator() throws {
        let rows = try groups(#"^ *MachineCase\("(TC-THING-\d+)", "sm-thing", "(\w+)", SimContext\((?:thing_(numbers)=True)?\), \(([^)]*)\), "(\w+)"(?:, "(\w+)")?(?:, expect_(impossible)=True)?, description"#, Self.file("sim/cases.py"))
        let sim = rows.map { r in "\(r[0]) | \(r[1]) | \(r[2]) | \(r[3].filter { $0 != "\"" }.split(whereSeparator: { ", ".contains($0) }).joined(separator: " ")) | \(r[4]) | \(r[5])\(r[6])" }
        XCTAssertEqual(sim.count, try groups(#"(["']sm-thing["'])"#, Self.file("sim/cases.py")).count, "a case that this test cannot read")
        XCTAssertEqual(sim, Self.cases)
    }

    func testEachCase() throws {
        for row in Self.cases {
            let part = row.components(separatedBy: " | ")
            var thing = try ThingMachine(XCTUnwrap(ThingState(rawValue: part[1])), hasNumbers: part[2] == "numbers")
            var last: ThingAction?
            for event in part[3].split(separator: " ") { last = try thing.on(XCTUnwrap(ThingEvent(rawValue: String(event)))) }
            XCTAssertEqual(thing.state.rawValue, part[4], row)
            XCTAssertEqual(last?.rawValue ?? "impossible", part[5], row)
        }
    }

    /// All pairs, also those without a case. The table is the one of docs/design/STATE-MACHINES.md.
    func testEveryPairIsAsInTheTable() throws {
        let doc = try Self.file("docs/design/STATE-MACHINES.md"), start = try XCTUnwrap(doc.range(of: "(`sm-thing`)"))
        let rows = try groups(#"^\| `T\w+` \| `(\w+)` \| `(\w+)` \| (\S+) \| `(\w+)` \| `(\w+)` \|$"#, String(doc[start.upperBound...]))
        XCTAssertGreaterThan(rows.count, 25)
        for state in ThingState.allCases {
            for event in ThingEvent.allCases {
                for hasNumbers in [true, false] {
                    var thing = ThingMachine(state, hasNumbers: hasNumbers)
                    let action = thing.on(event)
                    let row = rows.first { $0[0] == state.rawValue && $0[1] == event.rawValue && ($0[2] != "`thing_numbers`" || hasNumbers) }
                    XCTAssertEqual(action?.rawValue, row?[3], "\(state) \(event)")
                    XCTAssertEqual(thing.state.rawValue, row?[4] ?? state.rawValue, "\(state) \(event)")
                }
            }
        }
    }

    func testNoOldNumberComesBack() {
        for (state, event) in [(ThingState.old, ThingEvent.answers), (.gone, .answers), (.gone, .remove), (.read, .notMine)] {
            var thing = ThingMachine(state, hasNumbers: true)
            _ = thing.on(event)
            XCTAssertFalse(thing.hasNumbers, "\(state) \(event)")
        }
        var known = ThingMachine(.known)
        _ = known.on(.numbers)
        XCTAssertTrue(known.hasNumbers)
        _ = known.on(.silent)
        XCTAssertTrue(known.hasNumbers, "what was read is kept")
    }
}
