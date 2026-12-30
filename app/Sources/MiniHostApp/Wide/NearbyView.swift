import MiniHostCore
import SwiftUI

/// What answers on the home network. Only computers and servers are asked about: the rest goes to Home Devices by itself.
struct NearbyView: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    /// The last answer, so it can be taken back.
    @State private var said: (id: String, name: String, isMine: Bool)?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    /// Many rows that all say "New machine" hide the few with a name.
    private static let mostNameless = 5
    @State private var showsAll = false

    var body: some View {
        let t = MHTheme(scheme), machines = store.machines, tab = things.nearbyTab
        let devices = DevicesPage(things.devices, told: things.told, home: things.home, look: things.devicesLook, now: store.now)
        VStack(alignment: .leading, spacing: 12) {
            Tabs(tabs: ThingsStore.NearbyTab.allCases.map { (tab: $0, title: title($0, machines)) }, picked: tab) { (next: ThingsStore.NearbyTab) in open(next) }.pageWidth()
            if tab == .devices {
                DevicesList(host: store, things: things, page: devices)
            } else {
                SnapshotScroll { rows(tab, machines, t).pageEdges() }
            }
        }
        .padding(.top, 2)
        .overlay(alignment: .bottom) { if let said { undo(said, t) } }
        .pageHead(AppSection.nearby.title, tab == .devices ? devices.subtitle : "What answers on your home network", search: tab == .devices && !devices.chips.isEmpty ? $things.devicesLook.search : nil) {
            HeadButton(symbol: "arrow.clockwise", label: isReading ? "Refreshing" : "Refresh", isOff: isReading) { store.pageRefresh()?.run() }
        }
        .onAppear { if tab == .devices, !isSnapshot { open(.devices) } }
    }

    private var isReading: Bool { store.isReadingHome || things.devices.isReading }

    private func open(_ tab: ThingsStore.NearbyTab) {
        things.nearbyTab = tab
        if tab == .devices { things.openDevices(things.devicesLook) }
    }

    private func title(_ tab: ThingsStore.NearbyTab, _ machines: MyMachines) -> String {
        let count: Int? = switch tab {
        case .mine: machines.mine.count
        case .new: machines.new.count
        case .devices: things.devices.answer?.devices.count
        case .hidden: machines.hidden.count
        }
        return count.map { "\(tab.rawValue) \($0)" } ?? tab.rawValue
    }

    @ViewBuilder
    private func rows(_ tab: ThingsStore.NearbyTab, _ machines: MyMachines, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            switch tab {
            case .mine:
                card(machines.mine) { (machine: MyMachine) in
                    row(machine.sign, machine.name, machine.detail.isEmpty ? machine.word : machine.detail, t) {
                        if case .seen = machine.source { SecondaryActionButton(title: "Not Mine") { tell(machine.id, machine.name, isMine: false) } }
                        SecondaryActionButton(title: "Open") { store.openMachine(machine.id) }
                    }
                }
            case .new:
                if machines.new.isEmpty { nothing(things.told.hasLookedAround ? "Nothing new" : "Mini Host did not look around yet", "A computer or a server that answers for the first time stands here.") } else {
                    let named = machines.new.filter { !$0.isNameless }, nameless = machines.new.filter(\.isNameless)
                    let shown = showsAll || nameless.count <= Self.mostNameless + 1 ? nameless : Array(nameless.prefix(Self.mostNameless))
                    card(named + shown, more: nameless.count - shown.count) { (machine: NearbyMachine) in
                        row(machine.sign, machine.name, machine.detail, t) {
                            SecondaryActionButton(title: "Not Mine") { tell(machine.id, machine.name, isMine: false) }.accessibilityLabel("Not Mine, \(machine.name)")
                            SecondaryActionButton(title: "This Is Mine") { tell(machine.id, machine.name, isMine: true) }.accessibilityLabel("This Is Mine, \(machine.name)")
                        }
                    }
                }
                Text("Only computers and servers are asked about. Phones, lights and TVs go to Home Devices by themselves. What you hide is not counted, drawn or read.")
                    .font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12)
            case .hidden:
                if machines.hidden.isEmpty { nothing("Nothing is hidden", "What you call not yours stands here, so you can put it back.") } else {
                    card(machines.hidden) { (machine: NearbyMachine) in
                        row(machine.sign, machine.name, machine.detail, t) {
                            SecondaryActionButton(title: "Put It Back") { put(machine.id) }.accessibilityLabel("Put It Back, \(machine.name)")
                        }
                    }
                }
            case .devices: EmptyView()
            }
            if let error = things.saveError { Text(error.message).font(.system(size: 12)).foregroundStyle(t.warnInk).padding(.horizontal, 12) }
        }
    }

    private func tell(_ id: String, _ name: String, isMine: Bool) {
        things.tell { (told: inout ThingsTold) in _ = (isMine ? HomeAct.mine : .notMine).tell(id, &told) }
        said = (id, name, isMine)
    }

    private func put(_ id: String) {
        things.tell { (told: inout ThingsTold) in _ = HomeAct.putBack.tell(id, &told) }
        said = nil
    }

    private func undo(_ said: (id: String, name: String, isMine: Bool), _ t: MHTheme) -> some View {
        HStack(spacing: 12) {
            Text(said.isMine ? "\(said.name) is yours now" : "\(said.name) is hidden").font(.system(size: 12.5)).foregroundStyle(t.ink1).lineLimit(1)
            SecondaryActionButton(title: "Undo") { put(said.id) }
            Button { self.said = nil } label: { Image(systemName: "xmark").font(.system(size: 9, weight: .semibold)).foregroundStyle(t.ink3).frame(width: 20, height: 20).contentShape(Rectangle()) }.buttonStyle(.plain).accessibilityLabel("Close")
        }
        .padding(.leading, 14).padding(.trailing, 8).padding(.vertical, 6)
        .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.raisedBG).shadow(color: .black.opacity(0.18), radius: 10, y: 4))
        .padding(.bottom, 14)
    }

    private func nothing(_ title: String, _ text: String) -> some View {
        InsetGroupCard { EmptyNote(symbol: "dot.radiowaves.left.and.right", title: title, text: text) { if !things.told.hasLookedAround { SecondaryActionButton(title: "Look Around", primary: true) { things.lookAround() } } } }
    }

    private func card<Item: Identifiable>(_ items: [Item], more: Int = 0, @ViewBuilder row: @escaping (Item) -> some View) -> some View {
        InsetGroupCard {
            ForEach(items) { (item: Item) in
                if item.id != items.first?.id { RowLine(leading: 54) }
                row(item)
            }
            if more > 0 {
                RowLine(leading: 54)
                ShowMoreRow(title: "Show \(more) more without a name", inset: 42) { showsAll = true }
            }
        }
    }

    private func row(_ sign: DeviceShape.Sign, _ name: String, _ detail: String, _ t: MHTheme, @ViewBuilder buttons: () -> some View) -> some View {
        HStack(spacing: 12) {
            DeviceView(sign, fit: 30, 24).frame(width: 30, height: 34).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(.system(size: 13)).foregroundStyle(t.ink1)
                if !detail.isEmpty { Text(detail).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
            }
            .lineLimit(1)
            Spacer(minLength: 8)
            buttons()
        }
        .padding(.horizontal, 12).frame(minHeight: 48)
    }
}
