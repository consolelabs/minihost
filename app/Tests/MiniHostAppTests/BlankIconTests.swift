import AppKit
import UniformTypeIdentifiers
import XCTest
@testable import MiniHostApp

@MainActor
final class BlankIconTests: XCTestCase {
    func testAnEmptyTileIsNoPicture() {
        func tile(_ mark: Bool) -> NSImage {
            NSImage(size: NSSize(width: 32, height: 32), flipped: false) { area in
                NSColor(white: 0.93, alpha: 1).setFill()
                area.fill()
                if mark { NSColor.black.setFill(); NSRect(x: 10, y: 10, width: 8, height: 8).fill() }
                return true
            }
        }
        XCTAssertTrue(Signs.isBlank(tile(false), "blank"))
        XCTAssertFalse(Signs.isBlank(tile(true), "marked"))
    }

    func testTheGeneralIconIsNoPictureAndAPaleAppIsOne() {
        XCTAssertTrue(Signs.isBlank(NSWorkspace.shared.icon(for: .applicationBundle), "general"))
        for app in ["TextEdit", "Notes", "Reminders", "Calendar"] {
            XCTAssertFalse(Signs.isBlank(NSWorkspace.shared.icon(forFile: "/System/Applications/\(app).app"), app), app)
        }
    }

    /// Settings walks back to the pane that was open before.
    func testSettingsWalksBack() {
        let store = HostStore(previewStatus: nil)
        store.settingsPane = .machines
        store.walkSettings(isBack: true)
        XCTAssertEqual(store.settingsPane, .general)
        store.walkSettings(isBack: false)
        XCTAssertEqual(store.settingsPane, .machines)
        XCTAssertTrue(store.settingsTrail.forward.isEmpty)
    }
}
