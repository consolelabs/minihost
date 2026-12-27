import Foundation
@testable import MiniHostCore
import XCTest

private final class RecordingRunner: CommandRunning, @unchecked Sendable {
    struct Call: Equatable {
        let executable: String
        let args: [String]
        let timeout: TimeInterval
    }

    private let lock = NSLock()
    var calls: [Call] = []
    var handler: (String, [String], TimeInterval) -> CommandOutput

    init(handler: @escaping (String, [String], TimeInterval) -> CommandOutput = { _, _, _ in
        CommandOutput(exitCode: 0, stdout: "", stderr: "")
    }) {
        self.handler = handler
    }

    func run(_ executable: String, args: [String], home: String, timeout: TimeInterval) -> CommandOutput {
        lock.lock()
        calls.append(Call(executable: executable, args: args, timeout: timeout))
        lock.unlock()
        return handler(executable, args, timeout)
    }

    func recordedCalls() -> [Call] {
        lock.lock()
        defer { lock.unlock() }
        return calls
    }
}

final class MiniHostCoreTests: XCTestCase {
    private func fixturesURL() throws -> URL {
        try XCTUnwrap(Bundle.module.url(forResource: "Fixtures", withExtension: nil))
    }

    private func fixtureText(_ name: String) throws -> String {
        let url = try fixturesURL().appendingPathComponent(name)
        return try String(contentsOf: url, encoding: .utf8)
    }

    private func makeTempDir(_ prefix: String) throws -> URL {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("\(prefix)-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    func testDecodeRecordedFixtures() throws {
        let decoder = JSONDecoder()

        let status = try decoder.decode(CLIStatusSnapshot.self, from: Data(fixtureText("status.json").utf8))
        XCTAssertEqual(status.host, "mini-noa")
        XCTAssertEqual(status.status, "red")
        XCTAssertEqual(status.disks.count, 5)
        XCTAssertEqual(status.tailnet.count, 2)
        XCTAssertEqual(status.pendingScripts.map(\.name), ["caddy-apply.sh"])
        XCTAssertTrue(status.groups.flatMap(\.rows).contains(where: \.isProblem))

        let doctor = try decoder.decode(CLIDoctorReport.self, from: Data(fixtureText("doctor.json").utf8))
        XCTAssertFalse(doctor.findings.isEmpty)
        XCTAssertEqual(doctor.summary.warn, doctor.findings.filter { $0.status == "warn" }.count)

        let doctorLI = try decoder.decode(CLIDoctorReport.self, from: Data(fixtureText("doctor-login-items.json").utf8))
        XCTAssertTrue(doctorLI.findings.contains { $0.name == "login-items" })

        let topo = try decoder.decode(CLITopologyReport.self, from: Data(fixtureText("topology.json").utf8))
        let net = try XCTUnwrap(topo.network)
        XCTAssertEqual(net.wan.publicIP, "203.0.113.42")
        XCTAssertEqual(net.mesh.nodes.count, 5)
        XCTAssertFalse(net.tunnels.isEmpty)
        XCTAssertFalse(net.tailscalePeers.isEmpty)

        let devices = try decoder.decode(CLIDeviceListReport.self, from: Data(fixtureText("device-list.json").utf8))
        XCTAssertEqual(devices.devices.map(\.id), ["mini", "air", "build-mini"])
        XCTAssertEqual(devices.isolationRules.first?.status, "ok")

        let plan = try decoder.decode(CLIPlanReport.self, from: Data(fixtureText("plan.json").utf8))
        XCTAssertEqual(plan.steps.first?.privilege, "human_gate")

        let applyDry = try decoder.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run.json").utf8))
        XCTAssertEqual(applyDry.humanGate?.code, "human_gate_required")

        let applyOK = try decoder.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run-ok.json").utf8))
        XCTAssertNil(applyOK.humanGate)
        XCTAssertEqual(applyOK.steps.count, 1)

        let rbDry = try decoder.decode(CLIRollbackResult.self, from: Data(fixtureText("rollback-dry-run.json").utf8))
        XCTAssertTrue(rbDry.dryRun)
        XCTAssertEqual(rbDry.reverted, ["s1"])
    }

    func testFakeCLISubprocessFlow() throws {
        let dir = try makeTempDir("mh-fake-cli")
        defer { try? FileManager.default.removeItem(at: dir) }

        let fixDir = try fixturesURL().path
        let argvLog = dir.appendingPathComponent("argv.log")
        let fakeBin = dir.appendingPathComponent("minihost-fake")
        let script = """
        #!/bin/bash
        printf '%s\\n' "$*" >> "\(argvLog.path)"
        verb="$1"
        sub="$2"
        case "$verb" in
          status) cat "\(fixDir)/status.json"; exit 1 ;;
          doctor)
            if [[ "$*" == *"--login-items"* ]]; then
              cat "\(fixDir)/doctor-login-items.json"; exit 1
            fi
            cat "\(fixDir)/doctor.json"; exit 1 ;;
          topology) cat "\(fixDir)/topology.json"; exit 1 ;;
          device)
            if [ "$sub" = "list" ]; then cat "\(fixDir)/device-list.json"; exit 0; fi
            echo "unexpected device verb" >&2; exit 2 ;;
          plan) cat "\(fixDir)/plan.json"; exit 1 ;;
          apply)
            if [[ "$*" == *"--dry-run"* ]]; then cat "\(fixDir)/apply-dry-run.json"; exit 5; fi
            echo "mutating apply forbidden" >&2; exit 9 ;;
          rollback)
            if [[ "$*" == *"--dry-run"* ]]; then cat "\(fixDir)/rollback-dry-run.json"; exit 0; fi
            echo "mutating rollback forbidden" >&2; exit 9 ;;
          *) echo "unknown verb: $verb" >&2; exit 2 ;;
        esac
        """
        try script.write(to: fakeBin, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: fakeBin.path)

        let client = MinihostCLIClient(binaryPath: fakeBin.path, configPath: "/tmp/minihost.toml", home: dir.path)

        let st = try client.fetchStatus().get()
        XCTAssertEqual(st.exitCode, 1)
        XCTAssertEqual(st.value.host, "mini-noa")

        let doc = try client.fetchDoctor().get()
        XCTAssertEqual(doc.exitCode, 1)
        XCTAssertTrue(try String(contentsOf: argvLog, encoding: .utf8).contains("doctor --no-sudo --json --timeout 11s"))

        let docLI = try client.fetchDoctor(loginItems: true).get()
        XCTAssertTrue(docLI.value.findings.contains { $0.name == "login-items" })

        let topo = try client.fetchTopology().get()
        XCTAssertEqual(topo.exitCode, 1)
        XCTAssertEqual(topo.value.network?.wan.publicIP, "203.0.113.42")

        let dev = try client.fetchDevices(live: true).get()
        XCTAssertEqual(dev.exitCode, 0)
        XCTAssertEqual(dev.value.devices.count, 3)

        let plan = try client.fetchPlan().get()
        XCTAssertEqual(plan.exitCode, 1)

        let applyPreview = try client.previewApply().get()
        XCTAssertEqual(applyPreview.exitCode, 5)
        XCTAssertNotNil(applyPreview.value.humanGate)

        let rbPreview = try client.previewRollbackLatest().get()
        XCTAssertEqual(rbPreview.exitCode, 0)
        XCTAssertTrue(rbPreview.value.dryRun)

        let logged = try String(contentsOf: argvLog, encoding: .utf8)
        XCTAssertFalse(logged.contains("--apply"), "read/preview verbs must never pass --apply: \(logged)")
        XCTAssertTrue(logged.contains("--config /tmp/minihost.toml"))
        XCTAssertTrue(logged.contains("--timeout "))
    }

    func testChildCommandTimeoutKillsHungProcess() {
        let runner = SystemProcessRunner()
        let start = Date()
        let out = runner.run("/bin/sleep", args: ["30"], home: NSTemporaryDirectory(), timeout: 0.3)
        let elapsed = Date().timeIntervalSince(start)
        XCTAssertTrue(out.timedOut)
        XCTAssertEqual(out.exitCode, 124)
        XCTAssertLessThan(elapsed, 2.5)
    }

    private func shell(_ script: String, timeout: TimeInterval = 10) -> CommandOutput {
        SystemProcessRunner().run("/bin/sh", args: ["-c", script], home: NSTemporaryDirectory(), timeout: timeout)
    }

    func testTextThatComesAfterTheExitIsRead() {
        let out = shell("(sleep 1.5; echo late) & exit 3")
        XCTAssertEqual(out.stdout, "late\n")
        XCTAssertEqual(out.exitCode, 3)
        XCTAssertFalse(out.timedOut)
    }

    func testMoreTextThanAPipeHoldsIsRead() {
        let out = shell("head -c 400000 /dev/zero | tr '\\0' x; head -c 300000 /dev/zero | tr '\\0' y >&2")
        XCTAssertEqual(out.stdout.count, 400_000)
        XCTAssertEqual(out.stderr.count, 300_000)
        XCTAssertEqual(out.exitCode, 0)
    }

    /// A slow Mac may need seconds just to start the shell, so a try that was too late gets twice the time.
    /// Two timeouts in a row take twice the timeout or more, so then every try is too late.
    func testAPipeLeftOpenEndsAtTheOneTimeout() throws {
        #if !os(macOS)
        throw XCTSkip("Foundation on Linux reports the exit of a command only after its background children end too, so this ends as a timeout, 1.5 s later.")
        #else
        var tries: [String] = []
        for timeout in [1.0, 2, 4, 8] {
            let start = Date()
            let out = shell("echo now; sleep 20 & exit 0", timeout: timeout)
            let took = Date().timeIntervalSince(start)
            if out.stdout == "now\n", out.exitCode == 0, !out.timedOut, took < 1.9 * timeout { return }
            tries.append("timeout \(timeout): \(took) seconds, exit \(out.exitCode), text \(out.stdout.debugDescription)")
        }
        XCTFail(tries.joined(separator: "; "))
        #endif
    }

    #if !os(macOS)
    /// macOS uses its own function for this.
    func testTheHomeFolderIsATilde() {
        for (path, text) in [("/home/noa", "~"), ("/home/noa/.config/minihost", "~/.config/minihost"), ("/home/noah/a", "/home/noah/a"), ("/etc", "/etc")] { // private-data: allow a made-up home that only starts like the first
            XCTAssertEqual(CLIVersionReport.withTilde(path, home: "/home/noa"), text)
        }
    }
    #endif

    /// Six reads at once on a Mac with few cores: the readers must not need a thread from the shared pool.
    func testManyCommandsAtOnceKeepTheirText() async {
        let count = ProcessInfo.processInfo.activeProcessorCount * 2
        let texts = await withTaskGroup(of: String.self) { group in
            for _ in 0 ..< count { group.addTask(priority: .utility) { self.shell("sleep 0.2; echo ok").stdout } }
            return await group.reduce(into: [String]()) { $0.append($1) }
        }
        XCTAssertEqual(texts, Array(repeating: "ok\n", count: count))
    }

    func testPasswordScriptRealpathValidation() throws {
        let root = try makeTempDir("mh-pending")
        defer { try? FileManager.default.removeItem(at: root) }

        let allowed = root.appendingPathComponent("minihost-root")
        let outside = root.appendingPathComponent("outside")
        try FileManager.default.createDirectory(at: allowed, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: outside, withIntermediateDirectories: true)

        let validScript = allowed.appendingPathComponent("caddy-apply.sh")
        let doneScript = allowed.appendingPathComponent("done-apply.sh")
        let doneMarker = allowed.appendingPathComponent("done-apply.sh.done")
        let txtFile = allowed.appendingPathComponent("notes.txt")
        let dirSh = allowed.appendingPathComponent("folder.sh")
        let outsideScript = outside.appendingPathComponent("escape.sh")
        let escapeLink = allowed.appendingPathComponent("link-out.sh")

        FileManager.default.createFile(atPath: validScript.path, contents: Data("#!/bin/bash\n".utf8))
        FileManager.default.createFile(atPath: doneScript.path, contents: Data("#!/bin/bash\n".utf8))
        FileManager.default.createFile(atPath: doneMarker.path, contents: Data())
        FileManager.default.createFile(atPath: txtFile.path, contents: Data())
        FileManager.default.createFile(atPath: outsideScript.path, contents: Data("#!/bin/bash\n".utf8))
        try FileManager.default.createDirectory(at: dirSh, withIntermediateDirectories: true)
        try FileManager.default.createSymbolicLink(atPath: escapeLink.path, withDestinationPath: outsideScript.path)

        let runner = RecordingRunner()
        let okRes = HostActions.openPasswordScript(scriptPath: validScript.path, allowedDir: allowed.path, home: root.path, runner: runner)
        let resolved = try okRes.get()
        XCTAssertTrue(resolved.hasSuffix("/minihost-root/caddy-apply.sh"))
        XCTAssertEqual(runner.recordedCalls().count, 1)
        XCTAssertEqual(runner.recordedCalls().first?.executable, "/usr/bin/osascript")
        XCTAssertFalse((runner.recordedCalls().first?.args.joined(separator: " ") ?? "").contains("sudo"))

        let refusedPaths = [
            escapeLink.path,
            allowed.appendingPathComponent("../outside/escape.sh").path,
            outsideScript.path,
            dirSh.path,
            txtFile.path,
            doneScript.path,
            allowed.appendingPathComponent("missing.sh").path,
            "",
        ]
        let before = runner.recordedCalls().count
        for bad in refusedPaths {
            if case .success = HostActions.openPasswordScript(scriptPath: bad, allowedDir: allowed.path, home: root.path, runner: runner) {
                XCTFail("expected refusal for \(bad)")
            }
        }
        XCTAssertEqual(runner.recordedCalls().count, before, "refused scripts must never invoke osascript")
    }

    func testRunAgainKickstartRefusalsAndAllow() throws {
        let dir = try makeTempDir("mh-agents")
        defer { try? FileManager.default.removeItem(at: dir) }
        let agentsDir = dir.appendingPathComponent("LaunchAgents")
        let outsideDir = dir.appendingPathComponent("outside")
        try FileManager.default.createDirectory(at: agentsDir, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: outsideDir, withIntermediateDirectories: true)

        let goodPlist = agentsDir.appendingPathComponent("com.noa.models.plist")
        let outsidePlist = outsideDir.appendingPathComponent("com.noa.escape.plist")
        let linkPlist = agentsDir.appendingPathComponent("com.noa.escape.plist")
        FileManager.default.createFile(atPath: goodPlist.path, contents: Data())
        FileManager.default.createFile(atPath: outsidePlist.path, contents: Data())
        try FileManager.default.createSymbolicLink(atPath: linkPlist.path, withDestinationPath: outsidePlist.path)

        func row(_ name: String, isRoot: Bool = false, isStage: Bool = false, canKickstart: Bool = true) -> CLIJobRow {
            CLIJobRow(
                id: "id:\(name)", name: name, domain: isRoot ? "system" : (isStage ? "stage" : "gui/501"),
                isStage: isStage, isRoot: isRoot, running: false, lastExitCode: 0, lastExitText: "0",
                logPath: nil, canKickstart: canKickstart, packaging: "app-starter"
            )
        }

        let runner = RecordingRunner()
        let refused: [CLIJobRow] = [
            row(""),
            row("com.noa.backup/photo-check"),
            row("../com.noa.models"),
            row("com.noa.models;id"),
            row("com.noa.models bad"),
            row(".hidden"),
            row("com.noa.models", isRoot: true, canKickstart: true),
            row("com.noa.models", isStage: true, canKickstart: true),
            row("com.noa.models", canKickstart: false),
            row("com.noa.missing"),
            row("com.noa.escape"),
        ]
        for bad in refused {
            if case .success = HostActions.kickstartUserJob(bad, userAgentsDir: agentsDir.path, home: dir.path, uid: 501, runner: runner) {
                XCTFail("expected kickstart refusal for \(bad.name) root=\(bad.isRoot) stage=\(bad.isStage) can=\(bad.canKickstart)")
            }
        }
        XCTAssertEqual(runner.recordedCalls().count, 0, "refused kickstarts must never invoke launchctl")

        try HostActions.kickstartUserJob(row("com.noa.models"), userAgentsDir: agentsDir.path, home: dir.path, uid: 501, runner: runner).get()
        XCTAssertEqual(runner.recordedCalls().count, 1)
        XCTAssertEqual(runner.recordedCalls().first?.executable, "/bin/launchctl")
        XCTAssertEqual(runner.recordedCalls().first?.args, ["kickstart", "-k", "gui/501/com.noa.models"])
    }

    // covers: C6
    func testApplyAndRollbackConfirmationGuards() throws {
        let dec = JSONDecoder()
        let gatePreview = try dec.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run.json").utf8))
        let okPreview = try dec.decode(CLIApplyResult.self, from: Data(fixtureText("apply-dry-run-ok.json").utf8))
        let applyDoneText = try fixtureText("apply-result.json")
        let rbPreview = try dec.decode(CLIRollbackResult.self, from: Data(fixtureText("rollback-dry-run.json").utf8))
        let rbDoneText = try fixtureText("rollback-result.json")

        let runner = RecordingRunner { _, args, _ in
            if args.first == "apply" {
                return CommandOutput(exitCode: 0, stdout: applyDoneText, stderr: "")
            }
            if args.first == "rollback" {
                return CommandOutput(exitCode: 0, stdout: rbDoneText, stderr: "")
            }
            return CommandOutput(exitCode: 2, stdout: "", stderr: "unexpected")
        }
        let client = MinihostCLIClient(binaryPath: "/fake/minihost", configPath: nil, home: NSTemporaryDirectory(), runner: runner)

        let emptySteps = CLIApplyResult(
            schemaVersion: 1, planID: "p-empty", host: "h", target: "all", dryRun: true,
            finalState: "idle", steps: [], applied: [], reverted: [], humanGate: nil, errorCode: nil, error: nil
        )
        let errPreview = CLIApplyResult(
            schemaVersion: 1, planID: "p-err", host: "h", target: "all", dryRun: true,
            finalState: "planned", steps: okPreview.steps, applied: [], reverted: [], humanGate: nil, errorCode: "apply_lock_held", error: "locked"
        )
        let rbGate = CLIRollbackResult(
            schemaVersion: 1, planID: "p-rb-gate", dryRun: true, finalState: "committed",
            reverted: [], humanGate: CLIHumanGate(code: "human_gate_required", reason: "caddy", command: nil), errorCode: "human_gate_required", error: "caddy"
        )

        let rbEmpty = CLIRollbackResult(
            schemaVersion: 1, planID: "p-rb-empty", dryRun: true, finalState: "rolled_back",
            reverted: [], steps: [], humanGate: nil, errorCode: nil, error: nil
        )
        let rbErr = CLIRollbackResult(
            schemaVersion: 1, planID: "p-rb-err", dryRun: true, finalState: "partial_failed",
            reverted: ["s1"], steps: nil, humanGate: nil, errorCode: "apply_lock_held", error: "locked"
        )

        if case .success = client.executeApply(confirmedPlanID: "wrong", preview: okPreview) { XCTFail("expected mismatch refusal") }
        if case .success = client.executeApply(confirmedPlanID: gatePreview.planID, preview: gatePreview) { XCTFail("expected gate refusal") }
        if case .success = client.executeApply(confirmedPlanID: emptySteps.planID, preview: emptySteps) { XCTFail("expected empty refusal") }
        if case .success = client.executeApply(confirmedPlanID: errPreview.planID, preview: errPreview) { XCTFail("expected error_code refusal") }
        if case .success = client.executeRollbackLatest(confirmedPlanID: "wrong", preview: rbPreview) { XCTFail("expected rb mismatch refusal") }
        if case .success = client.executeRollbackLatest(confirmedPlanID: rbGate.planID, preview: rbGate) { XCTFail("expected rb gate refusal") }
        if case .success = client.executeRollbackLatest(confirmedPlanID: rbEmpty.planID, preview: rbEmpty) { XCTFail("expected rb empty refusal") }
        if case .success = client.executeRollbackLatest(confirmedPlanID: rbErr.planID, preview: rbErr) { XCTFail("expected rb error_code refusal") }
        XCTAssertEqual(runner.recordedCalls().count, 0)

        let applied = try client.executeApply(confirmedPlanID: okPreview.planID, preview: okPreview, target: "jobs").get()
        XCTAssertEqual(applied.value.finalState, "committed")
        XCTAssertEqual(runner.recordedCalls().first?.args.prefix(6).map { $0 }, ["apply", "--apply", "--plan-id", okPreview.planID, "--target", "jobs"])

        let rb = try client.executeRollbackLatest(confirmedPlanID: rbPreview.planID, preview: rbPreview).get()
        XCTAssertEqual(rb.value.finalState, "rolled_back")
        XCTAssertEqual(runner.recordedCalls().last?.args.prefix(5).map { $0 }, ["rollback", "--latest", "--apply", "--plan-id", rbPreview.planID])
    }

    func testCopyCommandsLogRedactionAndBinaryResolution() {
        XCTAssertEqual(DeviceCopyCommands.addCommand("/Applications/Mini Host.app/x"), "'/Applications/Mini Host.app/x' device add --help", "it runs as it is, also when the path has a space")
        XCTAssertEqual(DeviceCopyCommands.removeCommand("/x"), "'/x' device remove --help")

        XCTAssertEqual(HostActions.redactSecrets("Authorization: Bearer abc.def.ghi"), "Authorization: [REDACTED]")
        for (line, want) in [
            ("password=noa-1234 next", "password[REDACTED] next"), ("db_password: \"noa 1\"", "db_password[REDACTED]"), ("AWS_SECRET_ACCESS_KEY=noa", "AWS_SECRET_ACCESS_KEY[REDACTED]"),
            ("postgres://noa:sea@db/x", "[REDACTED]db/x"), ("the password is wrong", "the password is wrong"), ("copied 12:30 files", "copied 12:30 files"),
            ("\"token\": \"abc def\" end", "\"token[REDACTED] end"), ("run --password noa1 now", "run [REDACTED] now"),
        ] { XCTAssertTrue(HostActions.redactSecrets(line).hasPrefix(want), "\(line): \(HostActions.redactSecrets(line))") }
        // The log is read when the card is drawn, so no line of 16 KB may take long.
        for part in ["a", "a.", "a:", "a://", "password ", "password=\"", "-- ", "A1"] {
            let start = Date()
            _ = HostActions.redactSecrets(String(repeating: part, count: 16_000 / part.count))
            XCTAssertLessThan(Date().timeIntervalSince(start), 0.3, part)
        }
        XCTAssertEqual(HostActions.redactSecrets("token=ghp_1234567890abcdef"), "token=[REDACTED]")
        XCTAssertEqual(HostActions.readRedactedLogTail(path: "/etc/watchkeeper/foo-heartbeat-url"), ["[protected path hidden]"])

        let path = MinihostCLIClient.resolveBinaryPath(
            environment: ["MINIHOST_CLI_PATH": "/custom/minihost"],
            bundleURL: nil, executablePath: nil, home: "/Users/noa", isExecutable: { _ in false }
        )
        XCTAssertEqual(path, "/custom/minihost")
    }

    @MainActor
    func testHostPollLoopExitsWhenOwnerIsReleased() async {
        final class Owner { var ticks = 0 }
        let counter = SleepCounter()
        var owner: Owner? = Owner()
        let task = HostPollLoop.start(
            owner: owner!,
            intervalNanoseconds: 5_000_000,
            sleep: { _ in
                let n = counter.next()
                if n > 20 { return }
                try? await Task.sleep(nanoseconds: 5_000_000)
            },
            onTick: { target, _ in
                target.ticks += 1
            }
        )
        while (owner?.ticks ?? 0) < 2 && counter.value() < 20 {
            try? await Task.sleep(nanoseconds: 2_000_000)
        }
        XCTAssertGreaterThanOrEqual(owner?.ticks ?? 0, 2)
        owner = nil
        await task.value
        XCTAssertLessThan(counter.value(), 20, "poll loop must exit immediately when owner becomes nil")
    }

    func testHandoffPacketContainsPathOnlyNoLogContent() throws {
        let dir = try makeTempDir("mh-handoff")
        defer { try? FileManager.default.removeItem(at: dir) }
        let logURL = dir.appendingPathComponent("office.log")
        let fakeGH = "ghp_" + "ABCDEF1234567890", fakePass = "synth_pass_6789", fakeCookie = "sess_cookie_val_99"
        let fakeBody = "UNIQUE_LOG_LINE_NEVER_IN_PACKET\nCookie: session=\(fakeCookie)\npass" + "word=\(fakePass)\n\(fakeGH)\n"
        try fakeBody.write(to: logURL, atomically: true, encoding: .utf8)

        let parent = CLIJobRow(id: "user:com.noa.backup", name: "com.noa.backup", domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: 0, lastExitText: "0", logPath: logURL.path, canKickstart: true, packaging: "app-starter")
        let stage = CLIJobRow(id: "stage:com.noa.backup/photo-check", name: "com.noa.backup/photo-check", domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: nil, canKickstart: false, packaging: "stage", state: "failed")
        let packet = AgentHandoffPacket.build(
            forJob: stage, system: "Home backup", host: "mini-noa", allRows: [parent, stage],
            lastRun: "2026-12-22T00:34:39Z", nextRun: "2026-12-23T00:30:00Z", lastDurationSec: 8,
            timestamp: "2026-12-22T01:00:00Z"
        )
        for forbidden in ["UNIQUE_LOG_LINE_NEVER_IN_PACKET", fakeGH, fakePass, fakeCookie, "Cookie", "log_lines", "dropped_secret_lines"] {
            XCTAssertFalse(packet.jsonText.contains(forbidden), "unexpected log/secret content in packet: \(forbidden)")
        }
        let dec = try JSONDecoder().decode(AgentHandoffPayload.self, from: Data(packet.jsonText.utf8))
        XCTAssertEqual(dec.jobLabel, "com.noa.backup/photo-check")
        XCTAssertEqual(dec.system, "Home backup")
        XCTAssertEqual(dec.state, "failed")
        XCTAssertEqual(dec.lastExit, "1")
        XCTAssertEqual(dec.lastRun, "2026-12-22T00:34:39Z")
        XCTAssertEqual(dec.nextRun, "2026-12-23T00:30:00Z")
        XCTAssertEqual(dec.lastDurationSec, 8)
        XCTAssertEqual(dec.host, "mini-noa")
        XCTAssertEqual(dec.timestamp, "2026-12-22T01:00:00Z")
        XCTAssertEqual(dec.logPath, logURL.path)

        let prot = CLIJobRow(id: "user:sec", name: "com.noa.sec", domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: "/etc/watchkeeper/foo-heartbeat-url", canKickstart: true, packaging: "direct")
        XCTAssertNil(AgentHandoffPacket.build(forJob: prot, system: "Secrets", host: "mini", allRows: [prot]).payload.logPath)
    }

    func testAPacketIsWrittenForThisUserOnly() throws {
        XCTAssertEqual(AgentHandoff.resolveOrcaBinaryPath(environment: ["ORCA_CLI_COMMAND": "/custom/orca"], home: "/h", isExecutable: { _ in false }), "/custom/orca")
        XCTAssertEqual(AgentHandoff.resolveOrcaBinaryPath(environment: ["PATH": "/bin:/my/bin"], home: "/h", isExecutable: { $0 == "/my/bin/orca" }), "/my/bin/orca")
        XCTAssertEqual(AgentHandoff.resolveOrcaBinaryPath(environment: [:], home: "/h", isExecutable: { $0 == "/Applications/Orca.app/Contents/Resources/bin/orca" }), "/Applications/Orca.app/Contents/Resources/bin/orca")
        XCTAssertNil(AgentHandoff.resolveOrcaBinaryPath(environment: [:], home: "/h", isExecutable: { _ in false }))

        let dir = try makeTempDir("mh-packet")
        defer { try? FileManager.default.removeItem(at: dir) }
        let folder = dir.appendingPathComponent("handoff").path, name = AgentHandoff.packetName(now: Date(timeIntervalSince1970: 1_797_901_200), shortID: "id1")
        XCTAssertEqual(name, "20261222T010000Z-id1.json")
        for text in ["one", "two"] {
            let path = try AgentHandoff.writePacketAtomically(text, toDir: folder, name: name).get()
            XCTAssertEqual(try String(contentsOfFile: path, encoding: .utf8), text)
            XCTAssertEqual((try FileManager.default.attributesOfItem(atPath: path)[.posixPermissions] as? NSNumber)?.intValue, 0o600)
        }
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: folder), [name], "no temp file stays")
        XCTAssertEqual((try FileManager.default.attributesOfItem(atPath: folder)[.posixPermissions] as? NSNumber)?.intValue, 0o700)
        let runner = RecordingRunner { _, _, _ in CommandOutput(exitCode: 0, stdout: "queued", stderr: "") }
        XCTAssertNoThrow(try AgentHandoff.triggerAutomation("watch-1", environment: ["ORCA_CLI_COMMAND": "/fake/orca"], home: "/h", runner: runner).get())
        XCTAssertEqual(runner.recordedCalls().last?.args, ["automations", "run", "watch-1"])
    }
}

private final class SleepCounter: @unchecked Sendable {
    private let lock = NSLock()
    private var count = 0

    func next() -> Int {
        lock.lock()
        defer { lock.unlock() }
        count += 1
        return count
    }

    func value() -> Int {
        lock.lock()
        defer { lock.unlock() }
        return count
    }
}
