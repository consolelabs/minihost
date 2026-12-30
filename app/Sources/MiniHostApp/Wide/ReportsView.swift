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
        SnapshotScroll { content(page).pageEdges() }
            .pageHead(AppSection.reports.title, page.subtitle) {
                if !page.hasNoHelper { spans(home, nodes) }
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
    /// As `Tabs`, which cannot make one tab pale: a time without numbers cannot be picked.
    private func spans(_ home: ThingsHome, _ nodes: NodeJobs) -> some View {
        let t = MHTheme(scheme)
        let whyNot = Timing.shared.step("times") { UseReport.Span.allCases.map { UseReport.notYet($0, .summary, home, nodes) } }
        let times = Array(zip(UseReport.Span.allCases, whyNot)), picked = times.contains { $0.0 == pick.span && $0.1 == nil } ? pick.span : .day
        return HStack(spacing: 0) {
            ForEach(times, id: \.0) { (span: UseReport.Span, notYet: String?) in
                let isOn = span == picked
                Button { pick.span = span } label: {
                    Text(span.title).font(.system(size: 11.5, weight: .medium)).foregroundStyle(isOn ? t.ink1 : t.ink2).opacity(notYet == nil ? 1 : 0.6)
                        .padding(.horizontal, 12).frame(height: 23)
                        .background { if isOn { RoundedRectangle(cornerRadius: 6, style: .continuous).fill(t.pickedBG).shadow(color: .black.opacity(0.16), radius: 1, y: 0.5) } }
                }
                .buttonStyle(.plain).disabled(notYet != nil).help(notYet ?? "").accessibilityHint(notYet ?? "").accessibilityAddTraits(isOn ? .isSelected : [])
            }
        }
        .padding(2).background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(t.softBG)).fixedSize()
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
