import AppKit
import MiniHostCore
import SwiftUI

/// What a picked thing or a mode draws over the map. HomeMarks decides every place, name and line.
struct HomeMarksView: View {
    let marks: HomeMarks
    let layout: HomeLayout
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        ZStack(alignment: .topLeading) {
            // On the board they move. Here they stand still, so nothing is drawn while nothing changes.
            ForEach(layout.cables, id: \.to) { (cable: HomeCable) in
                if let spot = cable.dot {
                    Circle().fill(t.accent).frame(width: 9, height: 9)
                        .overlay(Circle().strokeBorder(t.windowBG, lineWidth: 1.5).padding(-1.5))
                        .offset(x: spot.x - 4.5, y: spot.y - 4.5)
                }
            }
            if let plug = layout.plug {
                RoundedRectangle(cornerRadius: 2.5).fill(t.ink4).frame(width: 10, height: 9).offset(x: plug.x - 5, y: plug.y)
            }
            ForEach(marks.lines) { (line: HomeMarks.Line) in link(line, t) }
            ForEach(marks.names) { (name: HomeMarks.Name) in label(name, t) }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true) // the panel says the same in words
    }

    private func link(_ line: HomeMarks.Line, _ t: MHTheme) -> some View {
        var path = Path()
        path.addLines(line.points.map { (spot: HomeSpot) -> CGPoint in CGPoint(x: spot.x, y: spot.y) })
        let dash: [CGFloat] = line.isGuess ? [2, 6] : line.isBad ? [0.1, 5] : []
        return path.stroke(line.isBad ? t.warnDot : t.accent, style: StrokeStyle(lineWidth: line.points.count == 2 ? 3.5 : 1.8, lineCap: .round, lineJoin: .round, dash: dash))
    }

    private func label(_ name: HomeMarks.Name, _ t: MHTheme) -> some View {
        let width: CGFloat = 78
        return Text(name.text).font(.system(size: 11)).foregroundStyle(t.ink1).lineLimit(1)
            .padding(.horizontal, 4).frame(height: 16)
            .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(t.surfaceBG))
            .frame(width: width)
            .offset(x: name.spot.x - width / 2, y: name.spot.y)
    }
}

/// An app on the shelf of the map. A press opens its panel.
struct HomeAppButton: View {
    let app: HomeApp
    let size: CGFloat
    let isPicked: Bool, isPale: Bool, isOut: Bool
    let pick: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Button(action: pick) {
            HomeAppIcon(app: app, size: size)
                .grayscale(isOut ? 1 : 0)
                .opacity(isOut ? 0.42 : isPale ? 0.28 : 1)
                .overlay { if isPicked { RoundedRectangle(cornerRadius: 11, style: .continuous).strokeBorder(t.ink3, lineWidth: 2).padding(-5) } }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(app.isSick ? "\(app.name), needs a look" : app.name)
        .accessibilityAddTraits(isPicked ? .isSelected : [])
    }
}

/// The small title of a part, with how many there are.
struct PanelTitle: View {
    let title: String
    var count: Int?
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 6) {
            Text(title).font(.system(size: 12, weight: .semibold)).foregroundStyle(t.ink1)
            if let count { Text("\(count)").font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3) }
        }
        .lineLimit(1)
        .padding(.top, 18).padding(.bottom, 7)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// The gray card of the panel. Its rows go from edge to edge.
struct PanelCard<Content: View>: View {
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 0) { content() }
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(MHTheme(scheme).surfaceBG)
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
    }
}

struct PanelFact: View {
    let line: HomePanel.Line
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(line.name).foregroundStyle(t.ink3)
            Spacer(minLength: 0)
            Text(line.value).foregroundStyle(t.ink1).multilineTextAlignment(.trailing).lineLimit(3).textSelection(.enabled)
        }
        .font(.system(size: 12)).monospacedDigit()
        .accessibilityElement(children: .combine)
    }
}

/// One part of a panel: a small title, then services, addresses, rows with a line above each, or words.
struct HomePartView: View {
    let part: HomePanel.Part
    var isOpen = false
    var address: String?
    var toggle: () -> Void = {}
    let pick: (String) -> Void
    let openAddress: (String) -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), count = isOpen ? Int.max : part.limit
        VStack(alignment: .leading, spacing: 0) {
            if !part.title.isEmpty { PanelTitle(title: part.title, count: part.count) } else { Color.clear.frame(height: 12) }
            if !part.list.isEmpty { PanelRows(rows: Array(part.list.prefix(count)), pick: pick) }
            if !part.apps.isEmpty {
                PanelCard {
                    ForEach(part.apps.prefix(count)) { (app: HomeApp) in
                        if app.id != part.apps.first?.id { line(t, 48) }
                        if let key = app.opens { Button { pick(key) } label: { service(app, t) }.buttonStyle(.plain) } else { service(app, t).accessibilityElement(children: .combine) }
                    }
                }
            }
            if !part.addresses.isEmpty {
                PanelCard {
                    ForEach(part.addresses.prefix(count)) { (one: HomeAddress) in
                        if one.id != part.addresses.first?.id { line(t, 40) }
                        row(one, isOpen: address == one.id, t)
                    }
                }
            }
            ForEach(part.rows.prefix(count), id: \.self) { (row: String) in
                line(t, 0)
                Text(row).font(.system(size: 12)).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true).padding(.vertical, 6).frame(minHeight: 29)
            }
            if part.more > 0 {
                Button(action: toggle) { Text(isOpen ? "Show Less" : "\(part.more) more").font(.system(size: 12)).foregroundStyle(t.accentInk).frame(minHeight: 24).contentShape(Rectangle()) }
                    .buttonStyle(.plain).padding(.top, 4).accessibilityLabel(isOpen ? "Show less, \(part.title)" : "Show \(part.more) more, \(part.title)")
            }
            if !part.words.isEmpty { Text(part.words).font(.system(size: 12)).lineSpacing(3).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func line(_ t: MHTheme, _ leading: CGFloat) -> some View { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, leading) }

    private func service(_ app: HomeApp, _ t: MHTheme) -> some View {
        HStack(spacing: 10) {
            HomeAppIcon(app: app, size: 26).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(app.name).font(.system(size: 12.5, weight: .medium)).foregroundStyle(t.ink1).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                if !app.purpose.isEmpty { Text(app.purpose).font(.system(size: 11)).foregroundStyle(t.ink3).lineLimit(1) }
            }
            Spacer(minLength: 0)
            if app.opens != nil { Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true) }
        }
        .padding(.horizontal, 12).padding(.vertical, 5)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .accessibilityLabel([app.name, app.isSick ? "needs a look" : "", app.purpose].filter { !$0.isEmpty }.joined(separator: ", "))
    }

    /// A press opens the facts of the address below its row.
    @ViewBuilder
    private func row(_ one: HomeAddress, isOpen: Bool, _ t: MHTheme) -> some View {
        Button { openAddress(one.id) } label: {
            HStack(spacing: 10) {
                if let app = one.app { HomeAppIcon(app: app, size: 20).accessibilityHidden(true) }
                Text(one.label).font(.system(size: 12.5)).foregroundStyle(t.ink1).lineLimit(1).truncationMode(.middle)
                Spacer(minLength: 0)
                if one.isBad { Circle().fill(t.warnDot).frame(width: 7, height: 7).accessibilityHidden(true) }
                Image(systemName: isOpen ? "chevron.down" : "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true)
            }
            .padding(.horizontal, 10).frame(minHeight: 32).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(one.name)
        .accessibilityLabel(one.isBad ? "\(one.name), needs a look" : one.name)
        .accessibilityValue(isOpen ? "Open" : "Closed")
        if isOpen {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(one.lines, id: \.name) { (line: HomePanel.Line) in PanelFact(line: line) }
                if let page = HomeAddress.web(one.page) { SecondaryActionButton(title: "Open in Browser", isWide: true) { NSWorkspace.shared.open(page) }.padding(.top, 4) }
            }
            .padding(.leading, 40).padding(.trailing, 10).padding(.top, 2).padding(.bottom, 10)
        }
    }
}
