// swift-tools-version: 5.10
import PackageDescription

var products: [Product] = [.library(name: "MiniHostCore", targets: ["MiniHostCore"])]
var targets: [Target] = [
    .target(name: "MiniHostCore"),
    .testTarget(name: "MiniHostCoreTests", dependencies: ["MiniHostCore"], resources: [.copy("Fixtures")]),
]

// The app needs AppKit and SwiftUI. On Linux only the core builds.
#if os(macOS)
products.append(.executable(name: "MiniHostApp", targets: ["MiniHostApp"]))
targets += [
    .executableTarget(name: "MiniHostApp", dependencies: ["MiniHostCore"]),
    .testTarget(name: "MiniHostAppTests", dependencies: ["MiniHostCore", "MiniHostApp"]),
]
#endif

let package = Package(name: "MiniHostApp", platforms: [.macOS(.v14)], products: products, targets: targets)
