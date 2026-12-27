@testable import MiniHostCore
import XCTest

final class AppReleaseTests: XCTestCase {
    func testAboutSaysTheVersionAndTheBuild() {
        XCTAssertEqual(AppRelease.text(["CFBundleShortVersionString": "1.0.0", "CFBundleVersion": "20261227.093000"]), "1.0.0 (20261227.093000)")
        XCTAssertEqual(AppRelease.text(["CFBundleShortVersionString": "1.0.0"]), "Development build")
        XCTAssertEqual(AppRelease.text(nil), "Development build")
    }

    func testWhatIsNewOpensTheReleases() {
        let links = AppRelease.links(["MHPublicSource": true])
        XCTAssertEqual(links.map(\.id), ["What is new", "Source on GitHub"])
        XCTAssertEqual(links.first?.address, "https://github.com/consolelabs/minihost/releases")
        XCTAssertTrue(links.allSatisfy { URL(string: $0.address) != nil })
        XCTAssertTrue(AppRelease.links([:]).isEmpty, "a build that is not for other people links to no private page")
    }
}
