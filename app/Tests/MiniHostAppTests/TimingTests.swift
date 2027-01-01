@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

@MainActor
final class TimingTests: XCTestCase {
    private var lines: [String] = [], now = 100.0

    private func timing(pressedAt: TimeInterval? = nil) -> Timing {
        let timing = Timing()
        timing.write = { [unowned self] in lines.append($0) }
        timing.clock = { [unowned self] in now }
        timing.pressed = { pressedAt }
        return timing
    }

    func testAClickIsTimedFromTheMomentOfThePress() {
        let timing = timing(pressedAt: 99.4)
        timing.opens("Reports")
        now = 100.2
        timing.draws("Reports", rows: false)
        timing.draws("Reports", rows: false)
        now = 101.4
        timing.draws("Reports", rows: true)
        timing.draws("Reports", rows: true)
        XCTAssertEqual(lines, ["Reports: click heard 600 ms", "Reports: drawn without rows 800 ms", "Reports: rows came 2000 ms"])
    }

    func testAPageThatWasLeftSaysNothingMore() {
        let timing = timing()
        timing.opens("Reports")
        timing.leaves()
        timing.draws("Reports", rows: true)
        XCTAssertEqual(lines, ["Reports: click heard 0 ms"])
    }

    func testOnlyASlowStepIsWritten() {
        let timing = timing()
        XCTAssertEqual(timing.step("rows") { 7 }, 7)
        timing.step("things.json") { now += 0.25 }
        XCTAssertEqual(lines, ["step things.json 250 ms"])
    }

    func testOnlyReportsStartsTheClock() {
        let old = Timing.shared.write
        defer { Timing.shared.write = old }
        Timing.shared.write = { [unowned self] in lines.append($0) }
        let store = HostStore(previewStatus: nil)
        for section in AppSection.pages { store.selectedSection = section }
        XCTAssertEqual(lines.filter { $0.contains("click heard") }.count, 1)
        XCTAssertTrue(lines.allSatisfy { !$0.contains(":") || $0.hasPrefix("Reports:") }, "\(lines)")
    }
}
