import Foundation
@testable import MiniHostCore
import XCTest

final class SheetFlowTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_797_901_320)
    private let running = SheetEnd.running(steps: 1, undo: false)
    private let good = SheetEnd.done(SheetNotice(tone: .ok, lead: "a", text: "b"))
    private let refusal = SheetEnd.refused(SheetNotice(tone: .warn, lead: "a", text: "b"))
    private let failure = SheetEnd.failed(SheetNotice(tone: .err, lead: "a", text: "b"))

    private func flow(_ phase: SheetFlow.Phase) -> SheetFlow {
        var f = SheetFlow()
        switch phase {
        case .closed: break
        case .reading: f.open(canRun: nil)
        case .ready: f.open(canRun: true)
        case .blocked: f.open(canRun: false)
        case .running: f.open(canRun: true); _ = f.confirm(running: running)
        case .failed: f.open(canRun: true); _ = f.confirm(running: running); f.ended(failure)
        }
        XCTAssertEqual(f.phase, phase)
        return f
    }

    private func after(_ phase: SheetFlow.Phase, _ move: (inout SheetFlow) -> Void) -> SheetFlow {
        var f = flow(phase)
        move(&f)
        return f
    }

    // covers: C1 C2 C3 C4 C5 C6 C7 C8 C9 C10 C11 C12 C13 C14 C15
    func testEveryMoveOfTheSheet() {
        XCTAssertEqual(after(.closed) { $0.open(canRun: nil) }.phase, .reading)            // C1
        XCTAssertEqual(after(.closed) { $0.open(canRun: true) }.phase, .ready)             // C2
        XCTAssertEqual(after(.reading) { $0.previewEnded(canRun: true) }.phase, .ready)    // C3
        XCTAssertEqual(after(.reading) { $0.previewEnded(canRun: false) }.phase, .blocked) // C4, C5
        XCTAssertEqual(after(.ready) { XCTAssertTrue($0.confirm(running: self.running)) }.phase, .running) // C6
        for phase in [SheetFlow.Phase.ready, .reading, .blocked, .failed] {                // C7, C8, C9, C15
            XCTAssertEqual(after(phase) { $0.cancel() }, SheetFlow(), "\(phase)")
        }
        XCTAssertEqual(after(.running) { $0.ended(self.good) }, SheetFlow())               // C10
        let refused = after(.running) { $0.ended(self.refusal) }                           // C12
        XCTAssertEqual(refused.phase, .reading)
        XCTAssertEqual(refused.notice?.tone, .warn)
        for end in [failure, SheetEnd.apply(.failure(CLIError("x", kind: .timedOut)), now: now)] { // C13, C11
            let failed = after(.running) { $0.ended(end) }
            XCTAssertEqual(failed.phase, .failed)
            XCTAssertEqual(failed.notice?.tone, .err)
        }
        XCTAssertEqual(after(.failed) { $0.again() }.phase, .reading)                      // C14
    }

    func testMovesThatMustNotHappen() {
        XCTAssertEqual(after(.running) { $0.cancel() }.phase, .running, "a run cannot be cancelled")
        for phase in [SheetFlow.Phase.closed, .reading, .blocked, .running, .failed] {
            XCTAssertEqual(after(phase) { XCTAssertFalse($0.confirm(running: self.running)) }.phase, phase)
        }
        XCTAssertEqual(after(.closed) { $0.previewEnded(canRun: true) }.phase, .closed, "a read that ends late opens nothing")
        XCTAssertEqual(after(.ready) { $0.previewEnded(canRun: false) }.phase, .ready, "a background read does not change an open sheet")
    }

    func testTheReasonStaysWhenTheNewPlanIsThere() {
        var f = flow(.running)
        f.ended(refusal)
        f.previewEnded(canRun: true)
        XCTAssertEqual(f.phase, .ready)
        XCTAssertNotNil(f.notice)
        XCTAssertEqual(ConfirmSheet.apply.firstRing(actionEnabled: true), .cancel)
    }

    // MARK: - what the CLI answered

    private func answer<T: CLIReport>(_ file: String, _ changes: [String: Any]) throws -> T {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "Fixtures", withExtension: nil)).appendingPathComponent(file)
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        object.merge(changes) { _, new in new }
        return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
    }

    private func apply(exit: Int32, _ changes: [String: Any] = [:]) throws -> SheetEnd {
        SheetEnd.apply(.success(CLIResponse(value: try answer("apply-result.json", changes), exitCode: exit)), now: now)
    }

    private func rollback(exit: Int32, _ changes: [String: Any] = [:]) throws -> SheetEnd {
        SheetEnd.rollback(.success(CLIResponse(value: try answer("rollback-result.json", changes), exitCode: exit)), now: now)
    }

    func testApplyDoneSaysWhenAndPromisesNoUndo() throws {
        XCTAssertEqual(try apply(exit: 0), .done(SheetNotice(
            tone: .ok, lead: "Applied 1 step at \(HumanNaming.clock(now)).", text: "This Mac matches the plan now."
        )))
        XCTAssertEqual(try rollback(exit: 0), .done(SheetNotice(
            tone: .ok, lead: "Undid 1 step at \(HumanNaming.clock(now)).", text: "The plan below is back to where it was."
        )))
    }

    func testARefusalIsNeverASuccess() throws {
        XCTAssertEqual(try apply(exit: 3, ["error_code": "plan_id_mismatch", "applied": [String]()]), .refused(SheetNotice(
            tone: .warn, lead: "The plan changed, so nothing ran.", text: "Check the new steps below."
        )))
        XCTAssertEqual(try rollback(exit: 3, ["error_code": "apply_lock_held", "error": "another run is in progress"]), .refused(SheetNotice(
            tone: .warn, lead: "Nothing ran.", text: "Another run is changing this Mac. Wait until it ends."
        )))
        for (code, exit) in [("unfinished_tx_exists", Int32(3)), ("some_new_code", 5), ("plan_error", 2)] {
            guard case .refused(let why) = try apply(exit: exit, ["error_code": code, "error": ""]) else { return XCTFail(code) }
            XCTAssertEqual(why.text, "The CLI says \(code).")
        }
        // An error code counts with any exit code.
        if case .done = try apply(exit: 0, ["error_code": "half_apply_rolled_back"]) { XCTFail("an error code was a success") }
    }

    func testAFailedApplyNamesTheStepAndWhatIsLeft() throws {
        let step = ["id": "s2", "target": "jobs", "action": "restart_job", "subject": "com.noa.solar", "summary": "x", "privilege": "user", "rollback_kind": "user-backup", "requires_bootout": false] as [String: Any]
        let first = step.merging(["id": "s1", "subject": "com.noa.models"]) { _, new in new }
        let back = try apply(exit: 4, ["error_code": "half_apply_rolled_back", "final_state": "rolled_back", "steps": [first, step], "applied": ["s1"], "reverted": ["s2", "s1"]])
        XCTAssertEqual(back, .failed(SheetNotice(
            tone: .err, lead: "Apply stopped at step s2.", text: "com.noa.solar did not restart. Nothing else changed. Read its log, then try again.", failedSteps: ["s2"]
        )))
        guard case .failed(let half) = try apply(exit: 4, ["error_code": "rollback_failed", "final_state": "partial_failed", "applied": [String]()]) else { return XCTFail("not failed") }
        XCTAssertTrue(half.text.contains("Some steps could not be undone. Use Rollback Latest."))
        guard case .failed(let check) = try apply(exit: 4, ["error_code": "half_apply_rolled_back", "final_state": "rolled_back", "error": "post-verify failed"]) else { return XCTFail("not failed") }
        XCTAssertEqual(check.lead, "Apply ran every step, but the check after it failed.")
        XCTAssertEqual(check.failedSteps, [])
    }

    func testAFailedRollbackNamesWhatIsStillThere() throws {
        func step(_ id: String, _ subject: String) -> [String: Any] {
            ["id": id, "target": "jobs", "action": "restart_job", "subject": subject, "privilege": "user", "rollback_kind": "user-backup"]
        }
        let end = try rollback(exit: 4, ["error_code": "rollback_failed", "final_state": "partial_failed", "reverted": ["s2"], "steps": [step("s1", "com.noa.models"), step("s2", "com.noa.solar")]])
        XCTAssertEqual(end, .failed(SheetNotice(
            tone: .err, lead: "Rollback did not finish.",
            text: "com.noa.models still has the new settings. The other 1 step is undone. Read its log, then try again.", failedSteps: ["s1"]
        )))
    }

    func testNoAnswerIsNotSure() {
        guard case .failed(let late) = SheetEnd.apply(.failure(CLIError("x", exitCode: 124, kind: .timedOut)), now: now) else { return XCTFail("not failed") }
        XCTAssertEqual(late.lead, "Mini Host does not know what ran.")
        XCTAssertEqual(late.text, "The CLI gave no answer in 90 seconds. Try again reads the plan first.")
        // The check inside the app refuses before anything starts.
        guard case .refused = SheetEnd.rollback(.failure(CLIError("rollback refused: no steps to revert", exitCode: 3)), now: now) else { return XCTFail("not refused") }
        XCTAssertEqual(SheetEnd.running(steps: 2, undo: true).lead, "Undoing 2 steps.")
    }

    // MARK: - which step failed

    private func steps(_ count: Int) -> [[String: Any]] {
        (1 ... count).map { ["id": "s\($0)", "target": "jobs", "action": "restart_job", "subject": "com.noa.job\($0)", "summary": "x", "privilege": "user", "rollback_kind": "user-backup", "requires_bootout": false] }
    }

    private func failure(_ count: Int, applied: [String], reverted: [String], notReverted: [String]? = nil, code: String = "half_apply_rolled_back") throws -> SheetNotice {
        var changes: [String: Any] = ["error_code": code, "final_state": code == "rollback_failed" ? "partial_failed" : "rolled_back", "steps": steps(count), "applied": applied, "reverted": reverted, "error": "cannot write the journal"]
        changes["not_reverted"] = notReverted
        guard case .failed(let notice) = try apply(exit: 4, changes) else { XCTFail("not failed"); throw CLIError("x") }
        return notice
    }

    func testTheStepThatFailedGetsTheBlameAlsoWhenItWasUndone() throws {
        // The CLI undoes the failed step too, so it is in `reverted`. The step after it never ran.
        XCTAssertEqual(try failure(3, applied: ["s1"], reverted: ["s2", "s1"]).failedSteps, ["s2"])
        XCTAssertEqual(try failure(2, applied: [], reverted: ["s1"]).failedSteps, ["s1"])
        // Not undone: the step has no way back, or the rollback itself failed.
        XCTAssertEqual(try failure(3, applied: ["s1"], reverted: ["s1"], notReverted: ["s2"]).failedSteps, ["s2"])
        XCTAssertEqual(try failure(3, applied: ["s1"], reverted: [], code: "rollback_failed").failedSteps, ["s2"])
        XCTAssertEqual(try failure(2, applied: [], reverted: [], code: "rollback_failed").failedSteps, ["s1"])
    }

    func testNoStepGetsTheBlameWhenTheCLIStoppedBetweenTwo() throws {
        let between = try failure(3, applied: ["s1"], reverted: ["s1"])
        XCTAssertEqual(between.failedSteps, [])
        XCTAssertEqual(between.lead, "Apply stopped.")
        XCTAssertTrue(between.text.hasPrefix("Cannot write the journal. Nothing else changed."))
        let kept = try failure(3, applied: ["s1"], reverted: ["s2"], notReverted: ["s1"])
        XCTAssertTrue(kept.text.contains("Step s1 cannot be undone and stays."), kept.text)
    }

    func testExitTwoWithoutAnAnswerRanNothing() {
        func end(_ message: String) -> SheetEnd { SheetEnd.apply(.failure(CLIError(message, exitCode: 2)), now: now) }
        XCTAssertEqual(end("config not found"), .refused(SheetNotice(tone: .warn, lead: "Nothing ran.", text: "Config not found.")))
        // A Go panic has exit 2 too, and it can come after the first step.
        guard case .failed(let crash) = end("panic: nil map\n\ngoroutine 1 [running]:") else { return XCTFail("a panic is not a refusal") }
        XCTAssertEqual(crash.lead, "Mini Host does not know what ran.")
    }

    func testAnEmptyReasonFallsBackToTheCode() throws {
        XCTAssertEqual(try apply(exit: 3, ["error_code": "plan_id_required", "error": " "]), .refused(SheetNotice(tone: .warn, lead: "Nothing ran.", text: "The CLI says plan_id_required.")))
    }

    // MARK: - the plan card

    func testOnlyAPlanWithNoGateAndNoErrorMatchesThisMac() throws {
        let none: [String: Any] = ["steps": [Any]()]
        let plan: CLIPlanReport = try answer("plan.json", none)
        func card(_ changes: [String: Any]) throws -> PlanCardState { .of(plan: plan, dryRun: try answer("apply-dry-run-ok.json", none.merging(changes) { _, new in new })) }
        XCTAssertEqual(try card([:]), .matches)
        XCTAssertEqual(try card(["error_code": "apply_lock_held", "error": "another run is in progress"]), .blocked("Another run is changing this Mac. Wait until it ends."))
        XCTAssertEqual(try card(["error_code": "plan_error", "error": ""]), .blocked("The CLI says plan_error."))
        XCTAssertEqual(try card(["human_gate": ["code": "x", "reason": "caddy"], "error_code": "x"]), .blocked("Human gate: caddy"))
        XCTAssertEqual(PlanCardState.of(plan: nil, dryRun: nil), .unread)
        XCTAssertEqual(PlanCardState.of(plan: try answer("plan.json", ["steps": [Any](), "errors": ["config broken"]]), dryRun: nil), .blocked("Config broken."))
        XCTAssertEqual(PlanCardState.of(plan: try answer("plan-applicable.json", [:]), dryRun: nil), .steps(1))
        let refused = PlanCardState.of(plan: try answer("plan.json", ["steps": [Any](), "errors": [String](), "refusal_code": "plan_id_mismatch"]), dryRun: nil)
        XCTAssertEqual(refused, .blocked(SheetEnd.detail(nil, code: "plan_id_mismatch")), "the code in words, not as text")
        XCTAssertNotEqual(refused, .blocked(SheetEnd.detail("plan_id_mismatch")))
    }

    func testTheRingStartsOverOnEachPhase() {
        // Running and ready differ in the buttons. Ready after a refusal goes through reading.
        func key(_ phase: SheetFlow.Phase) -> RingKey { RingKey(phase: phase, cancelDisabled: phase == .running, canAct: phase == .ready || phase == .failed) }
        for (from, to) in [(SheetFlow.Phase.running, SheetFlow.Phase.reading), (.reading, .ready), (.running, .failed), (.running, .ready), (.failed, .ready)] {
            XCTAssertNotEqual(key(from), key(to), "\(from) to \(to)")
        }
        XCTAssertEqual(ConfirmSheet.apply.firstRing(actionEnabled: true), .cancel)
        XCTAssertEqual(ConfirmSheet.rollback.firstRing(actionEnabled: true), .cancel)
    }
}
