import MiniHostCore
import SwiftUI

/// A title and its card with rows.
struct ReportGroupView: View {
    let group: UseReport.Group
    let isOld: Bool
    let press: (UseReport.Button) -> Void
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                GroupTitle(title: group.title, detail: group.detail)
                if let chart = group.chart { Spacer(minLength: 8); ReportChartLegend(hasOdd: chart.days.contains(where: \.isOdd)).padding(.trailing, 12) }
            }
            InsetGroupCard {
                if let chart = group.chart { ReportChart(chart: chart, isOld: isOld) }
                ForEach(Array(group.rows.enumerated()), id: \.offset) { (index: Int, row: UseReport.Row) in
                    if index > 0 { RowLine().padding(.leading, row.sign == .none && group.rows[0].sign == .none ? 0 : 41) }
                    ReportRowView(row: row, hasSign: group.rows[0].sign != .none, isOld: isOld, press: press)
                }
            }
            if let note = group.note { Text(note).font(.system(size: 12)).foregroundStyle(MHTheme(scheme).ink3).padding(.horizontal, 12).padding(.top, 10) }
        }
    }
}

private struct ReportRowView: View {
    let row: UseReport.Row
    let hasSign, isOld: Bool
    let press: (UseReport.Button) -> Void
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        HStack(spacing: 10) {
            words.accessibilityElement(children: .ignore).accessibilityLabel(row.words)
            if let button = row.button { SecondaryActionButton(title: button.title) { press(button) } }
            if let state = row.state { StatusPill(text: state, tone: row.tone == .fine ? .ok : row.tone == .warn ? .warn : .muted).frame(width: 134, alignment: .leading).accessibilityHidden(true) }
        }
        .padding(.horizontal, 12).frame(minHeight: 47)
    }
    /// One stop for VoiceOver, with the number, the share and the state. The button is its own.
    private var words: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 10) {
            if hasSign { sign.frame(width: 30, height: 36).opacity(isOld ? 0.45 : 1) }
            VStack(alignment: .leading, spacing: 1) {
                Text(row.name).font(.system(size: 13)).foregroundStyle(t.ink1).lineLimit(1)
                if !row.under.isEmpty { Text(row.under).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(2) }
            }
            .padding(.vertical, 6).frame(maxWidth: .infinity, alignment: .leading)
            if let bar = row.bar { level(bar) }
            // Without a number its place stays empty, so that each bar starts in one line.
            if row.bar != nil || row.value != nil { Text(row.value ?? "").font(.system(size: 12)).monospacedDigit().foregroundStyle(isOld ? t.ink3 : t.ink2).lineLimit(1).frame(width: 88, alignment: .trailing) }
        }
    }
    @ViewBuilder
    private var sign: some View {
        let t = MHTheme(scheme)
        switch row.sign {
        case .program: SignTile(sign: Signs.catalog.sign(ofProgram: row.name), size: 26) { SquircleIcon(symbol: "app.fill", colors: t.sectionGradient(.setup), size: 26) }
        case .thisMac: DeviceView(ThisMac.sign, fit: 30, 24)
        case .device(let sign): DeviceView(sign, fit: 30, 24)
        case .unknown:
            Text("?").font(.system(size: 14, weight: .medium)).foregroundStyle(t.ink3).frame(width: 25, height: 25)
                .overlay { RoundedRectangle(cornerRadius: 7).strokeBorder(t.ink4, style: StrokeStyle(lineWidth: 1.3, dash: [4, 3])) }
        case .none: Color.clear
        }
    }
    @ViewBuilder
    private func level(_ bar: UseReport.Bar) -> some View {
        let t = MHTheme(scheme)
        if bar == .notMeasured {
            Path { (p: inout Path) in p.move(to: CGPoint(x: 0, y: 3)); p.addLine(to: CGPoint(x: 210, y: 3)) }
                .stroke(t.devicePart, style: StrokeStyle(lineWidth: 1.5, dash: [4, 3])).frame(width: 210, height: 6)
        } else {
            Capsule().fill(t.subtleBG).frame(width: 210, height: 6).overlay(alignment: .leading) {
                if bar.part > 0 { Capsule().fill(t.accent).frame(width: max(6, 210 * bar.part)) }
            }
        }
    }
}
