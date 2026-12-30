import MiniHostCore
import SwiftUI

/// What a click in the sidebar opens.
enum SidebarRow: Hashable {
    case page(AppSection), machine(String), nearby
}

/// The window: the sidebar, and the open page beside it. macOS draws both, so the sidebar can be made wider and be hidden, and the window keeps that.
struct MainWindowView: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @ObservedObject var look = Look.shared
    let copy: CopyStore
    @State private var height: CGFloat = 620
    @State private var columns = NavigationSplitViewVisibility.automatic
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    init(store: HostStore, copy: CopyStore? = nil) { (self.store, things, apps, self.copy) = (store, store.things, store.apps, copy ?? .shared) }

    var body: some View {
        Group {
            if isSnapshot { drawn } else {
                NavigationSplitView(columnVisibility: $columns) {
                    SidebarList(store: store, things: things, apps: apps).navigationSplitViewColumnWidth(min: 190, ideal: 216, max: 320)
                } detail: {
                    PageView(store: store, things: things, apps: apps, copy: copy).background(PageGround())
                }
            }
        }
        .environment(\.logos, store.logos)
        .onAppear { store.look(homeWindow) }
        .onDisappear { store.look(.closed) }
        .onChange(of: homeWindow) { store.look(homeWindow) }
        .onGeometryChange(for: CGFloat.self) { (space: GeometryProxy) in space.size.height } action: { height = $0 }
        .sheet(isPresented: Binding(get: { store.applyFlow.isOpen }, set: { if !$0 { store.applyFlow.cancel() } })) { ApplyConfirmSheetView(store: store) }
        .sheet(isPresented: Binding(get: { store.rollbackFlow.isOpen }, set: { if !$0 { store.rollbackFlow.cancel() } })) { RollbackConfirmSheetView(store: store) }
        .sheet(isPresented: Binding(get: { store.cleanUp.isOpen }, set: { if !$0 { store.closeCleanUp() } })) { CleanUpSheetView(store: store, room: height - 40) }
        .sheet(item: Binding(get: { store.pendingJobRun }, set: { if $0 == nil { store.cancelJobRun() } })) { req in
            JobRunConfirmSheetView(presentation: req, onCancel: { store.cancelJobRun() }, onConfirm: { store.confirmJobRun() })
        }
        .sheet(isPresented: Binding(get: { apps.adding != nil }, set: { if !$0 { apps.adding = nil } })) { AddMachineSheet(store: store, apps: apps) }
    }

    private var homeWindow: HomeWindow { store.selectedSection == .reports ? .reports : .open }

    /// A picture has no window, so the frame of macOS is drawn here.
    private var drawn: some View {
        let t = MHTheme(scheme)
        return HStack(spacing: 0) {
            DrawnSidebar(store: store, things: things, apps: apps, isElsewhere: copy.place != nil).frame(width: 216).background(look.isGlass ? AnyShapeStyle(t.glassSidebar) : AnyShapeStyle(t.sidebarBG))
            Rectangle().fill(t.hairline).frame(width: 1)
            PageView(store: store, things: things, apps: apps, copy: copy).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .background(look.isGlass ? AnyShapeStyle(t.glassGround) : AnyShapeStyle(t.windowBG))
    }
}

/// The open page. Every page brings its own head.
struct PageView: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @ObservedObject var copy = CopyStore.shared

    var body: some View {
        if let place = copy.place {
            CopyPage(copy: copy, place: place)
        } else {
            switch store.selectedSection {
            case .overview: OverviewView(store: store, things: things, apps: apps)
            case .needsYou: NeedsYouView(store: store)
            case .apps: AppsView(store: store, things: things, apps: apps)
            case .jobs: JobsView(store: store)
            case .home, .network: NetworkPage(store: store, things: things)
            case .reports: ReportsView(host: store, things: things)
            case .setup: SetupView(store: store)
            case .machines: MachineView(store: store, things: things, apps: apps)
            case .nearby: NearbyView(store: store, things: things, apps: apps)
            }
        }
    }
}

extension HostStore {
    /// The machines of the person, and what answers beside them.
    var machines: MyMachines {
        MyMachines(home: things.home, told: things.told, nodes: allNodes, apps: apps.report, added: apps.added, disk: reads.insideDisk, now: now)
    }

    var appsPage: AppsPage {
        AppsPage(apps.report, added: apps.added, jobs: allNodes.rows, newPorts: PortRows.newNumbers(things.home, things.ports), macName: things.home.macName ?? ThisMac.name, now: now)
    }

    /// The row of the sidebar that belongs to the open page.
    var sidebarRow: SidebarRow? {
        get {
            if CopyStore.shared.place != nil { return nil }
            switch selectedSection {
            case .machines: return .machine(machineID)
            case .nearby: return .nearby
            default: return .page(selectedSection.page)
            }
        }
        set {
            guard let newValue else { return }
            CopyStore.shared.close()
            switch newValue {
            case .page(.network): openNetwork(networkTab)
            case .page(let section): selectedSection = section
            case .machine(let id): openMachine(id)
            case .nearby: selectedSection = .nearby
            }
        }
    }
}

extension MachineRow.Tone {
    func dot(_ t: MHTheme) -> Color { t.dot(pill) }
}

private struct SidebarList: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var apps: AppsStore
    @ObservedObject var copy = CopyStore.shared
    @ObservedObject var look = Look.shared
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), machines = store.machines, count = store.attention.count
        List(selection: Binding<SidebarRow?>(get: { store.sidebarRow }, set: { store.sidebarRow = $0 })) {
            Section {
                ForEach(AppSection.pages) { (page: AppSection) in
                    Label { Text(page.title).foregroundStyle(t.ink1) } icon: { Image(systemName: page.symbolName).foregroundStyle(t.accent) }.badge(page == .overview ? count : 0).tag(SidebarRow.page(page))
                        .accessibilityLabel(page == .overview && count > 0 ? "\(page.title), \(count) to look at" : page.title)
                }
            }
            Section("My machines") {
                ForEach(machines.mine) { (machine: MyMachine) in
                    MachineLabel(machine: machine).tag(SidebarRow.machine(machine.id))
                }
                Button { apps.adding = AddMachineFlow() } label: { Label { Text("Add Machine\u{2026}") } icon: { Image(systemName: "plus").foregroundStyle(.secondary) } }.buttonStyle(.plain).foregroundStyle(.secondary)
            }
        }
        .listStyle(.sidebar).environment(\.defaultMinListRowHeight, 30)
        .scrollContentBackground(look.isGlass ? .automatic : .hidden)
        .background { if !look.isGlass { t.sidebarBG.ignoresSafeArea() } }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 2) {
                FootRow(symbol: AppSection.nearby.symbolName, title: AppSection.nearby.title, count: machines.new.count, isPicked: store.sidebarRow == .nearby) { store.sidebarRow = .nearby }
                FootRow(symbol: "gearshape", title: "Settings") { store.wantsSettings = store.settingsPane }
                    .help("Settings (\u{2318},)")
            }
            .padding(10)
        }
    }
}

/// A row at the foot of the sidebar: it stays there while the machines above scroll.
struct FootRow: View {
    let symbol, title: String
    var count = 0
    var isPicked = false
    let press: () -> Void
    @State private var isPointed = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        Button(action: press) {
            HStack(spacing: 8) {
                Image(systemName: symbol).font(.system(size: 14)).frame(width: 20).accessibilityHidden(true)
                Text(title).font(.system(size: 13))
                Spacer(minLength: 0)
                if count > 0 { Text("\(count)").font(.system(size: 11, weight: .semibold)).monospacedDigit() }
            }
            .foregroundStyle(isPicked ? t.ink1 : t.ink3)
            .padding(.horizontal, 8).frame(height: 30)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isPicked ? t.sideBG : isPointed ? t.subtleBG : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { isPointed = $0 }
        .accessibilityLabel(count > 0 ? "\(title), \(count) new" : title).accessibilityAddTraits(isPicked ? .isSelected : [])
    }
}

struct MachineLabel: View {
    let machine: MyMachine
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 7) {
            DeviceView(machine.sign, fit: 20, 15).opacity(t.strength(machine.isPale ? 0.5 : 1)).frame(width: 20, height: 16)
            Text(machine.name).foregroundStyle(MHTheme(scheme).ink1).lineLimit(1)
            Spacer(minLength: 4)
            Circle().fill(machine.tone.dot(t)).frame(width: 7, height: 7)
        }
        .accessibilityElement(children: .ignore).accessibilityLabel(machine.spoken)
    }
}

/// The sidebar of a picture.
private struct DrawnSidebar: View {
    let store: HostStore, things: ThingsStore, apps: AppsStore
    var isElsewhere = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), machines = store.machines, count = store.attention.count, picked = isElsewhere ? nil : store.sidebarRow
        VStack(alignment: .leading, spacing: 1) {
            HStack { WindowButtonsRow().frame(width: 80); Spacer(); Image(systemName: "sidebar.left").font(.system(size: 13)).foregroundStyle(t.ink2) }.padding(.horizontal, 8).padding(.bottom, 6)
            ForEach(AppSection.pages) { (page: AppSection) in
                row(picked == .page(page), t) {
                    Image(systemName: page.symbolName).font(.system(size: 13)).foregroundStyle(t.accent).frame(width: 20)
                    Text(page.title)
                    Spacer(minLength: 0)
                    if page == .overview, count > 0 { Text("\(count)").monospacedDigit().foregroundStyle(t.ink3) }
                }
            }
            Text("My machines").font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink3).padding(.leading, 9).padding(.top, 13).padding(.bottom, 3)
            // The list of macOS scrolls. A picture shows what fits.
            ForEach(machines.mine.prefix(12)) { (machine: MyMachine) in row(picked == .machine(machine.id), t) { MachineLabel(machine: machine) } }
            row(false, t) { Image(systemName: "plus").font(.system(size: 12)).frame(width: 20); Text("Add Machine\u{2026}") }.foregroundStyle(t.ink3)
            Spacer(minLength: 0)
            FootRow(symbol: AppSection.nearby.symbolName, title: AppSection.nearby.title, count: machines.new.count, isPicked: picked == .nearby) {}
            FootRow(symbol: "gearshape", title: "Settings") {}
        }
        .font(.system(size: 13)).foregroundStyle(t.ink1)
        .padding(.horizontal, 10).padding(.vertical, 8)
    }

    private func row(_ isPicked: Bool, _ t: MHTheme, @ViewBuilder _ content: () -> some View) -> some View {
        HStack(spacing: 7, content: content).lineLimit(1).padding(.horizontal, 8).frame(height: 30)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isPicked ? t.sideBG : .clear))
    }
}
