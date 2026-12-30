import MiniHostCore
import SwiftUI

/// "Devices at home": who is on the Wi-Fi. DevicesPage decides every word and the order.
struct DevicesView: View {
    @ObservedObject var host: HostStore
    @ObservedObject var things: ThingsStore
    let look: DevicesLook
    @State private var naming: DeviceRow?
    @Environment(\.colorScheme) private var scheme

    /// As on Home: this page draws its own head over the head of the window.
    private static let head: CGFloat = 65

    var body: some View {
        let t = MHTheme(scheme)
        let page = DevicesPage(things.devices, told: things.told, home: things.home, look: look, now: host.now)
        SnapshotScroll { content(page, t).pageEdges().padding(.trailing, page.panel == nil ? 0 : HomeLayout.panel + 8) }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .overlay(alignment: .bottom) { if let error = things.saveError { Text(error.message).font(.system(size: 12)).foregroundStyle(t.warnInk).padding(.bottom, 8) } }
            .overlay(alignment: .topTrailing) {
                if let panel = page.panel {
                    DevicePanelView(panel: panel, name: { naming = panel.row }, take: { take(panel.row) }, isOurs: { (isOurs: Bool) in let row = panel.row; things.tell { (told: inout ThingsTold) in told.isOurs(row, isOurs) } }, close: { things.devicesLook?.pick(nil) })
                        .padding(.top, 9).padding(.trailing, 12).padding(.bottom, 12)
                }
            }
            .overlay(alignment: .top) { headWords(page, t).offset(y: -Self.head) }
            .sheet(item: $naming) { (row: DeviceRow) in
                DeviceNameSheet(row: row, save: { (name: String) in things.tell { (told: inout ThingsTold) in told.name(row, name) } }, close: { naming = nil })
            }
    }

    private func take(_ row: DeviceRow) {
        guard let offer = row.offer else { return }
        things.tell { (told: inout ThingsTold) in told.take(offer, for: row) }
    }

    /// Refresh in the menu View. Nil while the map stands there.
    static func refresh(_ things: ThingsStore) -> (isOff: Bool, run: () -> Void)? {
        guard things.devicesLook != nil else { return nil }
        return (things.devices.isReading, { things.readDevices() })
    }

    private func headWords(_ page: DevicesPage, _ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            Button { things.devicesLook = nil } label: {
                Image(systemName: "chevron.left").font(.system(size: 14, weight: .semibold)).foregroundStyle(t.ink2).frame(width: 22, height: 28).contentShape(Rectangle())
            }
            .buttonStyle(.plain).keyboardShortcut("[", modifiers: .command).accessibilityLabel("Back to Home")
            VStack(alignment: .leading, spacing: 1) {
                Text("Devices at home").font(.system(size: 20, weight: .bold)).tracking(-0.44).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                Text(page.subtitle).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1)
            }
            Spacer(minLength: 8)
            if !page.chips.isEmpty { SearchField(text: Binding<String>(get: { look.search }, set: { (text: String) in things.devicesLook?.search = text })) }
            HeadButton(symbol: "arrow.clockwise", label: things.devices.isReading ? "Refreshing" : "Refresh", isOff: things.devices.isReading) { things.readDevices() }
        }
        .padding(.leading, 16).padding(.trailing, 20)
        .frame(height: Self.head)
        .background(t.windowBG)
    }

    @ViewBuilder
    private func content(_ page: DevicesPage, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            if !page.chips.isEmpty {
                ChipRows(gap: 6) { ForEach(page.chips) { (chip: DevicesPage.Chip) in chipButton(chip, t) } }
            }
            switch page.cover {
            case .asking?: Text("Asking the router...").font(.system(size: 12.5)).foregroundStyle(t.ink3).frame(maxWidth: .infinity).padding(.vertical, 60)
            case .nothing(let text)?: Text(text).font(.system(size: 12.5)).foregroundStyle(t.ink3).frame(maxWidth: .infinity).padding(.vertical, 60)
            case .failed(let text, let hint)?: failed(text, hint, t)
            case nil: EmptyView()
            }
            ForEach(page.groups) { (group: DevicesPage.Group) in
                VStack(alignment: .leading, spacing: 7) {
                    GroupTitle(title: group.title, detail: group.detail)
                    InsetGroupCard {
                        ForEach(group.rows) { (row: DeviceRow) in
                            if row.id != group.rows.first?.id { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 60) }
                            line(row, isPale: group.isPale, t)
                        }
                        if group.more > 0 {
                            Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 60)
                            ShowMoreRow(title: "\(group.more) more without a name", inset: 48) { things.devicesLook?.opened.insert(group.id) }
                        }
                    }
                }
            }
        }
    }

    private func chipButton(_ chip: DevicesPage.Chip, _ t: MHTheme) -> some View {
        let isOn = chip.id == look.place
        return Button { things.devicesLook?.go(chip.id) } label: {
            HStack(spacing: 6) {
                Text(chip.title).fontWeight(isOn ? .semibold : .regular).foregroundStyle(t.ink1)
                Text("\(chip.count)").monospacedDigit().foregroundStyle(t.ink3)
            }
            .font(.system(size: 12)).lineLimit(1).fixedSize()
            .padding(.horizontal, 10).frame(height: 28)
            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(isOn ? t.subtleBG : t.surfaceBG))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(isOn ? [.isButton, .isSelected] : .isButton)
    }

    private func failed(_ text: String, _ hint: String, _ t: MHTheme) -> some View {
        InsetGroupCard {
            HStack(spacing: 12) {
                DeviceView(.router, fit: 44, 34).frame(width: 44, height: 34).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(text).font(.system(size: 13.5)).foregroundStyle(t.ink1)
                    Text(hint).font(.system(size: 12)).foregroundStyle(t.ink3)
                }
                Spacer(minLength: 8)
                SecondaryActionButton(title: "Try Again") { things.readDevices() }
            }
            .padding(12)
        }
    }

    /// The words are one button, "Name It" beside them another one.
    private func line(_ row: DeviceRow, isPale: Bool, _ t: MHTheme) -> some View {
        let isPicked = look.picked == row.id
        return HStack(spacing: 12) {
            Button { things.devicesLook?.pick(row.id) } label: {
                HStack(spacing: 12) {
                    DeviceView(shape: DeviceShape(row.kind.sign), scale: row.kind.scale).opacity(MHTheme(scheme).strength(isPale ? 0.5 : 1)).frame(width: 36, height: 36)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(row.title).font(.system(size: 13)).foregroundStyle(t.ink1)
                        Text(row.offer?.question ?? row.detail).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                    }
                    .lineLimit(1)
                    Spacer(minLength: 8)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel([row.spoken, row.offer?.question ?? ""].filter { !$0.isEmpty }.joined(separator: ", "))
            .accessibilityAddTraits(isPicked ? .isSelected : [])
            if row.offer != nil {
                SecondaryActionButton(title: "Yes, It Is") { take(row) }.fixedSize()
            } else if row.isNameless, row.isOn {
                SecondaryActionButton(title: "Name It") { naming = row }.fixedSize()
            }
            HStack(spacing: 8) {
                if let signal = row.signal { WiFiBars(bars: signal.bars) }
                Text(row.link).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1)
                Spacer(minLength: 0)
            }
            .frame(width: 82).accessibilityHidden(true)
            Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).accessibilityHidden(true)
        }
        .padding(.leading, 12).padding(.trailing, 14)
        .frame(height: 50)
        .background(isPicked ? t.subtleBG : .clear)
    }
}

/// Four gray bars. A device with a weak signal is no fault, so no colour.
private struct WiFiBars: View {
    let bars: Int
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(alignment: .bottom, spacing: 1.5) {
            ForEach(0 ..< 4, id: \.self) { (bar: Int) in
                RoundedRectangle(cornerRadius: 1).fill(bar < bars ? t.ink3 : t.deviceBody).frame(width: 3, height: 4 + CGFloat(bar) * 2.6)
            }
        }
        .frame(height: 12, alignment: .bottom)
    }
}

/// What is known about one device, and what the person can say about it.
private struct DevicePanelView: View {
    let panel: DevicePanel
    let name: () -> Void
    let take: () -> Void
    let isOurs: (Bool) -> Void
    let close: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        ViewThatFits(in: .vertical) {
            words(t)
            SnapshotScroll { words(t) }
        }
        .glassPanel(t, close: close)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(panel.row.title)
    }

    private func words(_ t: MHTheme) -> some View {
        let row = panel.row
        return VStack(spacing: 0) {
            DeviceView(shape: DeviceShape(row.kind.sign), scale: row.kind.scale * 2.5).opacity(MHTheme(scheme).strength(row.isOn ? 1 : 0.5))
                .frame(maxWidth: .infinity).frame(height: 150)
                .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(t.surfaceBG))
                .padding(.vertical, 14).accessibilityHidden(true)
            Text(row.title).font(.system(size: 16, weight: .semibold)).foregroundStyle(t.ink1).lineLimit(2).accessibilityAddTraits(.isHeader)
            Text(row.detail).font(.system(size: 12)).foregroundStyle(t.ink3).lineLimit(2).padding(.top, 2)
            HomeWordLine(word: panel.word, light: panel.light).padding(.top, 5).padding(.bottom, 13)
            if let offer = row.offer {
                Text("\(offer.question) It had the same router name, maker and Wi-Fi point, and it is not here now.")
                    .font(.system(size: 12)).lineSpacing(3).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(.bottom, 12)
            }
            PanelCard {
                ForEach(panel.lines, id: \.name) { (line: HomePanel.Line) in
                    if line.name != panel.lines.first?.name { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 12) }
                    PanelFact(line: line).padding(.horizontal, 12).padding(.vertical, 9)
                }
            }
            VStack(spacing: 7) {
                if row.offer != nil { SecondaryActionButton(title: "Yes, It Is", primary: true, isWide: true, action: take) }
                SecondaryActionButton(title: row.isNameless ? "Give It a Name..." : "Rename...", primary: row.offer == nil, isWide: true, action: name)
                SecondaryActionButton(title: row.isOurs ? "This Is Not Ours" : "This Is Ours", isWide: true) { isOurs(!row.isOurs) }
            }
            .padding(.top, 11)
        }
        .multilineTextAlignment(.center)
        .padding(18)
    }
}

private struct DeviceNameSheet: View {
    let row: DeviceRow
    let save: (String) -> Void
    let close: () -> Void
    @State private var text = ""
    @FocusState private var isFocused: Bool
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), isEmpty = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        VStack(alignment: .leading, spacing: 14) {
            Text("Name This Device").font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            TextField("Name", text: $text).textFieldStyle(.roundedBorder).focused($isFocused).onSubmit { if !isEmpty { end(text) } }
            Text(DevicesPage.nameNote).font(.system(size: 12)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                if row.isTold { SecondaryActionButton(title: "Forget This Name") { end("") } }
                Spacer(minLength: 0)
                SecondaryActionButton(title: "Cancel", key: .cancelAction, action: close)
                SecondaryActionButton(title: "Save", primary: true, disabled: isEmpty, key: .defaultAction) { end(text) }
            }
        }
        .padding(20)
        .frame(width: 400)
        .background(t.windowBG)
        .onAppear { (text, isFocused) = (row.name, true) }
    }

    private func end(_ name: String) {
        save(name)
        close()
    }
}

/// Filters beside each other, on the next line when there is no more room.
private struct ChipRows: Layout {
    let gap: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache _: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity, spots = places(subviews, width)
        let right = zip(spots, subviews).map { (spot: CGPoint, view: LayoutSubview) -> CGFloat in spot.x + view.sizeThatFits(.unspecified).width }.max() ?? 0
        let bottom = zip(spots, subviews).map { (spot: CGPoint, view: LayoutSubview) -> CGFloat in spot.y + view.sizeThatFits(.unspecified).height }.max() ?? 0
        return CGSize(width: width == .infinity ? right : width, height: bottom)
    }

    func placeSubviews(in bounds: CGRect, proposal _: ProposedViewSize, subviews: Subviews, cache _: inout ()) {
        for (spot, view) in zip(places(subviews, bounds.width), subviews) { view.place(at: CGPoint(x: bounds.minX + spot.x, y: bounds.minY + spot.y), proposal: .unspecified) }
    }

    private func places(_ views: Subviews, _ width: CGFloat) -> [CGPoint] {
        var spot = CGPoint.zero, spots: [CGPoint] = []
        for view in views {
            let size = view.sizeThatFits(.unspecified)
            if spot.x > 0, spot.x + size.width > width { spot = CGPoint(x: 0, y: spot.y + size.height + gap) }
            spots.append(spot)
            spot.x += size.width + gap
        }
        return spots
    }
}
