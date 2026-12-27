import AppKit
@testable import MiniHostApp
@testable import MiniHostCore
import XCTest

/// A CLI whose answers the test hands out one by one, in any order.
final class HeldCLI: CommandRunning, @unchecked Sendable {
    struct Call { let args: [String]; let gate = DispatchSemaphore(value: 0); var output: CommandOutput? }
    private let lock = NSLock()
    private var calls: [Call] = []
    /// After a test a late call ends at once. A call that waits forever keeps a thread of the pool from the next test.
    private var isOver = false
    private static let over = CommandOutput(exitCode: 9, stdout: "", stderr: "test over")

    func run(_: String, args: [String], home _: String, timeout _: TimeInterval) -> CommandOutput {
        let call = Call(args: args)
        guard let index = lock.withLock({ () -> Int? in
            if isOver { return nil }
            calls.append(call)
            return calls.count - 1
        }) else { return Self.over }
        call.gate.wait()
        return lock.withLock { calls[index].output! }
    }

    private func matching(_ words: [String]) -> [Int] {
        lock.withLock { calls.indices.filter { index in words.allSatisfy { calls[index].args.contains($0) } } }
    }

    func count(_ words: String...) -> Int { matching(words).count }
    /// The first call with this word that has no answer yet.
    func waits(_ word: String) -> Int? { let all = matching([word]); return lock.withLock { all.firstIndex { calls[$0].output == nil } } }

    /// Ends the `nth` call that has all these words, the first one is 0.
    func answer(_ words: String..., nth: Int, exit: Int32 = 0, _ text: String) {
        let index = matching(words)[nth]
        lock.withLock { calls[index].output = CommandOutput(exitCode: exit, stdout: text, stderr: "") }
        lock.withLock { calls[index].gate }.signal()
    }

    /// Ends the calls that wait with this word and without the other one. False when there is none yet.
    func answerWaiting(_ word: String, without other: String, _ text: String) -> Bool {
        lock.withLock {
            let open = calls.indices.filter { calls[$0].output == nil && calls[$0].args.contains(word) && !calls[$0].args.contains(other) }
            for index in open {
                calls[index].output = CommandOutput(exitCode: 0, stdout: text, stderr: "")
                calls[index].gate.signal()
            }
            return !open.isEmpty
        }
    }

    /// Ends every call that still waits, so no thread stays behind after a test.
    func releaseAll() {
        lock.withLock {
            isOver = true
            for index in calls.indices where calls[index].output == nil {
                calls[index].output = Self.over
                calls[index].gate.signal()
            }
        }
    }
}

@MainActor
final class HostStoreTests: XCTestCase {
    private let cli = HeldCLI()

    override func tearDown() async throws { cli.releaseAll() }

    private func store(_ applyDryRun: CLIApplyResult? = nil) -> HostStore {
        HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: nil, home: NSTemporaryDirectory(), runner: cli), previewApplyDryRun: applyDryRun)
    }

    private func text(_ file: String, _ changes: [String: Any] = [:]) throws -> String {
        let url = Samples.folder.appendingPathComponent(file)
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        object.merge(changes) { _, new in new }
        return String(decoding: try JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    /// The answer of `apply --dry-run`, with its plan.
    private func preview(_ id: String, hasStep: Bool = true) throws -> String {
        let plan = try JSONSerialization.jsonObject(with: Data(text("plan-applicable.json", hasStep ? ["plan_id": id] : ["plan_id": id, "steps": [Any]()]).utf8))
        return try text("apply-dry-run-ok.json", ["plan_id": id, "plan": plan])
    }

    private func until(_ what: String, _ done: () -> Bool) async {
        for _ in 0 ..< 2000 {
            if done() { return }
            try? await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("waited 20 seconds for: \(what)")
    }

    /// Long enough for an answer that must be ignored to arrive.
    private func settle() async { try? await Task.sleep(nanoseconds: 150_000_000) }

    func testARefusedSheetTakesOnlyAPlanThatWasReadAfterTheApply() async throws {
        let ready = try JSONDecoder().decode(CLIApplyResult.self, from: Data(text("apply-dry-run-ok.json").utf8))
        let store = store(ready)
        store.refreshAll()
        await until("the background read of the plan") { self.cli.count("apply", "--dry-run") == 1 }
        store.openApplyConfirmSheet()
        XCTAssertEqual(store.applyFlow.phase, .ready)
        store.confirmApply()
        await until("the apply") { self.cli.count("--apply") == 1 }
        cli.answer("--apply", nth: 0, exit: 3, try text("apply-result.json", ["error_code": "plan_id_mismatch", "applied": [String]()]))
        await until("a new read") { self.cli.count("apply", "--dry-run") == 2 }
        XCTAssertEqual(store.applyFlow.phase, .reading)

        // The read from before the apply ends now. It must not become the new plan.
        cli.answer("apply", "--dry-run", nth: 0, try preview("plan-old"))
        await settle()
        XCTAssertEqual(store.applyFlow.phase, .reading)
        XCTAssertNotEqual(store.applyDryRun?.planID, "plan-old")

        cli.answer("apply", "--dry-run", nth: 1, try preview("plan-new"))
        await until("the new plan") { store.applyFlow.phase == .ready }
        XCTAssertEqual([store.applyDryRun?.planID, store.plan?.planID], ["plan-new", "plan-new"])
        XCTAssertEqual(cli.count("plan"), 0, "one command carries both")
        XCTAssertEqual(store.applyFlow.notice?.lead, "The plan changed, so nothing ran.")
        XCTAssertEqual(store.tracks[.plan]?.phase, .fresh)
    }

    func testOnlyTheLastOpenedRollbackSheetGetsItsAnswer() async throws {
        let store = store()
        store.openRollbackConfirmSheet()
        await until("the first read") { self.cli.count("rollback") == 1 }
        store.rollbackFlow.cancel()
        store.openRollbackConfirmSheet()
        await until("the second read") { self.cli.count("rollback") == 2 }

        cli.answer("rollback", nth: 0, try text("rollback-dry-run.json", ["plan_id": "plan-old", "reverted": [String]()]))
        await settle()
        XCTAssertEqual(store.rollbackFlow.phase, .reading, "the older answer would block the sheet")
        XCTAssertNil(store.rollbackPreview)

        cli.answer("rollback", nth: 1, try text("rollback-dry-run.json", ["plan_id": "plan-new"]))
        await until("the second answer") { store.rollbackFlow.phase == .ready }
        XCTAssertEqual(store.rollbackPreview?.planID, "plan-new")
    }

    func testOneMeasurementADayAndNeverBecauseTheCardOpened() async throws {
        let store = store(), now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!
        store.fixedNow = now
        store.start()
        await until("the kept sizes") { self.cli.count("storage") == 1 }
        cli.answer("storage", nth: 0, try text("storage.json"))
        await until("the answer") { store.storage != nil }
        let row = try XCTUnwrap(JSONDecoder().decode(CLIStatusSnapshot.self, from: Data(text("status.json").utf8)).groups.first?.rows.first)
        store.press(.storage, row)
        XCTAssertEqual([store.selectedSection == .setup, store.things.openedCards.contains(.storage)], [true, true], "the card, and not the settings of macOS")
        store.readStorage()
        await until("the card asks again") { self.cli.count("storage") == 2 }
        cli.answer("storage", nth: 1, try text("storage.json"))
        store.tick()
        await settle()
        XCTAssertEqual(cli.count("storage", "measure"), 0)
        store.fixedNow = now + 86400
        store.tick()
        await until("the one of the day") { self.cli.count("storage", "measure") == 1 }
        cli.answer("storage", "measure", nth: 0, exit: 4, "")
        await settle()
        store.tick(); await settle()
        XCTAssertEqual(cli.count("storage", "measure"), 1, "one that failed waits an hour")
    }

    /// Setup stays closed the whole time.
    func testAFailedMeasurementIsTriedAgainAfterAnHour() async throws {
        let store = store(), day = JobRunFormatting.parseDate("2026-12-24T07:50:00Z")!, running = try text("storage.json", ["is_running": true]), idle = try text("storage.json")
        func tries() -> Int { cli.count("storage", "measure") }
        func report(_ text: String, _ what: String) async {
            await until(what) { self.cli.answerWaiting("storage", without: "measure", text) }
            await settle()
        }
        store.fixedNow = day
        store.start()
        await report(idle, "the kept sizes")
        store.tick()
        await until("the first try") { tries() == 1 }
        await report(running, "a read while it runs")
        XCTAssertEqual(store.storage?.isRunning, true)
        cli.answer("storage", "measure", nth: 0, exit: 4, "")
        await report(running, "a read after the failure, and another one runs still")
        store.fixedNow = day + 3500
        store.tick()
        await report(idle, "a read as long as one runs")
        store.tick()
        await settle()
        XCTAssertEqual(tries(), 1, "not within the hour")
        store.fixedNow = day + 3700
        store.tick()
        await until("the second try") { tries() == 2 }
        await report(running, "a read while it runs")
        // The clock was a week ahead when this one failed, and is right again.
        store.fixedNow = day + 7 * 86400
        cli.answer("storage", "measure", nth: 1, exit: 4, "")
        await report(idle, "a read after the failure")
        store.fixedNow = day + 7200
        store.tick()
        await until("the third try") { tries() == 3 }
        XCTAssertNotEqual(store.selectedSection, .setup)
    }

    func testAStatusReadAfterAFailureWaitsForTheOneThatRuns() async throws {
        let store = store()
        store.refreshStatusOnly()
        await until("the first read") { self.cli.count("status") == 1 }
        store.refreshStatusOnly()
        store.refreshStatusOnly(queued: true)
        cli.answer("status", nth: 0, try text("status.json"))
        await until("the queued read") { self.cli.count("status") == 2 }
        cli.answer("status", nth: 1, try text("status.json"))
        await until("the end") { !store.isRefreshing }
        await settle()
        XCTAssertEqual(cli.count("status"), 2, "a tick alone queues nothing")
    }

    func testOnlyATickOfTheClockTakesKeptParts() async throws {
        let store = store()
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store)
        XCTAssertEqual(cli.count("status", "--kept"), 0, "the first read is a whole one")
        store.fixedNow = now + 60
        store.tick()
        try await end(2, [], store)
        XCTAssertEqual(cli.count("status", "--kept"), 1)
        store.refreshAll()
        await until("the read of the person") { self.cli.count("status", "--timeout") == 3 }
        XCTAssertEqual(cli.count("status", "--kept"), 1)
    }

    private let now = Date(timeIntervalSince1970: 1_766_570_400)

    /// Answers read number `nth` of the status and one waiting call of each word, and waits until nothing runs.
    private func end(_ nth: Int, _ words: [String], _ store: HostStore, status: [String: Any] = [:], map: [String: Any] = [:], hasStep: Bool = false) async throws {
        await until("status \(nth)") { self.cli.count("status", "--timeout") == nth }
        cli.answer("status", "--timeout", nth: nth - 1, try text("status.json", status))
        for word in words {
            await until(word) { self.cli.waits(word) != nil }
            cli.answer(word, nth: cli.waits(word) ?? 0, word == "apply" ? try preview("plan", hasStep: hasStep) : try text(word == "device" ? "device-list.json" : "\(word).json", word == "topology" ? map : [:]))
        }
        await until("the end of read \(nth)") { !store.isRefreshing }
    }

    /// With no window open the map and the plan wait an hour. The window that opens, a picked page and a Mac that slept read what is late, once.
    func testWhatIsReadFollowsTheWindow() async throws {
        let store = store()
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store)
        func reads() -> [Int] { ["topology", "apply", "device", "doctor"].map { cli.count($0) } }
        store.fixedNow = now + 300
        store.tick()
        try await end(2, ["device"], store)
        XCTAssertEqual(reads(), [1, 1, 2, 0], "no window")
        XCTAssertFalse(store.reads.isOld(.topology, now: now + 3600), "it is read once an hour, and that is no fault")

        store.fixedNow = now + 1200
        store.look(.open)
        XCTAssertEqual(store.reads.maxAge(.topology), 900)
        await until("the old map stays, with its own time, until the new one is there") { store.tracks[.topology]?.phase == .refreshing }
        XCTAssertNotNil(store.topology)
        try await end(3, ["topology", "device", "apply"], store)
        XCTAssertEqual(reads(), [2, 2, 3, 0])

        store.selectedSection = .setup
        await until("the doctor") { self.cli.count("doctor") == 1 }
        store.selectedSection = .jobs
        store.selectedSection = .setup
        cli.answer("doctor", nth: 0, try text("doctor.json"))
        await until("the end of the doctor") { !store.isRefreshing }
        XCTAssertEqual(reads(), [2, 2, 3, 1], "a page that is picked again reads nothing twice")

        store.look(.closed)
        store.fixedNow = now + 9 * 3600
        store.tick()
        store.tick()
        try await end(4, ["topology", "device", "apply"], store)
        XCTAssertEqual(reads(), [3, 3, 4, 1], "after a sleep each part once")
    }

    private func iso(_ minutes: Double) -> String { ISO8601DateFormatter().string(from: now + minutes * 60) }

    /// The disks of an answer, with how full one of them is.
    private func disks(_ file: String, _ id: String, _ full: Int) throws -> [[String: Any]] {
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text(file).utf8)) as? [String: Any])
        return try XCTUnwrap(object["disks"] as? [[String: Any]]).map { $0["id"] as? String == id ? $0.merging(["used_pct": full, "ok": true]) { $1 } : $0.merging(["used_pct": 20, "ok": true]) { $1 } }
    }

    /// The network of the map with another word for the internet. A line that is down has no delay, unless the test says so.
    private func network(_ wan: String, hasDelay: Bool? = nil) throws -> [String: Any] {
        let map = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(text("topology.json").utf8)) as? [String: Any])
        var network = try XCTUnwrap(map["network"] as? [String: Any])
        network["wan"] = try XCTUnwrap(network["wan"] as? [String: Any]).merging(["state": wan]) { $1 }
        if !(hasDelay ?? (wan != "down")) { network["latency"] = ["source": "ping", "mode": "live"] }
        return network
    }

    private func status(_ minutes: Double, _ isUp: Bool, readAt: Double? = nil) throws -> [String: Any] {
        ["checked_at": iso(minutes), "internet_up": isUp, "read_at": ["internet": iso(readAt ?? minutes)], "disks": try disks("status.json", "projects", 20)]
    }

    func testAnUnreadAddressIsNoLostInternetAndHidesNone() async throws {
        let store = store()
        func menu() -> String { store.menuSentence(ThingsHome(), told: ThingsTold()).text }
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store, status: status(0, true), map: ["generated_at": iso(0), "network": network("down", hasDelay: true)])
        XCTAssertFalse(menu().contains("internet"), menu())
        XCTAssertNil(store.offlineSince)

        store.fixedNow = now + 360
        store.tick()
        try await end(2, ["device"], store, status: status(6, false))
        XCTAssertEqual(menu(), "No internet since \(HumanNaming.dayOrTime(iso(6), now: store.now))", "the delay of the map is from before")
    }

    func testAClientOfTailscaleThatIsSilentKeepsItsLastPicture() async throws {
        let store = store()
        func map(_ minutes: Double, _ state: String) throws -> [String: Any] {
            let member: [String: Any] = ["node": "studio-mini", "is_this_mac": true, "online": true, "path": "", "last_seen": ""], isOn = state == "on"
            let one: [String: Any] = ["id": isOn ? "tailscale:family" : "tailscale:app", "kind": "tailscale", "name": isOn ? "Family" : "Tailscale", "state": state, "clients": ["app"], "members": isOn ? [member] : [], "members_readable": isOn, "is_way_out": false, "read_at": iso(minutes)]
            return ["generated_at": iso(minutes), "network": try network("up", hasDelay: true).merging(["private_networks": [one], "way_out": "own"]) { $1 }]
        }
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store, status: status(0, true), map: map(0, "on"))
        store.fixedNow = now + 3600
        store.tick()
        try await end(2, ["topology", "device", "apply"], store, map: map(60, "unread"))
        XCTAssertEqual(store.topology?.network?.privateNetworks?.map { "\($0.name) \($0.state) \($0.readAt)" }, ["Family unread \(iso(0))"])
    }

    /// Five minutes at most for the internet, by `testALostInternetIsSeenAfterFiveMinutes` of the CLI. The menu tells it with the answer that has it.
    func testTheMenuTellsALostInternetWithNoWindow() async throws {
        let store = store()
        func menu() -> String { store.menuSentence(ThingsHome(), told: ThingsTold()).text }
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store, status: status(0, true), map: ["generated_at": iso(0)])
        XCTAssertFalse(menu().contains("internet"), menu())

        store.fixedNow = now + 360
        store.tick()
        try await end(2, ["device"], store, status: status(6, false, readAt: 5))
        XCTAssertEqual(cli.count("topology"), 1, "no map was needed for it")
        let since = HumanNaming.dayOrTime(iso(5), now: store.now)
        XCTAssertEqual(menu(), "No internet since \(since)")

        store.fixedNow = now + 420
        store.tick()
        // The next map sees the internet, and the answer about the internet is older than that map.
        try await end(3, ["topology"], store, status: status(7, false, readAt: 5), map: ["generated_at": iso(7)])
        XCTAssertFalse(menu().contains("No internet"), "the map is newer: \(menu())")

        store.fixedNow = now + 660
        store.tick()
        try await end(4, ["device"], store, status: status(11, false))
        XCTAssertTrue(menu().hasPrefix("No internet"), menu())
        store.fixedNow = now + 720
        store.tick()
        try await end(5, ["topology"], store, status: status(12, false), map: ["generated_at": iso(12), "network": network("down")])
        XCTAssertEqual(menu(), "No internet since \(HumanNaming.dayOrTime(iso(11), now: store.now))", "since the first look that saw it")
        store.fixedNow = now + 780
        store.tick()
        try await end(6, [], store, status: status(13, true))
        XCTAssertFalse(menu().contains("No internet"), menu())
        store.fixedNow = now + 840
        store.tick()
        try await end(7, ["topology"], store, status: status(14, true), map: ["generated_at": iso(14)])
        XCTAssertEqual(cli.count("topology"), 4, "the rest of the map is from the time without internet, so it is read again")
    }

    func testTheMenuTellsAFullDiskWithNoWindow() async throws {
        let store = store()
        let map: [String: Any] = ["generated_at": iso(0), "disks": try disks("topology.json", "projects", 20)]
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store, status: ["checked_at": iso(0), "disks": disks("status.json", "projects", 20)], map: map)
        let before = store.needsYou.count
        store.fixedNow = now + 60
        store.tick()
        try await end(2, [], store, status: ["checked_at": iso(1), "disks": disks("status.json", "projects", 95)])
        XCTAssertEqual(store.needsYou.count, before + 1)
        XCTAssertTrue(store.needsYou.steps.contains { $0.disk?.usedPct == 95 }, "\(store.needsYou.steps)")
        XCTAssertEqual(store.menuSentence(ThingsHome(), told: ThingsTold()).lamp, .look)
        XCTAssertEqual(cli.count("topology"), 1)
        store.fixedNow = now + 120
        store.tick()
        try await end(3, [], store, status: ["checked_at": iso(2), "disks": disks("status.json", "projects", 20)])
        XCTAssertEqual(store.needsYou.count, before, "it has room again")
    }

    func testTheMenuThatOpensReadsWhatIsLate() async throws {
        let store = store()
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store)
        store.selectedSection = .setup
        store.fixedNow = now + 1200
        NotificationCenter.default.post(name: NSMenu.didBeginTrackingNotification, object: nil)
        try await end(2, ["topology", "device", "apply"], store)
        NotificationCenter.default.post(name: NSMenu.didBeginTrackingNotification, object: nil)
        await settle()
        XCTAssertEqual([cli.count("status", "--timeout"), cli.count("topology"), cli.count("apply"), cli.count("doctor")], [2, 2, 2, 0], "once, and no doctor")
    }

    func testAFaultIsReadAgainAfterFiveMinutesWithNoWindow() async throws {
        let store = store()
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store, map: ["errors": ["asus probe failed"]], hasStep: true)
        store.fixedNow = now + 300
        store.tick()
        try await end(2, ["topology", "device", "apply"], store)
        store.fixedNow = now + 600
        store.tick()
        try await end(3, ["device"], store)
        XCTAssertEqual([cli.count("topology"), cli.count("apply")], [2, 2], "all is fine again")
    }

    func testAChangedFileOfThePlanBringsANewPlan() async throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString), settings = home.appendingPathComponent("minihost.toml")
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/bin/ls", configPath: settings.path, home: home.path, runner: cli))
        let steps = URL(fileURLWithPath: store.pendingDir)
        try FileManager.default.createDirectory(at: steps, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: home) }
        func touch(_ url: URL, _ seconds: Double) throws { try FileManager.default.setAttributes([.modificationDate: now + seconds], ofItemAtPath: url.path) }
        try Data().write(to: settings)
        try touch(settings, -60)
        try touch(steps, -60)
        store.fixedNow = now
        store.start()
        try await end(1, ["topology", "device", "apply"], store)
        for (minute, file) in [(1, nil), (2, steps), (3, nil), (4, settings), (5, nil)] as [(Int, URL?)] {
            let before = cli.count("apply")
            if let file { try touch(file, Double(minute) * 60 - 1) }
            store.fixedNow = now + Double(minute) * 60
            store.tick()
            try await end(minute + 1, (file == nil ? [] : ["apply"]) + (minute == 5 ? ["device"] : []), store)
            XCTAssertEqual(cli.count("apply") - before, file == nil ? 0 : 1, "minute \(minute)")
        }
    }

    func testAPickedRouteThatIsGoneIsLetGo() async throws {
        let store = store()
        let full = try text("topology.json"), empty = try text("topology.json", ["network": NSNull(), "services": [Any](), "endpoints": [Any]()])
        store.topology = try JSONDecoder().decode(CLITopologyReport.self, from: Data(full.utf8))
        let route = try XCTUnwrap(TopologyRoutes.build(store.topology).first?.routes.first?.id)
        store.selectedRouteID = route

        store.refreshAll()
        await until("the first map") { self.cli.count("topology") == 1 }
        cli.answer("topology", nth: 0, full)
        await until("the same map") { store.tracks[.topology]?.phase == .fresh }
        XCTAssertEqual(store.selectedRouteID, route)

        // A speed test brings a whole new map too.
        store.runSpeedTest()
        await until("the speed test") { self.cli.count("--speed-test") == 1 }
        cli.answer("--speed-test", nth: 0, empty)
        await until("the end of the speed test") { !store.isRunningSpeedTest }
        XCTAssertNil(store.selectedRouteID, "the pane button would stay on with no pane")
    }

    func testAFreshMapLetsGoOfARouteToo() async throws {
        let store = store()
        store.selectedRouteID = "gone"
        store.refreshAll()
        await until("the map") { self.cli.count("topology") == 1 }
        cli.answer("topology", nth: 0, try text("topology.json"))
        await until("the map") { store.tracks[.topology]?.phase == .fresh }
        XCTAssertNil(store.selectedRouteID)
    }

    func testASpeedTestLeavesARunningReadAlone() async throws {
        let store = store()
        store.refreshAll()
        await until("the read") { self.cli.count("topology") == 1 }
        store.runSpeedTest()
        await until("the speed test") { self.cli.count("--speed-test") == 1 }
        cli.answer("--speed-test", nth: 0, try text("topology.json"))
        await until("the end of the speed test") { !store.isRunningSpeedTest }
        XCTAssertEqual(store.tracks[.topology]?.phase, .refreshing)
    }

    /// The whole way: the CLI ends with 2 and plain text, the client calls it stopped, and the sheet says that nothing ran.
    func testExitTwoWithPlainTextRanNothing() async throws {
        let store = store(try JSONDecoder().decode(CLIApplyResult.self, from: Data(text("apply-dry-run-ok.json").utf8)))
        store.openApplyConfirmSheet()
        store.confirmApply()
        await until("the apply") { self.cli.count("--apply") == 1 }
        cli.answer("--apply", nth: 0, exit: 2, "unknown flag: --target")
        await until("the end of the apply") { store.applyFlow.phase == .reading }
        XCTAssertEqual(store.applyFlow.notice, SheetNotice(tone: .warn, lead: "Nothing ran.", text: "Unknown flag: --target."))
    }

    /// A refresh reads the plan already, and its answer has arrived but is not handled yet, when a sheet starts to wait.
    func testAnOlderPlanThatIsQueuedDoesNotFillAWaitingSheet() async throws {
        let store = store()
        store.refreshAll()
        await until("the background read of the plan") { self.cli.count("apply", "--dry-run") == 1 }
        cli.answer("apply", "--dry-run", nth: 0, try preview("plan-old"))
        // This blocks the main actor, so the answer waits in its queue, ahead of all that the sheet starts.
        Thread.sleep(forTimeInterval: 0.3)
        store.openApplyConfirmSheet()
        XCTAssertEqual(store.applyFlow.phase, .reading)
        await until("the read of the sheet") { self.cli.count("apply", "--dry-run") == 2 }
        await settle()
        XCTAssertEqual(store.applyFlow.phase, .reading)
        XCTAssertNil(store.applyDryRun)
        XCTAssertEqual(store.tracks[.plan]?.isReading, true, "the read of the sheet still runs")
    }

    func testAStoreThatStartsTwiceReadsOnce() async {
        let store = store()
        store.start()
        store.start()
        await until("the first read") { self.cli.count("status") >= 1 && self.cli.count("version") >= 1 }
        await settle()
        XCTAssertEqual([cli.count("status"), cli.count("version")], [1, 1])
    }

    func testAPlanReadStartsBeforeItsTask() {
        let store = store()
        store.previewPlan()
        XCTAssertEqual(store.tracks[.plan]?.isReading, true)
    }

    /// The helper went away after the status read, so only the map says that it is missing.
    func testAnyMissingAnswerLooksForTheHelperAgain() async throws {
        let store = HostStore(client: MinihostCLIClient(binaryPath: "/no/such/minihost", configPath: "/c.json", home: NSTemporaryDirectory(), runner: cli))
        setenv("MINIHOST_CLI_PATH", "/bin/ls", 1)
        defer { unsetenv("MINIHOST_CLI_PATH") }
        store.refreshAll()
        await until("the first reads") { self.cli.count("topology") == 1 && self.cli.count("status") == 1 }
        cli.answer("status", nth: 0, try text("status.json"))
        cli.answer("topology", nth: 0, exit: 127, "")
        await until("both answers") { store.tracks[.status]?.phase == .fresh && store.tracks[.topology]?.error?.kind == .missing }
        await until("the other reads") { self.cli.count("apply", "--dry-run") == 1 && self.cli.count("doctor") == 1 && self.cli.count("device") == 1 }
        cli.releaseAll()
        await until("the end") { !store.isRefreshing }
        store.refreshAll()
        XCTAssertEqual(store.client.binaryPath, "/bin/ls")
        XCTAssertEqual(store.client.configPath, "/c.json")
    }

    func testOfflineSinceIsTheFirstCheckThatSawIt() async throws {
        let store = store()
        func read(_ nth: Int, _ wan: String, _ at: String) async throws {
            let map = try text("topology.json", ["network": network(wan), "generated_at": at])
            store.runSpeedTest()
            await until("speed test \(nth)") { self.cli.count("--speed-test") == nth + 1 }
            cli.answer("--speed-test", nth: nth, map)
            await until("the end of speed test \(nth)") { !store.isRunningSpeedTest }
        }
        try await read(0, "down", "2026-12-21T13:10:00Z")
        XCTAssertEqual(store.offlineSince, "2026-12-21T13:10:00Z")
        try await read(1, "down", "2026-12-21T13:20:00Z")
        XCTAssertEqual(store.offlineSince, "2026-12-21T13:10:00Z", "kept")
        try await read(2, "up", "2026-12-21T13:30:00Z")
        XCTAssertNil(store.offlineSince)
        try await read(3, "down", "2026-12-21T13:40:00Z")
        XCTAssertEqual(store.offlineSince, "2026-12-21T13:40:00Z")
    }
}
