/// When this changes, the focus ring starts over on `firstRing`.
public struct RingKey: Equatable, Sendable {
    let phase: SheetFlow.Phase?
    let cancelDisabled, canAct: Bool

    public init(phase: SheetFlow.Phase?, cancelDisabled: Bool, canAct: Bool) {
        self.phase = phase; self.cancelDisabled = cancelDisabled; self.canAct = canAct
    }
}

/// The confirm sheets and the button that has the focus ring when one opens. Return presses the button with the ring.
public enum ConfirmSheet: CaseIterable, Sendable {
    case apply, rollback, runJob, runParent

    public enum Button: Hashable, Sendable { case cancel, action }

    /// Apply and Rollback change the Mac, so they start on Cancel.
    public func firstRing(actionEnabled: Bool) -> Button {
        guard actionEnabled else { return .cancel }
        switch self {
        case .apply, .rollback: return .cancel
        case .runJob, .runParent: return .action
        }
    }
}
