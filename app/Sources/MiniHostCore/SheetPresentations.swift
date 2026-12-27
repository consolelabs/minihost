import Foundation

public enum ApplySheetPhase: Equatable, Sendable {
    case loading
    case failed(String)
    case ready(CLIApplyResult)
}

public struct ApplySheetPresentation: Equatable, Sendable {
    public let phase: ApplySheetPhase
    public let canConfirm: Bool
    public let confirmButtonTitle: String

    public static func build(
        preview: CLIApplyResult?,
        isLoading: Bool,
        isApplying: Bool,
        errorMessage: String?
    ) -> ApplySheetPresentation {
        if isLoading {
            return ApplySheetPresentation(
                phase: .loading,
                canConfirm: false,
                confirmButtonTitle: "Loading Preview..."
            )
        }
        if let err = errorMessage, !err.isEmpty {
            return ApplySheetPresentation(
                phase: .failed(err),
                canConfirm: false,
                confirmButtonTitle: "Run Apply"
            )
        }
        guard let preview else {
            return ApplySheetPresentation(
                phase: .loading,
                canConfirm: false,
                confirmButtonTitle: "Loading Preview..."
            )
        }
        let canConfirm = !isLoading
            && !isApplying
            && !preview.steps.isEmpty
            && preview.humanGate == nil
            && preview.errorCode == nil
        return ApplySheetPresentation(
            phase: .ready(preview),
            canConfirm: canConfirm,
            confirmButtonTitle: isApplying ? "Applying..." : "Run Apply"
        )
    }
}

public struct RollbackStepDisplay: Identifiable, Equatable, Sendable {
    public let id: String
    public let title: String
    public let detail: String
    public let privilege: String?
    public let hasMetadata: Bool
}

public enum RollbackSheetPhase: Equatable, Sendable {
    case loading
    case failed(String)
    case ready(CLIRollbackResult)
}

public struct RollbackSheetPresentation: Equatable, Sendable {
    public let phase: RollbackSheetPhase
    public let steps: [RollbackStepDisplay]
    public let canConfirm: Bool
    public let confirmButtonTitle: String
    public let emptyReason: String?

    public static func build(
        preview: CLIRollbackResult?,
        isLoading: Bool,
        isRollingBack: Bool,
        errorMessage: String?,
        lastApply: CLIApplyResult? = nil,
        applyDryRun: CLIApplyResult? = nil,
        plan: CLIPlanReport? = nil
    ) -> RollbackSheetPresentation {
        if isLoading {
            return RollbackSheetPresentation(
                phase: .loading,
                steps: [],
                canConfirm: false,
                confirmButtonTitle: "Loading Preview...",
                emptyReason: nil
            )
        }
        if let err = errorMessage, !err.isEmpty {
            return RollbackSheetPresentation(
                phase: .failed(err),
                steps: [],
                canConfirm: false,
                confirmButtonTitle: "Run Rollback",
                emptyReason: nil
            )
        }
        guard let preview else {
            return RollbackSheetPresentation(
                phase: .loading,
                steps: [],
                canConfirm: false,
                confirmButtonTitle: "Loading Preview...",
                emptyReason: nil
            )
        }

        let resolvedSteps: [RollbackStepDisplay] = preview.reverted.map { stepID in
            if let rs = preview.steps?.first(where: { $0.id == stepID }) {
                return RollbackStepDisplay(
                    id: rs.id,
                    title: "\(rs.action), \(rs.subject)",
                    detail: "target: \(rs.target), rollback: \(rs.rollbackKind)",
                    privilege: rs.privilege,
                    hasMetadata: true
                )
            }
            if let ps = matchingPlanStep(planID: preview.planID, stepID: stepID, lastApply: lastApply, applyDryRun: applyDryRun, plan: plan) {
                return RollbackStepDisplay(
                    id: ps.id,
                    title: "\(ps.action), \(ps.subject)",
                    detail: "\(ps.summary), rollback: \(ps.rollbackKind)",
                    privilege: ps.privilege,
                    hasMetadata: true
                )
            }
            return RollbackStepDisplay(
                id: stepID,
                title: "Step \(stepID)",
                detail: "No step details in preview",
                privilege: nil,
                hasMetadata: false
            )
        }

        let isEmpty = preview.reverted.isEmpty
        let emptyReason = (isEmpty && preview.humanGate == nil && preview.errorCode == nil)
            ? "No steps to revert in this transaction."
            : nil
        let canConfirm = !isLoading
            && !isRollingBack
            && !preview.reverted.isEmpty
            && preview.humanGate == nil
            && preview.errorCode == nil

        return RollbackSheetPresentation(
            phase: .ready(preview),
            steps: resolvedSteps,
            canConfirm: canConfirm,
            confirmButtonTitle: isRollingBack ? "Rolling back..." : "Run Rollback",
            emptyReason: emptyReason
        )
    }

    private static func matchingPlanStep(
        planID: String,
        stepID: String,
        lastApply: CLIApplyResult?,
        applyDryRun: CLIApplyResult?,
        plan: CLIPlanReport?
    ) -> CLIPlanStep? {
        if let lastApply, lastApply.planID == planID, let s = lastApply.steps.first(where: { $0.id == stepID }) {
            return s
        }
        if let applyDryRun, applyDryRun.planID == planID, let s = applyDryRun.steps.first(where: { $0.id == stepID }) {
            return s
        }
        if let plan, plan.planID == planID, let s = plan.steps.first(where: { $0.id == stepID }) {
            return s
        }
        return nil
    }
}

public struct JobRunConfirmPresentation: Identifiable, Equatable, Sendable {
    public let id: String
    public private(set) var title: String
    public private(set) var confirmButtonTitle: String
    public let targetJob: CLIJobRow
    public let stageTitle: String?
    public let stageName: String?
    public private(set) var summary: String
    /// Set when there is more than one node.
    public private(set) var nodeName: String?

    /// The same sheet with the name of the node. Only the Mini runs jobs from here.
    public func naming(_ node: JobNode) -> JobRunConfirmPresentation {
        var sheet = self
        sheet.nodeName = node.name
        sheet.title = stageName == nil ? "Run Job on \(node.name)" : "Run Parent on \(node.name)"
        if stageName == nil { sheet.confirmButtonTitle = "Run on \(node.name)" }
        sheet.summary = summary.replacingOccurrences(of: " again", with: " again on the \(node.name)")
        return sheet
    }

    public static func build(for action: JobRunAction, in rows: [CLIJobRow]) -> JobRunConfirmPresentation? {
        // An action has names only, and another node can have a job with the same one.
        let allRows = rows.filter { $0.node.allows(.runJob) }
        func findUserJob(_ label: String) -> CLIJobRow? {
            allRows.first { !$0.isStage && !$0.isRoot && $0.canKickstart && $0.name == label }
        }
        func stageCount(for parentLabel: String) -> Int {
            allRows.filter { $0.isStage && $0.name.hasPrefix("\(parentLabel)/") }.count
        }
        switch action {
        case .confirmJob(let label):
            guard let job = findUserJob(label) else { return nil }
            return build(job: job, stepCount: stageCount(for: job.name))
        case .confirmParent(let stageLabel, let parentLabel):
            guard let parent = findUserJob(parentLabel) else { return nil }
            let stage = allRows.first { $0.isStage && $0.name == stageLabel }
                ?? CLIJobRow(
                    id: "stage:\(stageLabel)", name: stageLabel, domain: "stage",
                    isStage: true, isRoot: false, running: false, lastExitCode: nil,
                    lastExitText: "unknown", logPath: nil, canKickstart: false, packaging: "stage"
                )
            return build(stage: stage, parent: parent, stepCount: stageCount(for: parent.name))
        }
    }

    public static func build(job: CLIJobRow, stepCount: Int = 0) -> JobRunConfirmPresentation {
        let jobTitle = HumanNaming.jobTitle(job.name)
        let scope = stepCount > 0 ? "all of \(jobTitle) again, \(stepCount) \(stepCount == 1 ? "step" : "steps")" : "\(jobTitle) again"
        return JobRunConfirmPresentation(
            id: "job:\(job.id)",
            title: "Confirm Run Job",
            confirmButtonTitle: "Run Job",
            targetJob: job,
            stageTitle: nil,
            stageName: nil,
            summary: "This runs \(scope). A run in progress stops and starts over."
        )
    }

    public static func build(stage: CLIJobRow, parent: CLIJobRow, stepCount: Int = 0) -> JobRunConfirmPresentation {
        let stageTitle = HumanNaming.jobTitle(stage.name)
        let parentTitle = HumanNaming.jobTitle(parent.name)
        let scope = stepCount > 0 ? "all of \(parentTitle) again, \(stepCount) \(stepCount == 1 ? "step" : "steps")" : "\(parentTitle) again"
        return JobRunConfirmPresentation(
            id: "\(stage.id)->\(parent.id)",
            title: "Confirm Run Parent",
            confirmButtonTitle: "Run parent",
            targetJob: parent,
            stageTitle: stageTitle,
            stageName: stage.name,
            summary: "\(stageTitle) cannot run on its own. This runs \(scope). A run in progress stops and starts over."
        )
    }
}

public final class JobRunConfirmController {
    public private(set) var pending: JobRunConfirmPresentation?
    private let kickstart: (CLIJobRow) -> Void

    public init(kickstart: @escaping (CLIJobRow) -> Void) {
        self.kickstart = kickstart
    }

    public func request(for row: CLIJobRow, in allRows: [CLIJobRow]) {
        guard let action = JobRunAction.of(row, in: allRows) else { return }
        action.perform(in: allRows) { [weak self] presentation in
            self?.pending = presentation
        }
    }

    public func cancel() {
        pending = nil
    }

    public func confirm() {
        guard let req = pending else { return }
        pending = nil
        kickstart(req.targetJob)
    }
}
