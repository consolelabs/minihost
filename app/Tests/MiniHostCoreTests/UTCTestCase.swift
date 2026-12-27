import XCTest

/// The samples say hours of UTC. A machine with another time zone would show another hour, and near midnight another day.
class UTCTestCase: XCTestCase {
    override func setUp() {
        super.setUp()
        let zone = NSTimeZone.default
        NSTimeZone.default = TimeZone(identifier: "UTC")!
        addTeardownBlock { NSTimeZone.default = zone }
    }
}
