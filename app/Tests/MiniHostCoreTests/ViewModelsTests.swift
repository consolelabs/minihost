import Foundation
@testable import MiniHostCore
import XCTest

final class ViewModelsTests: XCTestCase {
    private func fixtureText(_ name: String) throws -> String {
        let url = try XCTUnwrap(Bundle.module.url(forResource: "Fixtures", withExtension: nil))
            .appendingPathComponent(name)
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testMenuPresentationAndHumanNaming() throws {
        let dec = JSONDecoder()
        let status = try dec.decode(CLIStatusSnapshot.self, from: Data(fixtureText("status.json").utf8))
        let plan = try dec.decode(CLIPlanReport.self, from: Data(fixtureText("plan.json").utf8))

        let menu = MenuPresentation.build(status: status, needsYou: NeedsYouList(status: status, plan: plan, applyDryRun: nil, topology: nil))
        XCTAssertTrue(menu.hasAlert)
        XCTAssertEqual(menu.openNeedsYouCount, 2)
        XCTAssertEqual(menu.problemGroups.count, 1)
        XCTAssertEqual(menu.failingJobCount, 1)
        XCTAssertGreaterThan(menu.healthySystemCount, 0)
        XCTAssertTrue(menu.statusHeadline.contains("checks failed"))

        XCTAssertEqual(HumanNaming.jobTitle("com.noa.backup/photo-check"), "Photo check")
        XCTAssertEqual(HumanNaming.jobTitle("com.noa.host.cloudflare-tunnel"), "Cloudflare tunnel")
        XCTAssertEqual(HumanNaming.shortTimestamp("2026-12-21T13:58:05Z").count, 5)
        XCTAssertEqual(AppSection.pages.map(\.title), ["Overview", "Apps", "Jobs", "Network", "Activity", "Maintenance"], "the six pages of the sidebar")
        let failed = HostReads(errors: [.status: CLIError("x"), .topology: CLIError("x")])
        for page in AppSection.pages where page.isWide {
            XCTAssertNil(failed.cover(for: page), "it tells its own state")
            XCTAssertNil(failed.line(for: page, now: Date()))
        }
    }

    func testADropOfATunnelIsNewsForOneDay() throws {
        let now = try XCTUnwrap(JobRunFormatting.parseDate("2026-12-21T14:00:00Z"))
        func map(_ state: String, _ last: String?) throws -> CLITopologyReport {
            var whole = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(fixtureText("topology.json").utf8)) as? [String: Any])
            var net = try XCTUnwrap(whole["network"] as? [String: Any]), tunnels = try XCTUnwrap(net["tunnels"] as? [[String: Any]])
            (tunnels[0]["state"], tunnels[0]["restarts"], tunnels[0]["last_restart"]) = (state, 1, last)
            net["tunnels"] = tunnels
            whole["network"] = net
            return try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: whole))
        }
        for (state, last, isTold, isFault) in [
            ("up", "2026-12-21T13:00:00Z", true, false), ("up", "2026-12-20T14:00:01Z", true, false), ("up", "2026-12-20T14:00:00Z", false, false), ("up", nil, false, false),
            ("down", nil, true, true), ("down", "2026-12-01T00:00:00Z", true, true),
        ] {
            let map = try map(state, last), summary = NetworkAttentionSummary.evaluate(topology: map, devices: nil, status: nil, now: now)
            XCTAssertEqual([summary.tunnelsNeedAttention, summary.issueCount == 1, map.hasFault], [isTold, isTold, isFault], "\(state), \(last ?? "no time")")
        }
    }

    func testNetworkAttentionSummaryFlagsDegradedStates() throws {
        let dec = JSONDecoder()
        let status = try dec.decode(CLIStatusSnapshot.self, from: Data(fixtureText("status.json").utf8))
        let topo = try dec.decode(CLITopologyReport.self, from: Data(fixtureText("topology.json").utf8))
        let devices = try dec.decode(CLIDeviceListReport.self, from: Data(fixtureText("device-list.json").utf8))

        let summary = NetworkAttentionSummary.evaluate(topology: topo, devices: devices, status: status, now: Date())
        XCTAssertFalse(summary.meshBlind)
        XCTAssertFalse(summary.wanNeedsAttention)
        XCTAssertFalse(summary.dnsNeedsAttention)
        XCTAssertFalse(summary.tunnelsNeedAttention)
        XCTAssertFalse(summary.devicesNeedAttention)
        XCTAssertEqual(summary.issueCount, 0, "an old speed test is no work for a person")

        var obj = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(fixtureText("topology.json").utf8)) as? [String: Any])
        var net = try XCTUnwrap(obj["network"] as? [String: Any])
        var wan = try XCTUnwrap(net["wan"] as? [String: Any]); wan["state"] = "down"; net["wan"] = wan
        net["latency"] = ["gateway_ms": 9.1, "source": "ping", "mode": "live"] as [String: Any]
        var dns = try XCTUnwrap(net["dns"] as? [String: Any]); dns["verdict"] = "upstream-failing"; net["dns"] = dns
        var mesh = try XCTUnwrap(net["mesh"] as? [String: Any]); mesh["state"] = "blind"; net["mesh"] = mesh
        var tunnels = try XCTUnwrap(net["tunnels"] as? [[String: Any]]); tunnels[0]["state"] = "down"; net["tunnels"] = tunnels
        obj["network"] = net
        var rules = try XCTUnwrap(obj["isolation_rules"] as? [[String: Any]]); rules[0]["status"] = "violated"; obj["isolation_rules"] = rules
        let badData = try JSONSerialization.data(withJSONObject: obj)
        let badTopo = try dec.decode(CLITopologyReport.self, from: badData)
        let badSummary = NetworkAttentionSummary.evaluate(topology: badTopo, devices: devices, status: status, now: Date())
        XCTAssertTrue(badSummary.wanNeedsAttention)
        XCTAssertTrue(badSummary.dnsNeedsAttention)
        XCTAssertTrue(badSummary.meshBlind)
        XCTAssertTrue(badSummary.meshNeedsAttention)
        XCTAssertTrue(badSummary.tunnelsNeedAttention)
        XCTAssertTrue(badSummary.devicesNeedAttention)
        XCTAssertEqual(badSummary.issueCount, 5)
    }

    func testMenuHealthyAndNilStates() {
        let nilMenu = MenuPresentation.build(status: nil)
        XCTAssertFalse(nilMenu.hasAlert)
        XCTAssertEqual(nilMenu.statusHeadline, "Nothing is read yet")
        XCTAssertTrue(nilMenu.isUnread)
        let failed = MenuPresentation.build(status: nil, error: CLIError("x"))
        XCTAssertFalse(failed.isUnread, "the first read has ended")

        let healthyStatus = CLIStatusSnapshot(
            schemaVersion: 1, checkedAt: "2026-12-21T13:00:00Z", host: "mini-noa",
            status: "green", coreCount: 14,
            metrics: CLISystemMetrics(load1: 2.1, load5: 2.0, load15: 1.9, swapUsedMB: 512, swapTotalMB: 3072),
            checks: CLIChecksResult(passes: ["a", "b"], failures: []),
            disks: [], tailnet: [],
            groups: [CLISystemGroup(id: "host", title: "Host", rows: [
                CLIJobRow(id: "user:a", name: "com.noa.models", domain: "gui/501", isStage: false, isRoot: false, running: true, lastExitCode: 0, lastExitText: "0", logPath: nil, canKickstart: true, packaging: "direct"),
            ])],
            pendingScripts: [], errors: []
        )
        let okMenu = MenuPresentation.build(status: healthyStatus)
        XCTAssertFalse(okMenu.hasAlert)
        XCTAssertEqual(okMenu.statusHeadline, "All 2 checks pass")
        XCTAssertEqual(okMenu.problemGroups.count, 0)
        XCTAssertEqual(okMenu.healthySystemCount, 1)
    }

    // covers: C3 C4 C5
    func testRollbackSheetDisablesEmptyAndResolvesStepNames() throws {
        let dec = JSONDecoder()
        let rbFixture = try dec.decode(CLIRollbackResult.self, from: Data(fixtureText("rollback-dry-run.json").utf8))
        let applyOK = try dec.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run-ok.json").utf8))

        let withSteps = RollbackSheetPresentation.build(preview: rbFixture, isLoading: false, isRollingBack: false, errorMessage: nil)
        XCTAssertTrue(withSteps.canConfirm)
        XCTAssertEqual(withSteps.steps.first?.id, "s1")
        XCTAssertEqual(withSteps.steps.first?.title, "restart_job, com.noa.models")
        XCTAssertTrue(withSteps.steps.first?.hasMetadata == true)

        let legacyPreview = CLIRollbackResult(
            schemaVersion: 1, planID: applyOK.planID, dryRun: true, finalState: "partial_failed",
            reverted: ["s1"], steps: nil, humanGate: nil, errorCode: nil, error: nil
        )
        let resolvedFromPlan = RollbackSheetPresentation.build(
            preview: legacyPreview, isLoading: false, isRollingBack: false, errorMessage: nil, applyDryRun: applyOK
        )
        XCTAssertTrue(resolvedFromPlan.canConfirm)
        XCTAssertEqual(resolvedFromPlan.steps.first?.title, "restart_job, com.noa.models")

        let emptyPreview = CLIRollbackResult(
            schemaVersion: 1, planID: "plan-empty", dryRun: true, finalState: "rolled_back",
            reverted: [], steps: [], humanGate: nil, errorCode: nil, error: nil
        )
        let emptyPres = RollbackSheetPresentation.build(preview: emptyPreview, isLoading: false, isRollingBack: false, errorMessage: nil)
        XCTAssertFalse(emptyPres.canConfirm)
        XCTAssertEqual(emptyPres.emptyReason, "No steps to revert in this transaction.")

        let gatedPreview = CLIRollbackResult(
            schemaVersion: 1, planID: "plan-gate", dryRun: true, finalState: "committed",
            reverted: ["s1"], steps: rbFixture.steps,
            humanGate: CLIHumanGate(code: "human_gate_required", reason: "caddy downgrade", command: nil),
            errorCode: "human_gate_required", error: "caddy downgrade"
        )
        XCTAssertFalse(RollbackSheetPresentation.build(preview: gatedPreview, isLoading: false, isRollingBack: false, errorMessage: nil).canConfirm)
        XCTAssertFalse(RollbackSheetPresentation.build(preview: rbFixture, isLoading: true, isRollingBack: false, errorMessage: nil).canConfirm)
        XCTAssertFalse(RollbackSheetPresentation.build(preview: rbFixture, isLoading: false, isRollingBack: false, errorMessage: "boom").canConfirm)
    }

    // covers: C3 C4 C5
    func testApplySheetLoadingStateDisablesConfirmUntilLoaded() throws {
        let dec = JSONDecoder()
        let okPreview = try dec.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run-ok.json").utf8))
        let gatePreview = try dec.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run.json").utf8))

        let nilLoading = ApplySheetPresentation.build(preview: nil, isLoading: false, isApplying: false, errorMessage: nil)
        XCTAssertEqual(nilLoading.phase, .loading)
        XCTAssertFalse(nilLoading.canConfirm)
        XCTAssertEqual(nilLoading.confirmButtonTitle, "Loading Preview...")

        let reloading = ApplySheetPresentation.build(preview: okPreview, isLoading: true, isApplying: false, errorMessage: nil)
        XCTAssertEqual(reloading.phase, .loading)
        XCTAssertFalse(reloading.canConfirm)

        let failed = ApplySheetPresentation.build(preview: nil, isLoading: false, isApplying: false, errorMessage: "timeout")
        XCTAssertEqual(failed.phase, .failed("timeout"))
        XCTAssertFalse(failed.canConfirm)

        let ready = ApplySheetPresentation.build(preview: okPreview, isLoading: false, isApplying: false, errorMessage: nil)
        XCTAssertEqual(ready.phase, .ready(okPreview))
        XCTAssertTrue(ready.canConfirm)
        XCTAssertEqual(ready.confirmButtonTitle, "Run Apply")

        let gated = ApplySheetPresentation.build(preview: gatePreview, isLoading: false, isApplying: false, errorMessage: nil)
        XCTAssertFalse(gated.canConfirm)

        let empty = CLIApplyResult(
            schemaVersion: 1, planID: "p-empty", host: "h", target: "all", dryRun: true,
            finalState: "idle", steps: [], applied: [], reverted: [], humanGate: nil, errorCode: nil, error: nil
        )
        XCTAssertFalse(ApplySheetPresentation.build(preview: empty, isLoading: false, isApplying: false, errorMessage: nil).canConfirm)
    }

    func testDecodeJobStateWithFallback() throws {
        func decode(_ extra: String) throws -> CLIJobRow {
            let json = #"{"id":"user:a","name":"com.noa.a","domain":"gui/501","is_stage":false,"is_root":false,"running":true,"last_exit_code":1,"last_exit_text":"1","can_kickstart":true,"packaging":"direct""# + extra + "}"
            return try JSONDecoder().decode(CLIJobRow.self, from: Data(json.utf8))
        }
        let new = try decode(#","state":"running","restarted_after_exit":1"#)
        XCTAssertEqual(new.state, "running")
        XCTAssertEqual(new.restartNote, "restarted after exit 1")
        XCTAssertFalse(new.isProblem)
        XCTAssertTrue(try decode(#","state":"failed","restarted_after_exit":null"#).isProblem)
        let old = try decode("")
        XCTAssertNil(old.state)
        XCTAssertNil(old.restartNote)
        XCTAssertTrue(old.isProblem, "no state field keeps the old non-zero exit rule")
    }

    private func job(_ name: String, stage: Bool = false, running: Bool = false, exit: Int = 0, state: String? = nil, restarted: Int? = nil) -> CLIJobRow {
        CLIJobRow(id: name, name: name, domain: stage ? "stage" : "gui/501", isStage: stage, isRoot: false, running: running, lastExitCode: exit, lastExitText: "\(exit)", logPath: nil, canKickstart: !stage, packaging: "direct", state: state, restartedAfterExit: restarted)
    }

    func testRestartedRunningJobIsNotCountedAsFailed() {
        let row = job("com.noa.assistant", running: true, exit: 1, state: "running", restarted: 1)
        let status = CLIStatusSnapshot(schemaVersion: 1, checkedAt: "2026-12-22T06:29:00Z", host: "mini", status: "green", coreCount: 14, metrics: CLISystemMetrics(load1: 1, load5: 1, load15: 1, swapUsedMB: 0, swapTotalMB: 4096), checks: CLIChecksResult(passes: ["ok"], failures: []), disks: [], tailnet: [], groups: [CLISystemGroup(id: "agents", title: "Agents", rows: [row])], pendingScripts: [], errors: [])
        let menu = MenuPresentation.build(status: status)
        XCTAssertEqual(menu.failingJobCount, 0)
        XCTAssertFalse(menu.hasAlert)
        XCTAssertTrue(menu.problemGroups.isEmpty)
    }

    func testStageRunsOnlyItsParentAndOnlyWhenFailed() {
        let parent = job("com.noa.backup")
        let failed = job("com.noa.backup/photo-check", stage: true, exit: 1)
        let healthy = job("com.noa.backup/photo-pull", stage: true)
        let orphan = job("com.noa.gone/step", stage: true, exit: 1)
        let rows = [parent, failed, healthy, orphan]
        XCTAssertEqual(JobRunnerTarget.resolve(for: failed, in: rows), parent)
        XCTAssertNil(JobRunnerTarget.resolve(for: healthy, in: rows))
        XCTAssertNil(JobRunnerTarget.resolve(for: orphan, in: rows))
        XCTAssertEqual(JobRunnerTarget.resolve(for: parent, in: rows), parent)
        let confirm = JobRunConfirmPresentation.build(stage: failed, parent: parent)
        XCTAssertEqual(confirm.targetJob, parent)
        XCTAssertEqual(confirm.stageName, "com.noa.backup/photo-check")
        XCTAssertTrue(confirm.summary.contains("Photo check cannot run on its own."))
        XCTAssertTrue(confirm.summary.contains("Backup again"))
        XCTAssertTrue(confirm.summary.contains("A run in progress stops and starts over."))
    }

    private func status(_ rows: [CLIJobRow], tailnet: [CLITailnetNode] = []) -> CLIStatusSnapshot {
        CLIStatusSnapshot(schemaVersion: 1, checkedAt: "2026-12-22T06:29:00Z", host: "mini", status: "green", coreCount: 14, metrics: CLISystemMetrics(load1: 1, load5: 1, load15: 1, swapUsedMB: 0, swapTotalMB: 4096), checks: CLIChecksResult(passes: ["ok"], failures: []), disks: [], tailnet: tailnet, groups: [CLISystemGroup(id: "agents", title: "Agents", rows: rows)], pendingScripts: [], errors: [])
    }

    func testTheWorstJobComesFirst() {
        let rows = [job("com.noa.beta"), job("com.noa.alpha", running: true), job("com.noa.gamma", exit: 1), job("com.noa.delta")]
        XCTAssertEqual(JobTable.worstFirst(rows, pending: []).map(\.name), ["com.noa.gamma", "com.noa.alpha", "com.noa.beta", "com.noa.delta"])
    }

    func testStageLogFallsBackToParentLog() {
        let parent = CLIJobRow(id: "p", name: "com.noa.office", domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: 0, lastExitText: "0", logPath: "/tmp/backup.log", canKickstart: true, packaging: "direct")
        let stage = job("com.noa.office/pull", stage: true)
        XCTAssertEqual(JobTable.logPath(for: stage, in: [parent, stage]), "/tmp/backup.log")
        XCTAssertNil(JobTable.logPath(for: job("com.noa.other"), in: [parent]))
    }

    func testWaitingRowMatchesPendingScript() {
        let pending = [CLIPendingScript(name: "caddy-apply.sh", path: "/tmp/caddy-apply.sh", reason: "pending_root_script")]
        XCTAssertTrue(JobTable.isWaiting(job("com.noa.caddy"), pending: pending))
        XCTAssertFalse(JobTable.isWaiting(job("com.noa.caddy", exit: 1), pending: pending))
        XCTAssertFalse(JobTable.isWaiting(job("com.noa.models"), pending: pending))
    }

    func testADiskThatWasNotReadHasNoWrongCable() throws {
        let text = #"{"id":"projects","volume":"Projects","mount":"/Volumes/Projects","tier":"CI","bus":"not read","link":"","owners_enabled":true,"used_pct":40,"ok":true}"#
        let disk = try JSONDecoder().decode(CLITopologyDisk.self, from: Data(text.utf8))
        XCTAssertEqual(disk.linkText, "Not read")
        XCTAssertFalse(disk.needsAttention)
        let known = try JSONDecoder().decode(CLITopologyDisk.self, from: Data(text.replacingOccurrences(of: #""bus":"not read","link":"""#, with: #""bus":"Thunderbolt","link":"40 Gb/s""#).utf8))
        XCTAssertEqual(known.linkText, "40 Gb/s")
    }

    func testEveryFailedJobNeedsAction() {
        let failed = FailedJobList(status([job("com.noa.a", exit: 1), job("com.noa.b"), job("com.noa.c", exit: 2)])).shown
        XCTAssertEqual(failed.map(\.id), ["com.noa.a", "com.noa.c"])
    }

    func testEveryRunPathRequiresConfirmation() {
        let parent = job("com.noa.backup")
        let failed = job("com.noa.backup/photo-check", stage: true, exit: 1)
        let healthy = job("com.noa.backup/photo-pull", stage: true)
        let orphan = job("com.noa.missing/step", stage: true, exit: 1)
        let rootJob = CLIJobRow(id: "root:r", name: "so.console.watchkeeper", domain: "system", isStage: false, isRoot: true, running: false, lastExitCode: 0, lastExitText: "0", logPath: nil, canKickstart: false, packaging: "app-starter")
        let lockedJob = CLIJobRow(id: "user:l", name: "com.noa.locked", domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: 0, lastExitText: "0", logPath: nil, canKickstart: false, packaging: "direct")
        let rows = [parent, failed, healthy, orphan, rootJob, lockedJob]

        XCTAssertEqual(JobRunAction.of(parent, in: rows), .confirmJob(label: "com.noa.backup"))
        XCTAssertEqual(JobRunAction.of(failed, in: rows), .confirmParent(stageLabel: "com.noa.backup/photo-check", parentLabel: "com.noa.backup"))
        XCTAssertNil(JobRunAction.of(healthy, in: rows))
        XCTAssertNil(JobRunAction.of(orphan, in: rows))
        XCTAssertNil(JobRunAction.of(rootJob, in: rows))
        XCTAssertNil(JobRunAction.of(lockedJob, in: rows))

        var presented: [JobRunConfirmPresentation] = []
        JobRunAction.of(parent, in: rows)?.perform(in: rows) { presented.append($0) }
        JobRunAction.of(failed, in: rows)?.perform(in: rows) { presented.append($0) }
        for blocked in [healthy, orphan, rootJob, lockedJob] {
            JobRunAction.of(blocked, in: rows)?.perform(in: rows) { presented.append($0) }
        }
        XCTAssertEqual(presented.count, 2)
        XCTAssertEqual(presented[0].targetJob.name, "com.noa.backup")
        XCTAssertNil(presented[0].stageName)
        XCTAssertTrue(presented[0].summary.contains("all of Backup again, 2 steps"))
        XCTAssertTrue(presented[0].summary.contains("A run in progress stops and starts over."))
        XCTAssertFalse(presented[0].summary.contains("launchctl"))
        XCTAssertFalse(presented[0].summary.contains("kickstart"))
        XCTAssertEqual(presented[1].targetJob.name, "com.noa.backup")
        XCTAssertEqual(presented[1].stageName, "com.noa.backup/photo-check")
        XCTAssertTrue(presented[1].summary.contains("Photo check cannot run on its own."))
        XCTAssertTrue(presented[1].summary.contains("all of Backup again, 2 steps"))
        XCTAssertTrue(presented[1].summary.contains("A run in progress stops and starts over."))
        XCTAssertFalse(presented[1].summary.contains("launchctl"))
        XCTAssertFalse(presented[1].summary.contains("kickstart"))
    }

    func testJobRunConfirmControllerRequiresConfirmBeforeKickstart() {
        let parent = job("com.noa.backup")
        let failed = job("com.noa.backup/photo-check", stage: true, exit: 1)
        let rootJob = CLIJobRow(id: "root:r", name: "so.console.watchkeeper", domain: "system", isStage: false, isRoot: true, running: false, lastExitCode: 0, lastExitText: "0", logPath: nil, canKickstart: false, packaging: "app-starter")
        let rows = [parent, failed, rootJob]

        var kickstarted: [String] = []
        let controller = JobRunConfirmController { kickstarted.append($0.name) }

        controller.request(for: parent, in: rows)
        XCTAssertEqual(controller.pending?.targetJob.name, "com.noa.backup")
        XCTAssertTrue(kickstarted.isEmpty)

        controller.confirm()
        XCTAssertNil(controller.pending)
        XCTAssertEqual(kickstarted, ["com.noa.backup"])

        controller.confirm()
        XCTAssertEqual(kickstarted, ["com.noa.backup"])

        controller.request(for: failed, in: rows)
        XCTAssertEqual(controller.pending?.targetJob.name, "com.noa.backup")
        XCTAssertEqual(kickstarted.count, 1)

        controller.cancel()
        XCTAssertNil(controller.pending)
        controller.confirm()
        XCTAssertEqual(kickstarted.count, 1)

        controller.request(for: failed, in: rows)
        controller.confirm()
        XCTAssertEqual(kickstarted, ["com.noa.backup", "com.noa.backup"])

        controller.request(for: rootJob, in: rows)
        XCTAssertNil(controller.pending)
        XCTAssertEqual(kickstarted.count, 2)
    }

    func testDecodeJobRowHistoryAndFormatting() throws {
        let legacyJSON = #"{"id":"u:a","name":"com.noa.a","domain":"gui/501","is_stage":false,"is_root":false,"running":true,"last_exit_code":0,"last_exit_text":"0","can_kickstart":true,"packaging":"direct"}"#
        let legacy = try JSONDecoder().decode(CLIJobRow.self, from: Data(legacyJSON.utf8))
        XCTAssertNil(legacy.lastRuns)
        XCTAssertNil(legacy.nextRun)
        XCTAssertNil(legacy.lastDurationSec)

        let richJSON = #"{"id":"s:a","name":"com.noa.a/s","domain":"stage","is_stage":true,"is_root":false,"running":false,"last_exit_code":2,"last_exit_text":"2","can_kickstart":false,"packaging":"stage","last_duration_sec":125,"next_run":"2026-12-22T01:00:00Z","last_runs":[{"start":"2026-12-21T01:00:00Z","end":"2026-12-21T01:02:05Z","status":"failed","exit_code":2,"duration_sec":125,"source":"mini-jobs"},{"start":"2026-12-20T01:00:00Z","status":"failed","exit_code":null,"duration_sec":9,"source":"homelab-runs"}]}"#
        let rich = try JSONDecoder().decode(CLIJobRow.self, from: Data(richJSON.utf8))
        XCTAssertEqual(rich.lastRuns?.count, 2)
        XCTAssertEqual(rich.lastDurationSec, 125)
        let first = try XCTUnwrap(rich.lastRuns?[0])
        XCTAssertEqual(first.start, "2026-12-21T01:00:00Z")
        XCTAssertEqual(first.end, "2026-12-21T01:02:05Z")
        XCTAssertEqual(first.status, "failed")
        XCTAssertEqual(first.exitCode, 2)
        XCTAssertEqual(first.source, "mini-jobs")
        let second = try XCTUnwrap(rich.lastRuns?[1])
        XCTAssertNil(second.exitCode)
        XCTAssertEqual(second.status, "failed")
        XCTAssertEqual(second.source, "homelab-runs")

        XCTAssertEqual(JobRunFormatting.dotTone(for: CLIJobRunRecord(start: "t", status: "ok", exitCode: nil, source: "homelab-runs")), .ok)
        XCTAssertEqual(JobRunFormatting.dotTone(for: second), .failed)
        XCTAssertEqual(JobRunFormatting.dotTone(for: CLIJobRunRecord(start: "t", status: "unknown", exitCode: nil, source: "mini-jobs")), .unknown)
        XCTAssertEqual(JobRunFormatting.dotTone(for: CLIJobRunRecord(start: "t", status: nil, exitCode: 0, source: "mini-jobs")), .ok)
        XCTAssertEqual(JobRunFormatting.dotTone(for: CLIJobRunRecord(start: "t", status: nil, exitCode: 2, source: "mini-jobs")), .failed)
        XCTAssertEqual(JobRunFormatting.dotTone(for: CLIJobRunRecord(start: "t", status: nil, exitCode: nil, source: "mini-jobs")), .unknown)
        XCTAssertEqual(JobRunFormatting.statusLabel(for: first), "exit 2")
        XCTAssertEqual(JobRunFormatting.statusLabel(for: second), "failed")
        XCTAssertEqual(JobRunFormatting.formatDuration(8), "8s")
        XCTAssertEqual(JobRunFormatting.formatDuration(125), "2m")
        XCTAssertEqual(JobRunFormatting.formatDuration(7200), "2h")
        XCTAssertEqual(JobRunFormatting.formatDuration(nil), "")
        let now = ISO8601DateFormatter().date(from: "2026-12-22T00:30:00Z")!
        XCTAssertEqual(JobRunFormatting.formatNextRun("2026-12-22T01:00:00Z", now: now), "in 30m")
        XCTAssertEqual(JobRunFormatting.formatNextRun("2026-12-22T00:00:00Z", now: now), "overdue")
        XCTAssertEqual(JobRunFormatting.formatNextRun(nil, now: now), "")

        let packet = AgentHandoffPacket.build(forJob: rich, system: "Stage", host: "mini", allRows: [rich], timestamp: "2026-12-22T01:00:00Z")
        XCTAssertEqual(packet.payload.lastRun, "2026-12-20T01:00:00Z")
        XCTAssertEqual(packet.payload.nextRun, "2026-12-22T01:00:00Z")
        XCTAssertEqual(packet.payload.lastDurationSec, 125)
        XCTAssertFalse(packet.jsonText.contains("log_lines"))
    }

    func testScheduledJobThatRunsNowStaysScheduled() throws {
        func kind(_ extra: String, running: Bool) throws -> String {
            let json = #"{"id":"u","name":"com.noa.a","domain":"gui/501","is_stage":false,"is_root":false,"running":\#(running),"last_exit_code":0,"last_exit_text":"0","can_kickstart":true,"packaging":"direct"\#(extra)}"#
            return HumanNaming.jobKind(try JSONDecoder().decode(CLIJobRow.self, from: Data(json.utf8)))
        }
        XCTAssertEqual(try kind(#","start_mode":"scheduled""#, running: true), "Scheduled")
        XCTAssertEqual(try kind(#","start_mode":"always_on""#, running: false), "Always on")
        XCTAssertEqual(try kind(#","start_mode":"on_demand""#, running: true), "On demand")
        XCTAssertEqual(try kind(#","next_run":"2026-12-23T00:00:00Z""#, running: true), "Scheduled")
        XCTAssertEqual(try kind("", running: true), "Always on")
        XCTAssertEqual(try kind(#","start_mode":"scheduled","daily_at":["07:34"]"#, running: false), "Every day at 07:34")
        XCTAssertEqual(try kind(#","start_mode":"scheduled","daily_at":["07:34","19:34"]"#, running: false), "Every day at 07:34 and 19:34")
        XCTAssertEqual(try kind(#","start_mode":"scheduled","daily_at":["01:00","02:00","03:00"]"#, running: false), "3 times every day")
        XCTAssertEqual(try kind(#","start_mode":"scheduled","interval_sec":900"#, running: false), "Every 15 minutes")
        XCTAssertEqual(try kind(#","start_mode":"scheduled","interval_sec":3600"#, running: false), "Every hour")
        XCTAssertEqual(try kind(#","start_mode":"scheduled","interval_sec":90"#, running: false), "Every 90 seconds")
        XCTAssertEqual(try kind("", running: false), "Scheduled")
    }

    func testJobGroupsPutFailedFirstAndCutLongOnes() {
        func group(_ id: String, _ rows: [CLIJobRow]) -> CLISystemGroup { CLISystemGroup(id: id, title: id, rows: rows) }
        let long = (0 ..< 24).map { job("com.noa.long\($0)", exit: $0 >= 18 ? 1 : 0) }
        let pending = [CLIPendingScript(name: "held-apply.sh", path: "/tmp/held-apply.sh", reason: "x")]
        let input = [group("ok", [job("com.noa.ok")]), group("held", [job("com.noa.held"), job("com.noa.b")]), group("few", [job("com.noa.c", exit: 1)]), group("long", long)]
        let built = JobTable.groups(input, pending: pending)
        XCTAssertEqual(built.map(\.id), ["long", "few", "held", "ok"])
        XCTAssertEqual(built.map(\.pillText), ["6 failed", "1 failed", "1 waiting", "Healthy"])
        XCTAssertEqual(built.map(\.countText), ["24 jobs", "1 job", "2 jobs", "1 job"])
        XCTAssertEqual(built[0].shortRows.count, 4)
        XCTAssertTrue(built[0].shortRows.allSatisfy(\.isProblem))
        XCTAssertEqual(built[0].moreText(pending: pending), "Show 2 more failed, 18 healthy")
        XCTAssertNil(built[1].moreText(pending: pending))
        XCTAssertEqual(JobTable.groups(input, pending: pending) { JobTable.isWaiting($0, pending: pending) }.map(\.id), ["held"])
    }

    func testCheckTimeNeedsAGoodRead() throws {
        let text = try XCTUnwrap(HumanNaming.checkedText("2026-12-22T00:50:00Z"))
        XCTAssertEqual(text, ", checked " + HumanNaming.shortTimestamp("2026-12-22T00:50:00Z"))
        XCTAssertNil(HumanNaming.checkedText(nil))
        XCTAssertNil(HumanNaming.checkedText(""))
        XCTAssertNil(HumanNaming.checkedText("soon"))
    }

    func testRingStartsOnTheSafeButton() {
        let first = ConfirmSheet.allCases.map { $0.firstRing(actionEnabled: true) }
        XCTAssertEqual(first, [.cancel, .cancel, .action, .action])
        XCTAssertTrue(ConfirmSheet.allCases.allSatisfy { $0.firstRing(actionEnabled: false) == .cancel })
    }

    func testArrowKeysStopAtBothEnds() {
        let ids = ["a", "b", "c"]
        XCTAssertEqual(ArrowKeys.next(in: ids, from: "a", by: 1), "b")
        XCTAssertEqual(ArrowKeys.next(in: ids, from: "c", by: 1), "c")
        XCTAssertEqual(ArrowKeys.next(in: ids, from: "a", by: -1), "a")
        XCTAssertEqual(ArrowKeys.next(in: ids, from: nil, by: 1), "a")
        XCTAssertEqual(ArrowKeys.next(in: ids, from: "gone", by: -1), "a")
        XCTAssertNil(ArrowKeys.next(in: [String](), from: "a", by: 1))
    }

    func testEachSectionShowsTheTimeOfItsOwnData() throws {
        func read<T: Decodable>(_ name: String, _ key: String, _ time: String) throws -> T {
            let text = try fixtureText(name).replacingOccurrences(of: "\"\(key)\"\\s*:\\s*\"[^\"]*\"", with: "\"\(key)\": \"\(time)\"", options: .regularExpression)
            return try JSONDecoder().decode(T.self, from: Data(text.utf8))
        }
        func at(_ minute: Int) -> String { "2026-12-22T01:\(minute):00Z" }
        func times(_ reads: HostReads) -> [String?] { [AppSection.overview, .jobs, .network, .setup, .needsYou].map { reads.checkedAt(for: $0) } }

        var reads = HostReads()
        XCTAssertEqual(times(reads), [nil, nil, nil, nil, nil])

        // The map never loaded: Network has no time.
        reads.status = try read("status.json", "checked_at", at(20))
        XCTAssertEqual(times(reads), [at(20), at(20), nil, at(20), at(20)])

        // The map loaded alone is not enough for the status sections.
        let topology: CLITopologyReport = try read("topology.json", "generated_at", at(21))
        XCTAssertEqual(times(HostReads(topology: topology)), [nil, nil, at(21), nil, nil])

        // Two reads in one section: the older one.
        reads.topology = topology
        XCTAssertEqual(times(reads), Array(repeating: at(20), count: 5))

        // A status poll alone, or a refresh where topology failed, moves only what stands on status alone.
        reads.status = try read("status.json", "checked_at", at(25))
        XCTAssertEqual(times(reads), [at(21), at(25), at(21), at(21), at(21)])

        reads.plan = try read("plan.json", "generated_at", at(19))
        XCTAssertEqual(times(reads), [at(19), at(25), at(21), at(19), at(19)])
        reads.plan = nil
        reads.devices = try read("device-list.json", "checked_at", at(18))
        XCTAssertEqual(times(reads), [at(21), at(25), at(18), at(21), at(21)])
        reads.devices = nil
        reads.doctor = try read("doctor.json", "checked_at", at(17))
        XCTAssertEqual(times(reads), [at(21), at(25), at(21), at(17), at(21)])

        // A time that cannot be read is no time.
        reads.topology = try read("topology.json", "generated_at", "soon")
        XCTAssertNil(reads.checkedAt(for: .network))
    }

    func testStageShowsItsParentAndTheOtherSteps() throws {
        let rows = [job("com.noa.office"), job("com.noa.office/a", stage: true, exit: 1), job("com.noa.office/b", stage: true), job("com.noa.office/c", stage: true), job("com.noa.officer/d", stage: true)]
        let failed = try XCTUnwrap(JobTable.parentFacts(for: rows[1], in: rows))
        XCTAssertEqual(failed.parent, "Office")
        XCTAssertEqual(failed.steps, "2 of 3 ok")
        XCTAssertEqual(JobTable.parentFacts(for: rows[2], in: rows)?.steps, "1 of 3 ok")
        XCTAssertNil(JobTable.parentFacts(for: rows[0], in: rows))
    }

    func testRoutesGroupEveryAddressOnce() throws {
        let text = try fixtureText("topology.json")
        func groups(_ json: String) throws -> [TopologyRouteGroup] {
            TopologyRoutes.build(try JSONDecoder().decode(CLITopologyReport.self, from: Data(json.utf8)))
        }
        let built = try groups(text)
        XCTAssertEqual(built.map(\.title), ["Public, Cloudflare tunnels", "Tailnet only", "Runnerpool tunnel", "On this Mac only"])
        XCTAssertEqual(built.map(\.routes.count), [5, 3, 1, 6])
        XCTAssertEqual(built.map(\.opensByDefault), [true, true, true, false])
        let buzz = try XCTUnwrap(built[0].routes.first { $0.address == "talk.example.org" })
        XCTAssertEqual(buzz.service, "mini-ingress")
        XCTAssertEqual(buzz.impact, "3 public addresses stop answering. Tailnet services stay up.")
        XCTAssertEqual(built[1].routes.map(\.service), ["1Password Connect", "Solar API", "SSH"])
        XCTAssertEqual(built[2].routes.map(\.service), ["Runnerpool Hub :9443"])
        XCTAssertTrue(built.flatMap(\.routes).allSatisfy { $0.state == .up })

        // A tunnel that is down takes only its own addresses with it.
        let tunnel = try XCTUnwrap(text.range(of: #""name"\s*:\s*"mini-wiki"[\s\S]*?"state"\s*:\s*"up""#, options: .regularExpression))
        let down = try groups(text.replacingCharacters(in: tunnel, with: text[tunnel].replacingOccurrences(of: "\"up\"", with: "\"down\"")))
        XCTAssertEqual(down.flatMap(\.routes).filter { $0.state != .up }.map(\.address), ["wiki.example.com"])
        XCTAssertTrue(TopologyRoutes.build(nil).isEmpty)

        // Runnerpool: only the hub and the tunnel job decide, not what Tailscale says about the machine.
        func hub(_ from: String, _ to: String) throws -> RouteState? {
            let range = try XCTUnwrap(text.range(of: from, options: .regularExpression))
            let changed = text.replacingCharacters(in: range, with: String(text[range]).replacingOccurrences(of: to.components(separatedBy: ">")[0], with: to.components(separatedBy: ">")[1]))
            return try groups(changed).first { $0.title == "Runnerpool tunnel" }?.routes.first?.state
        }
        let job = #""so.console.runnerpool.tunnel"[^}]*"state"\s*:\s*"running""#
        XCTAssertEqual(try hub(#""id"\s*:\s*"build-mini"[^}]*"reachable"\s*:\s*true"#, "true>false"), .up)
        XCTAssertEqual(try hub(#""runnerpool-hub"\s*,\s*"bind"[^}]*"healthy"\s*:\s*true"#, "true>false"), .down)
        XCTAssertEqual(try hub(job, "running>unloaded"), .down)
        XCTAssertEqual(try hub(job, "running>unknown"), .unknown)
        XCTAssertEqual(try hub(job, "so.console.runnerpool.tunnel>com.noa.other"), .unknown)
    }
}

final class NamelessTests: XCTestCase {
    func testOnlyAnAddressIsNoName() {
        func machine(_ name: String, _ detail: String) -> NearbyMachine { NearbyMachine(id: name, name: name, detail: detail, sign: .any) }
        XCTAssertTrue(machine("New machine", "Answers at 192.0.2.60").isNameless)
        XCTAssertTrue(machine("192.0.2.60", "Answers at 192.0.2.60").isNameless)
        XCTAssertFalse(machine("A Linux computer", "Answers at 192.0.2.21").isNameless)
        XCTAssertEqual(HumanNaming.programTitle("IPNExtension"), "Tailscale")
    }
}
