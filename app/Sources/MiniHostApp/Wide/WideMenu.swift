import AppKit
import MiniHostCore
import SwiftUI

/// Board MenuBarLight: one line that says how it goes, a row for each thing that the number counts, and the way into the window.
struct WideMenu: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    let open: (AppSection) -> Void
    let show: (AttentionRow) -> Void

    var body: some View {
        let sentence = store.menuSentence(things.home, told: things.told)
        // macOS pales a line that cannot be pressed, so this one leads to what it is about.
        Button { open(sentence.isAboutJobs ? .jobs : .overview) } label: { Label { Text(sentence.text) } icon: { Image(nsImage: Self.lead(sentence)) } }
            .badge(sentence.note.map { Text($0) })
        let rows = store.attention.rows
        if rows.isEmpty {
            Divider()
        } else {
            // A section brings a line above and below it.
            Section(MenuSigns.header(rows)) {
                ForEach(rows) { (row: AttentionRow) in
                    if let story = row.story, let job = store.allNodes.rows.first(where: { $0.id == row.id }) { menu(of: row, story, job) } else {
                    // The second text is the subtitle of a menu row. It says what a press shows.
                    Button { show(row) } label: { Image(nsImage: MenuSigns.image(of: row, store)); Text(row.menuTitle); Text(row.hint) }
                    }
                }
            }
        }
        Button { open(.home) } label: { Label("Open Home", systemImage: MenuSigns.home) }.keyboardShortcut("1")
        Button { open(.overview) } label: { Label("Overview", systemImage: MenuSigns.overview) }.keyboardShortcut("o")
        Button { open(.jobs) } label: { Label("All Jobs", systemImage: MenuSigns.jobs) }.keyboardShortcut("j")
        Divider()
        Button {
            open(store.selectedSection)
            store.footPage = .settings
        } label: { Label("Settings...", systemImage: MenuSigns.settings) }
        .keyboardShortcut(",")
        Divider()
        // With the window closed the app has no icon in the Dock, so this is the way to end it.
        Button { NSApp.terminate(nil) } label: { Label("Quit", systemImage: MenuSigns.quit) }.keyboardShortcut("q")
    }

    /// What happened and what to do, below a failed job.
    private func menu(of row: AttentionRow, _ story: JobStory, _ job: CLIJobRow) -> some View {
        let items = story.items(hasAgent: store.cliVersion?.watchAutomation != nil), lines = story.happened(now: store.now)
        return Menu {
            if !lines.isEmpty {
                Section("What is happening") {
                    ForEach(Array(lines.enumerated()), id: \.offset) { (line: EnumeratedSequence<[(when: String, text: String)]>.Element) in
                        let words = "\(line.element.when)  \(line.element.text)"
                        // macOS pales a line that cannot be pressed, and what the owner has to do must stand out.
                        if line.element.when == "Now" { Button(words) { show(row) } } else { Text(words) }
                    }
                }
                ForEach(items.main, id: \.title) { item($0, row, job) }
            } else {
                Section("How to fix") { ForEach(items.main, id: \.title) { item($0, row, job) } }
            }
            Divider()
            ForEach(items.more, id: \.title) { item($0, row, job) }
        } label: { Image(nsImage: MenuSigns.image(of: row, store)); Text(row.menuTitle); Text(row.hint) }
    }

    private func item(_ item: JobStory.Item, _ row: AttentionRow, _ job: CLIJobRow) -> some View {
        Button {
            // What asks first or changes the page needs the window.
            switch item.action {
            case .show: show(row)
            case .agent: show(row); store.askAgent(job)
            case .orca: store.openOrca()
            case .fix(.network): show(row); store.press(.network, job)
            case .fix(.storage): show(row); store.press(.storage, job)
            case .fix(.runAgain): show(row); store.requestRun(for: job)
            case .fix(let button): store.press(button, job)
            }
        } label: { Label(item.title, systemImage: item.symbol) }
    }

    static func color(_ lamp: MenuSentence.Lamp) -> Color {
        let t = MHTheme(.light)
        switch lamp {
        case .fine: return t.okDot
        case .look: return t.warnDot
        case .quiet: return t.ink4
        }
    }

    /// A menu paints symbols in its own colour, so the ring and the lamp are pictures.
    static func lead(_ sentence: MenuSentence) -> NSImage {
        if let progress = sentence.progress { return ring(progress) }
        let color = NSColor(color(sentence.lamp))
        // As wide as a sign, so every line of the menu starts at one edge.
        let image = NSImage(size: NSSize(width: MenuSigns.side, height: MenuSigns.side), flipped: false) { (rect: NSRect) -> Bool in
            color.setFill()
            NSBezierPath(ovalIn: rect.insetBy(dx: 4.5, dy: 4.5)).fill()
            return true
        }
        image.isTemplate = false
        return image
    }

    /// Green for the jobs that are fine, blue for the ones that somebody works on, orange for what needs a fix, gray for what nobody knows. A check mark when all are fine.
    private static func ring(_ progress: JobProgress) -> NSImage {
        let t = MHTheme(.light), rest = progress.all - progress.good - progress.working - progress.unknown
        // One of a hundred jobs has to be seen too.
        let parts = [(progress.good, t.okDot), (progress.working, t.accentFill), (rest, t.warnDot), (progress.unknown, t.ink4)].filter { $0.0 > 0 }.map { (max(Double($0.0) / Double(progress.all), 0.12), NSColor($0.1)) }
        let sum = parts.reduce(0) { $0 + $1.0 }
        let image = NSImage(size: NSSize(width: MenuSigns.side, height: MenuSigns.side), flipped: false) { (rect: NSRect) -> Bool in
            let center = NSPoint(x: rect.midX, y: rect.midY), gap = parts.count > 1 ? 14.0 : 0
            var from = 90.0
            for (part, color) in parts {
                let to = from - part / sum * 360, arc = NSBezierPath()
                arc.appendArc(withCenter: center, radius: 6, startAngle: from - gap / 2, endAngle: to + gap / 2, clockwise: true)
                arc.lineWidth = 2.6
                color.setStroke()
                arc.stroke()
                from = to
            }
            if parts.count == 1, progress.good == progress.all {
                let mark = NSBezierPath()
                mark.move(to: NSPoint(x: 5.4, y: 7.9)); mark.line(to: NSPoint(x: 7.2, y: 6.1)); mark.line(to: NSPoint(x: 10.6, y: 9.8))
                (mark.lineWidth, mark.lineCapStyle, mark.lineJoinStyle) = (1.6, .round, .round)
                mark.stroke()
            }
            return true
        }
        image.isTemplate = false
        return image
    }
}

/// The signs of the menu: the logo of a job in its colours, and a line drawing for a page.
@MainActor
enum MenuSigns {
    static let side: CGFloat = 16
    static func header(_ rows: [AttentionRow]) -> String { rows.contains { $0.story != nil } ? "Needs a fix" : "Needs a look" }
    static let home = "house", overview = "square.grid.2x2", jobs = "list.bullet.rectangle", settings = "gearshape", quit = "power"
    private static var images: [String: NSImage] = [:]

    /// As on Overview. What has no sign gets the one of its page.
    static func sign(of row: AttentionRow, _ store: HostStore) -> SignCatalog.Sign? {
        switch row.section {
        case .jobs: return store.allNodes.rows.first { $0.id == row.id }.flatMap { store.logos.logo(of: .job($0)).sign }
        case .needsYou: return store.needsYou.items.first { $0.id == row.id }?.signName.flatMap { store.logos.logo(of: .title($0)).sign }
        default: return nil
        }
    }

    static func tile(_ sign: SignCatalog.Sign?, _ section: AppSection) -> some View {
        SignTile(sign: sign, size: side, isFlat: true) { SquircleIcon(symbol: section.symbolName, colors: MHTheme(.light).sectionGradient(section), size: side) }
    }

    /// A menu takes pictures only, so the tile is drawn once for each sign, for a light and for a dark menu.
    static func image(of row: AttentionRow, _ store: HostStore) -> NSImage {
        let sign = sign(of: row, store), key = "\(row.section.rawValue) \(String(describing: sign))"
        if let image = images[key] { return image }
        func draw(_ scheme: ColorScheme) -> NSImage? {
            let renderer = ImageRenderer(content: tile(sign, row.section).environment(\.colorScheme, scheme))
            renderer.scale = 2
            return renderer.nsImage
        }
        let light = draw(.light), dark = draw(.dark)
        let image = NSImage(size: NSSize(width: side, height: side), flipped: false) { rect in
            let isDark = NSAppearance.currentDrawing().bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
            (isDark ? dark : light)?.draw(in: rect)
            return true
        }
        images[key] = image
        return image
    }
}

/// The icon in the menu bar. VoiceOver reads the sentence and its detail, which says if it is a guess or old.
struct WideMenuIcon: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore

    var body: some View {
        let sentence = store.menuSentence(things.home, told: things.told)
        HStack(spacing: 3) {
            Image(nsImage: menuBarIconImage(hasFailedCheck: sentence.lamp == .look, isUnread: sentence.lamp == .quiet))
            if let number = store.shownNumber { Text(number) }
        }
        .onChange(of: store.shownNumber, initial: true) { DockIcon.shared.badge = store.shownNumber }
        .accessibilityLabel("Mini Host: " + [sentence.text, sentence.detail].compactMap { $0 }.joined(separator: ". "))
    }
}

extension HostStore {
    /// The number in the menu bar and on the icon in the Dock.
    var shownNumber: String? { showsProblemCount && problemCount > 0 ? "\(problemCount)" : nil }

    func menuSentence(_ home: ThingsHome, told: ThingsTold) -> MenuSentence {
        let reading = Set<HostPart>(tracks.filter { $0.value.isReading }.map { $0.key })
        return MenuSentence.of(
            home: home, told: told, reads: reads, reading: reading, today: menuPresentation,
            needsYou: needsYou, network: networkSummary, nodes: allNodes, offlineSince: offlineSince, waiting: attention.waiting, working: attention.working, now: now
        )
    }
}

/// The menu as a picture, because macOS draws the real one and it cannot be drawn off screen.
private struct WideMenuPicture: View {
    let sentence: MenuSentence
    let rows: [AttentionRow]
    let signs: [SignCatalog.Sign?]
    let showsCount: Bool
    let clock: String
    let now: Date
    var hasAgent = false
    /// The row whose menu is open.
    var opened: Int?

    var body: some View {
        let t = MHTheme(.light)
        VStack(spacing: 0) {
            bar(t)
            HStack(alignment: .top, spacing: 2) {
                menu(t)
                if let opened, rows.indices.contains(opened), let story = rows[opened].story { below(story, t).padding(.top, 57 + CGFloat(opened) * 38) }
            }
            .padding(.top, 6).padding(.trailing, 84).frame(maxWidth: .infinity, alignment: .trailing)
            Spacer(minLength: 0)
        }
        .foregroundStyle(t.ink1)
        .background(LinearGradient(colors: [MHTheme.hex(0xD9E2F0), MHTheme.hex(0xE9DFEE)], startPoint: .topLeading, endPoint: .bottomTrailing))
    }

    private func bar(_ t: MHTheme) -> some View {
        HStack(spacing: 18) {
            Text("Finder").fontWeight(.bold); Text("File"); Text("Edit")
            Spacer()
            HStack(spacing: 3) {
                Image(nsImage: menuBarIconImage(hasFailedCheck: sentence.lamp == .look, isUnread: sentence.lamp == .quiet)).renderingMode(.template)
                if showsCount, !rows.isEmpty { Text("\(rows.count)") }
            }
            Text(clock)
        }
        .font(.system(size: 13)).padding(.horizontal, 16).frame(height: 28).background(t.sidebarBG)
    }

    private func below(_ story: JobStory, _ t: MHTheme) -> some View {
        let lines = story.happened(now: now), items = story.items(hasAgent: hasAgent)
        return VStack(alignment: .leading, spacing: 0) {
            Text(lines.isEmpty ? "How to fix" : "What is happening").font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink3).padding(.horizontal, 9).frame(height: 20)
            ForEach(Array(lines.enumerated()), id: \.offset) { Text("\($0.element.when)  \($0.element.text)").foregroundStyle($0.element.when == "Now" ? t.ink1 : t.ink3).padding(.horizontal, 9).frame(height: 24) }
            if !lines.isEmpty { line(t) }
            ForEach(items.main, id: \.title) { item in row(item.title, "", t) { Image(systemName: item.symbol) } }
            line(t)
            ForEach(items.more, id: \.title) { item in row(item.title, "", t) { Image(systemName: item.symbol) } }
        }
        .font(.system(size: 13)).padding(6).frame(width: 268)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(t.raisedBG).shadow(color: .black.opacity(0.22), radius: 15, y: 10))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(t.cardBorder, lineWidth: 0.5))
    }

    private func menu(_ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Image(nsImage: WideMenu.lead(sentence))
                Text(sentence.text).fixedSize()
                Spacer(minLength: 9)
                if let note = sentence.note { Text(note).font(.system(size: 11)).foregroundStyle(t.ink3).fixedSize() }
            }
            .padding(.horizontal, 9).frame(height: 26)
            line(t)
            if !rows.isEmpty { Text(MenuSigns.header(rows)).font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink3).padding(.horizontal, 9).frame(height: 20) }
            ForEach(Array(rows.enumerated()), id: \.offset) { index, item in row(item.menuTitle, item.story == nil ? "" : "›", t, hint: item.hint) { MenuSigns.tile(signs[index], item.section) } }
            if !rows.isEmpty { line(t) }
            row("Open Home", "⌘1", t) { Image(systemName: MenuSigns.home) }
            row("Overview", "⌘O", t) { Image(systemName: MenuSigns.overview) }
            row("All Jobs", "⌘J", t) { Image(systemName: MenuSigns.jobs) }
            line(t)
            row("Settings...", "⌘,", t) { Image(systemName: MenuSigns.settings) }
            line(t)
            row("Quit", "⌘Q", t) { Image(systemName: MenuSigns.quit) }
        }
        .font(.system(size: 13)).padding(6).frame(minWidth: rows.isEmpty ? 264 : 316).fixedSize(horizontal: true, vertical: false)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(t.raisedBG).shadow(color: .black.opacity(0.22), radius: 15, y: 10))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(t.cardBorder, lineWidth: 0.5))
    }

    private func line(_ t: MHTheme) -> some View {
        Rectangle().fill(t.hairline).frame(height: 1).padding(.horizontal, 9).padding(.vertical, 5)
    }

    private func row(_ title: String, _ key: String, _ t: MHTheme, hint: String? = nil, @ViewBuilder sign: () -> some View) -> some View {
        HStack(spacing: 0) {
            sign().frame(width: MenuSigns.side, height: MenuSigns.side).padding(.trailing, 8)
            VStack(alignment: .leading, spacing: 0) {
                Text(title).lineLimit(1)
                if let hint { Text(hint).font(.system(size: 11)).foregroundStyle(t.ink3) }
            }
            Spacer(minLength: 9)
            Text(key).font(.system(size: 12.5)).foregroundStyle(t.ink3)
        }
        .padding(.horizontal, 9).frame(height: hint == nil ? 26 : 38)
    }
}

#if !SHIPPED
extension StateFixture {
    /// The first window and the menu, which are no page of the main window. Nil for every other state.
    @MainActor
    func firstOrMenu() throws -> (view: AnyView, size: CGSize)? {
        if name == "first" { return (AnyView(FirstWindow {}), CGSize(width: 1060, height: 720)) }
        guard isMenu else { return nil }
        let store = try store()
        var home = ThingsHome()
        for (part, answer) in try scene()?.answers ?? [:] {
            home.take(.success(CLIResponse(value: answer, exitCode: 0)), of: HomePart(rawValue: part), now: store.now)
        }
        let day = DateFormatter()
        (day.locale, day.dateFormat) = (Locale(identifier: "en_US_POSIX"), "EEE HH:mm")
        let sentence = store.menuSentence(home, told: ThingsTold(hasLookedAround: true))
        return (AnyView(WideMenuPicture(sentence: sentence, rows: store.attention.rows, signs: store.attention.rows.map { MenuSigns.sign(of: $0, store) }, showsCount: store.showsProblemCount, clock: day.string(from: store.now), now: store.now, hasAgent: store.cliVersion?.watchAutomation != nil, opened: raw["opens"] as? Int)), CGSize(width: 1060, height: 540))
    }
}
#endif
