import XCTest
@testable import MiniHostCore

final class SettingsPaneTests: XCTestCase {
    func testEveryPaneHasOnePlaceInTheSidebar() {
        XCTAssertEqual(([.thisMac] + SettingsPane.groups.flatMap { $0 } + [.about]).map(\.id).sorted(), SettingsPane.allCases.map(\.id).sorted())
    }

    func testTheSearchFindsRowsByEveryWord() {
        XCTAssertTrue(SettingsPane.found("  ").isEmpty)
        XCTAssertEqual(SettingsPane.found("dock").map(\.pane), [.general])
        XCTAssertEqual(SettingsPane.found("LOGIN open").first?.rows, ["Open at login"])
        XCTAssertEqual(SettingsPane.found("menu bar number").first?.rows, ["Number of things that need you"])
        XCTAssertTrue(SettingsPane.found("spaceship").isEmpty)
    }

    func testBackAndForward() {
        var trail = SettingsTrail()
        trail.went(from: .general, to: .general)
        XCTAssertNil(trail.walk(isBack: true, from: .general))
        trail.went(from: .general, to: .machines)
        trail.went(from: .machines, to: .about)
        XCTAssertEqual(trail.walk(isBack: true, from: .about), .machines)
        trail.went(from: .about, to: .machines)
        XCTAssertEqual([trail.back, trail.forward], [[.general], [.about]])
        XCTAssertEqual(trail.walk(isBack: false, from: .machines), .about)
        trail.went(from: .machines, to: .about)
        XCTAssertEqual([trail.back, trail.forward], [[.general, .machines], []])
        // A press on another pane ends the way forward.
        _ = trail.walk(isBack: true, from: .about)
        trail.went(from: .about, to: .machines)
        trail.went(from: .machines, to: .reading)
        XCTAssertEqual([trail.back, trail.forward], [[.general, .machines], []])
    }
}
