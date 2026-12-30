import MiniHostCore
import SwiftUI

/// Refresh in the head of Home and Network, as on Overview and Jobs.
struct ReadHomeButton: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore

    var body: some View {
        HeadButton(symbol: "arrow.clockwise", label: store.isReadingHome ? "Refreshing" : "Refresh", isOff: store.isReadingHome) { store.readHomeAgain() }
    }
}

/// A row of the Network page: its sign, two lines of words, and what stands at its end.
struct NetRowView: View {
    let row: NetRow
    /// Its word and what it does.
    var button: (title: String, isOff: Bool, action: () -> Void)?
    var more: (title: String, isOff: Bool, action: () -> Void)?
    @Environment(\.colorScheme) private var scheme
    private var t: MHTheme { MHTheme(scheme) }

    var body: some View {
        HStack(spacing: 10) {
            sign.opacity(t.strength(row.isPale ? 0.5 : 1)).frame(width: 46, height: 36).accessibilityHidden(true)
            words
            if let button { SecondaryActionButton(title: button.title, disabled: button.isOff, action: button.action).accessibilityLabel("\(button.title), \(row.title)") }
            if let more { SecondaryActionButton(title: more.title, disabled: more.isOff, action: more.action).accessibilityLabel("\(more.title), \(row.title)") }
            if let bars = row.bars { signal(bars).accessibilityHidden(true) }
            if let state = row.state { StatusPill(text: state.word, tone: tone(state.tone)).frame(width: 134, alignment: .leading).accessibilityHidden(true) }
            if let port = row.port { Text(String(port)).font(.system(size: 12, design: .monospaced)).foregroundStyle(t.ink1).accessibilityHidden(true) }
            if let link = row.link { Text(link).font(.system(size: 12)).foregroundStyle(t.accentInk) }
        }
        .padding(.horizontal, 12)
        .frame(maxWidth: .infinity, minHeight: 47, alignment: .leading)
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(row.title).font(.system(size: 13)).foregroundStyle(row.isPale ? t.ink3 : t.ink1).lineLimit(1).help(row.title)
            if !row.text.isEmpty { Text(row.text).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(2) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(row.spoken)
    }

    private func tone(_ tone: NetRow.Tone) -> PillTone {
        switch tone {
        case .ok: return .ok
        case .info: return .info
        case .warn: return .warn
        case .bad: return .err
        case .muted: return .muted
        }
    }

    @ViewBuilder private var sign: some View {
        switch row.sign {
        case .none: Color.clear // it keeps the words in the column of the other rows
        case .internet: Image(systemName: "globe").font(.system(size: 20)).foregroundStyle(t.ink3)
        case .ports: Image(systemName: "list.bullet").font(.system(size: 18)).foregroundStyle(t.ink3)
        case .routes: Image(systemName: "link").font(.system(size: 18)).foregroundStyle(t.ink3)
        case .more: Image(systemName: "point.3.connected.trianglepath.dotted").font(.system(size: 18)).foregroundStyle(t.ink3)
        case .port(let program): SignTile(sign: Signs.catalog.sign(ofProgram: program), size: 28) { SquircleIcon(symbol: "network", colors: t.sectionGradient(.network), size: 28) }
        case .device(let kind): DeviceView(kind, fit: 44, 34)
        case .ring(let days, let part, let isLow): ring(days, part, isLow ? t.warnDot : t.okDot)
        case .unknown:
            Text("?").font(.system(size: 15)).foregroundStyle(t.ink3).frame(width: 24, height: 24)
                .overlay(RoundedRectangle(cornerRadius: 7).strokeBorder(t.ink4, style: StrokeStyle(lineWidth: 1.3, dash: [4, 3])))
        }
    }

    private func ring(_ days: Int?, _ part: Double, _ color: Color) -> some View {
        ZStack {
            Circle().stroke(t.cardBorder, lineWidth: 2.6)
            if part > 0 { Circle().trim(from: 0, to: part).stroke(color, style: StrokeStyle(lineWidth: 2.6, lineCap: .round)).rotationEffect(.degrees(-90)) }
            if let days { Text(String(days)).font(.system(size: 10, weight: .semibold)).foregroundStyle(t.ink1) }
        }
        .frame(width: 24, height: 24)
    }

    /// Four bars. When there is only one, it is amber.
    private func signal(_ bars: Int) -> some View {
        let on = bars == 1 ? t.warnDot : t.okDot
        return HStack(alignment: .bottom, spacing: 2) {
            ForEach(1 ..< 5, id: \.self) { (bar: Int) in
                RoundedRectangle(cornerRadius: 1.5).fill(bar > bars ? t.deviceBody : on).frame(width: 3.5, height: CGFloat(1 + 3 * bar))
            }
        }
    }
}

struct NetLink: View {
    let title: String, action: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Button(action: action) { Text(title).font(.system(size: 12)).foregroundStyle(MHTheme(scheme).accentInk).contentShape(Rectangle()) }.buttonStyle(.plain)
    }
}

/// The steps behind a button. Nothing runs from here.
struct NetHelpSheet: View {
    let store: HostStore, help: NetHelp, putBack: (PortID) -> Void, close: () -> Void
    @Environment(\.colorScheme) private var scheme
    private var t: MHTheme { MHTheme(scheme) }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(help.title).font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            ForEach([help.text] + help.steps, id: \.self) { (line: String) in
                Text(line).font(.system(size: 12.5)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            }
            if let line = help.copy { CommandRow(store: store, command: line) }
            HStack(spacing: 8) {
                if let id = help.back { SecondaryActionButton(title: HomeAct.putBack.title) { putBack(id); close() } }
                SecondaryActionButton(title: "Close", key: .cancelAction) { close() }
            }
            .frame(maxWidth: .infinity, alignment: .trailing)
        }
        .padding(20)
        .frame(width: 520)
        .background(t.windowBG)
    }
}
