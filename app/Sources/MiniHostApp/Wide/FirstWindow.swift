import MiniHostCore
import SwiftUI

/// Board WideFirst: the window before Look Around was pressed once. After that it never comes back. One sentence, one button: a copy file opens with a double click.
struct FirstWindow: View {
    let look: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        // A line on the board is higher than its letters: 35 points for the title, 21 for the text, 16 for the note.
        VStack(spacing: 0) {
            DeviceView(shape: DeviceShape(.mini), scale: 2.5) // 230 wide, as on the board
                .accessibilityElement(children: .ignore).accessibilityLabel("This Mac").accessibilityAddTraits(.isImage)
            Text(FirstWords.title)
                .font(.system(size: 26, weight: .semibold)).tracking(-0.52).foregroundStyle(t.ink1)
                .accessibilityAddTraits(.isHeader)
                .frame(minHeight: 35)
                .padding(.top, 38).padding(.bottom, 6)
            Text(FirstWords.text)
                .font(.system(size: 14)).lineSpacing(4).foregroundStyle(t.ink2)
                .frame(maxWidth: 430).padding(.top, 2).padding(.bottom, 22)
            button(t)
            Text(FirstWords.note)
                .font(.system(size: 12)).foregroundStyle(t.ink3)
                .frame(minHeight: 16).padding(.top, 16)
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .overlay(alignment: .topLeading) { WindowButtonsRow().padding(8) }
        .background(t.windowBG)
    }

    private func button(_ t: MHTheme) -> some View {
        Button(action: look) {
            Text(FirstWords.button)
                .font(.system(size: 14)).foregroundStyle(Color.white)
                .padding(.horizontal, 22).frame(height: 36)
                .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(t.accentFill))
        }
        .buttonStyle(.plain)
        .keyboardShortcut(.defaultAction)
    }
}

/// The window of the app: the first window, then the pages.
struct WideWindow: View {
    @ObservedObject var store: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject var copy = CopyStore.shared
    @ObservedObject var agent = AgentStore.shared

    var body: some View {
        page
            .onOpenURL { (url: URL) in copy.open(url) }
            .onChange(of: copy.place) { if copy.place != nil, !store.isBeforeFirstLook { (store.selectedSection, store.footPage) = (.home, nil) } }
            .onChange(of: agent.isOpen) { if agent.isOpen { (store.selectedSection, store.footPage) = (.home, nil) } }
            .onChange(of: store.selectedSection) { if store.selectedSection != .home { copy.close(); agent.close() } }
            .onChange(of: store.footPage) { if store.footPage != nil { copy.close(); agent.close() } }
    }

    @ViewBuilder private var page: some View {
        if store.isBeforeFirstLook, let place = copy.place {
            CopyPage(copy: copy, place: place, isBare: true)
                .background(FloatingSidebarWindow.Finder())
                .ignoresSafeArea(.container, edges: .top)
        } else if store.isBeforeFirstLook {
            FirstWindow(look: { store.lookAroundFirst() })
                .background(FloatingSidebarWindow.Finder())
                .ignoresSafeArea(.container, edges: .top)
        } else {
            // They lie over Home, beside the sidebar.
            MainWindowView(store: store).accessibilityHidden(copy.place != nil || agent.isOpen)
                .overlay {
                    if let place = copy.place { CopyPage(copy: copy, place: place).padding(.leading, 221).ignoresSafeArea(.container, edges: .top) }
                    else if agent.isOpen { AgentPageView(agent: agent, now: store.now) { store.selectedSection = .needsYou }.padding(.leading, 221).ignoresSafeArea(.container, edges: .top) }
                }
        }
    }
}

extension HostStore {
    /// The person did not press Look Around yet, and there is no kept answer.
    var isBeforeFirstLook: Bool {
        if things.told.hasLookedAround { return false }
        return PageState.of(needs: PageState.homeNeeds, home: things.home, asked: false, now: now) == .invite
    }

    /// Before Look Around nothing reads the home, also not the map and the jobs. The CLI is only asked for the names of its readers.
    /// Who had the app before keeps the reads of before, so that a failed job is still told. The home waits for Look Around there too.
    func startAtLaunch() {
        if isBeforeFirstLook, !wasUsedBefore { things.start() } else { start() }
    }

    func lookAroundFirst() {
        things.lookAround()
        selectedSection = selectedSection == .jobs ? .jobs : .home // "All Jobs" in the menu asked for them
        start()
    }

    /// Refresh on Home and Network. Before Look Around it reads only what the other pages read too.
    func readHomeAgain() {
        if things.told.hasLookedAround { things.lookAround() }
        refreshAll()
    }
    var isReadingHome: Bool { isRefreshing || !things.home.wanted.isEmpty }
}
