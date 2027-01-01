import XCTest

final class AppearanceTests: XCTestCase {
    /// No page has a look of its own. Look.swift holds what the person chose, and the picture tool draws both.
    func testNoPageChoosesLightOrDarkItself() throws {
        let app = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../Sources/MiniHostApp").standardizedFileURL
        let files = try XCTUnwrap(FileManager.default.enumerator(at: app, includingPropertiesForKeys: nil)).compactMap { $0 as? URL }.filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 40)
        let own = try Regex(#"MHTheme\(\.(light|dark)\)|colorScheme, *\.(light|dark)|ColorScheme\.(light|dark)|preferredColorScheme|NSAppearance\(named"#)
        var found: [String] = []
        for file in files where !["Look.swift", "WindowCapture.swift", "OffscreenSnapshotRenderer.swift"].contains(file.lastPathComponent) {
            for (index, line) in try String(contentsOf: file, encoding: .utf8).split(separator: "\n", omittingEmptySubsequences: false).enumerated() where try own.firstMatch(in: line) != nil {
                found.append("\(file.lastPathComponent):\(index + 1) \(line.trimmingCharacters(in: .whitespaces))")
            }
        }
        XCTAssertEqual(found, [])
    }
}
