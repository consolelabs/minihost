import Foundation

/// The samples stay with the Core tests, which also run on Linux.
enum Samples {
    static let folder = URL(fileURLWithPath: #filePath).appendingPathComponent("../../MiniHostCoreTests/Fixtures").standardizedFileURL
}
