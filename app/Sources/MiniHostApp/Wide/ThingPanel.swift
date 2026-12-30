import AppKit
import MiniHostCore
import SwiftUI

/// What is known about the picked thing, and what the person can say about it.
struct ThingPanel: View {
    let panel: HomePanel
    let act: (HomeAct) -> Void
    /// The address that is open in place.
    var address: String?
    let pick: (String) -> Void
    let openAddress: (String) -> Void
    var put: (String) -> Void = { _ in }
    let close: () -> Void
    @State private var says: String?
    /// Here and not in the part: ViewThatFits has two copies of each part.
    @State private var opened: Set<String> = []
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        ViewThatFits(in: .vertical) {
            words(t)
            SnapshotScroll { words(t) }
        }
        .glassPanel(t, close: close)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(panel.item.name)
        .alert(panel.button?.title ?? "", isPresented: Binding<Bool>(get: { says != nil }, set: { if !$0 { says = nil } }), presenting: says) { (_: String) in
            Button("Done") { says = nil }
        } message: { (text: String) in Text(text) }
    }

    /// The app asks nobody outside: it opens the browser of the person, or tells what to do.
    private func press(_ button: HomePanel.Button) {
        says = button.says
        if let page = HomeAddress.web(button.page) { NSWorkspace.shared.open(page) }
    }

    private func words(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if let back = panel.back {
                Button { pick(back.id) } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "chevron.left").font(.system(size: 10, weight: .semibold))
                        Text(back.name).font(.system(size: 12.5)).lineLimit(1)
                    }
                    .foregroundStyle(t.accentInk).frame(minHeight: 24).contentShape(Rectangle())
                }
                .buttonStyle(.plain).padding(.top, -6).padding(.bottom, 8).padding(.trailing, 24)
                .accessibilityLabel("Back to \(back.name)")
            }
            HStack(spacing: 12) {
                if panel.isList {} else if let app = panel.app { HomeAppIcon(app: app, size: 44).accessibilityHidden(true) } else { DeviceView(panel.item.sign, fit: 64, 46).opacity(panel.item.opacity).frame(width: 64, height: 46).accessibilityHidden(true) }
                VStack(alignment: .leading, spacing: 2) {
                    Text(panel.item.name).font(.system(size: 16, weight: .semibold)).foregroundStyle(t.ink1).lineLimit(2).padding(.trailing, 24)
                        .accessibilityAddTraits(.isHeader)
                    HomeWordLine(word: panel.item.word, light: panel.item.light, lines: 2)
                }
            }
            if !panel.text.isEmpty { paragraph(panel.text, t).padding(.top, panel.isList ? 2 : 10) }
            if !panel.acts.isEmpty { buttons.padding(.top, 11) }
            ForEach(panel.parts) { (part: HomePanel.Part) in
                let key = [panel.item.id, panel.app?.name ?? "", part.id].joined(separator: " ")
                HomePartView(part: part, isOpen: opened.contains(key), address: address, toggle: { () -> Void in opened.formSymmetricDifference([key]) }, pick: pick, openAddress: openAddress)
            }
            if !(panel.lines + panel.networks).isEmpty || panel.place != nil { PanelAbout(lines: panel.lines + panel.networks, place: panel.place, hint: panel.hint, put: put) }
            if let button = panel.button { SecondaryActionButton(title: button.title, primary: button.says != nil, isWide: true) { press(button) }.padding(.top, 11) }
        }
        .padding(18)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var buttons: some View {
        VStack(spacing: 7) {
            ForEach(panel.acts) { (one: HomeAct) in SecondaryActionButton(title: one.title, primary: one == .mine, isWide: true) { act(one) } }
        }
    }

    private func paragraph(_ text: String, _ t: MHTheme) -> some View {
        Text(text).font(.system(size: 12)).lineSpacing(3).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true)
    }
}

extension View {
    /// The frame of a panel beside the page, with its button to close it.
    func glassPanel(_ t: MHTheme, close: @escaping () -> Void) -> some View {
        frame(width: HomeLayout.panel)
            .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(t.windowBG).shadow(color: .black.opacity(0.10), radius: 14, y: 6))
            .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(t.cardBorder, lineWidth: 0.5).allowsHitTesting(false))
            .overlay(alignment: .topTrailing) {
                PaneClose(close: close).padding(10)
            }
    }
}

/// The name of a thing with its word under it.
struct HomeWordsView: View {
    let name, word: String
    let light: DeviceShape.Light
    let side: HomePlace.Side
    let width: Double
    /// A gray field under the name, for a thing that has no field of its own on the map.
    var isPicked = false, lines = 1
    /// A third line, in the question about private networks.
    var more = ""
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let edge: HorizontalAlignment = side == .under ? .center : side == .right ? .leading : .trailing
        VStack(alignment: edge, spacing: 0) {
            Text(name).font(.system(size: 12.5, weight: .semibold)).foregroundStyle(t.ink1).lineLimit(lines)
                .multilineTextAlignment(side == .under ? .center : side == .right ? .leading : .trailing)
                .frame(minHeight: 16)
                .background { if isPicked { RoundedRectangle(cornerRadius: 5, style: .continuous).fill(t.subtleBG).padding(.horizontal, -7) } }
            HomeWordLine(word: word, light: light)
            if !more.isEmpty { Text(more).font(.system(size: 12)).foregroundStyle(t.ink3).lineLimit(1).frame(minHeight: 16) }
        }
        .frame(width: width, alignment: Alignment(horizontal: edge, vertical: .top))
        .accessibilityElement(children: .combine)
    }
}

/// A word with the colour of its lamp before it. Nothing without a word.
struct HomeWordLine: View {
    let word: String
    let light: DeviceShape.Light
    /// Only the panel has room for a word on two lines.
    var lines = 1
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        if !word.isEmpty {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Circle().fill(color(t)).frame(width: 7, height: 7)
                Text(word).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(lines)
            }
            .frame(minHeight: 16)
        }
    }

    private func color(_ t: MHTheme) -> Color {
        switch light {
        case .up: return t.okDot
        case .warn: return t.warnDot
        case .busy: return t.accent
        case .off: return t.ink4
        }
    }
}

/// An app on a shelf. A dot says that it needs a look.
struct HomeAppIcon: View {
    let app: HomeApp
    let size: CGFloat
    @Environment(\.colorScheme) private var scheme
    @Environment(\.logos) private var logos

    var body: some View {
        let t = MHTheme(scheme)
        SignTile(sign: (logos ?? Signs.catalog).logo(of: .service(app)).sign, size: size) { () -> AnyView in
            AnyView(SquircleIcon(symbol: app.symbol, colors: t.sectionGradient(app.hue), size: size))
        }
            .overlay(alignment: .topTrailing) {
                if app.isSick { Circle().fill(t.warnDot).frame(width: 9, height: 9).overlay(Circle().strokeBorder(t.surfaceBG, lineWidth: 1.5).padding(-1.5)).offset(x: 3, y: -3) }
            }
    }
}

/// The button that closes what stands beside a page. Escape does the same.
struct PaneClose: View {
    let close: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Button(action: close) {
            Image(systemName: "xmark").font(.system(size: 8.5, weight: .medium)).foregroundStyle(t.ink2)
                .frame(width: 20, height: 20)
                .background(Circle().fill(t.subtleBG))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .keyboardShortcut(.cancelAction)
        .accessibilityLabel("Close")
    }
}
