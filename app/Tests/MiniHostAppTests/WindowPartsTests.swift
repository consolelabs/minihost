import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

/// The window is made and laid out, and never shown.
@MainActor
final class WindowPartsTests: XCTestCase {
    private func window() -> NSWindow {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1060, height: 720), styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: true)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: MainWindowView(store: HostStore(previewStatus: nil)).frame(width: 1060, height: 720))
        window.contentView?.layoutSubtreeIfNeeded()
        return window
    }

    /// The panel goes from 8 to 221 points, and its button row from 8 to 44 below the top of the window.
    func testTheWindowButtonsStandInsideTheSidebar() throws {
        let window = window()
        XCTAssertTrue(window.styleMask.contains(.fullSizeContentView), "the view sets up its own window")
        window.layoutIfNeeded()
        let content = try XCTUnwrap(window.contentView)
        for kind in [NSWindow.ButtonType.closeButton, .miniaturizeButton, .zoomButton] {
            let button = try XCTUnwrap(window.standardWindowButton(kind))
            let frame = button.convert(button.bounds, to: nil)
            XCTAssertEqual(content.frame.height - frame.midY, 26, accuracy: 3)
            XCTAssertGreaterThan(frame.minX, 8)
            XCTAssertLessThan(frame.maxX, 221)
        }
    }

    func testTheTitleBarDoesNotTakeTheClicksOfThePageHead() throws {
        let window = window()
        window.layoutIfNeeded()
        let content = try XCTUnwrap(window.contentView)
        let refresh = NSPoint(x: 1060 - 35, y: content.frame.height - 33)
        let hit = try XCTUnwrap(content.superview?.hitTest(refresh))
        XCTAssertTrue(hit === content || hit.isDescendant(of: content), "\(type(of: hit)) lies over the button")
    }

    func testTheToolbarCannotBeHidden() async throws {
        let window = window()
        let toolbar = try XCTUnwrap(window.toolbar)
        XCTAssertFalse(toolbar.allowsUserCustomization)
        toolbar.isVisible = false
        for _ in 0 ..< 100 where !toolbar.isVisible { try await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(toolbar.isVisible, "the window buttons would leave the sidebar")
    }

    /// The smallest window is 920 by 620. A page that needs more width pushes the sidebar out, as the map once did.
    func testEveryPageFitsTheSmallestWindow() throws {
        func decode<T: CLIReport>(_ name: String) throws -> T {
            let url = Samples.folder.appendingPathComponent(name)
            return try JSONDecoder().decode(T.self, from: Data(contentsOf: url))
        }
        let store = HostStore(
            previewStatus: try decode("status.json"), previewDoctor: try decode("doctor.json"), previewTopology: try decode("topology.json"),
            previewDevices: try decode("device-list.json"), previewPlan: try decode("plan.json"), previewApplyDryRun: try decode("apply-dry-run-ok.json"), previewLogs: [:]
        )
        store.selectedJobID = store.status?.groups.flatMap(\.rows).first?.id
        for section in AppSection.pages {
            store.selectedSection = section
            let size = NSHostingController(rootView: MainWindowView(store: store)).sizeThatFits(in: NSSize(width: 920, height: 620))
            XCTAssertLessThanOrEqual(size.width, 920, section.title)
        }
    }
}
