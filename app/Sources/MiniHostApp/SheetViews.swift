import MiniHostCore
import SwiftUI

struct SheetNoticeLine: View {
    let notice: SheetNotice
    var button: String?
    var action: () -> Void = {}

    var body: some View {
        let (tone, symbol): (PillTone, String) = switch notice.tone {
        case .info: (.info, "arrow.clockwise")
        case .ok: (.ok, "checkmark.circle")
        case .warn: (.warn, "exclamationmark.triangle")
        case .err: (.err, "exclamationmark.triangle")
        }
        NoticeLine(tone: tone, symbol: symbol, lead: notice.lead, text: notice.text, button: button, action: action)
    }
}

/// The command that ends an open change, with Copy.
struct CommandRow: View {
    @ObservedObject var store: HostStore
    let command: String

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            CommandText(command: command)
            SecondaryActionButton(title: "Copy", symbol: "doc.on.doc") { store.copyCommand(command) }
        }
    }
}

/// What Apply and Rollback share: title, plan id, the line about the run, the steps and the buttons.
private struct PlanSheet<Content: View>: View {
    @ObservedObject var store: HostStore
    let sheet: ConfirmSheet
    let title: String
    let planID: String?
    let flow: SheetFlow
    let actionTitle, actionSymbol: String
    let canConfirm: Bool
    /// Why it cannot run. Its next step takes the place of the action.
    var block: BlockReason?
    let onLog: (() -> Void)?
    let onCancel, onConfirm, onAgain: () -> Void
    @ViewBuilder let content: () -> Content
    @Environment(\.colorScheme) private var scheme

    private var command: String? { store.changeState.change?.command }

    private func take(_ step: BlockReason.Step) {
        if step == .readAgain { return onAgain() }
        onCancel()
        switch step {
        case .readAgain: break
        // One sheet has to go before the next one can come.
        case .rollback: DispatchQueue.main.async { store.openRollbackConfirmSheet() }
        case .needsYou: store.selectedSection = .needsYou
        }
    }

    var body: some View {
        let t = MHTheme(scheme), failed = flow.phase == .failed, next = flow.phase == .blocked ? block?.step : nil
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text(title).font(.system(size: 16, weight: .bold)).foregroundStyle(t.ink1)
                Spacer()
                if let planID, flow.phase != .reading { CountChip(text: planID, monospaced: true) }
            }
            if let notice = flow.notice { SheetNoticeLine(notice: notice) }
            // After a refusal the line above says the same already.
            if let block, flow.phase == .blocked, flow.notice?.text.contains(block.text) != true {
                SheetNoticeLine(notice: SheetNotice(tone: .warn, lead: block.lead, text: block.text))
            }
            content()
            if let command, failed || flow.phase == .blocked { CommandRow(store: store, command: command) }
            SheetButtons(
                sheet: sheet, phase: flow.phase, cancelTitle: failed ? "Close" : "Cancel", cancelDisabled: flow.phase == .running, onCancel: onCancel, onLog: failed ? onLog : nil,
                actionTitle: failed ? "Try again" : next?.title ?? actionTitle, actionSymbol: failed || next == .readAgain ? "arrow.clockwise" : (next == nil ? actionSymbol : nil),
                actionPrimary: failed || next != nil || canConfirm || flow.phase == .running, actionDisabled: !(failed || next != nil || canConfirm),
                onAction: failed ? onAgain : next.map { step in { take(step) } } ?? onConfirm
            )
        }
        .padding(20)
        .frame(width: sheet == .rollback ? 500 : 520)
        .background(t.windowBG)
    }
}

private struct SheetStep: Identifiable {
    let id, title, detail: String
    let privilege: String?
}

/// The steps in one card. A long plan scrolls, so the buttons stay on screen.
private struct SheetSteps: View {
    let steps: [SheetStep]
    let failed: [String]
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        if steps.count > 7 {
            InsetGroupCard { SnapshotScroll { rows }.frame(height: 360) }
        } else {
            InsetGroupCard { rows }
        }
    }

    private var rows: some View {
        let t = MHTheme(scheme)
        return VStack(spacing: 0) {
            ForEach(Array(steps.enumerated()), id: \.element.id) { idx, step in
                if idx > 0 { Rectangle().fill(t.hairline).frame(height: 0.5) }
                HStack(spacing: 10) {
                    CountChip(text: step.id, monospaced: true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(step.title).font(.system(size: 12.5, weight: .medium)).foregroundStyle(t.ink1)
                        Text(step.detail).font(.system(size: 11)).foregroundStyle(t.ink3)
                    }
                    Spacer()
                    if failed.contains(step.id) {
                        StatusPill(text: "Failed", tone: .err)
                    } else if let privilege = step.privilege {
                        StatusPill(text: privilege, tone: .info)
                    }
                }
                .padding(.horizontal, 12).padding(.vertical, 9)
            }
        }
    }
}

private struct SheetCard: View {
    let text: String
    var isWarning = false
    var isBusy = false
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshotMode

    var body: some View {
        let t = MHTheme(scheme)
        InsetGroupCard {
            HStack(spacing: 10) {
                if isBusy, isSnapshotMode {
                    Image(systemName: "arrow.triangle.2.circlepath").font(.system(size: 13, weight: .medium)).foregroundStyle(t.accent)
                } else if isBusy {
                    ProgressView().controlSize(.small)
                }
                Text(text).font(.system(size: 12)).foregroundStyle(isWarning ? t.warnInk : t.ink2).fixedSize(horizontal: false, vertical: true)
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct ApplyConfirmSheetView: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), flow = store.applyFlow, sheet = store.applySheet, preview = store.applyDryRun
        let steps = preview?.steps ?? []
        let log = store.logPath(forFailed: flow, subjects: Dictionary(steps.map { ($0.id, $0.subject) }) { a, _ in a })
        PlanSheet(
            store: store, sheet: .apply, title: "Confirm Apply Plan", planID: preview?.planID, flow: flow,
            actionTitle: flow.phase == .reading ? "Loading Preview..." : sheet.confirmButtonTitle, actionSymbol: "play.fill",
            canConfirm: flow.phase == .ready && sheet.canConfirm, block: preview.flatMap { store.blockReason($0.errorCode, $0.error, gate: $0.humanGate) }, onLog: log.map { path in { store.openLog(path) } },
            onCancel: { store.applyFlow.cancel() }, onConfirm: { store.confirmApply() }, onAgain: { store.applyAgain() }
        ) {
            if flow.phase == .reading {
                SheetCard(text: "Reading the plan...", isBusy: true)
            } else if case .failed(let message) = sheet.phase {
                SheetCard(text: message, isWarning: true)
            } else if let gate = preview?.humanGate {
                SheetCard(text: gate.reason)
            } else if preview?.errorCode != nil {
                EmptyView()
            } else if steps.isEmpty {
                SheetCard(text: "This Mac matches the plan. No steps to apply.")
            } else {
                if flow.notice == nil {
                    Text("Mini Host will run the steps below on \(store.nodeJobs.hasOthers ? "the Mini" : "this Mac").").font(.system(size: 12)).foregroundStyle(t.ink2)
                }
                SheetSteps(steps: steps.map {
                    SheetStep(id: $0.id, title: "\($0.action), \($0.subject)", detail: "\($0.summary) (rollback: \($0.rollbackKind))", privilege: $0.privilege)
                }, failed: flow.notice?.failedSteps ?? [])
            }
        }
    }
}

struct RollbackConfirmSheetView: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), flow = store.rollbackFlow, sheet = store.rollbackSheet, preview = store.rollbackPreview
        let log = store.logPath(forFailed: flow, subjects: Dictionary(((store.lastRollbackResult?.steps ?? []) + (preview?.steps ?? [])).map { ($0.id, $0.subject) }) { a, _ in a })
        PlanSheet(
            store: store, sheet: .rollback, title: "Confirm Rollback Latest", planID: preview?.planID, flow: flow,
            actionTitle: sheet.confirmButtonTitle, actionSymbol: "arrow.uturn.backward",
            canConfirm: flow.phase == .ready && sheet.canConfirm, block: preview.flatMap { store.blockReason($0.errorCode, $0.error, gate: $0.humanGate) }, onLog: log.map { path in { store.openLog(path) } },
            onCancel: { store.rollbackFlow.cancel() }, onConfirm: { store.confirmRollback() }, onAgain: { store.rollbackAgain() }
        ) {
            if flow.phase == .reading {
                SheetCard(text: "Reading the last apply...", isBusy: true)
            } else if case .failed(let message) = sheet.phase {
                SheetCard(text: message, isWarning: true)
            } else if let gate = preview?.humanGate {
                SheetCard(text: gate.reason)
            } else if preview?.errorCode != nil {
                EmptyView()
            } else if let empty = sheet.emptyReason {
                SheetCard(text: empty)
            } else {
                if flow.notice == nil {
                    Text("Mini Host will undo the last apply\(store.nodeJobs.hasOthers ? " on the Mini" : ""), \(sheet.steps.count) \(sheet.steps.count == 1 ? "step" : "steps").").font(.system(size: 12)).foregroundStyle(t.ink2)
                }
                SheetSteps(steps: sheet.steps.map { SheetStep(id: $0.id, title: $0.title, detail: $0.detail, privilege: $0.privilege) }, failed: flow.notice?.failedSteps ?? [])
            }
        }
    }
}
