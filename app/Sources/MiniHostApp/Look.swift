import AppKit
import Combine
import MiniHostCore
import SwiftUI

/// Light or dark, and Classic or Glass, for every window of the app. The one place that knows them.
@MainActor
final class Look: ObservableObject {
    static let shared = Look()
    @Published private(set) var brightness: Brightness
    @Published private(set) var style: PageStyle
    /// "Reduce transparency" of macOS. It is stronger than the choice here.
    @Published private(set) var isReduced: Bool
    private let preferences: AppPreferences
    private var watch: AnyCancellable?

    init(_ preferences: AppPreferences = AppPreferences(), isReduced: Bool = NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency) {
        self.preferences = preferences
        (brightness, style, self.isReduced) = (preferences.brightness, preferences.style, isReduced)
        MHTheme.isGlass = isGlass
        watch = NSWorkspace.shared.notificationCenter.publisher(for: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification).sink { [weak self] _ in
            MainActor.assumeIsolated { self?.follow(isReduced: NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency) }
        }
    }

    var isGlass: Bool { style == .glass && !isReduced }

    func follow(isReduced: Bool) {
        MHTheme.isGlass = style == .glass && !isReduced
        self.isReduced = isReduced
    }

    func set(_ style: PageStyle) {
        MHTheme.isGlass = style == .glass && !isReduced
        (self.style, preferences.style) = (style, style)
    }

    func set(_ brightness: Brightness) {
        (self.brightness, preferences.brightness) = (brightness, brightness)
        apply()
    }

    /// Nil follows macOS.
    func apply() {
        let name: NSAppearance.Name? = switch brightness {
        case .auto: nil
        case .light: .aqua
        case .dark: .darkAqua
        }
        NSApp?.appearance = name.flatMap { NSAppearance(named: $0) }
    }

    /// Only for a picture, and it is not kept.
    func draw(_ style: PageStyle) {
        MHTheme.isGlass = style == .glass
        (self.style, isReduced) = (style, false)
    }
}

/// What stands behind a page: the colour of the window, or what is behind the window.
struct PageGround: View {
    @ObservedObject var look = Look.shared
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    var body: some View {
        if look.isGlass, isSnapshot { drawn } else if look.isGlass { Blur().ignoresSafeArea() } else { MHTheme(scheme).windowBG.ignoresSafeArea() }
    }

    /// A picture has nothing behind its window, so a quiet desktop stands for it.
    private var drawn: some View {
        let colors: [UInt32] = scheme == .dark ? [0x1D2B38, 0x24302C] : [0xC3D8E4, 0xC9DAD2]
        return LinearGradient(colors: colors.map { MHTheme.hex($0) }, startPoint: .topLeading, endPoint: .bottomTrailing)
    }

    private struct Blur: NSViewRepresentable {
        func makeNSView(context _: Context) -> NSVisualEffectView {
            let view = NSVisualEffectView()
            (view.material, view.blendingMode, view.state) = (.underWindowBackground, .behindWindow, .followsWindowActiveState)
            return view
        }
        func updateNSView(_: NSVisualEffectView, context _: Context) {}
    }
}

extension MHTheme {
    /// A card, in the style that is on.
    var cardBG: Color { Self.isGlass ? glassCard : surfaceBG }
}
