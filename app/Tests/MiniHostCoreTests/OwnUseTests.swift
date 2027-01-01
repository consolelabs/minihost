import Foundation
@testable import MiniHostCore
import XCTest

/// "Mini Host itself" on Settings. The home is the made-up one of Noa.
final class OwnUseTests: XCTestCase {
    private func processor(_ seconds: Double, of running: Double) -> [String]? {
        OwnUse(work: OwnWork(memory: nil, seconds: seconds, running: running), space: nil).rows.first.map { [$0.text, $0.value] }
    }

    func testTheMemoryIsTheNumberOfActivityMonitor() {
        XCTAssertEqual(OwnUse(work: OwnWork(memory: 38 << 20, seconds: nil, running: 0), space: nil).rows, [OwnUse.Row(title: "Memory", text: "The app, now", value: "38 MB")])
    }

    func testTheProcessorSinceTheStart() {
        let since = "The app and its helper, since the app started"
        XCTAssertEqual(processor(864, of: 86400), [since, "1.0% of one core"])
        XCTAssertEqual(processor(36 * 12.34, of: 3600), [since, "12.3% of one core"])
        XCTAssertEqual(processor(30, of: 86400), [since, "under 0.1% of one core"])
        XCTAssertEqual(processor(60, of: 86400), [since, "0.1% of one core"])
    }

    func testTheFirstHourSaysTheTime() {
        XCTAssertEqual(processor(24, of: 1230), ["The app and its helper, in its first 20 minutes awake", "2.0% of one core"])
        XCTAssertEqual(processor(24, of: 3599)?.first, "The app and its helper, in its first 59 minutes awake")
        XCTAssertEqual(processor(9, of: 300), ["The app and its helper, in its first 5 minutes awake", "3.0% of one core"])
        XCTAssertEqual(processor(9, of: 299), ["The app and its helper, since the app started", "Not measured yet"])
    }

    func testWhatNobodyReadHasNoRow() {
        XCTAssertEqual(OwnUse(work: nil, space: nil).rows, [])
        XCTAssertEqual(OwnUse(work: OwnWork(memory: nil, seconds: nil, running: 86400), space: OwnSpace(app: nil, measured: nil, other: nil)).rows, [])
    }

    /// A command that ended counts with what it waited for: here the shell in the shell does the work.
    func testACommandThatEndedCounts() throws {
        let before = try XCTUnwrap(OwnWork.used()), work = OwnWork.read()
        XCTAssertGreaterThanOrEqual(work.running, 0)
        let command = SystemProcessRunner().run("/bin/sh", args: ["-c", "/bin/sh -c 'i=0; while [ $i -lt 300000 ]; do i=$((i+1)); done'; exit 0"], home: NSTemporaryDirectory(), timeout: 30)
        XCTAssertEqual(command.exitCode, 0)
        XCTAssertGreaterThan(try XCTUnwrap(OwnWork.used()) - before, 0.1)
        #if canImport(Darwin)
        XCTAssertGreaterThan(try XCTUnwrap(work.memory), 1 << 20)
        #endif
    }

    func testTheSpaceIsASumWithItsLimit() {
        func row(_ app: Int64?, _ measured: Int64?, _ other: Int64?) -> OwnUse.Row? { OwnUse(work: nil, space: OwnSpace(app: app, measured: measured, other: other)).rows.first }
        XCTAssertEqual(row(14_000_000, 6_000_000, 1_200_000), OwnUse.Row(title: "Space on this Mac", text: "The app 14 MB, what it measured 6 MB, its other files 1 MB. It keeps what it measured under 16 MB.", value: "21 MB"))
        XCTAssertEqual(row(nil, 6_000_000, 0), OwnUse.Row(title: "Space on this Mac", text: "What it measured 6 MB, its other files 0 MB. It keeps what it measured under 16 MB. The app could not be read.", value: "at least 6 MB"))
        XCTAssertEqual(row(14_000_000, 40_000_000, 0)?.text, "The app 14 MB, what it measured 40 MB, its other files 0 MB.", "a limit that is not kept is not told")
    }

    /// Two files with holes, each as large as a number can say.
    func testTheSumOfSizesHasAnEnd() {
        XCTAssertEqual(OwnUse(work: nil, space: OwnSpace(app: .max, measured: 1, other: .max)).rows.count, 1)
        XCTAssertEqual([OwnSpace.sum(.max, .max), OwnSpace.sum(2, 3)], [.max, 5])
    }

    func testOnlyTheOwnFoldersAreCounted() throws {
        let files = FileManager.default, home = files.temporaryDirectory.appendingPathComponent("own-use-\(UUID().uuidString)")
        defer { try? files.removeItem(at: home) }
        func write(_ path: String, _ bytes: Int) throws {
            let file = home.appendingPathComponent(path)
            try files.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try Data(count: bytes).write(to: file)
        }
        XCTAssertEqual(OwnSpace.read(app: nil, home: home.path), OwnSpace(app: nil, measured: 0, other: 0), "nothing is there yet")
        try write(".local/state/minihost/use/2026-12-23.jsonl", 100)
        try write(".local/state/minihost/runs.json", 20)
        try write(".local/state/minihost-app/handoff/taken/one.json", 3)
        try write(".local/state/another/large.bin", 5000)
        try write("Mini Host.app/Contents/MacOS/Mini Host", 700)
        let link = home.appendingPathComponent(".local/state/minihost-app/link").path
        try files.createSymbolicLink(atPath: link, withDestinationPath: "/etc")
        let app = home.appendingPathComponent("Mini Host.app").path, space = OwnSpace.read(app: app, home: home.path)
        XCTAssertEqual(space, OwnSpace(app: 700, measured: 100, other: 23 + 4), "a link counts as itself, 4 bytes for its text")
        XCTAssertNil(OwnSpace.read(app: "/usr/local/bin", home: home.path).app, "a build that is no app")
    }

    func testOneLineSaysOnlyWhatWasMeasured() {
        let space = OwnSpace(app: 14_000_000, measured: 6_000_000, other: 1_000_000)
        XCTAssertEqual(OwnUse(work: OwnWork(memory: 38 << 20, seconds: 864, running: 86400), space: space).line, "Mini Host uses 38 MB of memory, 1.0% of one core and 21 MB of disk.")
        XCTAssertEqual(OwnUse(work: OwnWork(memory: 38 << 20, seconds: 5, running: 60), space: nil).line, "Mini Host uses 38 MB of memory.")
        XCTAssertEqual(OwnUse(work: nil, space: nil).line, "")
    }
}
