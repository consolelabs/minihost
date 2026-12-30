import AppKit
import MiniHostCore
import SwiftUI

/// The pictures of docs/design/signs. scripts/build.sh puts that folder into the app.
@MainActor
enum Signs {
    static let folder: URL? = {
        if let inside = Bundle.main.resourceURL?.appendingPathComponent("signs"), FileManager.default.fileExists(atPath: inside.appendingPathComponent("signs.json").path) { return inside }
        #if DEBUG // `swift run` and `swift test` have no app around them. A release build must not hold this path.
        return URL(fileURLWithPath: #filePath).appendingPathComponent("../../../docs/design/signs").standardizedFileURL
        #else
        return nil
        #endif
    }()
    static let catalog: SignCatalog = folder.map { (url: URL) -> SignCatalog in SignCatalog.read(url) } ?? .empty

    /// By name with its large and small letters, because a program "photos" is not the app "Photos".
    /// shortcut: read once, so an app that is installed later has its icon after the next start.
    private static let installed: [String: String] = {
        var paths: [String: String] = [:]
        for folder in [NSHomeDirectory() + "/Applications", "/Applications", "/System/Applications", "/System/Applications/Utilities"] {
            for file in (try? FileManager.default.contentsOfDirectory(atPath: folder)) ?? [] where file.hasSuffix(".app") { paths[String(file.dropLast(4))] = "\(folder)/\(file)" }
        }
        return paths
    }()
    private static var images: [String: NSImage] = [:]

    static func icon(ofApp name: String) -> NSImage? {
        guard let path = installed[name] else { return nil }
        return kept(path) { NSWorkspace.shared.icon(forFile: path) }.flatMap { isBlank($0, path) ? nil : $0 }
    }

    private static var blank: [String: Bool] = [:]
    /// An app that was built without a picture has an empty white tile, and that says less than the drawn sign.
    static func isBlank(_ image: NSImage, _ key: String) -> Bool {
        if let known = blank[key] { return known }
        guard let map = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 16, pixelsHigh: 16, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { return false }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: map)
        image.draw(in: NSRect(x: 0, y: 0, width: 16, height: 16))
        NSGraphicsContext.restoreGraphicsState()
        // The middle of the tile: a picture has light and dark there.
        let light = (4..<12).flatMap { (x: Int) in (4..<12).compactMap { (y: Int) in map.colorAt(x: x, y: y).map { ($0.redComponent + $0.greenComponent + $0.blueComponent) / 3 * $0.alphaComponent } } }
        let isBlank = (light.max() ?? 1) - (light.min() ?? 0) < 0.04 && (light.min() ?? 0) > 0.7
        blank[key] = isBlank
        return isBlank
    }

    static func picture(_ name: String) -> (image: NSImage, isDrawing: Bool)? {
        guard let folder, let file = SignCatalog.file(of: name, in: folder), let image = kept(file.path, { NSImage(contentsOf: file) }) else { return nil }
        return (image, file.pathExtension == "svg")
    }

    /// `side` and `width`: the box and the line of the drawing. 26 and 1.7 for a group of Home.
    static func line(_ draw: String, side: Int = 16, width: Double = 1.3) -> NSImage? {
        let svg = "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"\(side)\" height=\"\(side)\" viewBox=\"0 0 \(side) \(side)\" fill=\"none\" stroke=\"#000\" stroke-width=\"\(width)\" stroke-linecap=\"round\" stroke-linejoin=\"round\">\(draw)</svg>"
        return kept(draw) { NSImage(data: Data(svg.utf8)) }
    }

    /// The own picture of a person. One that cannot be drawn counts as none.
    static func picture(at file: URL) -> NSImage? { kept(file.path) { NSImage(contentsOf: file).flatMap { $0.isValid ? $0 : nil } } }

    private static func kept(_ key: String, _ make: () -> NSImage?) -> NSImage? {
        if let image = images[key] { return image }
        let image = make()
        images[key] = image
        return image
    }
}

/// The list of logos with what the person chose. The window sets it, so a new choice draws every page again.
private struct LogosKey: EnvironmentKey { static let defaultValue: SignCatalog? = nil }
extension EnvironmentValues { var logos: SignCatalog? { get { self[LogosKey.self] } set { self[LogosKey.self] = newValue } } }

/// The sign of a name, and `today` when nothing stands for it. The name is beside it, so VoiceOver skips it.
struct SignTile<Today: View>: View {
    let sign: SignCatalog.Sign?
    let size: CGFloat
    /// The flat tile in front of a job. The pages about the home have a rounder one with a shadow.
    var isFlat = false
    @ViewBuilder let today: () -> Today
    @Environment(\.isSnapshotMode) private var isSnapshot
    @Environment(\.colorScheme) private var scheme

    var body: some View { content.accessibilityHidden(true) }

    @ViewBuilder
    private var content: some View {
        if let file = sign?.file, let picture = Signs.picture(at: file) {
            if file.pathExtension == "icns" { image(picture, size).frame(width: size, height: size) } else { tile(picture, isDrawing: file.pathExtension == "svg") }
        // A drawn page is the same on every Mac, so it does not ask which apps are there.
        } else if !isSnapshot, let app = sign?.app, let icon = Signs.icon(ofApp: app) {
            image(icon, size).frame(width: size, height: size)
        } else if let sign, let name = sign.picture, let picture = Signs.picture(name) {
            if sign.isIcon { image(picture.image, size).frame(width: size, height: size) } else { tile(picture.image, isDrawing: picture.isDrawing) }
        } else if let draw = sign?.line, let line = Signs.line(draw) {
            // `.sign.kind` in window.css: as large as a logo, so the names stand in one line.
            RoundedRectangle(cornerRadius: size * 6 / 22, style: .continuous).fill(MHTheme(scheme).subtleBG).overlay(image(line, size * 15 / 22).foregroundStyle(MHTheme(scheme).ink2)).frame(width: size, height: size)
        } else if let tile = sign?.tile {
            SquircleIcon(symbol: tile.symbol, colors: MHTheme(scheme).sectionGradient(tile.hue), size: size)
        } else {
            today()
        }
    }

    private func image(_ image: NSImage, _ side: CGFloat) -> some View {
        Image(nsImage: image).renderingMode(sign?.line == nil ? .original : .template).resizable().interpolation(.high).scaledToFit().frame(width: side, height: side)
    }

    /// `.sign.white` in window.css and `.ab.wh` in wide-boards. White in dark mode too.
    private func tile(_ picture: NSImage, isDrawing: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: size * (isFlat ? 6 / 22 : 0.265), style: .continuous)
        return shape.fill(Color.white)
            .shadow(color: .black.opacity(isFlat ? 0 : 0.16), radius: 1.5, y: 1)
            .overlay(shape.stroke(Color.black.opacity(isFlat ? 0.12 : 0.1), lineWidth: 0.5))
            .overlay(image(picture, size * (isFlat ? (isDrawing ? 14 : 16) / 22 : 0.7)))
            .frame(width: size, height: size)
    }
}

/// A letter or a small mark on white, for what has no picture.
struct WhiteTile<Mark: View>: View {
    let size: CGFloat
    @ViewBuilder let mark: () -> Mark

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: size * 0.265, style: .continuous).fill(Color.white).shadow(color: .black.opacity(0.16), radius: 1.5, y: 1)
            mark().foregroundStyle(MHTheme.hex(0x3C3C3E)) // on white, also in dark
        }
        .frame(width: size, height: size)
    }
}
