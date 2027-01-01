import AppKit
import MiniHostCore
import SwiftUI

/// The picked time of Activity. It stays when the person looks at another page.
@MainActor
final class ReportsPick: ObservableObject {
    static let shared = ReportsPick()
    @Published var span = UseReport.Span.week
    /// Only for a picture: what was read, and when it is seen.
    var drawn: (home: ThingsHome, now: Date)?
}

/// The page Activity: what was used, in one long page. `UseReport` in the core decides every word, row and place.
struct ReportsView: View {
    @ObservedObject var host: HostStore
    @ObservedObject var things: ThingsStore
    @ObservedObject private var pick = ReportsPick.shared
    @State private var says: UseReport.Button?
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        let home = pick.drawn?.home ?? things.home, nodes = host.allNodes
        let page = Timing.shared.step("rows") { UseReport.activity(span: pick.span, home: home, nodes: nodes, told: things.told, catalog: Signs.catalog, now: pick.drawn?.now ?? Date()) }
        VStack(spacing: 2) {
            if !page.hasNoHelper { spans(home, nodes) }
            SnapshotScroll { content(page).pageEdges() }
        }
            .pageHead(AppSection.reports.title, page.subtitle) {
                HeadButton(symbol: "arrow.clockwise", label: "Refresh", isOff: home.tracks[.use]?.track.isReading == true) { host.pageRefresh()?.run() }
            }
        // After this turn of the main thread the page is on the screen.
        .onAppear { [hasRows = !page.groups.isEmpty] in DispatchQueue.main.async { Timing.shared.draws("Reports", rows: hasRows) } }
        .onChange(of: page.groups.isEmpty) { _, isEmpty in DispatchQueue.main.async { Timing.shared.draws("Reports", rows: !isEmpty) } }
        .alert(says?.title ?? "", isPresented: Binding<Bool>(get: { says != nil }, set: { if !$0 { says = nil } }), presenting: says) { (_: UseReport.Button) in
            Button("OK") {}
        } message: { (button: UseReport.Button) in
            if case .says(let words) = button.press { Text(words) }
        }
    }
    private func spans(_ home: ThingsHome, _ nodes: NodeJobs) -> some View {
        let whyNot = Timing.shared.step("times") { Dictionary(uniqueKeysWithValues: UseReport.Span.allCases.compactMap { (span: UseReport.Span) in UseReport.notYet(span, .summary, home, nodes).map { (span, $0) } }) }
        return TabBar(tabs: UseReport.Span.allCases.map { ($0, $0.title) }, picked: whyNot[pick.span] == nil ? pick.span : .day, whyNot: { whyNot[$0] }) { (span: UseReport.Span) in pick.span = span }
    }
    @ViewBuilder
    private func content(_ page: UseReport) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            if page.hasNoHelper { noHelper } else {
                if let line = page.line { NoticeLine(tone: line.isBroken ? .warn : .muted, symbol: line.isBroken ? "exclamationmark.triangle" : "clock", lead: line.lead, text: line.text, button: line.button?.title) { line.button.map(press) } }
                if let verdict = page.verdict { card(verdict) }
                ForEach(page.groups, id: \.id) { (group: UseReport.Group) in
                    ReportGroupView(group: group, isOld: page.isOld, press: press)
                }
            }
        }
    }
    private func card(_ verdict: UseReport.Line) -> some View {
        Group {
            VStack(alignment: .leading, spacing: 3) {
                Text(verdict.lead).font(.system(size: 15, weight: .semibold)).foregroundStyle(MHTheme(scheme).ink1)
                Text(verdict.text).font(.system(size: 13)).foregroundStyle(MHTheme(scheme).ink2)
            }
            .padding(.horizontal, 4).frame(maxWidth: .infinity, alignment: .leading).accessibilityElement(children: .combine)
        }
    }
    @ViewBuilder // The board CliMissing.
    private var noHelper: some View {
        InsetGroupCard {
            EmptyNote(symbol: "powerplug", title: "Mini Host cannot find its helper", text: "It needs the minihost command to read this Mac. Your jobs keep running without it.\nInstall minihost, then try again.") {
                SecondaryActionButton(title: "Try again") { things.window = .reports }
            }
        }
        GroupTitle(title: "Where it looked")
        CommandText(command: MinihostCLIClient.searchedPlaces().joined(separator: "\n"))
    }
    private func press(_ button: UseReport.Button) {
        switch button.press {
        case .look: things.window = .reports // Each time it is set, it asks for `use`.
        case .stop: things.stop()
        case .says: says = button
        case .copies(let command): host.copyCommand(command)
        }
    }
}
