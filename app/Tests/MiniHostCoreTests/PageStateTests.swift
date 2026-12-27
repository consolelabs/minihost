import Foundation
@testable import MiniHostCore
import XCTest

/// The cases PS-01 to PS-18 of docs/design/wide/BUILD-PLAN.md, part 2.
final class PageStateTests: XCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-24T07:50:00Z")!
    private let failed = CLIError("it broke"), missing = CLIError("no helper", exitCode: 127, kind: .missing)
    private func ago(_ minutes: Double) -> Date { now - minutes * 60 }

    private enum Track { case empty, reads, good(Double), again(Double), bad(CLIError, Double? = nil) }

    /// All parts of Home get `rest`, but for those that are named.
    private func home(_ rest: Track, _ named: [HomePart: Track] = [:]) -> ThingsHome {
        var home = ThingsHome()
        for part in PageState.homeNeeds {
            var track = ThingsTrack()
            switch named[part] ?? rest {
            case .empty: break
            case .reads: _ = track.start()
            case .good(let minutes): track = ThingsTrack(kept: ago(minutes))
            case .again(let minutes): track = ThingsTrack(kept: ago(minutes)); _ = track.start()
            case .bad(let error, let minutes): track = ThingsTrack(kept: minutes.map(ago)); track.end(error)
            }
            home.tracks[part] = track
        }
        return home
    }

    private func state(_ home: ThingsHome, _ needs: [HomePart] = PageState.homeNeeds, asked: Bool = true, at time: Date? = nil) -> PageState {
        PageState.of(needs: needs, home: home, asked: asked, now: time ?? now)
    }

    func testPS01NothingAskedAndNothingKept() {
        XCTAssertEqual(state(home(.empty), asked: false), .invite)
        XCTAssertEqual(state(ThingsHome(), asked: false), .invite)
    }

    func testPS02AKeptAnswerNeedsNoInvite() {
        XCTAssertEqual(state(home(.good(180)), asked: false), .old(at: ago(180), isReading: false))
        XCTAssertEqual(state(home(.empty, [.found: .good(180)]), asked: false), .old(at: ago(180), isReading: false))
    }

    func testPS03AllLoading() { XCTAssertEqual(state(home(.reads)), .firstScan(waiting: PageState.homeNeeds)) }

    func testPS04OneStillLoads() throws {
        var home = home(.good(0), [.found: .reads, .ports: .reads])
        try home.take(HomeSample.read("ports"), of: .ports)
        XCTAssertEqual(state(home), .firstScan(waiting: [.found]))
        XCTAssertEqual(home.things.filter { $0.kind == "port" }.count, 2)
        // The reads start one after the other. One that waits for its turn is no failure.
        var next = self.home(.good(0), [.found: .empty])
        next.want([.found])
        XCTAssertEqual(state(next), .firstScan(waiting: [.found]))
        XCTAssertEqual(PageState.of(needs: [.found], home: ThingsHome(), asked: true, now: now), .invite, "nothing was read and nothing waits")
        next.stopWaiting([.found], now: now)
        XCTAssertEqual(state(next), .partial(at: now, failed: [.found]), "Stop also ends what waits")
    }

    func testPS05AllFailed() {
        XCTAssertEqual(state(home(.bad(CLIError("later")), [.found: .bad(failed)])), .noAnswer(failed))
        XCTAssertEqual(state(home(.bad(failed), [.inside: .bad(missing)])), .noHelper)
    }

    func testPS06TheHelperIsMissingWithAKeptAnswer() {
        for minutes in [5.0, 180] {
            let home = home(.bad(missing, minutes))
            XCTAssertEqual(state(home), .old(at: ago(minutes), isReading: false))
            XCTAssertEqual(home.reason(PageState.homeNeeds), "Mini Host cannot find its helper.")
        }
    }

    func testPS07AllFresh() {
        XCTAssertEqual(state(home(.good(1), [.inside: .good(4)])), .fresh(at: ago(4)))
        XCTAssertEqual(state(home(.again(1))), .fresh(at: ago(1)))
    }

    func testPS08OneFailed() {
        let home = home(.good(1), [.found: .bad(failed, 3)])
        XCTAssertEqual(state(home), .partial(at: ago(1), failed: [.found]))
        XCTAssertEqual(state(home, [.ports, .map]), .fresh(at: ago(1)))
        // One that never answered is read again and again. The page does not go back to the first scan each time.
        var never = self.home(.good(1), [.found: .bad(failed)])
        XCTAssertEqual(never.tracks[.found]?.start(), true)
        XCTAssertEqual(state(never), .partial(at: ago(1), failed: [.found]))
        never = self.home(.bad(failed))
        for part in PageState.homeNeeds { _ = never.tracks[part]?.start() }
        XCTAssertEqual(state(never), .firstScan(waiting: PageState.homeNeeds), "Try Again with nothing to show")
    }

    func testPS09FailedTwoTimesAndOverTheLimit() {
        var home = home(.good(1), [.found: .bad(failed, 16)])
        home.tracks[.found]?.end(failed)
        XCTAssertEqual(state(home), .partial(at: ago(1), failed: [.found]))
        XCTAssertEqual(state(self.home(.good(1), [.found: .good(16)])), .partial(at: ago(1), failed: [.found]), "too old without an error")
        home.tracks[.found] = ThingsTrack(kept: ago(16), every: 10 * 60)
        XCTAssertEqual(state(home), .fresh(at: ago(16)), "a slow pace has a longer limit")
    }

    func testPS10AllOldAndAReadRuns() { XCTAssertEqual(state(home(.again(180))), .old(at: ago(180), isReading: true)) }

    func testPS11TheReadEndsWell() {
        var home = home(.again(180))
        for part in PageState.homeNeeds { home.tracks[part]?.end(at: now) }
        XCTAssertEqual(state(home), .fresh(at: now))
    }

    private func alone(_ change: (String) -> String = { $0 }) throws -> (ThingsHome, Date) {
        var home = home(.good(0))
        try home.take(HomeSample.read("alone", change: change), of: .found)
        let at = try XCTUnwrap(home.tracks[.found]?.at)
        for part in PageState.homeNeeds { home.tracks[part] = ThingsTrack(kept: at) }
        return (home, at)
    }

    func testPS12OnlyThisMac() throws {
        let (home, at) = try alone()
        XCTAssertEqual(state(home, at: at), .onlyThisMac(at: at))
        XCTAssertEqual(state(home, [.ports, .map], at: at), .fresh(at: at))
        var whole = ThingsHome()
        try whole.take(HomeSample.read("found") { $0.replacingOccurrences(of: "the account of the router", with: "Local Network") }, of: .found)
        let time = try XCTUnwrap(whole.tracks[.found]?.at)
        XCTAssertEqual(state(whole, [.found], at: time), .fresh(at: time), "the same gap with other things at home")
    }

    func testPS13OneMacWithoutTheGap() throws {
        let (home, at) = try alone { $0.replacingOccurrences(of: "Local Network", with: "Other") }
        XCTAssertEqual(state(home, at: at), .fresh(at: at))
    }

    func testPS14Exit4WithJSON() throws {
        var home = ThingsHome()
        try home.take(HomeSample.read("mixed", exit: 4), of: .copies)
        try home.take(HomeSample.read("mixed", exit: 4), of: .ports)
        XCTAssertNil(home.tracks[.copies]?.track.error)
        XCTAssertTrue(home.things.contains { $0.kind == "update" })
        XCTAssertEqual(home.tracks[.ports]?.track.phase, .empty)
        XCTAssertNotNil(home.tracks[.ports]?.track.error)
        try home.take(HomeSample.read("crashed", exit: 4), of: .ports)
        XCTAssertEqual(home.tracks[.ports]?.track.error?.message, "this part of Mini Host crashed, the others went on")
    }

    func testPS15AStoppedAnswerKeepsTheOldValue() throws {
        var home = try HomeSample.home([.inside])
        let before = home.things, at = home.tracks[.inside]?.at
        try home.take(HomeSample.read("stopped", exit: 4), of: .inside)
        XCTAssertEqual(home.things, before)
        XCTAssertEqual(home.tracks[.inside]?.at, at)
        XCTAssertEqual(home.tracks[.inside]?.track.error?.kind, .stopped)
    }

    func testPS16AnotherVersion() throws {
        let next = try HomeSample.read("found") { $0.replacingOccurrences(of: #""schema_version":1"#, with: #""schema_version":2"#) }
        var home = ThingsHome()
        home.take(next, of: .found)
        guard case .noAnswer(let error) = state(home, [.found]) else { return XCTFail("\(state(home, [.found]))") }
        XCTAssertEqual(error.kind, .wrongVersion)
        var kept = try HomeSample.home([.found])
        let before = kept.things, at = try XCTUnwrap(kept.tracks[.found]?.at)
        kept.take(next, of: .found)
        XCTAssertEqual(kept.things, before)
        XCTAssertEqual(state(kept, [.found], at: at), .old(at: at, isReading: false))
    }

    func testPS17TheClockWasSetBack() {
        var home = home(.good(-180))
        XCTAssertEqual(state(home), .fresh(at: now), "no time after now")
        home.clockIs(now)
        XCTAssertEqual(state(home, at: now + 15 * 60), .fresh(at: now))
        XCTAssertEqual(state(home, at: now + 15 * 60 + 1), .old(at: now, isReading: false))
    }

    func testPS18StopOnAnOldPage() {
        var home = home(.again(180))
        for part in PageState.homeNeeds { home.tracks[part]?.end(CLIError("Stop")) }
        XCTAssertEqual(state(home), .old(at: ago(180), isReading: false))
    }
}
