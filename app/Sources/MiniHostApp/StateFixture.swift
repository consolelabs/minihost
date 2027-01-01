#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import Foundation
import MiniHostCore

/// One drawn state: a file in Fixtures/states. It names its board, and holds only what differs from the base fixtures.
///   section, tab, pick, route, query   what is open. The section can be "menu" too. `network` with the tab `routes` is the Routes list that Network opened
///   now, errors   the time it is seen, and why a part could not be read: timedOut, stopped, badData, wrongVersion, missing
///   offlineSince, isRefreshing   what the store remembers
///   issues   entries of issues.json with their `job`, for a card about several steps
///   issue, asks, sendError, otherCopy    what became of the failure of the picked job, see `drawIssue`
///   terminalError             what osascript said
///   sheet   apply or rollback. With `phase`: reading, ready or running. With `answer`: how the CLI ended, with its `exit`. `again` is the plan read after it
///   fleet   keys that replace the ones in fleet.json. `node` is the picked one, `showsNodes` opens the menu, `runs` the sheet that runs the picked job. Without it there is one Mac
///   fleetError   the fleet command broke twice. `scroll`   how far down the page is
///   things   a scene of Fixtures/noa/scenes.json, for a page about the home. Without it only the name of the Mac is known
///   cards   the cards of Setup that are open, for example "storage"
///   storage   keys that replace the ones in storage.json, what fills the inside disk. Without it nobody asked. `size` of the window, for a long card
///   clean   the sheet of Clean Up: its `way`, and what a `run` did with the list of clean.json, with the `states` of the folders. `phase`: reading or working
///   logos, logoSearch   what the person chose, by the id of the job, and the picker with its search
///   home   what is open on Home, see `HomeSamples`. The section `copy` has keys of its own, see `CopySamples.swift`
///   agentChange   what an agent prepared. The section `agent` has keys of its own, see `AgentSamples.swift`
///   notes, logs   what an agent wrote about a job, by its name, and the end of its log. `gives` opens the question for an agent on a Mac that sends to no bot. `opens` opens the menu of a failed job
///   noSettings   the Mac of somebody without a settings file
///   ownWork, ownSpace   what Settings says of Mini Host itself: its memory in bytes, its seconds of the processor in how many `running`, and the bytes of its files
///   status, topology, devices, plan, doctor, loginItems, applyDryRun   keys that replace the ones in the base file, or null for no answer
struct StateFixture {
    let name: String
    let raw: [String: Any]
    let fixtures: URL

    var scroll: CGFloat { raw["scroll"] as? CGFloat ?? 0 }
    var size: CGSize { (raw["size"] as? [CGFloat]).map { CGSize(width: $0[0], height: $0[1]) } ?? CGSize(width: 1060, height: 720) }
    var isMenu: Bool { raw["section"] as? String == "menu" }
    var style: PageStyle { (raw["style"] as? String).flatMap(PageStyle.init) ?? .classic }
    var isSettings: Bool { raw["section"] as? String == "settings" }
    var isWide: Bool { raw["things"] != nil }

    static func all(in fixtures: URL) throws -> [StateFixture] {
        let files = try FileManager.default.contentsOfDirectory(at: fixtures.appendingPathComponent("states"), includingPropertiesForKeys: nil)
        return try files.filter { $0.pathExtension == "json" }.sorted { $0.path < $1.path }.map { file in
            guard let raw = try JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any], raw["board"] is String else {
                throw CLIError("\(file.lastPathComponent) is not a state with a board")
            }
            return StateFixture(name: file.deletingPathExtension().lastPathComponent, raw: raw, fixtures: fixtures)
        }
    }

    /// When the scene is seen, and what each reader of the scene said. Nil for a state without things.
    func scene() throws -> (now: String, answers: [String: ThingsReport])? {
        guard isWide else { return nil }
        let folder = fixtures.appendingPathComponent("noa")
        let all = try JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("scenes.json"))) as? [String: [String: Any]]
        guard let scene = (raw["things"] as? String).flatMap({ all?[$0] }), let now = scene["now"] as? String, let files = scene["answers"] as? [String: String] else {
            throw CLIError("\(name) names no scene of the home of Noa")
        }
        return (now, try files.mapValues { try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: folder.appendingPathComponent($0))) })
    }

    /// Walks the sheet the way the app does, so a picture cannot show a phase the app cannot reach.
    @MainActor
    private func openSheet(_ sheet: String, _ store: HostStore) throws {
        let phase = raw["phase"] as? String, exit = (raw["answer"] as? [String: Any])?["exit"] as? Int32 ?? 0
        if sheet == "apply" {
            store.applyFlow.open(canRun: phase == "reading" ? nil : store.applySheet.canConfirm)
            guard phase == "running" || raw["answer"] != nil else { return }
            _ = store.applyFlow.confirm(running: SheetEnd.running(steps: store.applyDryRun?.steps.count ?? 0, undo: false))
            guard let answer: CLIApplyResult = raw["answer"] == nil ? nil : try report("answer", base: "apply-result.json") else { return }
            let end = SheetEnd.apply(.success(CLIResponse(value: answer, exitCode: exit)), now: store.now)
            store.applyFlow.ended(end)
            if case .done(let line) = end { store.resultLine = line }
            // After a run or a refusal the app reads the plan again.
            if case .failed = end { return }
            store.applyDryRun = try report("again", base: "apply-dry-run-ok.json")
            store.applyFlow.previewEnded(canRun: store.applySheet.canConfirm)
        } else {
            store.rollbackPreview = try report("rollback", base: "rollback-dry-run.json")
            store.rollbackFlow.open(canRun: phase == "reading" ? nil : store.rollbackSheet.canConfirm)
            guard phase == "running" || raw["answer"] != nil else { return }
            _ = store.rollbackFlow.confirm(running: SheetEnd.running(steps: store.rollbackPreview?.reverted.count ?? 0, undo: true))
            guard let answer: CLIRollbackResult = raw["answer"] == nil ? nil : try report("answer", base: "rollback-result.json") else { return }
            let end = SheetEnd.rollback(.success(CLIResponse(value: answer, exitCode: exit)), now: store.now)
            store.rollbackFlow.ended(end)
            if case .done(let line) = end { store.resultLine = line }
        }
    }

    /// Walks the sheet of Clean Up: the list, and then what the record says of the run.
    @MainActor
    private func openCleanUp(_ clean: [String: Any], _ store: HostStore) throws {
        func answer(_ changes: Any?) throws -> CLIClean {
            var all = try JSONSerialization.jsonObject(with: Data(contentsOf: fixtures.appendingPathComponent("clean.json"))) as? [String: Any] ?? [:]
            guard let changes = changes as? [String: Any] else { return try JSONDecoder().decode(CLIClean.self, from: JSONSerialization.data(withJSONObject: all)) }
            // The states of the folders, in their order. The rest replaces a key.
            if let states = changes["states"] as? [String], let folders = all["folders"] as? [[String: Any]] {
                all["folders"] = zip(folders, states).map { folder, state in folder.merging(["state": state, "late": folder["state"] as? String == "ready" && !["removed", "trashed"].contains(state)]) { $1 } }
            }
            all.merge(changes) { $1 }
            return try JSONDecoder().decode(CLIClean.self, from: JSONSerialization.data(withJSONObject: all))
        }
        _ = store.cleanUp.open(CleanUpWay.of(clean["way"] as? String))
        if clean["phase"] as? String == "reading" { return }
        store.cleanUp.listed(.success(try answer(nil)))
        store.cleanUp.saw()
        guard let run = clean["run"], store.cleanUp.confirm() != nil else { return }
        let now = try answer(run)
        clean["phase"] as? String == "working" ? store.cleanUp.goesOn(now) : store.cleanUp.ended(now, error: nil)
    }

    /// `issue` is an entry of issues.json for the picked job. `asks` opens the card that asks before a send.
    @MainActor
    private func drawIssue(_ row: CLIJobRow?, _ store: HostStore) throws {
        guard let row else { return }
        let drawn = raw["issues"] as? [[String: Any]] ?? (raw["issue"] as? [String: Any]).map { [$0] }
        if let drawn {
            let entries = drawn.map { $0.merging(["job": row.id, "try": 1, "taken": false, "first_taken": false, "older_packets": [String](), "unsure": false, "mark": [String: Any]()]) { mine, _ in mine } }
            let decoder = JSONDecoder()
            decoder.dateDecodingStrategy = .iso8601
            store.loadIssues(drawing: try decoder.decode([IssueEntry].self, from: JSONSerialization.data(withJSONObject: entries)), error: (raw["sendError"] as? String).map { CLIError($0, exitCode: 127) }, block: raw["otherCopy"] == nil ? nil : IssueFile.otherCopyText)
        }
        if raw["gives"] != nil { store.asksAgent = row.id }
        if raw["asks"] != nil { store.pressIssue(.request, row) }
        store.showsPacketText = raw["showsText"] != nil
        store.showsIssueDetails = raw["showsDetails"] != nil
    }

    static func error(_ kind: String) throws -> CLIError {
        switch kind {
        case "timedOut": return CLIError("minihost timed out", exitCode: 124, kind: .timedOut)
        case "stopped": return CLIError("minihost exited 2 with empty output", exitCode: 2)
        case "badData": return CLIError("failed to decode minihost JSON", exitCode: 0, kind: .badData)
        case "missing": return CLIError("Mini Host cannot find its helper", exitCode: 127, kind: .missing)
        case "wrongVersion": return CLIError("Mini Host is older than its CLI. Install the app again.", exitCode: 0, kind: .wrongVersion)
        default: throw CLIError("no error named \(kind)")
        }
    }

    func report<T: CLIReport>(_ key: String, base: String) throws -> T? {
        if raw[key] is NSNull { return nil }
        var object = try JSONSerialization.jsonObject(with: Data(contentsOf: fixtures.appendingPathComponent(base))) as? [String: Any] ?? [:]
        object.merge(raw[key] as? [String: Any] ?? [:]) { _, new in new }
        return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
    }

    /// `apps` and `added` replace keys of apps.json and added.json, or are null for no answer. `look` is how the page Apps is looked at, `add` the sheet Add Machine, `nearby` the tab of Nearby devices.
    @MainActor
    private func drawApps(_ store: HostStore) throws {
        store.apps.draw(raw["apps"] == nil ? nil : try report("apps", base: "apps.json"), raw["added"] == nil ? nil : try report("added", base: "added.json"), error: (raw["appsError"] as? String).map { CLIError($0) })
        if let look = raw["look"] as? [String: Any] {
            store.apps.look.onlyNeedLook = look["onlyNeedLook"] as? Bool ?? false
            store.apps.look.byMachine = look["byMachine"] as? Bool ?? false
            store.apps.look.opened = Set(look["opened"] as? [String] ?? [])
            store.apps.look.picked = look["picked"] as? String
            if let order = (look["order"] as? String).flatMap(AppsPage.Order.init) { store.apps.look.order = order }
        }
        if let tab = (raw["nearby"] as? String).flatMap(ThingsStore.NearbyTab.init) { store.things.nearbyTab = tab }
        if let add = raw["add"] as? [String: String] {
            var flow = AddMachineFlow()
            (flow.host, flow.user, flow.name) = (add["host"] ?? "", add["user"] ?? "noa", add["name"] ?? "")
            if let way = add["way"].flatMap(AddMachine.Way.init) { (flow.way, flow.isPicked) = (way, true) }
            flow.candidate = add["candidate"]
            switch add["step"] {
            case "asking": flow.step = .asking
            case "command": flow.step = .command
            case "checking": flow.step = .checking
            case "connected": flow.step = .connected(store.apps.added?.machines.first)
            case let state?: if let trouble = AddMachine.trouble(CLIAddAnswer(state: state), name: flow.shownName) { flow.step = .trouble(trouble, isAsk: add["asked"] != nil) }
            case nil: break
            }
            store.apps.adding = flow
        }
    }

    @MainActor
    func store() throws -> HostStore {
        let things: ThingsStore? = raw["section"] as? String == "network" ? try WideSample.store(scene(), changes: raw["wide"]) : try drawnThings(raw)
        let store = HostStore(
            previewStatus: try report("status", base: "status.json"), previewDoctor: try report("doctor", base: "doctor.json"),
            previewLoginItems: try report("loginItems", base: "doctor-login-items.json"), previewTopology: try report("topology", base: "topology.json"),
            previewDevices: try report("devices", base: "device-list.json"), previewPlan: try report("plan", base: "plan.json"),
            previewApplyDryRun: try report("applyDryRun", base: "apply-dry-run.json"), previewLogs: OffscreenSnapshotRenderer.sampleLogs.merging(raw["logs"] as? [String: [String]] ?? [:]) { _, new in new }, things: try HomeSamples.things(of: self, raw) ?? things
        )
        // One home, one name in the sidebar. Only Reports needs the part `use`, so a state without a scene says nothing else of the home.
        if !isWide, !isMenu {
            var home = store.things.home
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(contentsOf: fixtures.appendingPathComponent("this-mac.json"))), exitCode: 0)), of: .use, now: Date())
            store.things.draw(home, store.things.told)
        }
        store.previewNotes = try (raw["notes"] as? [String: Any] ?? [:]).compactMapValues { FollowNote.decode(try JSONSerialization.data(withJSONObject: $0)) }
        // A drawn state is seen when its status was read, or at the time it names.
        store.fixedNow = try JobRunFormatting.parseDate(raw["now"] as? String ?? scene()?.now ?? store.status?.checkedAt ?? store.topology?.generatedAt)
        for (name, kind) in raw["errors"] as? [String: String] ?? [:] {
            guard let part = HostPart.allCases.first(where: { "\($0)" == name }) else { throw CLIError("no part named \(name)") }
            store.tracks[part] = ReadTrack(hasValue: store.tracks[part]?.hasValue ?? false, error: try Self.error(kind))
        }
        store.selectedSection = (raw["section"] as? String).flatMap(AppSection.named) ?? .overview
        if let tab = raw["tab"] as? String, let tab = HostStore.NetworkTab(rawValue: tab) { store.openNetwork(tab) }
        if let machine = raw["machine"] as? String { store.openMachine(machine) }
        if let pane = raw["pane"] as? String { store.settingsPane = SettingsPane(rawValue: pane) ?? .general }
        try drawApps(store)
        store.loginState = .on
        if let work = raw["ownWork"] { store.ownWork = try JSONDecoder().decode(OwnWork.self, from: JSONSerialization.data(withJSONObject: work)) }
        if let space = raw["ownSpace"] { store.ownSpace = try JSONDecoder().decode(OwnSpace.self, from: JSONSerialization.data(withJSONObject: space)) }
        if raw["noSettings"] != nil {
            store.cliVersion = CLIVersionReport(schemaVersion: 2, version: "20261221.135800-07515b2a3", configFound: false, configError: "missing", noSettings: true)
        } else { store.cliVersion = CLIVersionReport(schemaVersion: 2, version: "20261221.135800-07515b2a3", configPath: "/etc/minihost.toml", configFound: raw["noSettingsFile"] == nil, say: ["page.overview": "Studio mini, M4 Pro", "system.Estate monitor (Watchkeeper)": "Estate Monitor", "system.Host upkeep": "Host Upkeep"],
            jobNames: ["so.console.watchkeeper.user": "com.noa.host.watchkeeper-checks", "so.console.runnerpool.tunnel": "com.noa.host.runnerpool-tunnel-serve"], watchAutomation: "watch") }
        if raw["tab"] as? String == "routes" { store.openRoutes() }
        store.agentChange = try raw["agentChange"].flatMap { AgentChange(try JSONSerialization.data(withJSONObject: $0)) }
        store.storage = raw["storage"] == nil ? nil : try report("storage", base: "storage.json")
        if let clean = raw["clean"] as? [String: Any] { try openCleanUp(clean, store) }
        store.things.openedCards = Set((raw["cards"] as? [String] ?? []).compactMap { (name: String) in SetupRow.Card(rawValue: name) })
        store.fleet = raw["fleet"] == nil ? nil : try report("fleet", base: "fleet.json")
        if raw["fleetError"] != nil { for _ in 0 ..< 2 { store.fleetTrouble.ended(CLIError("x", exitCode: 124, kind: .timedOut), hadNodes: true) } }
        if let node = raw["node"] as? String { store.pickNode(node) }
        store.selectedJobID = raw["pick"] as? String
        store.selectedRouteID = raw["route"] as? String
        (store.logoChoices, store.logoSearch) = (LogoChoices(raw["logos"] as? [String: String] ?? [:]), raw["logoSearch"] as? String)
        store.offlineSince = raw["offlineSince"] as? String
        store.isRefreshing = raw["isRefreshing"] as? Bool ?? false
        store.search = raw["query"] as? String ?? ""
        let rows = store.status?.groups.flatMap(\.rows) ?? []
        try drawIssue(rows.first { $0.id == store.selectedJobID }, store)
        if raw["runs"] != nil, let row = rows.first(where: { $0.id == store.selectedJobID }) { store.requestRun(for: row) }
        if let error = raw["terminalError"] as? String {
            for script in store.status?.pendingScripts ?? [] { store.terminalNotices[script.path] = TerminalNotice.of(CLIError(error)) }
        }
        if let sheet = raw["sheet"] as? String { try openSheet(sheet, store) }
        return store
    }
}
#endif
