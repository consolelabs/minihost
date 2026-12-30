import AppKit
import MiniHostCore
import SwiftUI

private struct SnapshotModeKey: EnvironmentKey {
    static let defaultValue = false
}

private struct SnapshotScrollKey: EnvironmentKey {
    static let defaultValue: CGFloat = 0
}

extension EnvironmentValues {
    /// How far down a drawn page is.
    var snapshotScroll: CGFloat {
        get { self[SnapshotScrollKey.self] }
        set { self[SnapshotScrollKey.self] = newValue }
    }

    var isSnapshotMode: Bool {
        get { self[SnapshotModeKey.self] }
        set { self[SnapshotModeKey.self] = newValue }
    }
}

struct MHTheme {
    let isDark: Bool

    init(_ scheme: ColorScheme) { self.isDark = scheme == .dark }

    /// How strong a drawing is. A pale one would get lost on the dark ground.
    func strength(_ value: Double) -> Double { isDark && value < 1 ? value + 0.15 : value }

    static func hex(_ v: UInt32, alpha: Double = 1.0) -> Color {
        Color(.sRGB,
              red: Double((v >> 16) & 0xFF) / 255.0,
              green: Double((v >> 8) & 0xFF) / 255.0,
              blue: Double(v & 0xFF) / 255.0,
              opacity: alpha)
    }

    var windowBG: Color { isDark ? Self.hex(0x1E1E20) : .white }
    var canvasBG: Color { isDark ? Self.hex(0x1E1E20) : .white }
    /// The style Glass lets the desktop through. `Look` sets it.
    nonisolated(unsafe) static var isGlass = false
    var surfaceBG: Color { isDark ? Self.hex(0x29292B) : Self.hex(0xF6F6F6) }
    var glassCard: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.08) : Self.hex(0xFFFFFF, alpha: 0.58) }
    // In a picture nothing stands behind the window, so its glass is a pale colour of a desktop.
    var glassGround: LinearGradient { LinearGradient(colors: isDark ? [Self.hex(0x26303B), Self.hex(0x22322F)] : [Self.hex(0xDCE8F0), Self.hex(0xD9E6DF)], startPoint: .topLeading, endPoint: .bottomTrailing) }
    var glassSidebar: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.05) : Self.hex(0xFFFFFF, alpha: 0.42) }
    var surface2BG: Color { isDark ? Self.hex(0x202022) : Self.hex(0xFBFBFB) }
    var sidebarBG: Color { isDark ? Self.hex(0x29292B) : Self.hex(0xF2F2F1) }
    var raisedBG: Color { isDark ? Self.hex(0x2B2B2E) : .white }
    var subtleBG: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.08) : Self.hex(0x000000, alpha: 0.05) }
    var hoverBG: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.05) : Self.hex(0x000000, alpha: 0.03) }
    var selectedBG: Color { isDark ? Self.hex(0x4092FF, alpha: 0.20) : Self.hex(0x0A6CF0, alpha: 0.12) }
    var hairline: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.10) : Self.hex(0x000000, alpha: 0.09) }
    var cardBorder: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.10) : Self.hex(0x000000, alpha: 0.09) }

    var ink1: Color { isDark ? Self.hex(0xF3F3F5) : Self.hex(0x1D1D1F) }
    var ink2: Color { isDark ? Self.hex(0xC6C6CB) : Self.hex(0x56565B) }
    var ink3: Color { isDark ? Self.hex(0xA1A1A7) : Self.hex(0x6E6E73) }
    var ink4: Color { isDark ? Self.hex(0x87878D) : Self.hex(0x8A8A8E) }

    var accent: Color { isDark ? Self.hex(0x4A96FF) : Self.hex(0x0A6CF0) }
    var accentInk: Color { isDark ? Self.hex(0x8EC4FF) : Self.hex(0x0050AD) }
    var accentSoft: Color { isDark ? Self.hex(0x4092FF, alpha: 0.17) : Self.hex(0x0A6CF0, alpha: 0.09) }

    var softBG: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.08) : Self.hex(0x000000, alpha: 0.05) }
    /// The edge of a button.
    var controlEdge: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.12) : Self.hex(0x000000, alpha: 0.16) }
    /// The picked row of a side list, and of a list beside its details.
    var sideBG: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.13) : Self.hex(0x000000, alpha: 0.085) }
    /// Every second row of a table without lines.
    var zebraBG: Color { isDark ? Self.hex(0xFFFFFF, alpha: 0.055) : Self.hex(0x000000, alpha: 0.035) }
    var pickedBG: Color { isDark ? Self.hex(0x4A4A4E) : .white }
    var accentFill: Color { isDark ? Self.hex(0x2478EE) : Self.hex(0x0A6CF0) }

    var okDot: Color { isDark ? Self.hex(0x3FCB82) : Self.hex(0x2DB56B) }
    var okInk: Color { isDark ? Self.hex(0x5EF2B6) : Self.hex(0x0F6B3A) }
    var okSoft: Color { isDark ? Self.hex(0x45F1A6, alpha: 0.13) : Self.hex(0x148A4C, alpha: 0.12) }

    var warnDot: Color { isDark ? Self.hex(0xF59E0B) : Self.hex(0xD97706) }
    var warnInk: Color { isDark ? Self.hex(0xFBBF24) : Self.hex(0x92400E) }
    var warnSoft: Color { isDark ? Self.hex(0xF59E0B, alpha: 0.15) : Self.hex(0xD97706, alpha: 0.12) }

    var errDot: Color { isDark ? Self.hex(0xFF6B6B) : Self.hex(0xD93036) }
    var errInk: Color { isDark ? Self.hex(0xFF9498) : Self.hex(0xA81D22) }
    var errSoft: Color { isDark ? Self.hex(0xFF6369, alpha: 0.15) : Self.hex(0xD93036, alpha: 0.12) }

    var teal: Color { isDark ? Self.hex(0x2DD4BF) : Self.hex(0x0D9488) }
    var tealInk: Color { isDark ? Self.hex(0x5EEAD4) : Self.hex(0x0F625C) }
    var purple: Color { isDark ? Self.hex(0xA78BFA) : Self.hex(0x7C4DFF) }
    // The device signs, DeviceShape.
    var deviceBody: Color { isDark ? Self.hex(0x5C5C61) : Self.hex(0xD6D6D9) }
    var devicePart: Color { isDark ? Self.hex(0x86868B) : Self.hex(0xAEAEB3) }
    var levelBlue: Color { isDark ? Self.hex(0x5B9CF6) : Self.hex(0x7FB2F8) }
    var levelWarn: Color { Self.hex(0xEBA54B) }

    var termBG: Color { Self.hex(0x11151D) }
    var termInk: Color { Self.hex(0xE6EDF3) }
    var termDim: Color { Self.hex(0x9AA5B5) }
    var termOK: Color { Self.hex(0x5EF2B6) }
    var termWarn: Color { Self.hex(0xFBBF24) }
    var termErr: Color { Self.hex(0xFF8085) }



    func sectionGradient(_ s: AppSection) -> [Color] {
        switch s {
        case .overview, .reports, .apps: return [Self.hex(0x0EA770), Self.hex(0x098351)]
        case .jobs: return [Self.hex(0x1493FE), Self.hex(0x0D6CFF)]
        case .network, .machines, .nearby: return [Self.hex(0x7480F5), Self.hex(0x545FE0)]
        case .home: return [Self.hex(0x5ECADE), Self.hex(0x44B8D0)]
        case .setup: return [Self.hex(0x858585), Self.hex(0x616161)]
        case .needsYou: return [Self.hex(0xF29720), Self.hex(0xED7017)]
        }
    }
}

/// What a colour says: fine, needs a look, failed, runs now, or nothing to say.
enum PillTone { case ok, warn, err, info, muted }

extension JobState {
    var tone: PillTone {
        switch self {
        case .failed: return .err
        // Should have run and did not, so somebody has to look.
        case .waiting, .notLoaded, .neverRun, .failedBefore, .noNews, .notSure: return .warn
        case .unknown, .notRead, .idle: return .muted
        case .running, .withAgent: return .info
        case .healthy: return .ok
        }
    }
}

extension MHTheme {
    func colors(_ tone: PillTone) -> (ink: Color, soft: Color) {
        switch tone {
        case .ok: return (okInk, okSoft)
        case .warn: return (warnInk, warnSoft)
        case .err: return (errInk, errSoft)
        case .info: return (accentInk, accentSoft)
        case .muted: return (ink2, subtleBG)
        }
    }

    func dot(_ tone: PillTone) -> Color {
        switch tone {
        case .ok: return okDot
        case .warn: return warnDot
        case .err: return errDot
        case .info: return accent
        case .muted: return ink4
        }
    }
}

/// A state in one word: a dot, and the word in its colour when somebody has to look or when it runs now.
struct StatusPill: View {
    let text: String
    let tone: PillTone
    /// On the colour of a picked row.
    var ink: Color?
    /// In a column of a table a long word ends in dots.
    var isTight = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 6) {
            Circle().fill(t.dot(tone)).frame(width: 7, height: 7)
            Text(text).font(.system(size: 12, weight: tone == .err ? .medium : .regular)).monospacedDigit().lineLimit(1)
        }
        .foregroundStyle(ink ?? (tone == .ok || tone == .muted ? t.ink2 : t.colors(tone).ink))
        .fixedSize(horizontal: !isTight, vertical: true)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(text)
        .accessibilityAddTraits(.isStaticText)
    }
}

/// A count or an address in quiet gray text.
struct CountChip: View {
    let text: String
    var monospaced = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Text(text)
            .font(monospaced ? .system(size: 11, design: .monospaced) : .system(size: 12).monospacedDigit())
            .foregroundStyle(t.ink3)
            .lineLimit(1)
            .fixedSize()
    }
}

struct SquircleIcon: View {
    let symbol: String
    let colors: [Color]
    var size: CGFloat = 22

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 6, style: .continuous)
                .fill(LinearGradient(colors: colors, startPoint: .top, endPoint: .bottom))
            RoundedRectangle(cornerRadius: 6, style: .continuous)
                .strokeBorder(.white.opacity(0.28), lineWidth: 0.5)
            Image(systemName: symbol)
                .font(.system(size: size * 0.52, weight: .semibold))
                .foregroundStyle(.white)
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

struct MiniHostAppIconView: View {
    var size: CGFloat = 32

    /// x, y, width, height, corner radius, colour on a 32 pt tile. docs/design/sync writes this line from logo.svg.
    private static let parts: [(CGFloat, CGFloat, CGFloat, CGFloat, CGFloat, UInt32)] = [(0, 0, 32, 32, 7.1845, 0x0D1117), (5.44, 11.3684, 21.12, 9.2632, 1.9761, 0xE6EDF3), (6.6133, 14.0856, 3.8288, 3.8288, 1.9144, 0x0D1117), (7.4779, 14.9502, 2.0996, 2.0996, 1.0498, 0x45F1A6), (20.5698, 15.3825, 1.0498, 1.2351, 0.3705, 0x0D1117), (22.4225, 15.3825, 1.0498, 1.2351, 0.3705, 0x0D1117)]

    var body: some View {
        Canvas { context, _ in
            let unit = size / 32
            for (x, y, width, height, radius, color) in Self.parts {
                let rect = CGRect(x: x * unit, y: y * unit, width: width * unit, height: height * unit)
                context.fill(Path(roundedRect: rect, cornerRadius: radius * unit, style: .circular), with: .color(MHTheme.hex(color)))
            }
        }
        .frame(width: size, height: size)
    }
}

struct InsetGroupCard<Content: View>: View {
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let shape = RoundedRectangle(cornerRadius: 11, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            content()
        }
        .background(shape.fill(t.cardBG))
        .clipShape(shape)
        .overlay(shape.strokeBorder(t.cardBorder, lineWidth: 0.5).allowsHitTesting(false))
    }
}

/// One past run. The shape says the result, so colour is not needed to read it.
struct RunDot: View {
    let tone: RunDotTone
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        switch tone {
        case .ok: Circle().fill(t.okDot).frame(width: 7, height: 7)
        case .unknown: Circle().strokeBorder(t.ink4, lineWidth: 1.5).frame(width: 7, height: 7)
        case .failed:
            Path { p in
                p.move(to: CGPoint(x: 0.5, y: 0.5)); p.addLine(to: CGPoint(x: 7.5, y: 7.5))
                p.move(to: CGPoint(x: 7.5, y: 0.5)); p.addLine(to: CGPoint(x: 0.5, y: 7.5))
            }
            .stroke(t.errDot, lineWidth: 1.6).frame(width: 8, height: 8)
        }
    }
}

struct UsageBar: View {
    let fraction: Double
    let warn: Bool
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let clamped = min(max(fraction, 0), 1)
        GeometryReader { geo in
            ZStack(alignment: .leading) {
                Capsule().fill(t.subtleBG)
                Capsule().fill(warn ? t.warnDot : t.okDot)
                    .frame(width: max(4, geo.size.width * clamped))
            }
        }
        .frame(height: 7)
    }
}

/// The end of a log. An error line is red, the rest is quiet.
struct TerminalLogView: View {
    let lines: [String]
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 3) {
            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                Text(line).font(.system(size: 10.5, design: .monospaced))
                    .foregroundStyle(line.contains("[err]") || line.lowercased().contains("error") ? t.errInk : t.ink3)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.horizontal, 10).padding(.vertical, 9)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(t.windowBG))
    }
}

struct SnapshotScroll<Content: View>: View {
    @ViewBuilder let content: () -> Content
    @Environment(\.isSnapshotMode) private var isSnapshot
    @Environment(\.snapshotScroll) private var scroll

    var body: some View {
        if isSnapshot {
            Color.clear
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .overlay(alignment: .topLeading) {
                    content()
                        .frame(maxWidth: .infinity, alignment: .topLeading)
                        .fixedSize(horizontal: false, vertical: true)
                        .offset(y: -scroll)
                }
                .clipped()
        } else {
            ScrollView(.vertical) {
                content()
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }
}

struct SecondaryActionButton: View {
    let title: String
    var symbol: String? = nil
    var primary: Bool = false
    var disabled: Bool = false
    /// On a coloured line, where gray on colour would look off.
    var isOnColour = false
    /// Takes its share of a row of buttons.
    var isWide = false
    /// Short buttons in a list get one width, so what stands before them lines up.
    var minWidth: CGFloat?
    var key: KeyboardShortcut?
    let action: () -> Void

    // One button for the window and for a picture. Two of them drifted apart, and only the one of the pictures was looked at.
    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                if let symbol { Image(systemName: symbol).font(.system(size: 11, weight: .medium)).accessibilityHidden(true) }
                Text(title).lineLimit(1)
            }
        }
        .buttonStyle(PageButtonStyle(isPrimary: primary, isWide: isWide, isOnColour: isOnColour, minWidth: minWidth))
        .keyboardShortcut(key).disabled(disabled).fixedSize(horizontal: !isWide, vertical: true)
    }
}

/// A button on a page, `.bt` in the design: 24 points high, 28 when it takes its share of a row.
struct PageButtonStyle: ButtonStyle {
    var isPrimary = false, isWide = false, isOnColour = false
    var minWidth: CGFloat?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        let t = MHTheme(scheme), shape = RoundedRectangle(cornerRadius: 7, style: .continuous)
        configuration.label
            .font(.system(size: 13)).foregroundStyle(isPrimary ? Color.white : t.ink1)
            .padding(.horizontal, isWide ? 6 : 11)
            .frame(minWidth: minWidth, maxWidth: isWide ? .infinity : nil).frame(height: isWide ? 28 : 24)
            .background(shape.fill(isPrimary ? t.accentFill : isOnColour ? t.windowBG : t.pickedBG).shadow(color: .black.opacity(isPrimary || t.isDark ? 0 : 0.08), radius: 0.5, y: 0.5))
            .overlay { if !isPrimary { shape.strokeBorder(t.controlEdge, lineWidth: 0.5) } }
            .brightness(configuration.isPressed ? (t.isDark ? 0.08 : -0.07) : 0)
            .opacity(isEnabled ? 1 : 0.45).contentShape(shape)
    }
}

/// Pale until something was read, so it never looks like a Mac that is fine.
func menuBarIconImage(hasFailedCheck: Bool, isUnread: Bool = false) -> NSImage {
    let img = NSImage(size: NSSize(width: 20, height: 18), flipped: false) { _ in
        guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
        let ink = NSColor.black.withAlphaComponent(isUnread ? 0.4 : 1)
        ink.setFill()
        NSBezierPath(roundedRect: NSRect(x: 1.0, y: 4.5, width: 17.5, height: 8.5), xRadius: 2.5, yRadius: 2.5).fill()
        ctx.setBlendMode(.clear)
        NSBezierPath(ovalIn: NSRect(x: 3.1, y: 6.75, width: 4.0, height: 4.0)).fill()
        NSBezierPath(roundedRect: NSRect(x: 13.0, y: 8.0, width: 1.3, height: 1.7), xRadius: 0.5, yRadius: 0.5).fill()
        NSBezierPath(roundedRect: NSRect(x: 15.1, y: 8.0, width: 1.3, height: 1.7), xRadius: 0.5, yRadius: 0.5).fill()
        if hasFailedCheck {
            NSBezierPath(ovalIn: NSRect(x: 14.3, y: 10.6, width: 5.4, height: 5.4)).fill()
        }
        ctx.setBlendMode(.normal)
        ink.setFill()
        NSBezierPath(ovalIn: NSRect(x: 4.1, y: 7.75, width: 2.0, height: 2.0)).fill()
        if hasFailedCheck {
            NSBezierPath(ovalIn: NSRect(x: 15.1, y: 11.4, width: 3.8, height: 3.8)).fill()
        }
        return true
    }
    img.isTemplate = true
    return img
}
