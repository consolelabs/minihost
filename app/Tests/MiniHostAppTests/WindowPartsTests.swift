import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

/// The window is made and laid out, and never shown.
@MainActor
final class WindowPartsTests: XCTestCase {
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
        for section in AppSection.pages + [.needsYou, .machines, .nearby] {
            store.selectedSection = section
            let size = NSHostingController(rootView: MainWindowView(store: store)).sizeThatFits(in: NSSize(width: 920, height: 620))
            XCTAssertLessThanOrEqual(size.width, 920, section.title)
        }
    }
}
