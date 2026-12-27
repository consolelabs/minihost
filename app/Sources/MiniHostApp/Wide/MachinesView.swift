import MiniHostCore
import SwiftUI

/// The page Machines with its own head, because the board has words and tabs there. Boards WideVm, WideUps, WideHub, WideMemoryFull, WideServerAway, and for the tab Backups WideBackups, WideGoodCopy.
struct MachinesView: View {
    private enum Tab: Hashable { case all, backups }

    @ObservedObject var things: ThingsStore
    /// How many jobs this Mac has, nil when nobody read them.
    var jobs: Int?
    /// Set only by the pictures.
    var now: Date?
    /// The row that is picked first, or "backups" for that tab. An ID of another page picks nothing.
    var first: String?
    /// Nil until the person picks one.
    @State private var pickedTab: Tab?
    @State private var picked: String?
    @Environment(\.colorScheme) private var scheme

    private var tab: Tab { pickedTab ?? (first == "backups" ? .backups : .all) }

    var body: some View {
        let t = MHTheme(scheme)
        let page = MachinesPage(home: things.home, told: things.told, jobs: jobs, now: now ?? Date())
        VStack(spacing: 0) {
            head(page, t)
            if let error = things.saveError { Text(error.message).font(.system(size: 12)).foregroundStyle(t.warnInk).padding(.bottom, 8) }
            content(page, t)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
    }

    /// The same places as the head of the other pages.
    private func head(_ page: MachinesPage, _ t: MHTheme) -> some View {
        HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 1) {
                Text("Machines").font(.system(size: 20, weight: .bold)).tracking(-0.44).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                Text(tab == .all ? page.words : page.copies.words).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).lineLimit(1)
            }
            Spacer(minLength: 8)
            Tabs<Tab>(tabs: [(tab: Tab.all, title: "All"), (tab: Tab.backups, title: "Backups")], picked: tab) { (next: Tab) in pickedTab = next }
        }
        .padding(.horizontal, 20)
        .frame(height: 65)
    }

    @ViewBuilder
    private func content(_ page: MachinesPage, _ t: MHTheme) -> some View {
        switch page.state {
        case .noHelper: noHelper
        case .invite: VStack { onlyThisMac(t) }.padding(.top, 60)
        case .noAnswer: trouble(page).padding(.horizontal, 20).frame(maxHeight: .infinity, alignment: .top)
        case .firstScan, .old, .partial, .onlyThisMac, .fresh:
            switch tab {
            case .all: list(page, t)
            case .backups: backups(page, t)
            }
        }
    }

    private func backups(_ page: MachinesPage, _ t: MHTheme) -> some View {
        VStack(spacing: 0) {
            SnapshotScroll {
                VStack(alignment: .leading, spacing: 17) {
                    trouble(page)
                    BackupsPart(copies: page.copies)
                    if case .onlyThisMac = page.state { onlyThisMac(t).padding(.top, 40) }
                }
                .padding(.bottom, 20)
            }
            foot(page.state, t)
        }
        .padding(.horizontal, 20).padding(.top, 1)
    }

    private func list(_ page: MachinesPage, _ t: MHTheme) -> some View {
        let row = page.picked(picked ?? first)
        return HStack(alignment: .top, spacing: 20) {
            VStack(spacing: 0) {
                SnapshotScroll { rows(page, row?.id, t) }
                foot(page.state, t)
            }
            if let row, let panel = page.panel(row.id) {
                SnapshotScroll { MachinePanelView(row: row, panel: panel) { things.lookAround() }.padding(.bottom, 20) }.frame(width: 276)
            }
        }
        .padding(.horizontal, 20).padding(.top, 1)
    }

    private func rows(_ page: MachinesPage, _ id: String?, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 17) {
            trouble(page)
            group("At home", page.atHome, id, t)
            group("Rented", page.rented, id, t)
            if case .onlyThisMac = page.state { onlyThisMac(t).padding(.top, 40) }
        }
        .padding(.bottom, 20)
        .arrowKeyList { (direction: MoveCommandDirection) in
            guard let step = direction.step else { return }
            picked = ArrowKeys.next(in: (page.atHome + page.rented).map(\.id), from: id, by: step)
        }
    }

    @ViewBuilder
    private func group(_ title: String, _ rows: [MachineRow], _ id: String?, _ t: MHTheme) -> some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: title, detail: "\(rows.count)")
                InsetGroupCard {
                    ForEach(Array(rows.enumerated()), id: \.element.id) { (index: Int, row: MachineRow) in
                        let isLineHidden = index == 0 || row.id == id || rows[index - 1].id == id
                        line(row, isPicked: row.id == id, t)
                            .overlay(alignment: .top) { Rectangle().fill(isLineHidden ? Color.clear : t.hairline).frame(height: 1).padding(.leading, 68) }
                    }
                }
            }
        }
    }

    private func line(_ row: MachineRow, isPicked: Bool, _ t: MHTheme) -> some View {
        HStack(spacing: 10) {
            SignView(row: row, width: 44, height: 34).frame(width: 46, height: 36)
            VStack(alignment: .leading, spacing: 1) {
                Text(row.name).font(.system(size: 13)).foregroundStyle(row.isPale ? t.ink3 : t.ink1)
                if !row.detail.isEmpty { Text(row.detail).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3) }
            }
            .lineLimit(1)
            Spacer(minLength: 0)
            StatusPill(text: row.word, tone: row.tone.pill).frame(width: 134, alignment: .leading)
        }
        .padding(.horizontal, 12)
        .frame(maxWidth: .infinity, minHeight: isPicked ? 55 : 47, alignment: .leading)
        .background { if isPicked { RoundedRectangle(cornerRadius: 7, style: .continuous).fill(t.subtleBG).padding(4) } }
        .arrowKeyRow(isSelected: isPicked, radius: 8) { picked = row.id }
        .spokenButton(row.spoken, isSelected: isPicked) { picked = row.id }
    }

    @ViewBuilder
    private func trouble(_ page: MachinesPage) -> some View {
        if let line = page.trouble {
            NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: line.lead, text: line.text, button: "Try Again", isBusy: !things.home.wanted.isEmpty) { things.lookAround() }
        }
    }

    /// The words of the board WideMapOne.
    private func onlyThisMac(_ t: MHTheme) -> some View {
        VStack(spacing: 0) {
            Text("Only this Mac so far").font(.system(size: 13.5, weight: .semibold)).foregroundStyle(t.ink1)
            Text("Mini Host looks at your network after you allow it. macOS asks you once.").font(.system(size: 12)).foregroundStyle(t.ink3).padding(.top, 3).padding(.bottom, 12)
            SecondaryActionButton(title: "Look for More at Home...", primary: true) { things.lookAround() }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
    }

    /// The cover of today, with the read of this page.
    private var noHelper: some View {
        InsetGroupCard {
            EmptyNote(symbol: "powerplug", title: "Mini Host cannot find its helper", text: "It needs the minihost command to read this Mac. Your jobs keep running without it.\nInstall minihost, then try again.", tone: .warn) {
                SecondaryActionButton(title: "Try Again") { things.lookAround() }
            }
        }
        .padding(.horizontal, 20)
        .frame(maxHeight: .infinity, alignment: .top)
    }

    /// The small card at the bottom of the boards WideScanHome and WideMapOld.
    @ViewBuilder
    private func foot(_ state: PageState, _ t: MHTheme) -> some View {
        switch state {
        case .firstScan: tray("Looking...", "Stop", t) { things.stop() }
        case .old(_, isReading: true): tray("It looks again now", "Stop", t) { things.stop() }
        case .old(_, isReading: false): tray("", "Look Again", t) { things.lookAround() }
        default: EmptyView()
        }
    }

    private func tray(_ words: String, _ button: String, _ t: MHTheme, press: @escaping () -> Void) -> some View {
        HStack(spacing: 12) {
            if !words.isEmpty { Text(words).font(.system(size: 12)).foregroundStyle(t.ink2) }
            SecondaryActionButton(title: button, action: press)
        }
        .padding(.leading, words.isEmpty ? 6 : 13).padding(.trailing, 6).padding(.vertical, 5)
        .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(t.surfaceBG))
        .padding(.vertical, 8)
    }
}
