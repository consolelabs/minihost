import Foundation
@testable import MiniHostCore
import XCTest

/// The drawings of the app against `sign()` of the boards. The list is made new in each run, so a change on the boards turns this red.
final class DeviceShapeTests: XCTestCase {
    private struct Drawn: Decodable {
        /// `ink`: each colour in the light and in the dark theme.
        struct Part: Decodable { let form: String, n: Numbers, ink: [[String]], alpha, line: Double, dash: [Double] }
        /// The numbers of a shape, or the steps of a path.
        struct Numbers: Decodable {
            let steps: [[Double]]
            init(from decoder: Decoder) throws {
                let value = try decoder.singleValueContainer()
                steps = try (try? value.decode([[Double]].self)) ?? [value.decode([Double].self)]
            }
        }
        let sign: String, size: [Double], parts: [Part]
    }

    func testEveryDeviceIsTheDeviceOfTheBoards() throws {
        let list = try boardSigns()
        XCTAssertEqual(list.map(\.sign).sorted(), DeviceShape.Sign.allCases.map(\.rawValue).sorted())
        for d in list {
            let shape = DeviceShape(try XCTUnwrap(.init(rawValue: d.sign)))
            same([[shape.width, shape.height]], [d.size], d.sign)
            XCTAssertEqual(shape.parts.count, d.parts.count, d.sign)
            for (i, (ours, theirs)) in zip(shape.parts, d.parts).enumerated() {
                let name = "\(d.sign), part \(i)", (form, steps) = Self.plain(ours.form)
                XCTAssertEqual(form, theirs.form, name)
                same(steps, theirs.n.steps, name)
                same([[ours.alpha, ours.line] + ours.dash], [[theirs.alpha, theirs.line] + theirs.dash], name)
                XCTAssertEqual(ours.ink.map { [Self.hex($0.light), Self.hex($0.dark)] }, theirs.ink, name)
            }
        }
    }

    func testAWiFiPointIsASmallerRouterInEveryHolder() {
        let router = DeviceShape(.router), point = DeviceShape(.mesh)
        XCTAssertEqual(point.parts, router.parts)
        XCTAssertEqual(point.width * point.fit(44, 34), router.width * router.fit(44, 34) * 0.72, accuracy: 0.001)
        for shape in DeviceShape.Sign.allCases.map(DeviceShape.init) {
            XCTAssertTrue(shape.width * shape.fit(44, 34) < 44.001 && shape.height * shape.fit(44, 34) < 34.001)
        }
    }

    private func same(_ a: [[Double]], _ b: [[Double]], _ name: String) {
        XCTAssertEqual(a.map(\.count), b.map(\.count), name)
        for (x, y) in zip(a.joined(), b.joined()) { XCTAssertEqual(x, y, accuracy: 0.001, name) }
    }

    private static func hex(_ ink: UInt32) -> String { String(format: "#%06X", ink) }

    private static func plain(_ form: DeviceShape.Form) -> (String, [[Double]]) {
        switch form {
        case let .rect(x, y, w, h, r): return ("rect", [[x, y, w, h, r]])
        case let .circle(x, y, r): return ("circle", [[x, y, r]])
        case let .mark(x, y, size): return ("mark", [[x, y, size]])
        case let .path(steps): return ("path", steps)
        }
    }

    private func boardSigns() throws -> [Drawn] {
        let script = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../docs/design/wide-boards").standardizedFileURL
        // A Mac without Homebrew has Python 3.9. There the boards cannot be asked, and the board checks on Linux hold the same rule.
        let version = Process()
        version.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        version.arguments = ["python3", "-c", "import sys; sys.exit(sys.version_info < (3, 12))"]
        try version.run()
        version.waitUntilExit()
        try XCTSkipIf(version.terminationStatus != 0, "wide-boards --shapes needs python3 of version 3.12 or newer")
        let run = Process(), out = Pipe()
        run.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        run.arguments = ["python3", script.path, "--shapes"]
        run.standardOutput = out
        try run.run()
        let data = out.fileHandleForReading.readDataToEndOfFile()
        run.waitUntilExit()
        XCTAssertEqual(run.terminationStatus, 0, "wide-boards --shapes")
        return try JSONDecoder().decode([Drawn].self, from: data)
    }
}
