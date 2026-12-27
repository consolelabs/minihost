import MiniHostCore
import SwiftUI

/// Draws a device. The shapes come from DeviceShape.
struct DeviceView: View {
    let shape: DeviceShape
    var scale: CGFloat = 1
    @Environment(\.colorScheme) private var scheme

    init(shape: DeviceShape, scale: CGFloat = 1) { (self.shape, self.scale) = (shape, scale) }

    /// As large as fits into a holder.
    init(_ sign: DeviceShape.Sign, fit width: Double, _ height: Double) {
        let shape = DeviceShape(sign)
        self.init(shape: shape, scale: shape.fit(width, height))
    }

    var body: some View {
        let isDark = scheme == .dark
        Canvas { (context: inout GraphicsContext, _: CGSize) in
            context.scaleBy(x: scale * shape.zoom, y: scale * shape.zoom)
            for part in shape.parts {
                var layer = context
                layer.opacity = part.alpha
                let inks = part.ink.map { (ink: DeviceShape.Ink) -> Color in MHTheme.hex(isDark ? ink.dark : ink.light) }
                if case .mark(let x, let y, let size) = part.form {
                    let mark = layer.resolve(Text("?").font(.system(size: size, weight: .semibold)).foregroundColor(inks[0]))
                    let box = mark.measure(in: CGSize(width: 100, height: 100))
                    layer.draw(mark, at: CGPoint(x: x - box.width / 2, y: y - mark.firstBaseline(in: box)), anchor: .topLeading)
                    continue
                }
                let path = Self.path(part.form), box = path.boundingRect
                let paint: GraphicsContext.Shading = inks.count == 1 ? .color(inks[0])
                    : .linearGradient(Gradient(colors: inks), startPoint: CGPoint(x: box.midX, y: box.minY), endPoint: CGPoint(x: box.midX, y: box.maxY))
                if part.line > 0 {
                    layer.stroke(path, with: paint, style: StrokeStyle(lineWidth: part.line, dash: part.dash.map { (length: Double) -> CGFloat in CGFloat(length) }))
                } else {
                    layer.fill(path, with: paint)
                }
            }
        }
        .frame(width: shape.width * scale, height: shape.height * scale)
        .accessibilityHidden(true)
    }

    private static func path(_ form: DeviceShape.Form) -> Path {
        switch form {
        case .rect(let x, let y, let w, let h, let r): return Path(roundedRect: CGRect(x: x, y: y, width: w, height: h), cornerRadius: r)
        case .circle(let x, let y, let r): return Path(ellipseIn: CGRect(x: x - r, y: y - r, width: 2 * r, height: 2 * r))
        case .mark: return Path()
        case .path(let steps):
            var path = Path()
            for (i, n) in steps.enumerated() {
                if n.count == 6 {
                    path.addCurve(to: CGPoint(x: n[4], y: n[5]), control1: CGPoint(x: n[0], y: n[1]), control2: CGPoint(x: n[2], y: n[3]))
                } else if i == 0 {
                    path.move(to: CGPoint(x: n[0], y: n[1]))
                } else {
                    path.addLine(to: CGPoint(x: n[0], y: n[1]))
                }
            }
            path.closeSubpath()
            return path
        }
    }
}

/// The machine in the button of the sidebar and in its menu. Nil is all machines: a MacBook with a Mac mini in front of it.
struct MachineSign: View {
    let sign: DeviceShape.Sign?
    let ground: Color

    var body: some View {
        ZStack {
            if let sign {
                DeviceView(sign, fit: 34, 26)
            } else {
                DeviceView(shape: DeviceShape(.book), scale: 0.25).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                DeviceView(shape: DeviceShape(.mini), scale: 0.24).padding(1.4)
                    .background(RoundedRectangle(cornerRadius: 3).fill(ground)) // keeps the two apart
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
            }
        }
        .frame(width: 38, height: 28)
    }
}
