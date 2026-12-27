import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

@MainActor
final class SignsTests: XCTestCase {
    func testEveryPictureAndEveryLineCanBeDrawn() throws {
        XCTAssertNotNil(Signs.folder)
        for name in Array(Signs.catalog.apps.keys) + Array(Signs.catalog.logos.keys) {
            let image = try XCTUnwrap(Signs.picture(name)?.image, name)
            XCTAssertTrue(image.isValid && image.size.width > 0 && image.size.width == image.size.height, name)
        }
        for (name, kind) in Signs.catalog.kinds { XCTAssertEqual(Signs.line(kind.draw)?.size, NSSize(width: 16, height: 16), name) }
    }

    func testAnAppIsFoundByItsWholeName() {
        XCTAssertNotNil(Signs.icon(ofApp: "Calculator"))
        XCTAssertNil(Signs.icon(ofApp: "calculator"))
    }
}
