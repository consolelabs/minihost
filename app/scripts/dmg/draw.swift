// The picture behind the icons of the disk image. After a change here:
//   swift app/scripts/dmg/draw.swift app/scripts/dmg/background.png
// layout.py puts the icons at 180, 180 and at 460, 180.
import AppKit

let width = 640, height = 400
func rgb(_ hex: Int) -> NSColor {
    NSColor(srgbRed: CGFloat(hex >> 16) / 255, green: CGFloat(hex >> 8 & 255) / 255, blue: CGFloat(hex & 255) / 255, alpha: 1)
}
let ground = rgb(0xf5f7f9), grid = rgb(0xd6dce3), mark = rgb(0x8d97a5), title = rgb(0x12161c), small = rgb(0x5b6573), lamp = rgb(0x1fa463)

guard CommandLine.arguments.count == 2,
      let map = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: width * 2, pixelsHigh: height * 2, bitsPerSample: 8, samplesPerPixel: 4,
                                 hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)?
          .retagging(with: .sRGB),
      let context = NSGraphicsContext(bitmapImageRep: map)?.cgContext
else { fatalError("usage: swift draw.swift OUT.png") }
context.scaleBy(x: 2, y: 2)
context.translateBy(x: 0, y: CGFloat(height))
context.scaleBy(x: 1, y: -1)
NSGraphicsContext.current = NSGraphicsContext(cgContext: context, flipped: true)

func fill(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ color: NSColor) {
    color.setFill()
    NSRect(x: x, y: y, width: w, height: h).fill(using: .sourceOver)
}
func line(_ points: [(CGFloat, CGFloat)]) {
    let path = NSBezierPath()
    path.lineWidth = 1.5
    path.move(to: NSPoint(x: points[0].0, y: points[0].1))
    for point in points.dropFirst() { path.line(to: NSPoint(x: point.0, y: point.1)) }
    mark.setStroke()
    path.stroke()
}
func text(_ words: String, _ x: CGFloat, base: CGFloat, _ font: NSFont, _ color: NSColor, toTheRight: Bool = false) {
    let line = NSAttributedString(string: words, attributes: [.font: font, .foregroundColor: color])
    line.draw(at: NSPoint(x: toTheRight ? x - line.size().width : x, y: base - font.ascender))
}

fill(0, 0, CGFloat(width), CGFloat(height), ground)
// The grid fades out before it reaches the words above and below.
func strength(_ y: CGFloat) -> CGFloat { max(0, min(1, (y - 60) / 60, (335 - y) / 75)) }
for y in stride(from: CGFloat(60), to: 340, by: 20) { fill(0, y, CGFloat(width), 1, grid.withAlphaComponent(strength(y))) }
for x in stride(from: CGFloat(0), to: CGFloat(width), by: 20) {
    for y in stride(from: CGFloat(60), to: 340, by: 1) where Int(y) % 20 != 0 { fill(x, y, 1, 1, grid.withAlphaComponent(strength(y))) }
}

let long: CGFloat = 11
for left in [CGFloat(100), 380] {
    let right = left + 160, top: CGFloat = 100, bottom: CGFloat = 280
    line([(left, top + long), (left, top), (left + long, top)])
    line([(right - long, top), (right, top), (right, top + long)])
    line([(right, bottom - long), (right, bottom), (right - long, bottom)])
    line([(left + long, bottom), (left, bottom), (left, bottom - long)])
}
line([(260, 180), (373, 180)])
line([(366, 174), (373, 180), (366, 186)])
fill(256.5, 176.5, 7, 7, lamp)

let mono = NSFont.monospacedSystemFont(ofSize: 11, weight: .regular)
text("Drag Mini Host to Applications", 30, base: 46, .systemFont(ofSize: 15, weight: .semibold), title)
text("macOS 14 or later", 30, base: 368, mono, small)
text("consolelabs/minihost", 610, base: 368, mono, small, toTheRight: true)

map.size = NSSize(width: width, height: height) // 144 dots per inch: sharp on a Retina screen, and still 640 wide
try map.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
