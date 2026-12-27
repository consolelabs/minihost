import AppKit
import Foundation
@testable import MiniHostApp
@testable import MiniHostCore
import SwiftUI
import XCTest

/// Hand to agent, from the card to the counts. Orca is always `HeldCLI`, so no test reaches a real agent.
@MainActor
final class IssueFlowTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_797_900_600)
    private func at(_ minutes: Double) -> Date { now.addingTimeInterval(minutes * 60) }
    private func iso(_ minutes: Double) -> String { ISO8601DateFormatter().string(from: at(minutes)) }

    private func job(_ name: String = "com.noa.a", _ state: String = "failed", run: Double = -10) -> CLIJobRow {
        let exit = state == "ok" ? 0 : 1
        return CLIJobRow(
            id: "stage:\(name)", name: name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: exit, lastExitText: "\(exit)", logPath: nil, canKickstart: false,
            packaging: "stage", state: state, lastRuns: [CLIJobRunRecord(start: iso(run), end: iso(run + 1), status: state, exitCode: exit, source: "mini-jobs")]
        )
    }

    private func snapshot(_ rows: [CLIJobRow], errors: [String] = [], load: Double = 1, read: Double = 0) -> CLIStatusSnapshot {
        CLIStatusSnapshot(
            schemaVersion: 1, checkedAt: iso(read), host: "mini", status: rows.contains { $0.resultState == .failed } ? "amber" : "green", coreCount: 14,
            metrics: CLISystemMetrics(load1: load, load5: 1, load15: 1, swapUsedMB: 0, swapTotalMB: 1), checks: CLIChecksResult(passes: ["a"], failures: []), disks: [], tailnet: [],
            groups: [CLISystemGroup(id: "g", title: "Workload clusters / Home backup", rows: rows)], pendingScripts: [], errors: errors
        )
    }

    private func store(_ cli: HeldCLI, _ rows: [CLIJobRow], home given: String? = nil) throws -> (HostStore, String) {
        let home = given ?? FileManager.default.temporaryDirectory.appendingPathComponent("mh-flow-\(UUID().uuidString)").path
        try FileManager.default.createDirectory(atPath: home, withIntermediateDirectories: true)
        setenv("ORCA_CLI_COMMAND", "/fake/orca", 1)
        addTeardownBlock {
            unsetenv("ORCA_CLI_COMMAND")
            cli.releaseAll()
            try? FileManager.default.removeItem(atPath: home)
        }
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: home, runner: cli), previewStatus: snapshot(rows))
        store.cliVersion = CLIVersionReport(schemaVersion: 2, version: "x", watchAutomation: "watch-1")
        store.fixedNow = now
        store.loadIssues()
        return (store, "\(home)/.local/state/minihost-app")
    }

    private func until(_ what: String, _ done: () -> Bool) async {
        for _ in 0 ..< 500 where !done() { try? await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertTrue(done(), what)
    }

    private func read(_ store: HostStore, _ cli: HeldCLI, _ nth: Int, _ status: CLIStatusSnapshot) async throws {
        store.refreshStatusOnly()
        await until("status \(nth)") { cli.count("status") == nth + 1 }
        cli.answer("status", nth: nth, String(decoding: try JSONEncoder().encode(status), as: UTF8.self))
        await until("the end of status \(nth)") { !store.isRefreshing }
    }

    private func files(_ folder: String) -> [String] { ((try? FileManager.default.contentsOfDirectory(atPath: folder)) ?? []).filter { $0.hasSuffix(".json") }.sorted() }
    private func row(_ store: HostStore) throws -> CLIJobRow { try XCTUnwrap(store.status?.groups.first?.rows.first) }
    private func card(_ store: HostStore) throws -> IssueCard? { store.issueCard(try row(store)) }

    func testNothingLeavesBeforeSend() throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        XCTAssertEqual(try card(store)?.buttons, [.hand])
        store.pressIssue(.request, try row(store))
        XCTAssertEqual(try card(store)?.title, "Let an agent fix this?")
        XCTAssertEqual(store.packetText(for: "stage:com.noa.a")?.contains("\"job_label\" : \"com.noa.a\""), true)
        XCTAssertEqual(store.packetText(for: "stage:com.noa.a")?.contains("first_packet"), false)
        store.pressIssue(.cancel, try row(store))
        XCTAssertEqual(try card(store)?.buttons, [.hand])
        XCTAssertEqual([files("\(dir)/handoff").count, cli.count("automations")], [0, 0])
    }

    /// The id of the automation is a setting of the host. Without it no button sends, and no call does either.
    func testAHostWithoutAnAutomationHasNoButtonThatSends() throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        store.cliVersion = CLIVersionReport(schemaVersion: 2, version: "x")
        XCTAssertEqual(try card(store)?.buttons, [.ask])
        store.pressIssue(.request, try row(store))
        store.sendIssue(try row(store))
        XCTAssertNil(store.issues.card)
        // The question here only gives a text, and the clipboard of the owner is not touched by a test.
        store.pasteboard = NSPasteboard(name: NSPasteboard.Name("mh-\(UUID().uuidString)"))
        store.askAgent(try row(store))
        XCTAssertEqual(try card(store)?.buttons.suffix(2), [.copyText, .cancel])
        let text = store.packetText(for: "stage:com.noa.a")
        XCTAssertEqual(text?.contains("Job: com.noa.a, in stage"), true)
        store.copyForAgent(try row(store))
        XCTAssertEqual(store.pasteboard.string(forType: .string), text, "what the card showed is what was copied")
        XCTAssertEqual(try card(store)?.buttons, [.ask])
        XCTAssertEqual([files("\(dir)/handoff").count, cli.count("automations")], [0, 0])
    }

    /// The file that `minihost follow` writes, from the folder to the menu.
    func testANoteOfAnAgentShowsInTheMenuAndOnTheCard() async throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("mh-note-\(UUID().uuidString)").path, folder = FollowNote.dir(home: home)
        let cli = HeldCLI(), (store, _) = try store(cli, [job()], home: home)
        XCTAssertEqual(store.attention.rows.first?.hint, "Nobody is on it yet")
        try FileManager.default.createDirectory(atPath: folder, withIntermediateDirectories: true)
        let sample = try String(contentsOf: Samples.folder.appendingPathComponent("follow-waits.json"), encoding: .utf8).replacingOccurrences(of: "com.noa.backup", with: "com.noa.a")
        try sample.write(toFile: "\(folder)/a.json", atomically: true, encoding: .utf8)
        try await read(store, cli, 0, snapshot([job()], read: 5))
        XCTAssertEqual(store.attention.rows.first?.hint, "Waits for you")
        XCTAssertEqual(store.attention.rows.first?.title.hasSuffix(": it may not read the disk"), true)
        XCTAssertEqual(try card(store)?.fixes.count, 3)
        XCTAssertEqual(try card(store)?.title, "It may not read the disk")
    }

    func testASentJobLeavesTheCountUntilItFailsAgain() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        XCTAssertEqual(store.menuPresentation.failingJobCount, 1)
        store.pressIssue(.request, try row(store))
        let text = store.packetText(for: "stage:com.noa.a")
        store.sendIssue(try row(store))
        store.sendIssue(try row(store))
        XCTAssertEqual(try card(store)?.buttons, [.sending, .cancel])
        let saved = try String(contentsOfFile: "\(dir)/issues.json", encoding: .utf8)
        XCTAssertTrue(saved.contains("\"sending\""), "the entry is on the disk before Orca starts")
        await until("the send") { cli.count("automations", "run") == 1 }
        let packet = try XCTUnwrap(files("\(dir)/handoff").first)
        XCTAssertEqual(try String(contentsOfFile: "\(dir)/handoff/\(packet)", encoding: .utf8), text, "what the card showed is what was sent")
        cli.answer("automations", nth: 0, "")
        await until("with the agent") { store.issues.state("stage:com.noa.a") == .withAgent }
        XCTAssertEqual(cli.count("automations"), 1, "two clicks are one send")
        XCTAssertEqual(try card(store)?.title.hasPrefix("Sent at"), true)
        let menu = store.menuPresentation
        XCTAssertEqual([menu.failingJobCount, store.problemCount], [0, 0])
        XCTAssertFalse(menu.hasAlert, "the CLI is amber only for this job")
        XCTAssertEqual([store.attention.working, store.attention.count], [1, 0], "the ring of the menu has it, the number does not")
        XCTAssertEqual(menu.statusHeadline, "1 job with the agent · 1 checks pass")
        XCTAssertFalse(menu.health.isHealthy, "never All healthy")

        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        try FileManager.default.moveItem(atPath: "\(dir)/handoff/\(packet)", toPath: "\(dir)/handoff/taken/\(packet)")
        try await read(store, cli, 0, snapshot([job()]))
        XCTAssertEqual(try card(store)?.title.hasPrefix("The agent has it since"), true)
        store.fixedNow = at(30)
        try await read(store, cli, 1, snapshot([job(run: 20)]))
        XCTAssertEqual(try card(store)?.title.hasPrefix("It failed again at"), true)
        XCTAssertEqual(store.menuPresentation.failingJobCount, 1)

        store.pressIssue(.request, try row(store))
        let second = try JSONDecoder().decode(AgentHandoffPayload.self, from: Data(XCTUnwrap(store.packetText(for: "stage:com.noa.a")).utf8))
        XCTAssertEqual([second.firstPacket, second.firstSentAt], [packet, iso(0)])
        XCTAssertEqual(second.tries, 2)
        store.sendIssue(try row(store))
        await until("the second send") { cli.count("automations", "run") == 2 }
        cli.answer("automations", nth: 1, exit: 1, "")
        await until("not sent") { store.issues.state("stage:com.noa.a") == .notSent }
        XCTAssertEqual(files("\(dir)/handoff").count, 1)
        store.pressIssue(.cancel, try row(store))
        XCTAssertEqual(store.issues.state("stage:com.noa.a"), .failedAgain)
        XCTAssertEqual([files("\(dir)/handoff").count, files("\(dir)/handoff/taken").count], [0, 1], "only the packet that was not sent goes")
        store.fixedNow = at(60)
        try await read(store, cli, 2, snapshot([job("com.noa.a", "ok", run: 50)], read: 60))
        XCTAssertEqual(try card(store)?.title.hasPrefix("Fixed at"), true)
        XCTAssertEqual(store.menuPresentation.statusHeadline, "All 1 checks pass")
    }

    func testAFailedSendSaysWhyAndSendsTheSameFileAgain() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        store.pressIssue(.request, try row(store))
        store.sendIssue(try row(store))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { store.issues.state("stage:com.noa.a") == .notSent }
        XCTAssertEqual(try card(store)?.errorLine, "orca exited 1")
        XCTAssertEqual(try card(store)?.buttons, [.tryAgain, .cancel])
        XCTAssertFalse(try String(contentsOfFile: "\(dir)/issues.json", encoding: .utf8).contains("orca exited"), "no words of Orca are saved")
        let first = files("\(dir)/handoff")
        try await read(store, cli, 0, snapshot([job(run: 5)]))
        XCTAssertTrue(try String(contentsOfFile: "\(dir)/handoff/\(XCTUnwrap(first.first))", encoding: .utf8).contains(iso(5)), "the packet has the newest run")
        store.sendIssue(try row(store))
        await until("the second try") { cli.count("automations") == 2 }
        XCTAssertEqual(files("\(dir)/handoff"), first)
        cli.answer("automations", nth: 1, "")
        await until("with the agent") { store.issues.state("stage:com.noa.a") == .withAgent }
    }

    private func row(_ store: HostStore, _ name: String) throws -> CLIJobRow { try XCTUnwrap(store.status?.groups.first?.rows.first { $0.name == name }) }

    func testTwoStepsAreOneSendAndEachHasItsOwnNews() async throws {
        let cli = HeldCLI(), names = ["com.noa.a/one", "com.noa.a/two"], (store, dir) = try store(cli, names.map { job($0) })
        store.pressIssue(.request, try row(store, names[1]))
        XCTAssertEqual(store.issueCard(try row(store, names[1]))?.title, "Send both to the agent?")
        XCTAssertEqual(store.issueCard(try row(store, names[1]))?.group?.jobs.count, 2)
        let text = try XCTUnwrap(store.packetText(for: "stage:\(names[1])"))
        store.sendIssue(try row(store, names[1]))
        store.sendIssue(try row(store, names[0]))
        await until("the send") { cli.count("automations") == 1 }
        let file = try XCTUnwrap(files("\(dir)/handoff").first), sent = try payload(text)
        XCTAssertEqual(try String(contentsOfFile: "\(dir)/handoff/\(file)", encoding: .utf8), text)
        XCTAssertEqual([sent.jobLabel] + (sent.alsoFailed ?? []).map(\.jobLabel), names)
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { names.allSatisfy { store.issues.state("stage:\($0)") == .notSent } }
        store.sendIssue(try row(store, names[0]))
        await until("the second try") { cli.count("automations") == 2 }
        cli.answer("automations", nth: 1, "")
        await until("with the agent") { names.allSatisfy { store.issues.state("stage:\($0)") == .withAgent } }
        XCTAssertEqual(files("\(dir)/handoff"), [file], "one packet, also after a retry")
        store.fixedNow = at(30)
        try await read(store, cli, 0, snapshot([job(names[0], "ok", run: 20), job(names[1], run: 20)]))
        XCTAssertNil(try payload(String(contentsOfFile: "\(dir)/handoff/\(file)", encoding: .utf8)).alsoFailed, "the fixed step left the packet that nobody took")
        store.selectedJobID = "stage:\(names[0])"
        store.pressIssue(.request, try row(store, names[0]))
        XCTAssertEqual(store.selectedJobID, "stage:\(names[1])", "only the open one is asked about")
        XCTAssertEqual([cli.count("automations"), store.issues.cards.count], [2, 1])
    }

    func testAPacketIsWrittenAgainAfterAReadThatMissedAStep() async throws {
        for isClosed in [false, true] {
            let cli = HeldCLI(), names = ["com.noa.a/one", "com.noa.a/two"], (first, dir) = try store(cli, names.map { job($0) })
            first.pressIssue(.request, try row(first, names[0]))
            first.sendIssue(try row(first, names[0]))
            await until("the send") { cli.count("automations") == 1 }
            cli.answer("automations", nth: 0, "")
            await until("with the agent") { names.allSatisfy { first.issues.state("stage:\($0)") == .withAgent } }
            let file = "\(dir)/handoff/\(try XCTUnwrap(files("\(dir)/handoff").first))", worked = job(names[0], "ok", run: 20)
            first.fixedNow = at(30)
            try await read(first, cli, 0, snapshot([worked], errors: ["launchctl did not answer"]))
            XCTAssertEqual(try payload(String(contentsOfFile: file, encoding: .utf8)).jobLabel, names[0], "nobody read the other step")
            var reader = first
            if isClosed {
                // The app ends here, before the packet is written again. The kernel would free the lock.
                try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
                reader = try store(cli, [worked], home: first.client.home).0
                reader.fixedNow = at(31)
            }
            try await read(reader, cli, 1, snapshot([worked, job(names[1])]))
            let packet = try payload(String(contentsOfFile: file, encoding: .utf8))
            XCTAssertEqual(packet.jobLabel, names[1])
            XCTAssertNil(packet.alsoFailed)
        }
    }

    func testAStepThatFailsAgainDuringTheSendIsNotInTheNextTry() async throws {
        let cli = HeldCLI(), names = ["com.noa.a/one", "com.noa.a/two"], (store, dir) = try store(cli, names.map { job($0) })
        store.pressIssue(.request, try row(store, names[0]))
        store.sendIssue(try row(store, names[0]))
        await until("the send") { cli.count("automations") == 1 }
        store.fixedNow = at(6)
        try await read(store, cli, 0, snapshot([job(names[0], run: 5), job(names[1])]))
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { store.issues.state("stage:\(names[1])") == .notSent }
        XCTAssertEqual(store.issues.state("stage:\(names[0])"), .none)
        store.sendIssue(try row(store, names[1]))
        await until("the second try") { cli.count("automations") == 2 }
        let packet = try payload(String(contentsOfFile: "\(dir)/handoff/\(XCTUnwrap(files("\(dir)/handoff").first))", encoding: .utf8))
        XCTAssertEqual(packet.jobLabel, names[1])
        XCTAssertNil(packet.alsoFailed)
        XCTAssertEqual(try store.issueCard(row(store, names[0]))?.buttons.first, .hand)
    }

    func testTheLogsOfACardAreLookedAtOncePerRead() async throws {
        let log = FileManager.default.temporaryDirectory.appendingPathComponent("mh-log-\(UUID().uuidString).log").path
        try Data("line\n".utf8).write(to: URL(fileURLWithPath: log))
        addTeardownBlock { try? FileManager.default.removeItem(atPath: log) }
        let steps = ["one", "two"].map { CLIJobRow(id: "stage:com.noa.a/\($0)", name: "com.noa.a/\($0)", domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: log, canKickstart: false, packaging: "stage", state: "failed", lastRuns: nil) }
        let cli = HeldCLI(), (store, _) = try store(cli, steps)
        XCTAssertEqual(store.logs(of: steps), [log], "two steps, one file")
        try FileManager.default.removeItem(atPath: log)
        XCTAssertEqual(store.logs(of: steps), [log], "a second draw does not look at the disk")
        XCTAssertEqual(store.logs(of: [steps[0]]), [], "another card does")
        XCTAssertEqual(store.logs(of: steps), [])
        try Data("line\n".utf8).write(to: URL(fileURLWithPath: log))
        try await read(store, cli, 0, snapshot(steps, read: 1))
        XCTAssertEqual(store.logs(of: steps), [log], "and so does the next read")
    }

    /// A card looks at every row, so a card for each row of a long list is slow.
    func testOnlyThePickedRowHasACard() throws {
        for count in [20, 200] {
            let names = (0 ..< count).map { "com.noa.a/step-\($0)" }, (store, _) = try store(HeldCLI(), names.map { job($0) })
            var asked: Set<String> = []
            store.selectedSection = .jobs
            store.selectedJobID = "stage:\(names[1])"
            let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1060, height: 720), styleMask: [.titled], backing: .buffered, defer: true)
            window.isReleasedWhenClosed = false
            window.contentView = NSHostingView(rootView: JobsView(store: store) { asked.insert($0.id); return store.issueCard($0) }.frame(width: 1060, height: 720))
            window.contentView?.layoutSubtreeIfNeeded()
            XCTAssertEqual(asked, ["stage:\(names[1])"])
        }
    }

    func testTryAgainSendsThePacketOfItsOwnJob() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job("com.noa.a"), job("com.noa.b")])
        store.pressIssue(.request, try row(store, "com.noa.b"))
        store.sendIssue(try row(store, "com.noa.b"))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { store.issues.state("stage:com.noa.b") == .notSent }
        store.pressIssue(.request, try row(store, "com.noa.a"))
        let shown = store.packetText(for: "stage:com.noa.a")
        store.sendIssue(try row(store, "com.noa.b"))
        XCTAssertEqual(store.issues.state("stage:com.noa.a"), .asking, "the card of the other job stays open")
        await until("the second try") { cli.count("automations") == 2 }
        let name = try XCTUnwrap(files("\(dir)/handoff").first)
        let sent = try JSONDecoder().decode(AgentHandoffPayload.self, from: Data(contentsOf: URL(fileURLWithPath: "\(dir)/handoff/\(name)")))
        XCTAssertEqual(sent.jobLabel, "com.noa.b")
        cli.answer("automations", nth: 1, "")
        await until("with the agent") { store.issues.state("stage:com.noa.b") == .withAgent }
        XCTAssertNotNil(shown)
        XCTAssertEqual(store.packetText(for: "stage:com.noa.a"), shown, "the answer for one job leaves the text of the other")
    }

    func testASecondSendWaitsForTheAnswerOfTheFirst() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job("com.noa.a"), job("com.noa.b")])
        for name in ["com.noa.a", "com.noa.b"] {
            store.pressIssue(.request, try row(store, name))
            store.sendIssue(try row(store, name))
        }
        await until("the first send") { cli.count("automations") == 1 }
        try await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertEqual([cli.count("automations"), files("\(dir)/handoff").count], [1, 1], "the second packet is not written yet")
        XCTAssertEqual(store.issueCard(try row(store, "com.noa.b"))?.buttons, [.sending, .cancel])
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("the second send") { cli.count("automations") == 2 }
        XCTAssertEqual(store.issues.state("stage:com.noa.a"), .notSent)
        XCTAssertEqual(files("\(dir)/handoff").count, 2)
        cli.answer("automations", nth: 1, "")
        await until("with the agent") { store.issues.state("stage:com.noa.b") == .withAgent }
    }

    func testASendThatWaitsIsNeverSentWhenTheAppEnds() async throws {
        let cli = HeldCLI(), (first, dir) = try store(cli, [job("com.noa.a"), job("com.noa.b")])
        for name in ["com.noa.a", "com.noa.b"] {
            first.pressIssue(.request, try row(first, name))
            first.sendIssue(try row(first, name))
        }
        await until("the first send") { cli.count("automations") == 1 }
        // The app ends here. The kernel would free the lock.
        try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
        let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
        let (second, _) = try store(cli, [job("com.noa.a"), job("com.noa.b")], home: home)
        XCTAssertEqual(second.issues.state("stage:com.noa.a"), .notSure)
        XCTAssertEqual(second.issues.state("stage:com.noa.b"), .notSent, "its packet was never written")
        XCTAssertEqual(second.issueCard(try row(second, "com.noa.b"))?.buttons, [.tryAgain, .cancel])
        // The old copy still lives in this test. It has no lock any more, so its answer starts nothing.
        cli.answer("automations", nth: 0, "")
        await until("the old copy stops") { first.issues.state("stage:com.noa.b") == .notSent }
        XCTAssertEqual([cli.count("automations"), files("\(dir)/handoff").count], [1, 1])
        XCTAssertEqual(first.issuesNote, IssueFile.otherCopyText)
    }

    func testASendThatWaitsStartsNothingWhenTheFirstRunTookItsPacket() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job("com.noa.a"), job("com.noa.b")])
        store.pressIssue(.request, try row(store, "com.noa.b"))
        store.sendIssue(try row(store, "com.noa.b"))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { store.issues.state("stage:com.noa.b") == .notSent }
        let packet = try XCTUnwrap(files("\(dir)/handoff").first)
        store.pressIssue(.request, try row(store, "com.noa.a"))
        store.sendIssue(try row(store, "com.noa.a"))
        store.sendIssue(try row(store, "com.noa.b"))
        await until("the send of the other job") { cli.count("automations") == 2 }
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        try FileManager.default.moveItem(atPath: "\(dir)/handoff/\(packet)", toPath: "\(dir)/handoff/taken/\(packet)")
        cli.answer("automations", nth: 1, "")
        await until("with the agent") { store.issues.state("stage:com.noa.b") == .withAgent }
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertEqual(cli.count("automations"), 2)
        XCTAssertFalse(files("\(dir)/handoff").contains(packet))
    }

    func testTryAgainStartsNothingWhenBotWatchHasThePacket() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        store.pressIssue(.request, try row(store))
        store.sendIssue(try row(store))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { store.issues.state("stage:com.noa.a") == .notSent }
        let name = try XCTUnwrap(files("\(dir)/handoff").first)
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        try FileManager.default.moveItem(atPath: "\(dir)/handoff/\(name)", toPath: "\(dir)/handoff/taken/\(name)")
        store.sendIssue(try row(store))
        await until("with the agent") { store.issues.state("stage:com.noa.a") == .withAgent }
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertEqual(cli.count("automations"), 1)
        XCTAssertEqual(files("\(dir)/handoff"), [], "it is not written a second time")
        XCTAssertTrue(try String(contentsOfFile: "\(dir)/issues.json", encoding: .utf8).contains("\"with_agent\""))
    }

    func testARestartOfTheAppKeepsTheEntry() async throws {
        let cli = HeldCLI(), (first, dir) = try store(cli, [job()])
        first.pressIssue(.request, try row(first))
        first.sendIssue(try row(first))
        await until("the send") { cli.count("automations") == 1 }
        // The app ends here, before Orca answers. The kernel would free the lock.
        try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
        let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
        let (second, _) = try store(cli, [job()], home: home)
        XCTAssertEqual(second.issues.state("stage:com.noa.a"), .notSure)
        try await read(second, cli, 0, snapshot([job()]))
        XCTAssertEqual(try card(second)?.buttons, [.openOrca, .close], "nothing sends it twice")
        second.pressIssue(.cancel, try row(second))
        XCTAssertEqual(try row(second).lastRunState, .notSure)
        XCTAssertEqual(second.menuPresentation.statusHeadline, "1 job without news · 1 checks pass")
        XCTAssertTrue(second.menuPresentation.hasAlert)
    }

    func testASecondCopyOfTheAppSendsNothing() async throws {
        let cli = HeldCLI(), (first, dir) = try store(cli, [job()])
        let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
        let (second, _) = try store(cli, [job()], home: home)
        XCTAssertEqual(second.issuesNote?.hasPrefix("Another copy of Mini Host is open"), true)
        first.pressIssue(.request, try row(first))
        first.sendIssue(try row(first))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, "")
        await until("with the agent") { first.issues.state("stage:com.noa.a") == .withAgent }
        let saved = try String(contentsOfFile: "\(dir)/issues.json", encoding: .utf8)
        second.pressIssue(.request, try row(second))
        second.sendIssue(try row(second))
        XCTAssertEqual(second.issues.state("stage:com.noa.a"), .none, "the button is off, and does nothing")
        XCTAssertEqual(second.sendBlock, IssueFile.otherCopyText)
        XCTAssertNil(first.sendBlock)
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertEqual(cli.count("automations"), 1)
        XCTAssertEqual(try String(contentsOfFile: "\(dir)/issues.json", encoding: .utf8), saved)
        try await read(second, cli, 0, snapshot([job()]))
        XCTAssertEqual(second.issues.state("stage:com.noa.a"), .withAgent, "it shows what the first copy saved")
    }

    func testACopyThatLosesTheLockStopsAndSaysSo() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        XCTAssertNil(store.issuesNote)
        try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
        let other = try IssueFile(dir: dir).hold().get()
        store.pressIssue(.request, try row(store))
        store.sendIssue(try row(store))
        XCTAssertEqual(store.issuesNote, IssueFile.otherCopyText)
        XCTAssertEqual(try card(store)?.errorLine, "another copy of Mini Host is open")
        XCTAssertEqual(files("\(dir)/handoff"), [])
        XCTAssertEqual(store.sendBlock, IssueFile.otherCopyText)
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertEqual(cli.count("automations"), 0)
        withExtendedLifetime(other) {}
    }

    func testTheCardSaysWhenARunEndedCloseToSend() throws {
        let row = job("com.noa.a", "ok")
        func card(_ state: IssueState, taken: Bool = true, unsure: Bool = false, unclear: Bool = true) throws -> IssueCard {
            let fields: [String: Any] = ["job": row.id, "state": state.rawValue, "state_at": iso(0), "sent_at": iso(-5), "failed_at": iso(-60), "packet": "a.json", "taken": taken, "unsure": unsure, "try": 1, "first_taken": false, "older_packets": [String](), "mark": [String: Any]()]
            let decoder = JSONDecoder()
            decoder.dateDecodingStrategy = .iso8601
            var entry = try decoder.decode(IssueEntry.self, from: JSONSerialization.data(withJSONObject: fields))
            entry.unclearRun = unclear ? at(-6) : nil
            return try XCTUnwrap(IssueCard.of(row, in: IssueBook(drawing: [entry]), now: now))
        }
        let words = "close to Send. Nobody can say which came first, so this card waits for the next run."
        for one in [try card(.withAgent), try card(.withAgent, taken: false), try card(.noNews), try card(.noNews, unsure: true)] {
            XCTAssertTrue(one.text.hasSuffix(words), one.text)
            XCTAssertEqual(one.steps.first?.text, "Worked near Send")
        }
        XCTAssertEqual(try card(.noNews).title, "No clear news for 4 hours")
        XCTAssertEqual(try card(.noNews, unclear: false).title, "No news for 4 hours")
        XCTAssertFalse(try card(.noNews, unclear: false).text.contains("close to Send"))
    }

    func testNothingIsSentWhenTheNotesCannotBeSaved() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        store.pressIssue(.request, try row(store))
        try FileManager.default.removeItem(atPath: dir)
        try "a file in place of the folder".write(toFile: dir, atomically: true, encoding: .utf8)
        store.sendIssue(try row(store))
        XCTAssertEqual(store.issues.state("stage:com.noa.a"), .notSent)
        XCTAssertNotNil(store.issuesNote)
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertEqual(cli.count("automations"), 0)
    }

    func testLostNotesComeBackAsOpen() async throws {
        let cli = HeldCLI(), home = FileManager.default.temporaryDirectory.appendingPathComponent("mh-lost-\(UUID().uuidString)").path, dir = "\(home)/.local/state/minihost-app"
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        try "damaged".write(toFile: "\(dir)/issues.json", atomically: true, encoding: .utf8)
        try AgentHandoffPacket.build(forJob: job(), system: "s", host: "h", allRows: []).jsonText.write(toFile: "\(dir)/handoff/taken/20261222T005000Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        let (store, _) = try store(cli, [job()], home: home)
        XCTAssertFalse(FileManager.default.fileExists(atPath: "\(dir)/issues.json"), "an empty file here would hide the loss when the app ends now")
        XCTAssertEqual(store.issuesNote?.hasPrefix("Mini Host lost its notes"), true)
        try await read(store, cli, 0, snapshot([job()]))
        XCTAssertEqual(store.issues.state("stage:com.noa.a"), .noNews)
        XCTAssertEqual(try row(store).lastRunState, .noNews)
    }

    func testALostPacketWaitsForAWholeRead() async throws {
        let cli = HeldCLI(), home = FileManager.default.temporaryDirectory.appendingPathComponent("mh-wait-\(UUID().uuidString)").path, dir = "\(home)/.local/state/minihost-app"
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        try "damaged".write(toFile: "\(dir)/issues.json", atomically: true, encoding: .utf8)
        for (index, name) in ["com.noa.a", "com.noa.gone-job"].enumerated() {
            try AgentHandoffPacket.build(forJob: job(name), system: "s", host: "h", allRows: []).jsonText.write(toFile: "\(dir)/handoff/taken/20261222T00500\(index)Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        }
        let (store, _) = try store(cli, [job("com.noa.c")], home: home)
        try await read(store, cli, 0, snapshot([job("com.noa.c")], errors: ["a silent one probe failed: no answer"]))
        XCTAssertFalse(FileManager.default.fileExists(atPath: "\(dir)/issues.json"), "a good file would hide the job that this read missed")
        XCTAssertNotNil(store.sendBlock)
        XCTAssertEqual(store.issuesNote?.hasSuffix("It sends nothing until it finds A, Gone job. Silent: a silent one."), true, store.issuesNote ?? "no note")
        store.pressIssue(.request, try row(store, "com.noa.c"))
        XCTAssertNil(store.issues.card)
        try await read(store, cli, 1, snapshot([job("com.noa.c"), job("com.noa.a")]))
        XCTAssertEqual(store.issues.state("stage:com.noa.a"), .noNews)
        XCTAssertEqual(store.issuesNote?.hasSuffix("Sent, and not on this Mac any more: Gone job."), true, store.issuesNote ?? "no note")
        XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/issues.json"))
        XCTAssertNil(store.sendBlock)
    }

    /// A folder with lost notes, and packets of these jobs.
    private func lostHome(_ jobs: [String]) throws -> (home: String, dir: String) {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("mh-silent-\(UUID().uuidString)").path, dir = "\(home)/.local/state/minihost-app"
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        try "damaged".write(toFile: "\(dir)/issues.json", atomically: true, encoding: .utf8)
        for (index, name) in jobs.enumerated() {
            try AgentHandoffPacket.build(forJob: job(name), system: "s", host: "h", allRows: []).jsonText.write(toFile: "\(dir)/handoff/taken/20261222T00500\(index)Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        }
        return (home, dir)
    }

    func testTheWaitAfterLostNotesEndsWhenAProbeIsAlwaysSilent() async throws {
        // A read each minute ends it at the fifth one, a read each three minutes at the third.
        for (minutes, last) in [(1.0, 5), (3.0, 3)] {
            let cli = HeldCLI(), (home, dir) = try lostHome(["com.noa.gone-job"]), (store, _) = try store(cli, [job()], home: home)
            for nth in 1 ... last {
                XCTAssertNotNil(store.sendBlock, "read \(nth)")
                XCTAssertFalse(FileManager.default.fileExists(atPath: "\(dir)/issues.json"), "read \(nth)")
                store.fixedNow = at(Double(nth) * minutes)
                try await read(store, cli, nth - 1, snapshot([job()], errors: ["df probe failed: timeout"]))
            }
            XCTAssertNil(store.sendBlock)
            XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/issues.json"))
            XCTAssertEqual(store.issuesNote?.hasSuffix("Sent, and not found: Gone job."), true, store.issuesNote ?? "no note")
            store.pressIssue(.request, try row(store))
            XCTAssertEqual(store.issues.state("stage:com.noa.a"), .asking)
        }
    }

    func testARestartBeginsTheWaitAgainAndItEndsAgain() async throws {
        let cli = HeldCLI(), (home, dir) = try lostHome(["com.noa.gone-job"]), silent = ["df probe failed: timeout"]
        let (first, _) = try store(cli, [job()], home: home)
        for nth in 0 ..< 3 { try await read(first, cli, nth, snapshot([job()], errors: silent)) }
        try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
        let (second, _) = try store(cli, [job()], home: home)
        for nth in 3 ..< 8 {
            XCTAssertNotNil(second.sendBlock, "read \(nth)")
            try await read(second, cli, nth, snapshot([job()], errors: silent))
        }
        XCTAssertNil(second.sendBlock)
        XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/issues.json"))
    }

    func testTheLineGoesWhenTheBlockEnds() async throws {
        let cli = HeldCLI(), (first, dir) = try store(cli, [job()])
        let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
        let (second, _) = try store(cli, [job()], home: home)
        XCTAssertEqual(second.issuesNote, IssueFile.otherCopyText)
        try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
        try await read(second, cli, 0, snapshot([job()]))
        XCTAssertNil(second.issuesNote)
        XCTAssertNil(second.sendBlock)

        let (lost, _) = try lostHome(["com.noa.a"]), (third, _) = try store(cli, [job("com.noa.c")], home: lost)
        try await read(third, cli, 1, snapshot([job("com.noa.c")], errors: ["df probe failed: timeout"]))
        XCTAssertEqual(third.issuesNote?.contains("sends nothing"), true)
        try await read(third, cli, 2, snapshot([job("com.noa.c"), job("com.noa.a")], errors: ["df probe failed: timeout"]))
        XCTAssertEqual(third.issuesNote?.contains("sends nothing"), false)
        XCTAssertNil(third.sendBlock)
        withExtendedLifetime(first) {}
    }

    func testAnOpenCardCanBeLeftWhenTheFailureIsForgotten() async throws {
        let cli = HeldCLI(), (store, _) = try store(cli, [job()])
        store.pressIssue(.request, try row(store))
        XCTAssertEqual(try card(store)?.escape, .cancel)
        try await read(store, cli, 0, snapshot([job("com.noa.a", "scheduled")]))
        XCTAssertEqual(try card(store)?.buttons, [.send, .dismiss])
        XCTAssertNil(try card(store)?.escape, "only a click lets a failure go")
        XCTAssertEqual(try card(store)?.packet?.contains { $0.value.contains("never") }, false)
        store.pressIssue(.dismiss, try row(store))
        XCTAssertNil(try card(store))
    }

    /// The Mac restarted: launchd knows nothing about the failure any more.
    private func forgotten(_ name: String = "com.noa.a") -> CLIJobRow {
        CLIJobRow(
            id: "stage:\(name)", name: name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: nil, lastExitText: "never", logPath: nil, canKickstart: false, packaging: "stage", state: "scheduled"
        )
    }

    private func payload(_ text: String?) throws -> AgentHandoffPayload { try JSONDecoder().decode(AgentHandoffPayload.self, from: Data(XCTUnwrap(text).utf8)) }

    func testThePacketNamesTheFailureThatLaunchdForgot() async throws {
        let cli = HeldCLI(), (store, dir) = try store(cli, [job()])
        store.pressIssue(.request, try row(store))
        try await read(store, cli, 0, snapshot([forgotten()]))
        let shown = try payload(store.packetText(for: "stage:com.noa.a"))
        XCTAssertEqual([shown.state, shown.lastExit, shown.lastRun], ["failed", "1", iso(-10)], "the open card")
        XCTAssertEqual(try card(store)?.packet?.contains { $0.value.hasSuffix("exit 1") }, true)
        store.sendIssue(try row(store))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { store.issues.state("stage:com.noa.a") == .notSent }
        let name = try XCTUnwrap(files("\(dir)/handoff").first)
        func sent() throws -> AgentHandoffPayload { try payload(try String(contentsOfFile: "\(dir)/handoff/\(name)", encoding: .utf8)) }
        XCTAssertEqual([try sent().state, try sent().lastExit, try sent().lastRun], ["failed", "1", iso(-10)], "the file")
        XCTAssertEqual(store.issues.entries["stage:com.noa.a"]?.exit, 1)
        XCTAssertEqual(store.issues.entries["stage:com.noa.a"]?.failedAt, at(-9))
        store.sendIssue(try row(store))
        await until("the second try") { cli.count("automations") == 2 }
        XCTAssertEqual([try sent().state, try sent().lastExit], ["failed", "1"], "Try again")
        cli.answer("automations", nth: 1, "")
        await until("with the agent") { store.issues.state("stage:com.noa.a") == .withAgent }
    }

    func testNothingStartsWhenThePacketIsTakenAroundTheWrite() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("mh-hand-\(UUID().uuidString)").path, folder = PacketFolder(dir: dir), name = "20261222T005000Z-1a2b3c4d.json"
        defer { try? FileManager.default.removeItem(atPath: dir) }
        try FileManager.default.createDirectory(atPath: "\(dir)/taken", withIntermediateDirectories: true)
        var starts = 0
        let taken = AgentHandoff.hand("new", name: name, folder: folder, start: { starts += 1; return .success("") }, write: { text, to, name in
            try? "old".write(toFile: "\(to)/taken/\(name)", atomically: true, encoding: .utf8)
            return AgentHandoff.writePacketAtomically(text, toDir: to, name: name)
        })
        XCTAssertEqual([starts, taken.isTaken ? 1 : 0], [0, 1])
        XCTAssertEqual(files(dir), [], "no second copy waits for the next run")
        XCTAssertEqual(try String(contentsOfFile: "\(dir)/taken/\(name)", encoding: .utf8), "old")
        let next = AgentHandoff.hand("new", name: "b.json", folder: folder) { starts += 1; return .success("") }
        XCTAssertEqual([starts, next.isTaken ? 1 : 0], [1, 0])
    }

    func testAFailedWriteLeavesNoTemporaryFile() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("mh-temp-\(UUID().uuidString)").path
        defer { try? FileManager.default.removeItem(atPath: dir) }
        try FileManager.default.createDirectory(atPath: "\(dir)/a.json/x", withIntermediateDirectories: true)
        XCTAssertThrowsError(try AgentHandoff.writePacketAtomically("text", toDir: dir, name: "a.json").get())
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir), ["a.json"])
    }

    func testACopyWithoutTheLockChangesNothing() async throws {
        let cli = HeldCLI(), (first, dir) = try store(cli, [job()])
        first.pressIssue(.request, try row(first))
        first.sendIssue(try row(first))
        await until("the send") { cli.count("automations") == 1 }
        cli.answer("automations", nth: 0, exit: 1, "")
        await until("not sent") { first.issues.state("stage:com.noa.a") == .notSent }
        let name = try XCTUnwrap(files("\(dir)/handoff").first), text = try String(contentsOfFile: "\(dir)/handoff/\(name)", encoding: .utf8)
        let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
        let (second, _) = try store(cli, [job()], home: home)
        XCTAssertEqual(second.issues.state("stage:com.noa.a"), .notSent)
        for event in [IssueEvent.cancel, .dismiss, .request] {
            second.pressIssue(event, try row(second))
            XCTAssertEqual(second.issues.state("stage:com.noa.a"), .notSent, event.rawValue)
        }
        let shown = try XCTUnwrap(try card(second))
        XCTAssertEqual(shown.buttons.filter(shown.isBlocked), [.tryAgain, .cancel])
        try await read(second, cli, 0, snapshot([job(run: 5)]))
        XCTAssertEqual(try String(contentsOfFile: "\(dir)/handoff/\(name)", encoding: .utf8), text, "only the copy with the lock writes the new run")

        // The lock goes while a card is open: the card can still be left.
        let other = HeldCLI(), (third, thirdDir) = try store(other, [job()])
        third.pressIssue(.request, try row(third))
        try FileManager.default.removeItem(atPath: "\(thirdDir)/issues.lock")
        third.sendIssue(try row(third))
        third.pressIssue(.request, try row(third))
        XCTAssertNotNil(third.sendBlock)
        withExtendedLifetime(first) {}
    }

    func testAnOpenCardCanAlwaysBeLeft() throws {
        let open = IssueCard(title: "", text: "", buttons: [.send, .dismiss]), quiet = IssueCard(title: "", text: "", buttons: [.openOrca, .runAgain, .sendAgain], canDismiss: true)
        XCTAssertEqual(open.buttons.filter(open.isBlocked), [.send])
        XCTAssertEqual(quiet.buttons.filter(quiet.isBlocked), [.sendAgain])
        XCTAssertTrue(quiet.isBlocked(.dismiss))
        XCTAssertTrue(quiet.hasBlocked)
        XCTAssertFalse(IssueCard(title: "", text: "", buttons: [.openLog]).hasBlocked)
    }

    func testAStartLooksIntoTheFolderOfTheTakenPackets() async throws {
        for isTaken in [false, true] {
            let cli = HeldCLI(), (first, dir) = try store(cli, [job()])
            first.pressIssue(.request, try row(first))
            first.sendIssue(try row(first))
            await until("the send") { cli.count("automations") == 1 }
            try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
            if isTaken {
                let name = try XCTUnwrap(files("\(dir)/handoff").first)
                try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
                try FileManager.default.moveItem(atPath: "\(dir)/handoff/\(name)", toPath: "\(dir)/handoff/taken/\(name)")
            }
            let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
            let (second, _) = try store(cli, [job()], home: home)
            if isTaken {
                XCTAssertEqual(second.issues.state("stage:com.noa.a"), .withAgent)
            } else {
                XCTAssertEqual(try card(second)?.text.hasPrefix("Mini Host closed while it sent this."), true, "Orca was never asked for an answer")
                XCTAssertEqual(try card(second)?.steps.first?.text, "Mini Host closed")
                second.pressIssue(.cancel, try row(second))
                XCTAssertEqual(try card(second)?.text.hasPrefix("Mini Host closed while it sent this at"), true)
            }
        }
    }

    func testAPictureNeverTouchesTheNotesOfTheUser() throws {
        let cli = HeldCLI(), (first, dir) = try store(cli, [job()])
        _ = first
        try FileManager.default.removeItem(atPath: dir)
        let home = URL(fileURLWithPath: dir).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().path
        let drawn = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: home, runner: cli), previewStatus: snapshot([job()]))
        drawn.pressIssue(.request, try row(drawn))
        drawn.sendIssue(try row(drawn))
        XCTAssertFalse(FileManager.default.fileExists(atPath: dir))
        XCTAssertEqual(cli.count("automations"), 0)
    }

    // MARK: - words and counts

    private func entry(_ state: IssueState, unsure: Bool = false, taken: Bool = true, stateAt: Double = 0) -> IssueEntry {
        IssueEntry(
            job: "stage:com.noa.a", state: state, stateAt: at(stateAt), failedAt: at(-16), exit: 1, sentAt: now, firstPacket: "a.json", packet: "a.json", firstSentAt: now, tries: 1, taken: taken, unsure: unsure,
            mark: RunMark(job())
        )
    }

    func testEveryPlaceSaysTheSame() throws {
        let cases: [(IssueEntry?, CLIJobRow, JobState, String, Int, String)] = [
            (nil, job(), .failed, "1 failed", 1, "A failed"), (entry(.withAgent), job(), .withAgent, "1 with the agent", 0, "A failed"), (entry(.noNews), job(), .noNews, "1 without news", 1, "A, no news"),
            (entry(.noNews, unsure: true), job(), .notSure, "1 not sure", 1, "A failed"), (entry(.failedAgain, stateAt: 22), job(), .failed, "1 failed", 1, "A failed again"),
            (entry(.notSent), job(), .failed, "1 failed", 1, "A failed"), (entry(.notSure), job(), .failed, "1 failed", 1, "A failed"),
            (entry(.fixed, stateAt: 22), job("com.noa.a", "ok"), .healthy, "Healthy", 0, "A, fixed at \(HumanNaming.clock(at(22)))"),
        ]
        for (entry, row, state, pill, open, title) in cases {
            let what = entry?.state.rawValue ?? "none", book = IssueBook(drawing: [entry].compactMap { $0 }), status = snapshot([row]).marked(with: book)
            let group = try XCTUnwrap(JobTable.groups(status.groups, pending: []).first), menu = MenuPresentation.build(status: status)
            XCTAssertEqual(group.rows.first?.lastRunState, state, what)
            XCTAssertEqual(group.pillText, pill, what)
            XCTAssertEqual([group.health.open, menu.failingJobCount], [open, open], what)
            XCTAssertEqual(menu.hasAlert, open > 0, what)
            let list = FailedJobList(status, book: book, now: at(30))
            XCTAssertEqual((list.shown + list.handed + list.fixed).map(\.title), [title], what)
            XCTAssertEqual(list.shown.count, open, what)
            XCTAssertEqual(list.fixed.isEmpty, entry?.state != .fixed, "\(what): a fixed job is not with the agent")
            XCTAssertEqual(book.isOpen(row), open > 0, what)
        }
        let loaded = snapshot([job()], load: 60).marked(with: IssueBook(drawing: [entry(.withAgent)]))
        XCTAssertTrue(MenuPresentation.build(status: loaded).hasAlert, "the load is still a reason")
    }

    func testAFailureThatMacOSForgotCanOnlyBeDismissed() {
        var row = job("com.noa.a", "scheduled")
        row.bootTime = iso(5)
        let card = IssueCard.of(row, in: IssueBook(drawing: [entry(.notSent)]), now: at(10))
        XCTAssertEqual(card?.title, "It failed before the Mac restarted")
        XCTAssertEqual(card?.buttons, [.tryAgain, .dismiss])
        XCTAssertEqual(card?.steps.map(\.text), ["Mac restarted", "Not sent", "Failed"])
        XCTAssertEqual(IssueCard.of(row, in: IssueBook(drawing: [entry(.noNews)]), now: at(300))?.canDismiss, true)
        XCTAssertEqual(IssueCard.of(job(), in: IssueBook(drawing: [entry(.noNews)]), now: at(300))?.canDismiss, false)
        XCTAssertNil(IssueCard.of(job("com.noa.a", "ok"), in: IssueBook(), now: now))
    }

    func testTheCardSaysOnlyWhatIsKnown() throws {
        func words(_ entry: IssueEntry, asks: Bool = false) throws -> String {
            var book = IssueBook(drawing: [entry])
            if asks { book.press(.request, "stage:com.noa.a", row: job(), now: at(300)) }
            return try XCTUnwrap(IssueCard.of(job(), in: book, now: at(300))).text
        }
        let time = HumanNaming.clock(now)
        for text in [try words(entry(.noNews, unsure: true, taken: false), asks: true), try words(entry(.noNews, taken: false)), try words(entry(.noNews, taken: false), asks: true), try words(entry(.failedAgain, taken: false))] {
            XCTAssertFalse(text.contains("The agent ha"), text)
        }
        XCTAssertTrue(try words(entry(.noNews, unsure: true, taken: false), asks: true).contains("sent at \(time), and Orca gave no answer"))
        XCTAssertTrue(try words(entry(.noNews, taken: false)).contains("sent at \(time), and bot watch did not take it"))
        XCTAssertTrue(try words(entry(.noNews)).hasPrefix("The agent has it since"))
        let book = IssueBook(drawing: [entry(.noNews, taken: false)]), list = FailedJobList(snapshot([job()]).marked(with: book), book: book, now: at(300))
        XCTAssertEqual(list.shown.first?.subtitle, "Sent at \(time), and bot watch did not take it")
    }

    /// The words of card 3c on the board IssueFlowLight, letter by letter.
    func testAnEarlyFailureIsOneQuietLine() throws {
        for (taken, end) in [(true, "The agent still has it."), (false, "Bot watch did not take it yet.")] {
            let quiet = entry(.withAgent, taken: taken)
            var noted = quiet
            noted.failedAfterSend = at(2)
            func card(_ entry: IssueEntry) throws -> IssueCard { try XCTUnwrap(IssueCard.of(job(), in: IssueBook(drawing: [entry]), now: at(5))) }
            let one = try card(noted), before = try card(quiet)
            XCTAssertEqual(one.text, "It failed once more at \(HumanNaming.clock(at(2))). \(end)")
            XCTAssertEqual([one.title, "\(one.buttons)", "\(one.steps)"], [before.title, "\(before.buttons)", "\(before.steps)"])
            XCTAssertFalse(one.isRed)
            let book = IssueBook(drawing: [noted]), status = snapshot([job()]).marked(with: book)
            XCTAssertFalse(book.isOpen(job()))
            XCTAssertEqual(MenuPresentation.build(status: status).failingJobCount, 0)
            XCTAssertEqual(FailedJobList(status, book: book, now: at(5)).handed.count, 1)
        }
    }

    func testOverviewNamesWhatWaitsWhenTheAgentHasTheFailure() {
        func lead(_ entry: IssueEntry?, scripts: Int = 0, badDisk: CLIDiskStatus? = nil) -> OverviewLead? {
            let status = snapshot([job()]).marked(with: IssueBook(drawing: [entry].compactMap { $0 }))
            let all = CLIStatusSnapshot(
                schemaVersion: 1, checkedAt: status.checkedAt, host: "mini", status: status.status, coreCount: 14, metrics: status.metrics, checks: status.checks, disks: [], tailnet: [], groups: status.groups,
                pendingScripts: (0 ..< scripts).map { CLIPendingScript(name: "x\($0)-apply.sh", path: "/x\($0)", reason: "") }, errors: []
            )
            return OverviewLead.of(MenuPresentation.build(status: all), needsYou: NeedsYouList(status: all, plan: nil, applyDryRun: nil, topology: nil), badDisk: badDisk)
        }
        XCTAssertNil(lead(entry(.withAgent)))
        XCTAssertEqual(lead(entry(.withAgent), scripts: 1), OverviewLead(title: "1 script waits for your password", button: "Review Script", section: .needsYou))
        let disk = CLIDiskStatus(id: "projects", volume: "Projects", bus: "usb", link: "", ownersEnabled: true, mounted: false, ok: false)
        XCTAssertEqual(lead(entry(.withAgent), badDisk: disk), OverviewLead(title: "Projects needs a look", button: "View Setup", section: .setup))
        XCTAssertNil(lead(nil, scripts: 1), "a failure comes first")
    }

    func testAJobThatIsNotLoadedCannotRunAgain() {
        var row = CLIJobRow(id: "user:com.noa.a", name: "com.noa.a", domain: "gui", isStage: false, isRoot: false, running: false, lastExitCode: nil, lastExitText: "unloaded", logPath: nil, canKickstart: true, packaging: "", state: "unknown")
        row.issue = .noNews
        XCTAssertEqual(row.resultState, .notLoaded)
        XCTAssertNil(JobRunnerTarget.resolve(for: row, in: [row]))
    }

    func testVoiceOverHearsAChangeOfTheSameJobOnly() throws {
        func card(_ state: IssueState) throws -> IssueCard { try XCTUnwrap(IssueCard.of(job(), in: IssueBook(drawing: [entry(state)]), now: at(300))) }
        XCTAssertEqual(IssueCard.news(from: ("a", try card(.sending)), to: ("a", try card(.withAgent)))?.hasPrefix("The agent has it since"), true)
        XCTAssertEqual(IssueCard.news(from: ("a", try card(.notSent)), to: ("a", try card(.sending)))?.hasPrefix("Sending"), true)
        XCTAssertNil(IssueCard.news(from: ("a", try card(.sending)), to: ("b", try card(.withAgent))))
        XCTAssertNil(IssueCard.news(from: ("a", try card(.withAgent)), to: ("a", try card(.withAgent))))
        XCTAssertNil(try card(.sending).escape)
    }

    func testTheErrorLineHasOnlyTheError() {
        XCTAssertEqual(IssueCard.errorLine(in: ["07:34:46 [err]  reconcile delta != 0 (exit 1)", "07:34:47 [info] stage ended rc=1"]), "reconcile delta != 0 (exit 1)")
        XCTAssertEqual(IssueCard.errorLine(in: ["2026-12-22T00:34:39Z Error: no such file"]), "Error: no such file")
        XCTAssertNil(IssueCard.errorLine(in: ["all fine"]))
    }

    func testTheTimeFromTheFailureToTheFix() {
        XCTAssertEqual(IssueCard.took(entry(.fixed, stateAt: 22)), "38 minutes")
        XCTAssertEqual(IssueCard.took(entry(.fixed, stateAt: 600)), "10 hours")
        XCTAssertNil(IssueCard.took(entry(.fixed, stateAt: -30)))
    }
}
