import MiniHostCore
import SwiftUI

/// The words, buttons and steps of a failed job, in the pane. It changes in place, there is no sheet.
struct IssueCardView: View {
    @ObservedObject var store: HostStore
    let row: CLIJobRow
    let card: IssueCard
    let canRun, hasLog: Bool
    let act: (IssueButton) -> Void
    @Environment(\.colorScheme) private var scheme
    @FocusState private var isOnSend: Bool

    private struct Shown: Equatable { let job: String; let card: IssueCard }

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 3) {
            Text(card.title).font(.system(size: 13.5, weight: .semibold)).foregroundStyle(card.isRed ? t.errInk : t.ink1)
            if let source = card.source { Text(source).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3) }
            if let line = card.errorLine { Text(line).font(.system(size: 11, design: .monospaced)).foregroundStyle(t.ink1).lineLimit(4).textSelection(.enabled) }
            if !card.text.isEmpty { Text(card.text).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3) }
        }
        .fixedSize(horizontal: false, vertical: true)
        .onChange(of: Shown(job: row.id, card: card)) { old, new in
            // Only a card that opens here takes the keys. A row that is picked with the arrows does not.
            if old.job == new.job, new.card.isAsking, !old.card.isAsking { DispatchQueue.main.async { isOnSend = true } }
            if let news = IssueCard.news(from: (old.job, old.card), to: (new.job, new.card)) { AccessibilityNotification.Announcement(news).post() }
        }
        if let packet = card.packet { packetBox(packet, t) }
        if !card.fixes.isEmpty { fixes(t) }
        if !card.buttons.isEmpty { buttons }
        if row.node.allows(.handToAgent), let why = store.sendBlock, card.hasBlocked { SayLine(text: why, tone: .warn) }
        if card.packet != nil {
            HStack {
                link(store.showsPacketText ? "Hide the exact text" : "Show the exact text", t) { store.showsPacketText.toggle() }
                if let only = card.group?.only {
                    Spacer(minLength: 0)
                    link(only, isOff: store.sendBlock != nil, t) { store.sendIssue(row, only: true) }
                }
            }
        } else {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(card.steps.enumerated()), id: \.offset) { index, step in stepLine(step, isFirst: index == 0, t) }
            }
            HStack {
                if !card.buttons.contains(.openLog) { link(card.title(of: .openLog), symbol: "doc.text", isOff: !hasLog, t) { act(.openLog) } }
                if card.canDismiss { link("Dismiss", isOff: store.sendBlock != nil, t) { act(.dismiss) } }
                Spacer(minLength: 0)
                if card.group == nil { link(store.showsIssueDetails ? "Hide details" : "Details", t) { store.showsIssueDetails.toggle() } }
            }
        }
    }

    private var buttons: some View {
        // Two such long words do not fit beside each other.
        let all = card.buttons, isTall = all.contains(.copyText), first = all.count == 3 || isTall ? Array(all.prefix(1)) : all, rest = Array(all.dropFirst(first.count))
        return VStack(spacing: 7) {
            HStack(spacing: 7) { ForEach(first, id: \.self) { button($0, isMain: card.isMainFirst && $0 == all.first) } }
            if isTall { ForEach(rest, id: \.self) { button($0, isMain: false) } } else if !rest.isEmpty { HStack(spacing: 7) { ForEach(rest, id: \.self) { button($0, isMain: false) } } }
        }
    }

    private func button(_ kind: IssueButton, isMain: Bool) -> some View {
        let symbol: String? = switch kind {
        case .openOrca, .sendAgain, .tryAgain: "paperplane"
        case .hand, .ask: "sparkle"
        case .claude: "terminal"
        case .copyText: "doc.on.doc"
        case .runAgain: "play"
        case .openLog: "doc.text"
        default: nil
        }
        let isOff = card.isOff(kind, on: row.node, mayRun: canRun, hasLog: hasLog, maySend: store.sendBlock == nil)
        return pressable(kind, isOff: isOff, SecondaryActionButton(title: card.title(of: kind), symbol: symbol, primary: isMain && !(card.isBlocked(kind) && isOff), disabled: isOff, isWide: true, key: kind == card.escape ? .cancelAction : nil) { act(kind) })
            // A disabled button loses its words on blue, so this one is only pale and does nothing.
            .opacity(kind == .sending ? 0.55 : 1)
            // Half of the card is too narrow for these words.
            .frame(width: kind == .hand && card.buttons.count > 1 ? 158 : nil)
    }

    /// How to fix it: each step with its number, and a button that opens the place or copies the command.
    private func fixes(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("How to fix").font(.system(size: 12, weight: .semibold)).foregroundStyle(t.ink1)
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(card.fixes.enumerated()), id: \.offset) { index, step in
                    if index > 0 { Rectangle().fill(t.hairline).frame(height: 0.5).padding(.leading, 28) }
                    HStack(alignment: .top, spacing: 8) {
                        Text("\(index + 1)").font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink2)
                            .frame(width: 20, height: 20).background(Circle().fill(t.hairline))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(step.title).font(.system(size: 12.5)).foregroundStyle(t.ink1).padding(.top, 2)
                            if !step.text.isEmpty { Text(step.text).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
                            if let button = step.button { SecondaryActionButton(title: button.title) { store.press(button, row) }.padding(.top, 4) }
                        }
                        .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                    }
                    .padding(.vertical, 8)
                }
            }
            .padding(.horizontal, 11).padding(.vertical, 2).background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.windowBG))
        }
    }

    /// Send takes Return and Space while it has the focus, so Return in the search field sends nothing.
    @ViewBuilder
    private func pressable(_ kind: IssueButton, isOff: Bool, _ button: some View) -> some View {
        if kind == .send {
            button.focusable(false).focusable(!isOff).focused($isOnSend)
                .onKeyPress(keys: [.return, .space, KeyEquivalent("\u{3}")], phases: .down) { _ in
                    act(kind)
                    return .handled
                }
        } else if kind == .sending {
            button.allowsHitTesting(false).accessibilityRepresentation { Text("Sending") }
        } else {
            button
        }
    }

    @ViewBuilder
    private func packetBox(_ packet: [(name: String, value: String)], _ t: MHTheme) -> some View {
        let shape = RoundedRectangle(cornerRadius: 9, style: .continuous), isMany = card.group != nil
        if store.showsPacketText, let text = store.packetText(for: row.id) {
            Text(text).font(.system(size: 10.5, design: .monospaced)).foregroundStyle(t.ink2).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                .padding(10).frame(maxWidth: .infinity, alignment: .leading).background(shape.fill(t.windowBG))
        } else {
            VStack(spacing: 0) {
                ForEach(Array(packet.enumerated()), id: \.offset) { index, line in
                    if index > 0 { Rectangle().fill(t.hairline).frame(height: 0.5) }
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Text(line.name).foregroundStyle(t.ink3).lineLimit(1).frame(minWidth: isMany ? 60 : nil, alignment: .leading)
                        Spacer(minLength: 0)
                        Text(line.value).monospacedDigit().foregroundStyle(t.ink1).multilineTextAlignment(.trailing).fixedSize(horizontal: false, vertical: true)
                            .layoutPriority(isMany ? 1 : 0) // Many steps: the time stays on one line, and the long name of a step is cut.
                    }
                    .font(.system(size: 12)).padding(.vertical, 7)
                }
            }
            .padding(.horizontal, 11).padding(.vertical, 3).background(shape.fill(t.windowBG))
        }
    }

    private func stepLine(_ step: IssueStep, isFirst: Bool, _ t: MHTheme) -> some View {
        let (symbol, tone): (String, PillTone) = switch step.kind {
        case .worked: ("checkmark", .ok)
        case .failed: ("xmark", .err)
        case .sent: ("paperplane", .info)
        case .unclear: ("clock", .warn)
        }
        let colors = t.colors(tone)
        return HStack(spacing: 8) {
            Image(systemName: symbol).font(.system(size: 9, weight: .bold)).foregroundStyle(colors.ink)
                .frame(width: 20, height: 20).background(Circle().fill(colors.soft)).accessibilityHidden(true)
            Text(step.text).fontWeight(.medium).foregroundStyle(t.ink1).lineLimit(1).minimumScaleFactor(0.8)
            Spacer(minLength: 0)
            Text(step.when).monospacedDigit().foregroundStyle(t.ink3).fixedSize()
        }
        .font(.system(size: 12)).frame(height: 29)
        .overlay(alignment: .topLeading) { if !isFirst { Rectangle().fill(t.ink4.opacity(0.5)).frame(width: 1, height: 10).offset(x: 9.5, y: -5) } }
        .accessibilityElement(children: .combine)
    }

    private func link(_ title: String, symbol: String? = nil, isOff: Bool = false, _ t: MHTheme, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 5) {
                if let symbol { Image(systemName: symbol).font(.system(size: 11)).accessibilityHidden(true) }
                Text(title)
            }
            .font(.system(size: 12)).foregroundStyle(t.accentInk).contentShape(Rectangle())
        }
        .buttonStyle(.plain).disabled(isOff).opacity(isOff ? 0.45 : 1)
    }
}
