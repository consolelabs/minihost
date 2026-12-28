import MiniHostCore
import SwiftUI

struct MainWindowView: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme
    @State private var height: CGFloat = 620

    var body: some View {
        // The pages about the home are drawn in light only, with the window around them.
        let shown = isWidePage ? ColorScheme.light : scheme
        let t = MHTheme(shown), nodes = store.nodeJobs
        HStack(spacing: 0) {
            sidebar(nodes, t)
                .frame(width: 213)
                .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(t.sidebarBG).shadow(color: .black.opacity(t.isDark ? 0.3 : 0.05), radius: 7, y: 3))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(t.cardBorder, lineWidth: 0.5))
                .padding([.leading, .vertical], 8)
            switch store.footPage {
            case .settings: SettingsView(store: store).frame(maxWidth: .infinity, maxHeight: .infinity)
            case .about: AboutView(store: store).frame(maxWidth: .infinity, maxHeight: .infinity)
            case nil where store.selectedSection == .network && !store.showsRoutes: NetworkWide(store: store)
            case nil where store.selectedSection == .machines: MachinesView(things: store.things, jobs: store.status.map { (status: CLIStatusSnapshot) -> Int in JobHealth(status).total }, now: store.fixedNow, first: store.chosenRow ?? store.selectedJobID)
            case nil:
                VStack(spacing: 0) {
                    if store.selectedSection != .reports { header(nodes, t) } // Reports draws its own, with the time
                    sectionContent(nodes, t).frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
        }
        .overlay(alignment: .topLeading) { if store.isNodeMenuOpen { NodeMenu(store: store) } }
        .background(t.windowBG)
        .background(FloatingSidebarWindow.Finder())
        .environment(\.colorScheme, shown)
        .environment(\.logos, store.logos)
        .onAppear { store.look(homeWindow) }
        .onDisappear { store.look(.closed) }
        .onChange(of: homeWindow) { store.look(homeWindow) }
        .ignoresSafeArea(.container, edges: .top)
        .onGeometryChange(for: CGFloat.self) { (space: GeometryProxy) in space.size.height } action: { height = $0 }
        .navigationTitle(store.selectedSection.title)
        .sheet(isPresented: Binding(get: { store.applyFlow.isOpen }, set: { if !$0 { store.applyFlow.cancel() } })) {
            ApplyConfirmSheetView(store: store)
        }
        .sheet(isPresented: Binding(get: { store.rollbackFlow.isOpen }, set: { if !$0 { store.rollbackFlow.cancel() } })) {
            RollbackConfirmSheetView(store: store)
        }
        .sheet(isPresented: Binding(get: { store.cleanUp.isOpen }, set: { if !$0 { store.closeCleanUp() } })) {
            CleanUpSheetView(store: store, room: height - 40)
        }
        .sheet(item: Binding(
            get: { store.pendingJobRun },
            set: { if $0 == nil { store.cancelJobRun() } }
        )) { req in
            JobRunConfirmSheetView(
                presentation: req,
                onCancel: { store.cancelJobRun() },
                onConfirm: { store.confirmJobRun() }
            )
        }
    }

    private var isWidePage: Bool { store.footPage == nil && (store.selectedSection.isWide || (store.selectedSection == .network && !store.showsRoutes)) }
    private var homeWindow: HomeWindow { isWidePage && store.selectedSection == .reports ? .reports : .open }

    private func sidebar(_ nodes: NodeJobs, _ t: MHTheme) -> some View {
        // Of the picked nodes. Rows of a node that did not answer are in none of them.
        let attention = store.attention(nodes)
        return VStack(alignment: .leading, spacing: 0) {
            WindowButtonsRow()
            MacName(things: store.things) { (told: String?) in nodeHead(nodes, told: told, t) }
                .padding(.bottom, 12)

            VStack(spacing: 0) {
            VStack(spacing: 2) {
                ForEach(AppSection.pages) { sec in
                    let isSelected = store.footPage == nil && store.selectedSection == sec
                    let count = attention.count(in: sec)
                    Button {
                        // The two pages over Home, see `WideWindow`: a press on Home goes back to it.
                        CopyStore.shared.close()
                        AgentStore.shared.close()
                        store.selectedSection = sec
                    } label: {
                        sidebarRow(sec.title, symbol: sec.symbolName, colors: t.sectionGradient(sec), count: count > 0 ? count : nil, isSelected: isSelected, t: t)
                    }
                    .buttonStyle(.plain)
                    .focusable(false)
                    .arrowKeyRow(isSelected: isSelected, radius: 8)
                    .accessibilityLabel(count > 0 ? "\(sec.title), \(count) to look at" : sec.title)
                    .accessibilityAddTraits(isSelected ? .isSelected : [])
                }
            }

            Spacer(minLength: 0)
            VStack(spacing: 2) {
                ForEach(FootPage.allCases) { page in
                    let isSelected = store.footPage == page
                    Button { store.footPage = page } label: {
                        sidebarRow(page.title, symbol: page.symbolName, colors: t.sectionGradient(.setup), isSelected: isSelected, t: t)
                    }
                    .buttonStyle(.plain)
                    .focusable(false)
                    .arrowKeyRow(isSelected: isSelected, radius: 8)
                    .keyboardShortcut(page == .settings ? KeyboardShortcut(",") : nil)
                    .accessibilityAddTraits(isSelected ? .isSelected : [])
                }
            }
            }
            .arrowKeyList { if let step = $0.step { store.stepPage(step) } }
        }
        .padding(.horizontal, 9).padding(.bottom, 9)
    }

    private func sidebarRow(_ title: String, symbol: String, colors: [Color], count: Int? = nil, isSelected: Bool, t: MHTheme) -> some View {
        HStack(spacing: 9) {
            SquircleIcon(symbol: symbol, colors: colors)
            Text(title).font(.system(size: 13, weight: isSelected ? .medium : .regular)).foregroundStyle(t.ink1)
            Spacer(minLength: 0)
            if let count {
                Text("\(count)").font(.system(size: 11, weight: .medium).monospacedDigit()).foregroundStyle(t.warnInk)
                    .padding(.horizontal, 6.5).padding(.vertical, 1.5)
                    .background(Capsule().fill(t.warnSoft))
            }
        }
        .padding(.horizontal, 9)
        .frame(height: 34)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isSelected ? t.subtleBG : .clear))
        .contentShape(Rectangle())
    }

    /// The Mac on screen. It is a menu when there is more than one node.
    @ViewBuilder
    private func nodeHead(_ nodes: NodeJobs, told: String?, _ t: MHTheme) -> some View {
        if nodes.hasOthers {
            let isMini = nodes.other == nil && nodes.picked != nil
            let (name, text) = ThisMac.head(isMini ? JobNode.mini.name : nodes.other?.name ?? "All machines", nodes.headText(store.things.home, told: store.things.told, now: store.now) ?? chipText, told: isMini ? told : nil)
            let sign = nodes.picked.map { store.things.home.face(of: $0, told: store.things.told, now: store.now).sign }
            Button { store.isNodeMenuOpen.toggle() } label: { headCard(name, text, sign, isMenu: true, t) }
                .buttonStyle(.plain)
                .accessibilityLabel("Machine: \(name), \(text)")
                .accessibilityValue(store.isNodeMenuOpen ? "Open" : "Closed")
        } else {
            let (name, text) = ThisMac.head(ThisMac.name, chipText, told: told)
            headCard(name, text, store.things.home.face(of: JobNode.mini.id, told: store.things.told, now: store.now).sign, isMenu: false, t)
        }
    }

    private var chipText: String { store.status.map { "\(ThisMac.chip), \($0.coreCount) cores" } ?? ThisMac.chip }

    private func headCard(_ name: String, _ text: String, _ sign: DeviceShape.Sign?, isMenu: Bool, _ t: MHTheme) -> some View {
        HStack(spacing: 9) {
            MachineSign(sign: sign, ground: t.subtleBG)
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1).lineLimit(1)
                Text(text).font(.system(size: 11)).foregroundStyle(t.ink3).lineLimit(1).minimumScaleFactor(0.8)
            }
            Spacer(minLength: 0)
            if isMenu { Image(systemName: "chevron.up.chevron.down").font(.system(size: 10, weight: .medium)).foregroundStyle(t.ink3).accessibilityHidden(true) }
        }
        .padding(.leading, 7).padding(.trailing, 9)
        .frame(height: 44)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(t.subtleBG))
        .overlay { if store.isNodeMenuOpen { RoundedRectangle(cornerRadius: 11.5, style: .continuous).strokeBorder(t.accentSoft, lineWidth: 3).padding(-3) } }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    private func header(_ nodes: NodeJobs, _ t: MHTheme) -> some View {
        let sec = store.selectedSection
        // Never newer than the rows of the node.
        let isOwnTime = store.showsRoutes || nodes.showsMini
        let checkedAt = isOwnTime ? store.reads.checkedAt(for: sec) : nodes.other.flatMap { $0.access == .liveness || (sec != .jobs && sec != .overview) ? nil : $0.asOf }
        let subtitle: String = {
            if store.showsRoutes { return TopologyRoutes.subtitle }
            if sec == .jobs { return store.jobsSubtitle(nodes) }
            if sec == .overview, nodes.hasOthers { return nodes.picked == nil ? "\(nodes.nodeCount) machines, \(JobHealth.jobs(nodes.counts.values.reduce(0, +)))" : nodes.subtitle ?? "" }
            if let other = nodes.other, sec == .setup { return "How \(other.name) is read" }
            if let other = nodes.other, sec == .needsYou { return "What \(other.name) needs from you" }
            if sec == .needsYou { return store.needsYou(nodes).subtitle(failed: store.reads.line(for: .needsYou, now: store.now) != nil, onlyLooks: store.onlyLooks) }
            return sec.subtitle
        }()
        return HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 1) {
                Text(store.showsRoutes ? TopologyRoutes.title : sec.title)
                    .font(.system(size: 20, weight: .bold)).tracking(-0.44)
                    .foregroundStyle(t.ink1)
                    .accessibilityAddTraits(.isHeader)
                // Only the words give way to a long message, never the time.
                HStack(spacing: 0) {
                    if sec == .setup, nodes.other == nil { UpdatesHead(store: store, things: store.things) } else { Text(subtitle).lineLimit(1) }
                    if let checked = HumanNaming.checkedText(checkedAt) {
                        Text(checked).monospacedDigit().fixedSize()
                    }
                }
                .font(.system(size: 11.5))
                .foregroundStyle(t.ink3)
                .accessibilityElement(children: .combine)
            }
            Spacer(minLength: 8)
            if let notice = store.notice {
                Text(notice)
                    .font(.system(size: 11))
                    .foregroundStyle(t.ink2)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(Capsule().fill(t.subtleBG))
                    .lineLimit(1)
                    .layoutPriority(1)
            }
            if sec == .home { Color.clear.frame(width: 30, height: 28) } // Home draws its own button here
            if sec == .jobs || store.showsRoutes { SearchField(text: $store.search) }
            // Machines and Reports have no such button.
            if !sec.isWide {
                HeadButton(
                    symbol: "arrow.clockwise", label: store.isRefreshing ? "Refreshing" : "Refresh", isOff: store.isRefreshing, key: KeyboardShortcut("r")
                ) { store.refreshAll() }
            }
            if sec == .jobs {
                PaneButton(isOpen: store.selectedJobID != nil) { store.selectedJobID = nil }
            } else if store.showsRoutes {
                PaneButton(isOpen: store.selectedRouteID != nil) { store.selectedRouteID = nil }
            }
            if store.showsRoutes { NetLink(title: "Back to Network") { store.selectedSection = .network }.keyboardShortcut("[", modifiers: .command).fixedSize() }
        }
        .padding(.horizontal, 20)
        .frame(height: 65)
    }

    @ViewBuilder
    private func sectionContent(_ nodes: NodeJobs, _ t: MHTheme) -> some View {
        if let cover = store.cover(nodes) {
            PageCoverView(store: store, cover: cover)
        } else {
            page
        }
    }

    @ViewBuilder
    private var page: some View {
        switch store.selectedSection {
        case .overview: OverviewView(store: store)
        case .jobs: JobsView(store: store)
        case .network: // the list of all addresses. The page itself has its own head, see `body`
            VStack(spacing: 12) {
                if let other = store.nodeJobs.other { SeenFromMiniNote(store: store, other: other) }
                RoutesView(store: store)
            }
        case .setup: SetupView(store: store)
        case .needsYou: NeedsYouView(store: store)
        case .home: HomeView(host: store, things: store.things)
        case .machines: MachinesView(things: store.things)
        case .reports: ReportsView(host: store, things: store.things)
        }
    }
}
