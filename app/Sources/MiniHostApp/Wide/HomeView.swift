import MiniHostCore
import SwiftUI

/// The map of the home, and its list. HomePage decides every word and every place.
struct HomeView: View {
    @ObservedObject var host: HostStore
    @ObservedObject var things: ThingsStore
    /// The two pages that lie over Home, see `WideWindow`.
    var copy = CopyStore.shared, agent = AgentStore.shared
    @Environment(\.colorScheme) private var scheme

    /// The machine under the pointer, and how far it was dragged.
    @State private var drag: (id: String, by: CGSize)?

    /// The places count from the top of the window, and the page begins under its head.
    private static let head: CGFloat = 65

    var body: some View {
        if let look = things.devicesLook { DevicesView(host: host, things: things, look: look) } else { home }
    }

    private var home: some View {
        let t = MHTheme(scheme)
        let page = things.homePages.page(things.home, told: things.told, map: host.topology, mapTrack: host.tracks[.topology], look: things.homeLook, logos: host.logos, now: host.now)
        let groups = things.homeLook.showsGroups && !page.showsList && page.state != .noHelper ? host.homeGroups(page, things) : nil
        return content(page, groups, t)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .overlay(alignment: .bottom) { if page.state != .noHelper { foot(page, isMap: !page.showsList && groups == nil, t) } }
            .overlay(alignment: .topTrailing) {
                if let panel = page.panel {
                    let close = { () -> Void in things.homeLook.close() }, put = { (name: String) -> Void in place { $0.put(panel.item, in: name, own: panel.place?.own ?? "", &$1) } }
                    Group {
                        if panel.item.isCluster, !panel.lines.isEmpty { ClusterPanel(panel: panel, pick: pick, put: put, close: close) }
                        else { ThingPanel(panel: panel, act: { (act: HomeAct) in press(act, panel.item.id) }, address: things.homeLook.opened, pick: pick, openAddress: { (id: String) in things.homeLook.open(id) }, put: put, close: close) }
                    }
                    .padding(.top, 9).padding(.trailing, 12).padding(.bottom, 12)
                }
            }
            .overlay(alignment: .top) { headWords(page, groups, t).offset(y: -Self.head) }
    }

    @ViewBuilder
    private func content(_ page: HomePage, _ groups: HomeGroups?, _ t: MHTheme) -> some View {
        if page.state == .noHelper {
            PageCoverView(store: host, cover: .noHelper)
        } else if let groups {
            SnapshotScroll {
                GroupsView(page: groups, isNarrow: page.panel != nil, go: go).pageEdges()
                    .padding(.trailing, page.panel == nil ? 0 : HomeLayout.panel + 8).padding(.bottom, page.foot == nil ? 0 : 40)
            }
        } else if page.showsList {
            SnapshotScroll { list(page, t).pageEdges().padding(.trailing, page.panel == nil ? 0 : HomeLayout.panel + 8) }
        } else {
            GeometryReader { (space: GeometryProxy) in
                let fit = HomeLayout.fit(space.size.width, hasPanel: page.panel != nil)
                SnapshotScroll {
                    VStack(alignment: .leading, spacing: 0) {
                        map(page, t)
                            .scaleEffect(fit, anchor: .topLeading)
                            .frame(width: HomeLayout.width * fit, height: (page.layout.height - Self.head) * fit, alignment: .topLeading)
                            .frame(maxWidth: .infinity, alignment: fit < 1 || !page.layout.blocks.isEmpty ? .leading : .center) // a place starts where the title does
                        if !page.also.isEmpty { also(page, t).padding(.leading, 20).padding(.trailing, page.panel == nil ? 20 : HomeLayout.panel + 28).padding(.bottom, page.foot == nil ? 16 : 56) }
                    }
                }
            }
        }
    }

    private func press(_ act: HomeAct, _ id: String) {
        switch act {
        case .lookAround, .tryAgain, .lookAgain: things.lookAround()
        case .stop: things.stop()
        case .putBack where id.isEmpty: place { $0.putBack(&$1) }
        default: things.tell { (told: inout ThingsTold) in _ = act.tell(id, &told) }
        }
    }

    /// Only the map changes, and the app keeps it. No machine is told anything.
    private func place(_ change: (inout HomeLook, inout ThingsTold) -> Void) {
        var look = things.homeLook, told = things.told
        change(&look, &told)
        let (places, placed) = (told.places, told.placed)
        things.homeLook = look
        things.tell { (told: inout ThingsTold) in (told.places, told.placed) = (places, placed) }
    }

    private func move(_ item: HomeItem, _ order: [String]?) {
        if let order { place { $0.move(item.name, to: order, &$1) } }
    }

    private func pick(_ id: String) { things.homeLook.pick(id) }

    /// The one step of a group.
    func go(_ goal: HomeGroups.Goal) {
        switch goal {
        case .row(let row): host.show(row)
        case .section(let section): host.selectedSection = section
        case .setup(let card): host.openSetup(card)
        case .devices(let place): things.openDevices(DevicesLook(place: place))
        case .machine(let id): host.openMachines(id)
        case .backups: host.openMachines("backups")
        case .panel(let id): pick(id)
        case .list: things.homeLook.openList()
        case .refresh: host.refreshAll()
        case .again:
            host.refreshAll()
            things.lookAround()
        case .agent: agent.open()
        case .copy: copy.openMake()
        }
    }

    // MARK: - head and foot

    /// The head of the window says one line for each page. Home has its own, from what was read, so it covers that one.
    private func headWords(_ page: HomePage, _ groups: HomeGroups?, _ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            HStack(spacing: 8) {
                // As on Devices at home.
                if page.showsList {
                    Button { things.homeLook.goBack() } label: {
                        Image(systemName: "chevron.left").font(.system(size: 14, weight: .semibold)).foregroundStyle(t.ink2).frame(width: 22, height: 28).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain).keyboardShortcut("[", modifiers: .command).accessibilityLabel(things.homeLook.showsGroups ? "Back to All groups" : "Back to the map")
                }
                VStack(alignment: .leading, spacing: 1) {
                    Text(page.title).font(.system(size: 20, weight: .bold)).tracking(-0.44).foregroundStyle(t.ink1).accessibilityHidden(true)
                    Text(groups?.subtitle ?? page.headLine).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(groups == nil && page.modes.count > 3 ? 2 : 1)
                }
            }
            .frame(minWidth: 100, alignment: .leading)
            .background(t.windowBG)
            Spacer(minLength: 8)
            if page.state != .noHelper, host.notice == nil {
                // The list opens over the map or the groups, and a press here closes it again.
                Tabs(tabs: [(tab: false, title: "Map"), (tab: true, title: "All groups")], picked: things.homeLook.showsGroups) { (isGroups: Bool) in (things.homeLook.showsGroups, things.homeLook.showsList, things.homeLook.only) = (isGroups, false, nil) }
                if page.hasModes, groups == nil {
                    Tabs(tabs: page.modes.map { (mode: HomeMode) in (tab: mode, title: mode.rawValue) }, picked: page.mode) { (mode: HomeMode) in things.homeLook.mode = mode }
                }
            }
            ReadHomeButton(store: host, things: things)
        }
        .padding(.leading, page.showsList ? 16 : 20).padding(.trailing, 20)
        .frame(height: Self.head)
    }

    private func foot(_ page: HomePage, isMap: Bool, _ t: MHTheme) -> some View {
        VStack(spacing: 8) {
            if let error = things.saveError { Text(error.message).font(.system(size: 12)).foregroundStyle(t.warnInk) }
            switch page.foot {
            case .more(let text)? where isMap:
                tray(t) { Text(text).padding(.horizontal, 13) }.frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 16).padding(.bottom, 16)
            case .looking(let part)?:
                tray(t) { progress(part, t).padding(.horizontal, 13) }.padding(.bottom, 16)
            case .bar(let text, let act)?: bar(text, act.title, t) { press(act, "") }
            case .disk(let text)?: bar(text, "Show", t) { host.openSetup(.storage) }
            default: EmptyView()
            }
        }
    }

    private func bar(_ text: String, _ button: String, _ t: MHTheme, _ press: @escaping () -> Void) -> some View {
        tray(t) {
            HStack(spacing: 14) {
                if !text.isEmpty { Text(text).padding(.leading, 13) }
                SecondaryActionButton(title: button, action: press)
            }
            .padding(5)
        }
        .padding(.horizontal, 16).padding(.bottom, 6)
    }

    private func tray<Content: View>(_ t: MHTheme, @ViewBuilder _ content: () -> Content) -> some View {
        content()
            .font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink2).lineLimit(2).fixedSize(horizontal: false, vertical: true)
            .padding(.vertical, 6).frame(minHeight: 28)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.surfaceBG))
    }

    private func progress(_ part: Double, _ t: MHTheme) -> some View {
        ZStack(alignment: .leading) {
            Capsule().fill(t.deviceBody)
            Capsule().fill(t.accentFill).frame(width: 90 * part)
        }
        .frame(width: 90, height: 4)
        .accessibilityElement()
        .accessibilityLabel("Looking around")
        .accessibilityValue("\(Int(part * 100)) percent")
    }

    // MARK: - map

    private func map(_ page: HomePage, _ t: MHTheme) -> some View {
        let layout = page.layout
        return ZStack(alignment: .topLeading) {
            HomeBlocksView(layout: layout, tile: page.tile) { (tile: HomeItem) in openList(tile.id) }
            if let item = page.mapItems.first(where: { $0.id == page.pickedOnMap || $0.holds.contains(page.pickedOnMap ?? "") }), let field = layout.field(item) {
                RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.subtleBG).frame(width: field.width, height: field.height).offset(x: field.x, y: field.y).accessibilityHidden(true)
            }
            ForEach(layout.cables, id: \.to) { (cable: HomeCable) in line(cable, t) }
            ForEach(page.mapItems) { (item: HomeItem) in
                let by = drag.flatMap { $0.id == item.id ? $0.by : nil } ?? .zero
                Group {
                    if let box = layout.shelf(item) { shelf(item, box, page, t) }
                    if let place = layout.places[item.id] {
                        if item.part == .home, page.near == nil, !page.isOne { movable(item, place, page, t) } else { thing(item, place, page, t) }
                    }
                }
                .offset(by).zIndex(by == .zero ? 0 : 1)
            }
            HomeMarksView(marks: page.marks, layout: layout)
            if let place = layout.internet {
                HomeWordsView(name: "Internet", word: page.internet.word, light: page.internet.light, side: place.side, width: place.words.width)
                    .offset(x: place.words.x, y: place.words.y)
            }
            if page.isOne { one(t).frame(width: HomeLayout.width).offset(y: 520) }
        }
        .frame(width: HomeLayout.width, height: layout.height, alignment: .topLeading)
        .coordinateSpace(name: "map")
        .offset(y: -Self.head)
        .frame(height: layout.height - Self.head, alignment: .top)
    }

    private func line(_ cable: HomeCable, _ t: MHTheme) -> some View {
        var path = Path()
        path.addLines(cable.points.map { (spot: HomeSpot) -> CGPoint in CGPoint(x: spot.x, y: spot.y) })
        let dash: [CGFloat] = switch cable.look {
        case .line: []
        case .air: [5, 5]
        case .far, .net: [0.1, 5]
        case .hot: [0.1, 6]
        }
        let ink = cable.look == .hot || cable.look == .net && !cable.isPale ? t.accent : cable.isPale ? t.deviceBody : t.devicePart
        return path.stroke(ink, style: StrokeStyle(lineWidth: cable.look == .hot ? 2 : 1.5, lineCap: .round, lineJoin: .round, dash: dash)).accessibilityHidden(true)
    }

    /// A person drags it to another place, or moves it with VoiceOver.
    private func movable(_ item: HomeItem, _ place: HomePlace, _ page: HomePage, _ t: MHTheme) -> some View {
        thing(item, place, page, t)
            .highPriorityGesture(DragGesture(minimumDistance: 6, coordinateSpace: .named("map"))
                .onChanged { (value: DragGesture.Value) in drag = (item.id, value.translation) }
                .onEnded { (value: DragGesture.Value) in
                    drag = nil
                    move(item, page.order(moving: item.id, to: HomeSpot(place.foot.x + value.translation.width, place.foot.y + value.translation.height)))
                })
            .accessibilityAction(named: "Move Left") { move(item, page.order(moving: item.id, by: -1)) }
            .accessibilityAction(named: "Move Right") { move(item, page.order(moving: item.id, by: 1)) }
    }

    /// The sign and its words are one button.
    private func thing(_ item: HomeItem, _ place: HomePlace, _ page: HomePage, _ t: MHTheme) -> some View {
        let scale = page.layout.scale, devices = page.devices(item), isNear = page.near != nil && item.part == .home
        let width = item.shape.width * scale, height = item.shape.height * scale
        let x = min(place.words.x, place.foot.x - width / 2), y = min(place.words.y, place.foot.y - height)
        let right = max(place.words.x + place.words.width, place.foot.x + width / 2), bottom = max(place.words.y + place.words.height, place.foot.y)
        let isPicked = things.homeLook.picked.map { (id: String) in id == item.id || item.holds.contains(id) } ?? false
        // A tile of many machines has no panel: it opens the list with them.
        return Button {
            if let devices { things.openDevices(devices) } else if !item.isTile { pick(item.id) } else { openList(item.id) }
        } label: {
            ZStack(alignment: .topLeading) {
                DeviceView(shape: item.shape, scale: scale).opacity(MHTheme(scheme).strength(item.opacity)).offset(x: place.foot.x - width / 2 - x, y: place.foot.y - height - y)
                Group {
                    if isNear { nearName(item, t).frame(width: place.words.width) }
                    else { HomeWordsView(name: item.name, word: page.layout.isShort ? item.brief : item.word, light: item.dot, side: place.side, width: place.words.width, isPicked: isPicked && item.part != .home, lines: place.lines, more: page.layout.isShort ? "" : item.more) }
                }
                    .offset(x: place.words.x - x, y: place.words.y - y)
            }
            .frame(width: right - x, height: bottom - y, alignment: .topLeading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(item.spoken)
        .accessibilityHint(devices != nil ? "Opens the devices at home" : item.isTile ? "Opens the list" : item.holds.isEmpty ? "" : "Shows its machines")
        .accessibilityAddTraits(isPicked ? .isSelected : [])
        .offset(x: x, y: y)
    }

    /// The list with only what stands behind a tile. The question and the picked network stay.
    private func openList(_ id: String) {
        things.homeLook.picked = nil
        (things.homeLook.showsList, things.homeLook.only) = (true, id)
    }

    /// In a cluster only the name stands under a machine, and "away" when it is.
    private func nearName(_ item: HomeItem, _ t: MHTheme) -> some View {
        Text(item.near).font(.system(size: 11.5)).foregroundStyle(item.isAway ? t.warnInk : t.ink3).lineLimit(1).frame(height: 16)
    }

    private func shelf(_ item: HomeItem, _ box: HomeBox, _ page: HomePage, _ t: MHTheme) -> some View {
        let layout = page.layout
        return HStack(spacing: layout.gap) {
            ForEach(item.apps.prefix(4)) { (app: HomeApp) in
                let key = app.key(on: item.id)
                HomeAppButton(app: app, size: layout.icon, isPicked: things.homeLook.picked == key, isPale: page.marks.pale.contains(key), isOut: page.marks.out.contains(key)) { pick(key) }
            }
            if item.apps.count > 4 { Text("+\(item.apps.count - 4)").font(.system(size: min(11, layout.icon * 0.7))).foregroundStyle(t.ink3).lineLimit(1).fixedSize().frame(width: layout.more) }
        }
        .frame(width: box.width, height: box.height)
        .background(RoundedRectangle(cornerRadius: layout.scale < 1 ? 9 : 12, style: .continuous).fill(t.surfaceBG))
        .offset(x: box.x, y: box.y)
    }

    /// The card of the board WideMapOne.
    private func one(_ t: MHTheme) -> some View {
        VStack(spacing: 0) {
            Text("Only this Mac so far").font(.system(size: 13.5, weight: .semibold)).foregroundStyle(t.ink1)
            Text("Mini Host looks at your network after you allow it. macOS asks you once.")
                .font(.system(size: 12)).foregroundStyle(t.ink3).padding(.top, 3).padding(.bottom, 12)
            SecondaryActionButton(title: HomeAct.lookAround.title, primary: true) { press(.lookAround, "") }
        }
    }

    // MARK: - also at home

    private func also(_ page: HomePage, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: "Also at home")
            InsetGroupCard {
                ForEach(page.also) { (row: HomeAlso) in
                    if row.id != page.also.first?.id { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 68) }
                    alsoRow(row, isPicked: things.homeLook.picked.map { (id: String) in row.holds.contains(id) } ?? false, t)
                }
            }
        }
    }

    @ViewBuilder
    private func alsoRow(_ row: HomeAlso, isPicked: Bool, _ t: MHTheme) -> some View {
        let open: () -> Void = { things.homeLook = row.look(things.homeLook.mode) }
        let words = HStack(spacing: 0) {
            Group {
                if let sign = row.sign { DeviceView(sign, fit: 44, 30) } else { Image(systemName: row.hasMachines ? "square.on.square" : "tv.and.hifispeaker.fill").font(.system(size: 15)).foregroundStyle(t.ink3) }
            }
            .opacity(MHTheme(scheme).strength(row.isOld ? 0.5 : 1)).frame(width: 44, height: 34).padding(.trailing, 12).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(row.title).font(.system(size: 13)).foregroundStyle(t.ink1)
                if !row.detail.isEmpty { Text(row.detail).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
            }
            .lineLimit(1)
            Spacer(minLength: 8)
            HomeWordLine(word: row.word, light: row.light).layoutPriority(1)
        }
        .contentShape(Rectangle())
        HStack(spacing: 10) {
            // Of the devices without a name only "Look" is a button, so nobody hears the same press twice.
            if row.holds.isEmpty || row.isNameless { words.accessibilityElement(children: .combine) } else { Button(action: open) { words }.buttonStyle(.plain).accessibilityHint("Opens the list") }
            if row.isNameless { SecondaryActionButton(title: "Look", action: open) }
        }
        .padding(.horizontal, 12)
        .frame(minHeight: 40)
        .background(isPicked ? t.subtleBG : .clear)
    }

    // MARK: - list

    private func list(_ page: HomePage, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 17) {
            if page.only != nil { SecondaryActionButton(title: "Show All") { things.homeLook.only = nil } }
            ForEach(page.groups) { (group: HomePage.Group) in
                VStack(alignment: .leading, spacing: 7) {
                    GroupTitle(title: group.title, detail: group.detail)
                    InsetGroupCard {
                        ForEach(group.items) { (item: HomeItem) in
                            if item.id != group.items.first?.id { Rectangle().fill(t.hairline).frame(height: 1).padding(.leading, 68) }
                            row(item, link: group.link(item), isNarrow: page.panel != nil, t)
                        }
                    }
                }
            }
        }
    }

    private func row(_ item: HomeItem, link: String, isNarrow: Bool, _ t: MHTheme) -> some View {
        let isPicked = things.homeLook.picked == item.id
        return Button { pick(item.id) } label: {
            HStack(spacing: 0) {
                DeviceView(item.sign, fit: 44, 34).opacity(MHTheme(scheme).strength(item.opacity)).frame(width: 44, height: 34).padding(.trailing, 12)
                VStack(alignment: .leading, spacing: 1) {
                    Text(item.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                    if !item.detail.isEmpty { Text(item.detail).font(.system(size: 11.5)).foregroundStyle(t.ink3) }
                }
                .lineLimit(1)
                Spacer(minLength: 8)
                if !isNarrow {
                    HStack(spacing: 5) { ForEach(item.apps.prefix(4)) { (app: HomeApp) in HomeAppIcon(app: app, size: 22) } }.padding(.trailing, 27)
                    Text(link).font(.system(size: 12)).foregroundStyle(t.ink3).lineLimit(1).frame(width: 122, alignment: .leading)
                }
                HomeWordLine(word: item.word, light: item.light).frame(width: 134, alignment: .leading)
            }
            .padding(.horizontal, 12)
            .frame(height: 46)
            .background(isPicked ? t.subtleBG : .clear)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel([item.spoken, item.detail, item.hangsOn.isEmpty ? "" : "hangs on \(item.hangsOn)"].filter { !$0.isEmpty }.joined(separator: ", "))
        .accessibilityAddTraits(isPicked ? .isSelected : [])
    }
}

extension HostStore {
    /// From the same lists as the menu, so the numbers of both agree.
    func homeGroups(_ page: HomePage, _ things: ThingsStore) -> HomeGroups {
        HomeGroups(
            page, home: things.home, told: things.told, reads: reads, reading: Set(tracks.filter { $0.value.isReading }.map(\.key)), nodes: allNodes, attention: attention, needsYou: needsYou,
            today: menuPresentation, devices: things.devices, offlineSince: offlineSince, now: now
        )
    }
}
