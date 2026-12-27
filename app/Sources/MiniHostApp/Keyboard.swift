import MiniHostCore
import SwiftUI

private struct ListFocus {
    var showsRing = false
    var take: () -> Void = {}
}

private struct ListFocusKey: EnvironmentKey {
    static let defaultValue = ListFocus()
}

private extension EnvironmentValues {
    var listFocus: ListFocus {
        get { self[ListFocusKey.self] }
        set { self[ListFocusKey.self] = newValue }
    }
}

/// Makes a list one Tab stop that moves with the arrow keys. The selected row draws the ring, and only when a key brought the focus.
private struct ArrowKeyList: ViewModifier {
    let move: (MoveCommandDirection) -> Void
    @FocusState private var focused: Bool
    @State private var cameByKey = false
    @Environment(\.isSnapshotMode) private var isSnapshot

    func body(content: Content) -> some View {
        if isSnapshot {
            content
        } else {
            content
                .environment(\.listFocus, ListFocus(showsRing: focused && cameByKey) { focused = true })
                .background(
                    Color.clear
                        .focusable()
                        .focused($focused)
                        .focusEffectDisabled()
                        .onMoveCommand { cameByKey = true; move($0) }
                        .accessibilityHidden(true)
                )
                .onChange(of: focused) { _, now in cameByKey = now && [.keyDown, .keyUp].contains(NSApp.currentEvent?.type) }
        }
    }
}

private struct ArrowKeyRow: ViewModifier {
    let isSelected: Bool
    let radius: CGFloat
    let select: (() -> Void)?
    @Environment(\.listFocus) private var focus

    func body(content: Content) -> some View {
        clickable(content)
            .overlay {
                if isSelected, focus.showsRing {
                    RoundedRectangle(cornerRadius: radius, style: .continuous)
                        .strokeBorder(Color(nsColor: .keyboardFocusIndicatorColor), lineWidth: 3)
                        .allowsHitTesting(false)
                }
            }
    }

    @ViewBuilder
    private func clickable(_ content: Content) -> some View {
        if let select {
            content.contentShape(Rectangle()).onTapGesture { focus.take(); select() }
        } else {
            content.simultaneousGesture(TapGesture().onEnded { focus.take() })
        }
    }
}

extension View {
    func arrowKeyList(move: @escaping (MoveCommandDirection) -> Void) -> some View { modifier(ArrowKeyList(move: move)) }

    /// Leave `select` out for a row that is a button already.
    func arrowKeyRow(isSelected: Bool, radius: CGFloat = 0, select: (() -> Void)? = nil) -> some View {
        modifier(ArrowKeyRow(isSelected: isSelected, radius: radius, select: select))
    }

    /// The row that a click elsewhere led to. It looks as a picked row of Jobs does.
    func chosen(_ isChosen: Bool, _ t: MHTheme) -> some View {
        background { if isChosen { RoundedRectangle(cornerRadius: 7, style: .continuous).fill(t.subtleBG).padding(4) } }
            .accessibilityAddTraits(isChosen ? .isSelected : [])
    }

    /// Reads as one selectable thing for VoiceOver, whatever is drawn inside.
    func spokenButton(_ label: String, isSelected: Bool, press: @escaping () -> Void) -> some View {
        accessibilityElement(children: .ignore)
            .accessibilityLabel(label)
            .accessibilityAddTraits(isSelected ? [.isButton, .isSelected] : .isButton)
            .accessibilityAction(.default, press)
    }
}

/// The button row of a confirm sheet. Tab moves the ring, Return presses the button that has it, Escape cancels.
struct SheetButtons: View {
    let sheet: ConfirmSheet
    /// Apply and Rollback pass their phase. Each new phase starts the ring over, also when the buttons look the same.
    var phase: SheetFlow.Phase?
    var cancelTitle = "Cancel"
    var cancelPrimary = false
    var cancelDisabled = false
    let onCancel: () -> Void
    /// Opens the log of a failed step. It is no answer to the sheet, so it never has the first ring.
    var onLog: (() -> Void)?
    var actionTitle = ""
    var actionSymbol: String?
    var actionPrimary = true
    var actionDisabled = false
    /// Nil when Cancel is the only button.
    var onAction: (() -> Void)?
    @FocusState private var ring: ConfirmSheet.Button?

    private var canAct: Bool { onAction != nil && !actionDisabled }

    var body: some View {
        HStack {
            Spacer()
            press(.cancel, disabled: cancelDisabled, action: onCancel) {
                SecondaryActionButton(title: cancelTitle, primary: cancelPrimary, disabled: cancelDisabled, key: .cancelAction, action: onCancel)
            }
            if let onLog { SecondaryActionButton(title: "Open Log", symbol: "doc.text", action: onLog) }
            if let onAction {
                press(.action, disabled: actionDisabled, action: onAction) {
                    SecondaryActionButton(title: actionTitle, symbol: actionSymbol, primary: actionPrimary, disabled: actionDisabled, action: onAction)
                }
            }
        }
        .onAppear { ring = sheet.firstRing(actionEnabled: canAct) }
        .onChange(of: RingKey(phase: phase, cancelDisabled: cancelDisabled, canAct: canAct)) { _, _ in
            // A button that was off keeps the key focus without a ring, so start over: after a failed Apply, Return cancels.
            ring = nil
            DispatchQueue.main.async { ring = sheet.firstRing(actionEnabled: canAct) }
        }
    }

    private func press(_ id: ConfirmSheet.Button, disabled: Bool, action: @escaping () -> Void, @ViewBuilder label: () -> some View) -> some View {
        label()
            .focusable(false)
            .focusable(!disabled)
            .focused($ring, equals: id)
            .onKeyPress(keys: [.return, .space, KeyEquivalent("\u{3}")], phases: .down) { _ in
                action()
                return .handled
            }
    }
}

extension MoveCommandDirection {
    var step: Int? {
        switch self {
        case .up: return -1
        case .down: return 1
        default: return nil
        }
    }
}
