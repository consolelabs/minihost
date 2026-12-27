import MiniHostCore
import SwiftUI

/// One line in the colour of what it says, with at most one button. Old numbers, a result, or work in progress.
struct NoticeLine: View {
    let tone: PillTone
    let symbol, lead, text: String
    var button: String?
    var isBusy = false
    var action: () -> Void = {}
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), colors = t.colors(tone)
        VStack(spacing: 0) {
            HStack(spacing: 9) {
                Image(systemName: symbol).font(.system(size: 12, weight: .medium)).accessibilityHidden(true)
                (Text(lead).fontWeight(.semibold) + Text(text.isEmpty ? "" : " \(text)"))
                    .font(.system(size: 12)).monospacedDigit().fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let button { SecondaryActionButton(title: isBusy ? "Reading..." : button, disabled: isBusy, isOnColour: true, action: action) }
            }
            .foregroundStyle(colors.ink)
            .padding(.leading, 12).padding(.trailing, 8).padding(.vertical, 8).frame(minHeight: 44)
            .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(colors.soft))
        }
    }
}

/// The amber line above the content of the open page. Nothing when every number is new.
struct PageLineView: View {
    @ObservedObject var store: HostStore

    @ViewBuilder var body: some View {
        if let line = store.pageLine {
            let symbol = switch line.kind {
            case .old: "clock"
            case .broken: "exclamationmark.triangle"
            case .unplugged: "powerplug"
            }
            NoticeLine(
                tone: .warn, symbol: symbol, lead: line.lead, text: line.text,
                button: "Try again", isBusy: store.isRefreshing
            ) { store.refreshAll() }
        }
        if let note = store.issuesNote { NoticeLine(tone: .warn, symbol: "exclamationmark.triangle", lead: note, text: "", button: "Dismiss") { store.issuesNote = nil } }
    }
}

/// A grey bar with the height of the words that will stand there. It does not move.
private struct SkeletonBar: View {
    var width: CGFloat
    var height: CGFloat = 9
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        RoundedRectangle(cornerRadius: min(5, height / 2), style: .continuous).fill(MHTheme(scheme).subtleBG).frame(width: width, height: height)
    }
}

/// A page before its first answer: what it does now, or what is missing.
struct PageCoverView: View {
    @ObservedObject var store: HostStore
    let cover: PageCover
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        SnapshotScroll {
            VStack(alignment: .leading, spacing: 16) {
                switch cover {
                case .reading: reading(t)
                case .noHelper: noHelper(t)
                case .nothing: PageLineView(store: store)
                case .silent: silent
                }
            }
            .pageEdges()
        }
    }

    @ViewBuilder
    private func reading(_ t: MHTheme) -> some View {
        InsetGroupCard {
            HStack(spacing: 12) {
                Image(systemName: "clock").font(.system(size: 16, weight: .medium)).foregroundStyle(t.ink2).accessibilityHidden(true)
                    .frame(width: 34, height: 34)
                    .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.subtleBG))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Checking this Mac...").font(.system(size: 14.5, weight: .semibold)).foregroundStyle(t.ink1)
                    Text("The first read takes up to 30 seconds.").font(.system(size: 12)).foregroundStyle(t.ink2)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 12).padding(.vertical, 14)
        }
        if store.selectedSection == .overview {
            skeleton("Needs your action", [(190, 130, 64)], t)
            skeleton("Health", [(120, 170, 64), (190, 280, 80), (140, 250, 64), (90, 330, 82)], t)
        }
    }

    private func skeleton(_ title: String, _ rows: [(CGFloat, CGFloat, CGFloat)], _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            GroupTitle(title: title)
            InsetGroupCard {
                ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                    if index > 0 { RowLine(leading: 44) }
                    HStack(spacing: 10) {
                        SkeletonBar(width: 22, height: 22) // the sign
                        VStack(alignment: .leading, spacing: 8) { SkeletonBar(width: row.0); SkeletonBar(width: row.1, height: 7) }
                        Spacer()
                        SkeletonBar(width: row.2, height: 18)
                    }
                    .padding(.horizontal, 12).padding(.vertical, 10)
                }
            }
        }
        .accessibilityHidden(true)
    }

    /// Board FirstFailed.
    private var silent: some View {
        InsetGroupCard {
            EmptyNote(symbol: "exclamationmark.triangle", title: OnlyLooks.failedTitle, text: OnlyLooks.failedText, tone: .warn) {
                SecondaryActionButton(title: store.isRefreshing ? "Reading..." : "Try again", primary: true, disabled: store.isRefreshing) { store.refreshAll() }
            }
        }
    }

    @ViewBuilder
    private func noHelper(_ t: MHTheme) -> some View {
        InsetGroupCard {
            EmptyNote(symbol: "powerplug", title: "Mini Host cannot find its helper", text: "It needs the minihost command to read this Mac. Your jobs keep running without it.\nInstall minihost, then try again.", tone: .warn) {
                SecondaryActionButton(title: "Try again", disabled: store.isRefreshing) { store.refreshAll() }
            }
        }
        VStack(alignment: .leading, spacing: 5) {
            Text("Where it looked").font(.system(size: 11, weight: .semibold)).foregroundStyle(t.ink2)
            Text(MinihostCLIClient.searchedPlaces().joined(separator: "\n"))
                .font(.system(size: 10.5, design: .monospaced)).foregroundStyle(t.ink3)
                .padding(.horizontal, 8).padding(.vertical, 6)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: 6).fill(t.subtleBG))
        }
    }
}
