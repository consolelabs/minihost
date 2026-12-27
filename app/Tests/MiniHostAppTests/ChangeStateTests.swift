import Foundation
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

final class ChangeStateTests: XCTestCase {
    private func preview(_ code: String?, _ error: String = "") -> CLIApplyResult {
        CLIApplyResult(schemaVersion: 1, planID: "p", host: "mini", target: "all", dryRun: true, finalState: "idle", steps: [], applied: [], reverted: [], humanGate: nil, errorCode: code, error: error, notReverted: nil)
    }

    // The words of `CheckUnfinishedTx` and `LockHeldText` in internal/tx/lock.go.
    private let halfWay = "unfinished tx apply-1 (plan plan-1, partial_failed); run: minihost rollback apply-1 --apply --plan-id plan-1"
    private let stuck = "unfinished tx upgrade-1 (plan plan-1, partial_failed); run: minihost rollback upgrade-1 --ack-reset --apply --plan-id plan-1"
    private let cutOff = "unfinished tx apply-1 (plan plan-1, applying); run: minihost rollback apply-1 --apply --plan-id plan-1"

    func testRollbackIsOnOnlyWhenItCanUndoSomething() {
        XCTAssertEqual(ChangeState.of(nil).noRollbackReason, "The plan is not read yet.")
        for code in [nil, "plan_error", "human_gate_required"] {
            XCTAssertEqual(ChangeState.of(preview(code)).noRollbackReason, "There is nothing to undo.", "after a good apply the CLI refuses it")
        }
        XCTAssertNil(ChangeState.of(preview("unfinished_tx_exists", halfWay)).noRollbackReason)
        XCTAssertNil(ChangeState.of(preview("unfinished_tx_exists", cutOff)).noRollbackReason)
        XCTAssertEqual(ChangeState.of(preview("unfinished_tx_exists", stuck)).noRollbackReason, "Only the command on Needs You ends this change.")
        let broken = ChangeState.of(preview("unfinished_tx_exists", "journal is broken\nmore"))
        XCTAssertEqual(broken.noRollbackReason, "Journal is broken.", "no promise of a command that is not there")
        XCTAssertEqual(broken.change?.text, "No plan can run until it is closed. Journal is broken.")
    }

    func testAnOpenChangeGivesItsCommand() throws {
        let half = try XCTUnwrap(ChangeState.of(preview("unfinished_tx_exists", halfWay)).change)
        XCTAssertEqual(half.command, "minihost rollback apply-1 --apply --plan-id plan-1")
        XCTAssertEqual(half.title, "A change stopped halfway")
        let inApp = OpenChange(code: "unfinished_tx_exists", error: halfWay, helper: "/Applications/Mini Host.app/Contents/Helpers/minihost-cli")
        XCTAssertEqual(inApp?.command, "'/Applications/Mini Host.app/Contents/Helpers/minihost-cli' rollback apply-1 --apply --plan-id plan-1", "minihost is not in the PATH of every Mac")
        XCTAssertEqual(ChangeState.of(preview("unfinished_tx_exists", cutOff)).change?.title, "A change was cut off")
        XCTAssertNil(try XCTUnwrap(ChangeState.of(preview("unfinished_tx_exists", "journal is broken")).change).command)
        XCTAssertNil(ChangeState.of(preview("plan_error", "run: minihost rollback x")).change)
    }

    func testAnOpenChangeCountsOnNeedsYou() throws {
        let change = try XCTUnwrap(OpenChange(code: "unfinished_tx_exists", error: cutOff))
        let list = NeedsYouList(status: nil, plan: nil, applyDryRun: preview("unfinished_tx_exists", cutOff), topology: nil, change: change)
        XCTAssertEqual(list.count, 1)
        XCTAssertEqual(list.subtitle(), "1 stuck change, password scripts not read, manual steps not read")
        XCTAssertEqual(try XCTUnwrap(OpenChange(code: "unfinished_tx_exists", error: stuck)).title, "A change is stuck")
        XCTAssertEqual(list.items.first?.title, "A change was cut off")
        XCTAssertEqual(list.items.first?.commandToCopy, .some(change.command))
        XCTAssertEqual(NeedsYouList(status: nil, plan: nil, applyDryRun: preview(nil), topology: nil).count, 0)
    }

    func testALockSaysWhoIsBusySinceWhen() throws {
        let since = "2026-12-22T08:29:36Z", clock = HumanNaming.clock(try XCTUnwrap(JobRunFormatting.parseDate(since)))
        let words = "Another run is changing this Mac. minihost device add runs since \(clock)."
        XCTAssertEqual(ChangeState.of(preview("apply_lock_held", "apply_lock_held: another minihost run is in progress: minihost device add since \(since)")), .locked(words))
        XCTAssertEqual(BlockReason.of(code: "apply_lock_held", error: "another minihost run is in progress (apply.lock held)").text, "Wait until it ends.")
    }

    func testEveryReasonHasWordsAndANextStep() {
        func of(_ code: String, _ error: String? = nil) -> BlockReason { BlockReason.of(code: code, error: error) }
        XCTAssertEqual(of("unfinished_tx_exists", halfWay), BlockReason(lead: "A change stopped halfway.", text: "Undo it first.", step: .rollback))
        XCTAssertEqual(of("unfinished_tx_exists", stuck).step, .needsYou)
        XCTAssertEqual(of("human_gate_required").step, .needsYou)
        XCTAssertEqual(of("disk_missing", "Projects is not mounted"), BlockReason(lead: "A disk is not there.", text: "Projects is not mounted."))
        for code in ["apply_lock_held", "brew_lock_held", "disk_usb_fallback", "disk_links_not_read", "tailnet_down", "duplicate_root_slot", "estate_root_missing_verb"] {
            XCTAssertEqual(of(code).step, .readAgain, code)
            XCTAssertNotEqual(of(code).lead, "This cannot run now.", code)
        }
        XCTAssertEqual(of("disk_links_not_read", "disk links not read: exit 2").text, "They may be fine. Read again before you change this Mac.")
        XCTAssertEqual(of("snapshot_failed"), BlockReason(lead: "This cannot run now.", text: "The CLI says snapshot_failed."))
        XCTAssertEqual(SheetEnd.reason(nil, code: "other"), "The CLI says other.")
    }

    func testABlockedSheetCanReadAgain() {
        var flow = SheetFlow()
        flow.open(canRun: false)
        flow.again()
        XCTAssertEqual(flow.phase, .reading)
        flow.previewEnded(canRun: true)
        flow.again()
        XCTAssertEqual(flow.phase, .ready, "a sheet that can run has nothing to read again")
    }

    /// After a failed apply the sheet keeps its plan, and the app must still learn that a change is open.
    @MainActor
    func testAFailedSheetStillLearnsAboutTheOpenChange() async throws {
        let cli = HeldCLI()
        defer { cli.releaseAll() }
        func text(_ file: String, _ changes: [String: Any]) throws -> String {
            let url = Samples.folder.appendingPathComponent(file)
            var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
            object.merge(changes) { _, new in new }
            return String(decoding: try JSONSerialization.data(withJSONObject: object), as: UTF8.self)
        }
        func until(_ what: String, _ done: () -> Bool) async {
            for _ in 0 ..< 500 where !done() { try? await Task.sleep(nanoseconds: 10_000_000) }
            XCTAssertTrue(done(), what)
        }
        let ready = try JSONDecoder().decode(CLIApplyResult.self, from: Data(text("apply-dry-run-ok.json", [:]).utf8))
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), previewApplyDryRun: ready)
        XCTAssertEqual(store.changeState, .none)
        store.openApplyConfirmSheet()
        store.confirmApply()
        await until("the apply") { cli.count("--apply") == 1 }
        cli.answer("--apply", nth: 0, exit: 4, try text("apply-result.json", ["error_code": "step_failed", "error": "x", "final_state": "partial_failed", "applied": [String]()]))
        await until("a new preview") { cli.count("apply", "--dry-run") == 1 }
        cli.answer("apply", "--dry-run", nth: 0, exit: 3, try text("apply-dry-run-ok.json", ["error_code": "unfinished_tx_exists", "error": halfWay, "steps": [Any]()]))
        await until("the plan alone, because the preview had none") { cli.count("plan", "--target") == 1 }
        cli.answer("plan", "--target", nth: 0, try text("plan-applicable.json", [:]))
        await until("the open change") { store.changeState.change != nil }
        XCTAssertEqual(store.applyFlow.phase, .failed)
        XCTAssertEqual(store.applyDryRun, ready, "the sheet keeps the plan it shows")
        XCTAssertEqual(store.needsYou.items.first?.id, "change")
    }
}
