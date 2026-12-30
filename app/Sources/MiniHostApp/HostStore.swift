import AppKit
import Combine
import Foundation
import MiniHostCore
import UniformTypeIdentifiers

@MainActor
final class HostStore: ObservableObject {
    @Published var status: CLIStatusSnapshot? { didSet { list.remember(status?.groups.flatMap(\.rows) ?? []) } }
    /// The other nodes. Nil with an older CLI. A read that failed keeps the old answer, and its age makes the rows old.
    @Published var fleet: CLIFleetReport?
    @Published var fleetTrouble = FleetTrouble()
    /// The node on every page. Nil for all.
    @Published private(set) var pickedNode: String?
    /// Apart from `isRefreshing`: no page and no button waits for another node.
    @Published private(set) var isReadingFleet = false
    @Published var doctor: CLIDoctorReport?
    @Published var loginItemsDoctor: CLIDoctorReport?
    @Published var topology: CLITopologyReport? { didSet { list.remember(topology?.services ?? []) } }
    /// The logos, with the programs that earlier reads saw.
    private var list = Signs.catalog
    @Published var devices: CLIDeviceListReport?
    /// What fills the inside disk, as it was measured last.
    @Published var storage: CLIStorageReport?
    private var isReadingStorage = false, isMeasuringStorage = false, storageFailedAt: Date? // one that failed waits an hour
    @Published var plan: CLIPlanReport?
    @Published var applyDryRun: CLIApplyResult?
    @Published var lastApplyResult: CLIApplyResult?
    @Published var rollbackPreview: CLIRollbackResult?
    @Published var lastRollbackResult: CLIRollbackResult?

    /// The app was opened, and the window is not there yet.
    @Published var wantsWindow = false
    /// The first screen, asked for again.
    @Published var showsFirstAgain = false
    @Published var isRefreshing = false
    @Published var isRunningSpeedTest = false
    @Published var isScanningLoginItems = false
    @Published var applyFlow = SheetFlow()
    @Published var rollbackFlow = SheetFlow()
    /// How the last Apply or Rollback ended, on Setup until it is dismissed.
    @Published var resultLine: SheetNotice?
    @Published var applyPreviewError: String?
    @Published var rollbackPreviewError: String?
    /// What the app knows about each answer: read, old, or never read, and why.
    @Published var tracks: [HostPart: ReadTrack] = [:]
    /// Every failed job that was sent, and the card that is open.
    @Published private(set) var issues = IssueBook()
    /// Why the last send of a job failed. Never saved: the words are from Orca or macOS.
    @Published private(set) var sendErrors: [String: CLIError] = [:]
    /// The notes about sent jobs were lost, or could not be saved.
    @Published var issuesNote: String?
    @Published var showsPacketText = false
    @Published var showsIssueDetails = false
    /// What the open card shows, and what a job sends right now.
    private var cardPackets: [String: AgentHandoffPacket] = [:]
    /// Packets that wait for the first read, after the notes were lost.
    private var lostPackets: [PacketFolder.Note] = []
    private var lostWait = (reads: 0, since: Date.distantPast)
    /// Nothing is written before the notes were read, so a picture or a test never touches the ones of this user.
    private var areIssuesLoaded = false
    /// Only one copy of the app may change the notes.
    private var issueLock: IssueLock?
    /// One send at a time. Orca answers when a run has started, not when it has ended. What stops a second item for one failure is
    /// bot watch, which looks for an open item first.
    private var lastSend: Task<Void, Never>?
    /// Why the notes cannot be used at all, or the words of a picture.
    private var lockTrouble: String?
    /// Per script path, until the script is opened again.
    @Published var terminalNotices: [String: TerminalNotice] = [:]
    @Published var notice: String?

    @Published var selectedSection: AppSection = .overview {
        didSet {
            if selectedSection != .reports { Timing.shared.leaves() } else if oldValue != .reports { Timing.shared.opens("Reports") }
            chosenRow = nil
            if oldValue != selectedSection || showsRoutes { search = "" }
            showsRoutes = false
            // Another machine is only picked on the page Jobs.
            if selectedSection != .jobs, pickedNode != nil { pickedNode = nil }
            if selectedSection == .home { networkTab = .map } else if selectedSection == .network, networkTab == .map { networkTab = .addresses }
            readDue()
            readApps()
        }
    }
    /// The row of Network or Needs You that a click in the menu or on Overview led to.
    @Published var chosenRow: String?
    /// The Routes list in the place of Network. Every way to a page closes it, so "Open Network" in its pane leads back.
    @Published private(set) var showsRoutes = false
    func openRoutes() {
        openNetwork(.addresses)
        showsRoutes = true
    }
    func closeRoutes() { (showsRoutes, search) = (false, "") }
    /// The tab of Network. The sidebar leads back to the one that was open.
    enum NetworkTab: String, CaseIterable { case map = "Map", ports = "Open Ports", addresses = "Web Addresses" }
    @Published private(set) var networkTab = NetworkTab.map
    func openNetwork(_ tab: NetworkTab) {
        networkTab = tab
        selectedSection = tab == .map ? .home : .network
    }
    /// The machine whose page is open.
    @Published private(set) var machineID = Thing.thisMac
    func openMachine(_ id: String) { (machineID, selectedSection) = (id, .machines) }
    /// The pane that the window Settings opens with. Set by whoever wants that window.
    @Published var wantsSettings: SettingsPane?
    @Published var settingsPane = SettingsPane.general { didSet { settingsTrail.went(from: oldValue, to: settingsPane) } }
    /// Where Back and Forward of Settings lead.
    @Published private(set) var settingsTrail = SettingsTrail()
    func walkSettings(isBack: Bool) { if let pane = settingsTrail.walk(isBack: isBack, from: settingsPane) { settingsPane = pane } }
    @Published var cliVersion: CLIVersionReport? {
        // Settings that cannot be read say nothing about the names, so the last ones stay.
        didSet { if let cliVersion, cliVersion.configFound != false || cliVersion.noSettings == true { HostNames.current = cliVersion.names } }
    }
    @Published var loginState = LoginItem.State.unknown
    @Published var ownSpace: OwnSpace?
    @Published var ownWork: OwnWork?
    /// Why the last choice of a settings file did not hold.
    @Published var settingsFileNote: String?
    @Published private(set) var isChoosingFile = false
    private var versionTurns = ReadTurns()
    var readLogin: () -> LoginItem.State = LoginItem.read
    private var comesToFront: AnyCancellable?
    private var opensMenu: AnyCancellable?
    private var seesPorts: AnyCancellable?
    @Published private(set) var showsProblemCount: Bool
    @Published private(set) var showsLoad: Bool
    @Published private(set) var panelOff: Set<PanelPart>
    @Published private(set) var dockWhen: DockWhen
    @Published private(set) var readEvery: ReadEvery
    @Published private(set) var cleanUpWay: CleanUpWay
    /// The sheet of Clean Up, see CleanUpView.
    @Published var cleanUp = CleanUpFlow()
    var cleanStop: CommandStop?
    var cleanTask: Task<Void, Never>?
    var quitNow: () -> Void = { NSApp.reply(toApplicationShouldTerminate: true) }
    /// So many seconds the app waits after Quit. Then it ends the command, and the next list shows what is left.
    var quitLimit: TimeInterval = 60
    /// The folder that is on its way out gets its time after a Stop. Only then the command is killed.
    var cleanRunner: (CommandStop) -> CommandRunning = { SystemProcessRunner(grace: 1800, stop: $0) }
    func cleaner(_ stop: CommandStop) -> MinihostCLIClient { MinihostCLIClient(binaryPath: client.binaryPath, configPath: client.configPath, home: client.home, runner: cleanRunner(stop)) }
    private let preferences: AppPreferences
    /// The pages about the whole home, and what they read.
    let things: ThingsStore
    /// What runs on this Mac and on the machines that were added.
    let apps: AppsStore
    @Published var selectedJobID: String?
    @Published var selectedRouteID: String?
    /// What the list of the open page is filtered by. Another page starts with none.
    @Published var search = ""
    /// Show in Jobs opens the page on the failed jobs, once.
    var opensOnFailedJobs = false
    /// The logos that the person chose, in the settings of the app.
    @Published var logoChoices = LogoChoices()
    /// What the picker of logos is filtered by. Nil when it is closed.
    @Published var logoSearch: String? { didSet { logoNote = nil } }
    /// Why the last picture was not taken.
    @Published private(set) var logoNote: String?
    @Published var pendingJobRun: JobRunConfirmPresentation?

    /// A refresh asked for while one ran, for example after an apply. It runs when that one ends.
    private var refreshAgain = false
    private var statusAgain = false
    /// The window opened or a page was picked while a read ran.
    private var dueAgain = false
    private var pace = HostPace()
    /// What an agent prepared, until the person dismisses it or its steps are gone from the plan.
    @Published var agentChange: AgentChange?
    /// From the last apply preview, also while an open sheet keeps the older plan.
    @Published private(set) var changeState = ChangeState.unread
    private var planTurns = ReadTurns()
    private var rollbackTurns = ReadTurns()
    /// Per script path: only the last click says what happened.
    private var terminalTurns: [String: ReadTurns] = [:]
    private(set) var client: MinihostCLIClient
    /// The check that first saw no internet. It stays until one sees internet again.
    var offlineSince: String?
    /// Where scripts wait that need the password: `pending_dir` of the settings.
    var pendingDir: String { cliVersion?.pendingDir ?? "\(home)/.local/state/minihost-app/minihost-root" }
    private lazy var runController = JobRunConfirmController { [weak self] job in
        self?.executeKickstart(job)
    }
    private let userAgentsDir: String
    private let home: String
    private let previewLogs: [String: [String]]?
    private var pollTask: Task<Void, Never>?

    init(
        client: MinihostCLIClient = MinihostCLIClient(),
        previewStatus: CLIStatusSnapshot? = nil,
        previewDoctor: CLIDoctorReport? = nil,
        previewLoginItems: CLIDoctorReport? = nil,
        previewTopology: CLITopologyReport? = nil,
        previewDevices: CLIDeviceListReport? = nil,
        previewPlan: CLIPlanReport? = nil,
        previewApplyDryRun: CLIApplyResult? = nil,
        previewRollback: CLIRollbackResult? = nil,
        previewLogs: [String: [String]]? = nil,
        preferences: AppPreferences = AppPreferences(),
        things: ThingsStore? = nil
    ) {
        (self.preferences, self.things) = (preferences, things ?? .empty())
        apps = AppsStore { [configPath = client.configPath, home = client.home] in MinihostCLIClient(configPath: configPath, home: home) }
        logoChoices = LogoChoices(preferences.logos, folder: FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first?.appendingPathComponent("Mini Host/Logos"))
        (showsProblemCount, readEvery, cleanUpWay) = (preferences.showsProblemCount, preferences.readEvery, preferences.cleanUpWay)
        (showsLoad, panelOff, dockWhen) = (preferences.showsLoad, preferences.panelOff, preferences.dockWhen)
        self.things.readEvery = TimeInterval(preferences.readEvery.rawValue)
        self.things.measure(preferences.measuresUse)
        self.client = client
        self.home = client.home
        self.userAgentsDir = "\(client.home)/Library/LaunchAgents"
        self.status = previewStatus
        self.doctor = previewDoctor
        self.loginItemsDoctor = previewLoginItems
        self.topology = previewTopology
        self.devices = previewDevices
        self.plan = previewPlan
        self.applyDryRun = previewApplyDryRun
        self.rollbackPreview = previewRollback
        changeState = ChangeState.of(previewApplyDryRun)
        self.previewLogs = previewLogs
        fixedNow = JobRunFormatting.parseDate(previewStatus?.checkedAt)
        let loaded: [(HostPart, Bool)] = [
            (.status, status != nil), (.topology, topology != nil), (.devices, devices != nil), (.plan, plan != nil), (.doctor, doctor != nil),
        ]
        for (part, hasValue) in loaded { tracks[part] = ReadTrack(hasValue: hasValue) }
        // The owner may come back from System Settings, where the login item was allowed.
        comesToFront = NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification).sink { [weak self] _ in
            MainActor.assumeIsolated { if let self { self.loginState = self.readLogin() } }
        }
        // The numbers of the sidebar and of the menu bar count a new port at once.
        seesPorts = self.things.$ports.dropFirst().sink { [weak self] _ in MainActor.assumeIsolated { self?.objectWillChange.send() } }
        // Any menu of the app. SwiftUI does not tell each time that the one in the menu bar opens.
        opensMenu = NotificationCenter.default.publisher(for: NSMenu.didBeginTrackingNotification).sink { [weak self] _ in
            MainActor.assumeIsolated { self?.menuOpens() }
        }
    }

    deinit {
        pollTask?.cancel()
    }

    /// The menu bar is about every node, whatever is picked in the window.
    var menuPresentation: MenuPresentation { miniMenu.with(allNodes.warnings) }

    var miniMenu: MenuPresentation {
        MenuPresentation.build(status: status, needsYou: needsYou, error: tracks[.status]?.error, isOld: reads.isOld(.status, now: now), now: now)
    }

    /// What Overview says about the picked nodes. The page of another node has no word about the Mini.
    func overviewMenu(_ nodes: NodeJobs) -> MenuPresentation { (nodes.showsMini ? miniMenu : MenuPresentation.build(status: nil)).with(nodes.pageWarnings) }

    /// The one list of what only the owner can do, on every node.
    var needsYou: NeedsYouList {
        NeedsYouList(status: status, plan: plan, applyDryRun: applyDryRun, topology: topology, change: changeState.change, nodes: allNodes.others, agentChange: agentChange)
    }

    /// Needs You of the picked node.
    func needsYou(_ nodes: NodeJobs) -> NeedsYouList {
        if let other = nodes.other { return NeedsYouList(only: other) }
        return nodes.picked == nil ? needsYou : NeedsYouList(status: status, plan: plan, applyDryRun: applyDryRun, topology: topology, change: changeState.change, agentChange: agentChange)
    }

    /// The one list of the Jobs page and of the menu of nodes.
    var nodeJobs: NodeJobs { nodeJobs(pickedNode) }
    var allNodes: NodeJobs { nodeJobs(nil) }
    func nodeJobs(_ picked: String?) -> NodeJobs {
        NodeJobs(status, fleet, picked: picked, now: now, maxAge: reads.maxAge(.devices), error: mayHaveNodes ? fleetTrouble.text : nil, isMiniOld: reads.isOld(.status, now: now), helper: client.binaryPath)
    }

    /// Without this a Mac that is alone would get a line about nodes when Tailscale is off.
    private var mayHaveNodes: Bool {
        preferences.hasNodes ?? (devices.map { $0.devices.contains { !$0.primaryHost && $0.state == "joined" } || !$0.isolationRules.isEmpty } ?? false)
    }

    private var isOnOtherNode: Bool { pickedNode != nil && pickedNode != JobNode.mini.id }

    /// The dot of the Mini: gray before its first answer, amber when the last read failed or is old.
    var miniTone: PillTone { reads.isOld(.status, now: now) ? .warn : status == nil ? .muted : .ok }

    func cover(_ nodes: NodeJobs) -> PageCover? { reads.cover(for: selectedSection, nodes, showsRoutes: showsRoutes) }

    func jobsSubtitle(_ nodes: NodeJobs) -> String {
        let hasOtherRows = status != nil || nodes.other != nil || (nodes.picked == nil && !nodes.groups.isEmpty)
        return hasOtherRows ? nodes.subtitle ?? HumanNaming.jobsSubtitle(status) : HumanNaming.jobsSubtitle(status, error: tracks[.status]?.error)
    }

    func pickNode(_ id: String?) {
        pickedNode = id
        dropMissingJob()
    }

    var reads: HostReads {
        var reads = HostReads(status: status, topology: topology, devices: devices, plan: plan, doctor: doctor, errors: tracks.compactMapValues(\.error))
        reads.version = cliVersion
        reads.readEvery = TimeInterval(readEvery.rawValue)
        reads.isWindowOpen = things.window != .closed || pollTask == nil // a picture has no window and no pace
        return reads
    }

    var settings: SettingsState { isBeforeFirstLook ? .neverLooked : reads.settings }
    /// This Mac has no settings: no page offers a change.
    var onlyLooks: Bool { reads.onlyLooks }

    /// Set only by the screenshots, so an age in a picture never changes.
    var fixedNow: Date?
    var now: Date { fixedNow ?? Date() }

    var networkSummary: NetworkAttentionSummary {
        NetworkAttentionSummary.evaluate(topology: topology, devices: devices, status: status, ports: PortRows.issues(things.home, things.ports), now: now)
    }

    func start() {
        guard pollTask == nil else { return }
        loadIssues()
        poll()
        read(dueParts, byItself: false)
        readCLIVersion()
        readStorage()
        things.start()
    }

    /// The kept sizes. When the one measurement of a day is due, it starts here too, and never because somebody opened the card.
    func readStorage() {
        guard pollTask != nil, !isReadingStorage else { return }
        isReadingStorage = true
        let c = client
        Task {
            if case .success(let answer) = await Blocking(priority: .utility, operation: { c.fetchStorage() }).value { storage = answer.value }
            isReadingStorage = false
        }
    }

    private func measureStorage() {
        // A failure waits an hour. When the clock went back since, the time is negative and counts as over.
        guard pollTask != nil, !isMeasuringStorage, storage?.isDue(now) == true, storageFailedAt.map({ (0 ... 3600).contains(now.timeIntervalSince($0)) }) != true else { return }
        isMeasuringStorage = true
        let c = client
        Task {
            switch await Blocking(priority: .background, operation: { c.measureStorage() }).value {
            case .success(let answer): (storage, storageFailedAt) = (answer.value, nil)
            case .failure: storageFailedAt = now
            }
            isMeasuringStorage = false
            if storageFailedAt != nil { readStorage() } // the kept report still says that one runs
        }
    }

    private func poll() {
        pollTask?.cancel()
        pollTask = HostPollLoop.start(owner: self, intervalNanoseconds: UInt64(readEvery.rawValue) * 1_000_000_000) { store, _ in store.tick() }
    }

    func tick() {
        // Numbers get old by the clock too, also when no read ends.
        objectWillChange.send()
        readAgentChange()
        measureStorage()
        if storage?.isRunning != false || isMeasuringStorage || selectedSection == .setup && things.window != .closed { readStorage() }
        if !isRefreshing { readDue() }
        readApps()
    }

    /// Only while somebody looks at a page that shows them.
    private func readApps() {
        guard pollTask != nil, showsLoad || things.window != .closed && [.overview, .apps, .machines].contains(selectedSection) else { return }
        apps.readIfLate(every: TimeInterval(readEvery.rawValue))
    }

    /// The panel of the menu bar opened.
    func panelOpens() {
        menuOpens()
        if pollTask != nil { apps.readIfLate(every: 20) }
    }

    /// What the person looks at. What is older than the pace of an open window is read at once, and its age stays on the page until then.
    func look(_ window: HomeWindow) {
        things.window = window
        readDue()
        readApps()
    }

    /// The menu shows what it has, and what is late for an open window is read now.
    private func menuOpens() {
        storyTurn += 1
        for part in pace.due(.open, on: .overview, readEvery: TimeInterval(readEvery.rawValue), now: now) { pace.forget(part) }
        readDue()
        things.readLate()
    }

    private var dueParts: Set<HostPart> {
        var trouble = Set(tracks.filter { $0.value.error != nil }.keys)
        if topology?.hasFault == true { trouble.insert(.topology) }
        if plan?.hasFault == true || applyDryRun?.hasFault == true { trouble.insert(.plan) }
        return pace.due(things.window, on: selectedSection, trouble: trouble, readEvery: TimeInterval(readEvery.rawValue), now: now)
    }

    /// The settings file and the folder of the waiting root steps, with the time of their last change.
    private func planFiles() -> [String: Date] {
        let paths = [client.configPath ?? cliVersion?.configPath, pendingDir].compactMap { $0 }
        return Dictionary(paths.map { path in
            let file = URL(fileURLWithPath: path).resolvingSymlinksInPath().path
            return (path, (try? FileManager.default.attributesOfItem(atPath: file))?[.modificationDate] as? Date ?? .distantPast)
        }) { first, _ in first }
    }

    private func readDue() {
        guard pollTask != nil else { return }
        Timing.shared.step("agent files") { readAgentChange() }
        guard !isRefreshing else { return dueAgain = true }
        Timing.shared.step("settings files") { pace.sees(planFiles()) }
        Timing.shared.step("start of due reads") { read(dueParts, byItself: true) }
    }

    private func readAgentChange() {
        let change = AgentFiles(home: home).change
        if change != agentChange { agentChange = change }
    }

    /// It takes away what the agent wrote. The plan and its steps stay.
    func dismissAgentChange() {
        if let agentChange { AgentFiles(home: home).dismiss(agentChange) }
        readAgentChange()
    }

    func setReadEvery(_ value: ReadEvery) {
        (readEvery, preferences.readEvery) = (value, value)
        things.readEvery = TimeInterval(value.rawValue)
        if pollTask != nil { poll() }
    }

    /// A list that is open keeps the way it was made for.
    func setCleanUpWay(_ value: CleanUpWay) { (cleanUpWay, preferences.cleanUpWay) = (value, value) }
    func setShowsProblemCount(_ value: Bool) { (showsProblemCount, preferences.showsProblemCount) = (value, value) }
    func setShowsLoad(_ value: Bool) {
        (showsLoad, preferences.showsLoad) = (value, value)
        readApps()
    }
    func setPanel(_ part: PanelPart, isOn: Bool) {
        if isOn { panelOff.remove(part) } else { panelOff.insert(part) }
        preferences.panelOff = panelOff
    }
    func setDockWhen(_ value: DockWhen) {
        (dockWhen, preferences.dockWhen) = (value, value)
        DockIcon.shared.follow(value)
    }

    /// The one list that every page asks for a logo.
    var logos: SignCatalog {
        var all = list
        all.chosen = logoChoices
        return all
    }

    /// Nil lets Mini Host choose.
    func chooseLogo(_ picture: String?, for id: String) {
        logoChoices.choose(picture, for: id)
        (preferences.logos, logoSearch) = (logoChoices.byID, nil)
    }

    func addLogo(_ file: URL, for id: String) {
        if let note = logoChoices.add(file, for: id, canDraw: { NSImage(data: $0)?.isValid == true }) { return logoNote = note }
        (preferences.logos, logoSearch) = (logoChoices.byID, nil)
    }

    func setMeasuresUse(_ value: Bool) {
        preferences.measuresUse = value
        things.measure(value)
    }

    /// What the number in the menu bar counts, on every node.
    var attention: AttentionList { attention(allNodes) }
    func attention(_ nodes: NodeJobs) -> AttentionList {
        AttentionList(nodes, book: issues, stories: stories, hasAgent: watchAutomation != nil, network: networkSummary, needsYou: needsYou(nodes), now: now)
    }
    var problemCount: Int { attention.count }

    /// Opens the page of the row, with the row chosen.
    func show(_ row: AttentionRow) {
        if row.section == .jobs { return jumpToJob(row.id) }
        if row.section == .network { return showNetwork(row.id) }
        selectedSection = row.section
        chosenRow = row.id
    }
    /// A row of Network. A port stands on another tab than a way in.
    func showNetwork(_ id: String) {
        openNetwork(id.hasPrefix(PortRows.look) ? .ports : .addresses)
        chosenRow = id
    }

    func readCLIVersion() { Task { await askVersion() } }

    /// Settings opened: what macOS says of the app itself, and how large the own files are. Nothing asks again by the clock.
    func readOwnUse() {
        ownWork = .read()
        let (app, user) = (Bundle.main.bundlePath, home)
        Task { ownSpace = await Blocking(priority: .utility) { OwnSpace.read(app: app, home: user) }.value }
    }

    /// Of several reads only the one that started last counts.
    @discardableResult
    private func askVersion() async -> CLIVersionReport? {
        let turn = versionTurns.begin(), c = client
        guard case .success(let answer) = await Blocking(priority: .utility, operation: { c.fetchVersion() }).value else { return nil }
        if versionTurns.isLast(turn) { cliVersion = answer.value }
        return answer.value
    }

    /// The app was started with MINIHOST_CONFIG_PATH, which is stronger than any choice.
    var isSettingsFileFixed: Bool { client.configPath != nil }

    /// A choice holds only when the CLI says so. Otherwise the old config.toml comes back.
    func chooseSettingsFile(_ path: String) {
        guard !isSettingsFileFixed, !isChoosingFile else { return }
        switch HostSettingsFile.choose(path, home: home) {
        case .failure(let error): settingsFileNote = error.message
        case .success(let old):
            (settingsFileNote, isChoosingFile) = (nil, true)
            Task {
                if let why = HostSettingsFile.refusal(await askVersion(), chosen: path) {
                    settingsFileNote = "\(why) " + (old.putBack() ? "Nothing was changed." : "\(HostSettingsFile.shortPath) could not be put back. Look at it.")
                    await askVersion()
                }
                isChoosingFile = false
                refreshAll()
            }
        }
    }

    /// A link that leads to a card of Setup. The card can be closed, so the link opens it.
    func openSetup(_ card: SetupRow.Card) {
        things.openedCards.insert(card)
        things.linkedCard = card
        selectedSection = .setup
    }

    /// Reads one answer, and gives its text. A failed read keeps the old value and says why.
    @discardableResult
    private func read<T: CLIReport>(
        _ part: HostPart, _ fetch: @escaping @Sendable () -> Result<CLIResponse<T>, CLIError>, keep: @MainActor (T) -> Void
    ) async -> String? {
        guard tracks[part, default: ReadTrack()].start() else { return nil }
        let result = await Blocking(priority: .utility) { fetch() }.value
        switch result {
        case .success(let answer):
            keep(answer.value)
            tracks[part]?.end(nil)
        case .failure(let error):
            tracks[part]?.end(error)
        }
        if part == .status {
            dropMissingJob()
        }
        if part == .topology { dropMissingRoute() }
        return try? result.get().text
    }

    private func keep(_ report: CLITopologyReport) {
        topology = report.keeping(topology)
        offlineSince = NetworkTrouble.offlineSince(offlineSince, report)
    }

    /// What this answer knows better than the map.
    private func updateMap(_ report: CLIStatusSnapshot) {
        guard let old = topology else { return }
        let map = old.with(report)
        guard map != old else { return }
        topology = map
        guard map.network != old.network else { return }
        offlineSince = NetworkTrouble.offlineSince(offlineSince, map, seen: report.internetReadAt)
        // The rest of the map is from before.
        pace.forget(.topology)
    }

    /// The one amber line of a page: old or unread numbers first, then a network fault.
    var pageLine: PageLine? {
        // The page of another node has no number of the Mini. `NodeLine` speaks for that node.
        if isOnOtherNode, !showsRoutes { return nil }
        if let line = reads.line(for: selectedSection, now: now) {
            // Jobs of other nodes can stand under it.
            guard selectedSection == .jobs, status == nil, fleet != nil, nodeJobs.hasOthers else { return line }
            return line.aboutTheMini
        }
        guard selectedSection == .network else { return nil }
        return NetworkTrouble.line(topology: topology, status: status, offlineSince: offlineSince, now: now)
    }

    /// `queued`: when a refresh runs already, read once more after it. A tick of the clock does not need that.
    func refreshStatusOnly(queued: Bool = false) {
        if isRefreshing { statusAgain = statusAgain || queued }
        guard !isRefreshing else { return }
        read([.status], byItself: false)
    }

    func refreshAll() {
        if isRefreshing { refreshAgain = true }
        guard !isRefreshing else { return }
        if pollTask != nil { apps.read() }
        read(Set(HostPart.allCases), byItself: false)
    }

    /// `byItself`: no person asked for it, so a slow part of the status may come from an earlier read.
    private func read(_ parts: Set<HostPart>, byItself: Bool) {
        guard !parts.isEmpty else { return }
        isRefreshing = true
        if parts.contains(.plan) { pace.sees(planFiles()) }
        pace.starts(parts, at: now)
        if parts.contains(.devices) { notice = nil }
        // Try again after an install: the helper may be in another place now.
        if tracks.values.contains(where: { $0.error?.kind == .missing }) { client = MinihostCLIClient(configPath: client.configPath, home: home, runner: client.runner) }
        let c = client
        Task {
            async let status: Void = readPart(.status, of: parts, c, byItself: byItself)
            async let doctor: Void = readPart(.doctor, of: parts, c, byItself: byItself)
            async let topology: Void = readPart(.topology, of: parts, c, byItself: byItself)
            async let devices: Void = readPart(.devices, of: parts, c, byItself: byItself)
            async let plan: Void = readPart(.plan, of: parts, c, byItself: byItself)
            _ = await (status, doctor, topology, devices, plan)
            isRefreshing = false
            if cliVersion == nil { readCLIVersion() }
            runQueuedRefresh()
        }
    }

    private func readPart(_ part: HostPart, of parts: Set<HostPart>, _ c: MinihostCLIClient, byItself: Bool) async {
        guard parts.contains(part) else { return }
        switch part {
        case .status:
            let answer = await read(.status, { c.fetchStatus(kept: byItself) }, keep: { keep($0) })
            if parts.contains(.devices) { readFleet(c, miniStatus: answer) }
        case .doctor: await read(.doctor, { c.fetchDoctor() }, keep: { self.doctor = $0 })
        case .topology: await read(.topology, { c.fetchTopology() }, keep: { self.keep($0) })
        case .devices: await read(.devices, { c.fetchDevices(live: true) }, keep: { self.devices = $0 })
        case .plan: await readPlanInBackground()
        }
    }

    /// Nobody waits for it. The first read shows what the last run saved, because a node can need many seconds.
    private func readFleet(_ c: MinihostCLIClient, miniStatus: String?) {
        guard !isReadingFleet else { return }
        isReadingFleet = true
        let isFirst = fleet == nil
        Task {
            if isFirst { keep(await Blocking(priority: .utility) { c.fetchFleet(last: true) }.value) }
            let answer = await Blocking(priority: .utility) { c.fetchFleet(miniStatus: miniStatus) }.value
            keep(answer)
            fleetTrouble.ended(answer.error, hadNodes: preferences.hasNodes == true)
            isReadingFleet = false
        }
    }

    private func keep(_ answer: Result<CLIResponse<CLIFleetReport>, CLIError>) {
        guard case .success(let report) = answer else { return }
        fleet = report.value
        preferences.hasNodes = allNodes.hasOthers || !report.value.broken.isEmpty
        let nodes = nodeJobs
        if pickedNode != nodes.picked { pickedNode = nil }
        dropMissingJob()
    }

    private func runQueuedRefresh() {
        let (all, statusOnly, due) = (refreshAgain, statusAgain, dueAgain)
        (refreshAgain, statusAgain, dueAgain) = (false, false, false)
        if all { return refreshAll() }
        if statusOnly { refreshStatusOnly() }
        if due { readDue() }
    }

    /// The plan and its apply preview are one thing on screen, so one failed read makes both old.
    /// `turn` is taken by the caller, before any wait. An answer whose turn is over can be from before the last apply.
    private func readPlan(turn: Int) async {
        let c = client
        let (planResult, previewResult) = await Blocking(priority: .utility) { () -> (Result<CLIPlanReport, CLIError>, Result<CLIResponse<CLIApplyResult>, CLIError>) in
            let preview = c.previewApply()
            // While a change is open the preview stops before its plan, and an older CLI never sends one.
            guard case .success(let answer) = preview, let plan = answer.value.plan else { return (c.fetchPlan().map(\.value), preview) }
            return (.success(plan), preview)
        }.value
        guard planTurns.isLast(turn) else { return }
        if case .success(let answer) = previewResult { changeState = ChangeState.of(answer.value, helper: c.binaryPath) }
        // An open sheet keeps the plan it shows. Only a sheet that waits for a plan takes the new one.
        if applyFlow.isOpen, applyFlow.phase != .reading {
            tracks[.plan]?.end(tracks[.plan]?.error)
            return
        }
        var error: CLIError?
        switch planResult {
        case .success(let answer): plan = answer
        case .failure(let e): error = e
        }
        switch previewResult {
        case .success(let answer): (applyDryRun, applyPreviewError) = (answer.value, nil)
        // Without settings nothing can be applied, and the plan says so.
        case .failure where plan?.isWithoutSettings == true: (applyDryRun, applyPreviewError) = (nil, nil)
        case .failure(let e): (applyPreviewError, error) = (e.message, error ?? e)
        }
        tracks[.plan]?.end(error)
        applyFlow.previewEnded(canRun: applySheet.canConfirm)
    }

    func runSpeedTest() {
        guard !isRunningSpeedTest else { return }
        isRunningSpeedTest = true
        let c = client
        Task {
            let res = await Blocking(priority: .userInitiated) { c.fetchTopology(speedTest: true) }.value
            switch res {
            case .success(let r): keep(r.value); tracks[.topology, default: ReadTrack()].gotValue(); dropMissingRoute(); notice = "Speed test updated."
            case .failure(let e): notice = e.message
            }
            isRunningSpeedTest = false
        }
    }

    func scanLoginItems() {
        guard !isScanningLoginItems else { return }
        isScanningLoginItems = true
        let c = client
        Task {
            let res = await Blocking(priority: .userInitiated) { c.fetchDoctor(loginItems: true) }.value
            switch res {
            case .success(let r): loginItemsDoctor = r.value; notice = "Login items scan complete."
            case .failure(let e): notice = e.message
            }
            isScanningLoginItems = false
        }
    }

    var applySheet: ApplySheetPresentation {
        ApplySheetPresentation.build(preview: applyDryRun, isLoading: false, isApplying: applyFlow.phase == .running, errorMessage: applyPreviewError)
    }

    func blockReason(_ code: String?, _ error: String?, gate: CLIHumanGate?) -> BlockReason? {
        (gate == nil ? code : "human_gate_required").map { BlockReason.of(code: $0, error: error) }
    }

    var rollbackSheet: RollbackSheetPresentation { rollbackPresentation(isLoading: rollbackFlow.phase == .reading) }

    private func rollbackPresentation(isLoading: Bool) -> RollbackSheetPresentation {
        RollbackSheetPresentation.build(
            preview: rollbackPreview, isLoading: isLoading, isRollingBack: rollbackFlow.phase == .running,
            errorMessage: rollbackPreviewError, lastApply: lastApplyResult, applyDryRun: applyDryRun, plan: plan
        )
    }

    /// Reads the plan from now on, for the button and for a sheet that waits.
    func previewPlan() {
        // Both now, not inside the task: an older read that ends before the task starts must find its turn over.
        let turn = planTurns.begin()
        pace.starts([.plan], at: now)
        _ = tracks[.plan, default: ReadTrack()].start()
        Task { await readPlan(turn: turn) }
    }

    private func readPlanInBackground() async {
        guard tracks[.plan, default: ReadTrack()].start() else { return }
        await readPlan(turn: planTurns.begin())
    }

    func openApplyConfirmSheet() {
        guard !isOnOtherNode, !onlyLooks else { return }
        applyFlow.open(canRun: applyDryRun == nil ? nil : applySheet.canConfirm)
        if applyFlow.phase == .reading { previewPlan() }
    }

    func applyAgain() {
        applyFlow.again()
        previewPlan()
    }

    func confirmApply() {
        guard applySheet.canConfirm, let preview = applyDryRun,
              applyFlow.confirm(running: SheetEnd.running(steps: preview.steps.count, undo: false)) else { return }
        resultLine = nil
        let c = client
        Task {
            let res = await Blocking(priority: .userInitiated) {
                c.executeApply(confirmedPlanID: preview.planID, preview: preview, target: preview.target)
            }.value
            if case .success(let r) = res { lastApplyResult = r.value }
            let end = SheetEnd.apply(res, now: now)
            applyFlow.ended(end)
            switch end {
            case .done(let line): resultLine = line; previewPlan(); refreshAll()
            case .refused: previewPlan()
            case .failed: previewPlan(); refreshStatusOnly(queued: true)
            }
        }
    }

    func openRollbackConfirmSheet() {
        guard !isOnOtherNode, !onlyLooks else { return }
        rollbackFlow.open(canRun: nil)
        readRollback()
    }

    func rollbackAgain() {
        rollbackFlow.again()
        readRollback()
    }

    private func readRollback() {
        (rollbackPreview, rollbackPreviewError) = (nil, nil)
        let turn = rollbackTurns.begin()
        let c = client
        Task {
            let res = await Blocking(priority: .userInitiated) { c.previewRollbackLatest() }.value
            // The sheet was closed and opened again: only the last open counts.
            guard rollbackTurns.isLast(turn) else { return }
            switch res {
            case .success(let r): rollbackPreview = r.value
            case .failure(let e): rollbackPreviewError = e.message
            }
            rollbackFlow.previewEnded(canRun: rollbackPresentation(isLoading: false).canConfirm)
        }
    }

    func confirmRollback() {
        guard rollbackSheet.canConfirm, let preview = rollbackPreview,
              rollbackFlow.confirm(running: SheetEnd.running(steps: preview.reverted.count, undo: true)) else { return }
        resultLine = nil
        let c = client
        Task {
            let res = await Blocking(priority: .userInitiated) {
                c.executeRollbackLatest(confirmedPlanID: preview.planID, preview: preview)
            }.value
            if case .success(let r) = res { lastRollbackResult = r.value }
            let end = SheetEnd.rollback(res, now: now)
            rollbackFlow.ended(end)
            switch end {
            case .done(let line): resultLine = line; previewPlan(); refreshAll()
            case .refused: readRollback()
            case .failed: previewPlan(); refreshStatusOnly(queued: true)
            }
        }
    }

    /// The log of the job a failed step is about, when the job is known.
    func logPath(forFailed flow: SheetFlow, subjects: [String: String]) -> String? {
        let rows = status?.groups.flatMap(\.rows) ?? []
        return flow.notice?.failedSteps.compactMap { id in rows.first { $0.name == subjects[id] }?.logPath }.first
    }

    func requestRun(for row: CLIJobRow) {
        guard !onlyLooks else { return }
        runController.request(for: row, in: status?.groups.flatMap(\.rows) ?? [])
        pendingJobRun = runController.pending.map { allNodes.hasOthers ? $0.naming(.mini) : $0 }
    }

    func cancelJobRun() {
        runController.cancel()
        pendingJobRun = runController.pending
    }

    func confirmJobRun() {
        runController.confirm()
        pendingJobRun = runController.pending
    }

    private func executeKickstart(_ job: CLIJobRow) {
        let dir = userAgentsDir
        let h = home
        Task {
            let res = await Blocking(priority: .userInitiated) {
                HostActions.kickstartUserJob(job, userAgentsDir: dir, home: h)
            }.value
            switch res {
            case .success:
                notice = "Restarted \(HumanNaming.jobTitle(job.name))"; refreshStatusOnly()
            case .failure(let e): notice = e.message
            }
        }
    }

    // MARK: - Hand to agent

    private var stateDir: String { "\(home)/.local/state/minihost-app" }
    /// Every version makes its notes about jobs at its first full start.
    var wasUsedBefore: Bool { IssueFile(dir: stateDir).wasMade }
    private var packets: PacketFolder { PacketFolder(dir: "\(stateDir)/handoff") }
    private var rows: [CLIJobRow] { status?.groups.flatMap(\.rows) ?? [] }
    func packetText(for job: String) -> String? {
        if asksAgent == job, let row = rows.first(where: { $0.id == job }) { return askText(row) }
        return cardPackets[job]?.jsonText
    }
    private var watchAutomation: String? { cliVersion?.watchAutomation }
    /// Why this copy sends nothing now. Nil when it can.
    var sendBlock: String? {
        guard areIssuesLoaded else { return lockTrouble }
        if issueLock == nil { return lockTrouble ?? IssueFile.otherCopyText }
        return lostPackets.isEmpty ? nil : "Mini Host still looks for the jobs of its lost notes. It sends nothing until then."
    }
    private static let lostText = "Mini Host lost its notes about sent jobs. A job can show as open while an agent works on it."

    /// The entries are drawn or read once. `entries` are for a picture.
    func loadIssues(drawing entries: [IssueEntry]? = nil, error: CLIError? = nil, block: String? = nil) {
        if let entries {
            (lockTrouble, issuesNote) = (block, block)
            issues = IssueBook(drawing: entries)
            for entry in entries { sendErrors[entry.job] = error }
            status = status?.marked(with: issues)
            return
        }
        guard issueLock == nil else { return }
        let oldBlock = sendBlock
        areIssuesLoaded = true
        let file = IssueFile(dir: stateDir)
        switch file.hold() {
        case .success(let lock): (issueLock, lockTrouble) = (lock, nil)
        case .failure(let error):
            lockTrouble = "The notes about sent jobs cannot be used: \(error.message). Mini Host sends nothing."
            issuesNote = lockTrouble
            return
        }
        // The line goes with the block that it is about.
        if issuesNote == oldBlock || issueLock == nil { issuesNote = issueLock == nil ? IssueFile.otherCopyText : nil }
        switch file.load(holding: issueLock) {
        case .entries(let saved):
            issues = IssueBook(saved, now: now, isGone: packets.isGone)
            // Bot watch can have taken a packet while the app was closed.
            issues.packetsTaken(packets.taken(), now: now)
            issues.findRewrites(packets.notes())
        case .lost where issueLock != nil:
            (lostPackets, lostWait) = (packets.notes(), (0, now))
            issuesNote = Self.lostText
            // The first save makes the file good again, so it has to wait for the packets of `keep`.
            return
        case .lost: break
        }
        // Only after the entries are on the disk: a packet that one of them names has to stay.
        if issueLock != nil, saveIssues() == nil { packets.tidyTaken(except: issues.entries.values.reduce(into: []) { $0.formUnion($1.packets) }, now: now) }
    }

    private func keep(_ report: CLIStatusSnapshot) {
        updateMap(report)
        let rows = report.groups.flatMap(\.rows)
        // The other copy may have ended, or changed the notes since.
        if areIssuesLoaded, issueLock == nil, issues.card == nil { loadIssues() }
        if areIssuesLoaded {
            // An answer with silent probes or with a damaged record can miss a job, so nothing is gone then.
            let isWhole = report.errors.isEmpty && report.groups.allSatisfy { $0.unreadable == 0 }
            for note in lostPackets {
                guard let row = rows.first(where: { $0.name == note.label }) else { continue }
                issues.addFromPacket(row.id, packet: note.file, sentAt: note.sentAt, isTaken: note.isTaken, row: row, now: now)
            }
            if !lostPackets.isEmpty { waitForLostJobs(report, isWhole: isWhole) }
            issues.packetsTaken(packets.taken(), now: now)
            let asked = issues.cards.map(\.job)
            issues.read(rows, isWhole: isWhole, every: TimeInterval(readEvery.rawValue), now: now)
            keepCardPacket(in: report)
            // The question goes on with the steps that are left, so the pane does too.
            if let picked = selectedJobID, asked.contains(picked), let next = issues.card?.job, issues.state(picked) != .asking { selectedJobID = next }
            writePacketsAgain(in: report)
            for job in issues.takeGone() { notice = "\(HumanNaming.jobTitle(job.split(separator: ":").last.map(String.init) ?? job)) is not on this Mac any more" }
            if issueLock != nil { saveIssues() }
        }
        status = report.marked(with: issues)
    }

    /// A probe can be silent for ever, so the wait ends: at the third read when five minutes are over, and at the fifth in any case.
    private func waitForLostJobs(_ report: CLIStatusSnapshot, isWhole: Bool) {
        let labels = Set(report.groups.flatMap(\.rows).map(\.name))
        lostPackets.removeAll { labels.contains($0.label) }
        lostWait.reads += 1
        let names = Set(lostPackets.map { HumanNaming.jobTitle($0.label) }).sorted().joined(separator: ", ")
        if lostPackets.isEmpty {
            if issuesNote != nil { issuesNote = Self.lostText }
        } else if isWhole || lostWait.reads >= 5 || (lostWait.reads >= 3 && now.timeIntervalSince(lostWait.since) >= 300) {
            issuesNote = "\(Self.lostText) Sent, and not \(isWhole ? "on this Mac any more" : "found"): \(names)."
            lostPackets = []
        } else if issuesNote != nil {
            issuesNote = "\(Self.lostText) It sends nothing until it finds \(names). Silent: \(report.silentText)."
        }
    }

    /// Nothing is deleted before the entries without it are on the disk.
    @discardableResult
    private func saveIssues() -> CLIError? {
        guard let issueLock else { return CLIError(areIssuesLoaded ? "another copy of Mini Host is open" : "the notes about sent jobs were not read yet") }
        // A saved file looks whole, so it waits until every lost packet has its job.
        guard lostPackets.isEmpty else { return CLIError("the jobs of the lost notes were not all read yet") }
        switch IssueFile(dir: stateDir).save(Array(issues.entries.values), holding: issueLock) {
        case .success: break
        case .failure(.lockLost):
            (self.issueLock, issuesNote) = (nil, IssueFile.otherCopyText)
            return CLIError("another copy of Mini Host is open")
        case .failure(.failed(let why)):
            issuesNote = "The notes about sent jobs could not be saved. After a restart of Mini Host they are old."
            return CLIError(why)
        }
        for file in issues.takeOldFiles() { packets.delete(file) }
        return nil
    }

    /// The open question has one text, for every step in it.
    private func keepCardPacket(in report: CLIStatusSnapshot?) {
        let asked = (report?.groups ?? []).flatMap(\.rows).filter { issues.state($0.id) == .asking }, text = packet(for: asked, in: report)
        for row in asked { cardPackets[row.id] = text }
    }

    /// A packet that nobody took, after a new failure of a job in it, or without a step that left it.
    private func writePacketsAgain(in report: CLIStatusSnapshot?) {
        for name in Set(issues.takeRewrites()) where issueLock != nil {
            let steps = (report?.groups ?? []).flatMap(\.rows).filter { issues.entries[$0.id]?.packet == name }
            guard steps.count == issues.entries.values.filter({ $0.packet == name }).count else { issues.rewriteLater(name); continue }
            guard let packet = packet(for: steps, in: report), FileManager.default.fileExists(atPath: "\(packets.dir)/\(name)") else { continue }
            _ = AgentHandoff.writePacketAtomically(packet.jsonText, toDir: packets.dir, name: name)
            // Taken in between: what was written now is a second copy.
            if packets.taken().contains(name) { packets.delete(.unsent(name)) }
        }
    }

    private func packet(for steps: [CLIJobRow], in report: CLIStatusSnapshot?) -> AgentHandoffPacket? { AgentHandoffPacket.join(steps.map { packet(for: $0, in: report) }) }

    private func packet(for row: CLIJobRow, in report: CLIStatusSnapshot?) -> AgentHandoffPacket {
        let groups = report?.groups ?? []
        return AgentHandoffPacket.build(
            forJob: row, system: groups.first { $0.rows.contains { $0.id == row.id } }.map { HumanNaming.systemTitle($0.title) } ?? "Host",
            host: report?.host ?? Host.current().localizedName ?? "unknown", allRows: groups.flatMap(\.rows), timestamp: ISO8601DateFormatter().string(from: now),
            first: issues.firstPacket(for: row.id), failure: issues.failure(of: row.id)
        )
    }

    /// Hand to agent, Send again, Cancel, Close and Dismiss.
    func pressIssue(_ event: IssueEvent, _ row: CLIJobRow) {
        guard event != .request || watchAutomation != nil else { return }
        // An open card has changed nothing yet, so it can always be left.
        guard sendBlock == nil || (event != .request && issues.state(row.id) == .asking) else { return }
        let steps = issues.steps(of: row.id)
        guard issues.pressCard(event, row, in: rows, now: now) else { return }
        showsPacketText = false
        for job in steps { cardPackets[job] = nil }
        keepCardPacket(in: status)
        if event != .request {
            for job in steps { sendErrors[job] = nil }
            saveIssues()
            writePacketsAgain(in: status)
        } else if issues.state(row.id) != .asking, let open = issues.card?.job {
            // Send again on the card of a fixed step asks about the one that is still open.
            selectedJobID = open
        }
        status = status?.marked(with: issues)
    }

    /// Send, or Try again. All steps of the card go in one packet and one start of Orca, or `only` the picked one. The entry is on the disk before the packet, and the packet before Orca starts.
    func sendIssue(_ row: CLIJobRow, only: Bool = false) {
        guard let automation = watchAutomation, areIssuesLoaded, sendBlock == nil, row.node.allows(.handToAgent) else { return }
        defer { status = status?.marked(with: issues) }
        // Another send can have let bot watch take the packet of this one.
        if issues.state(row.id) == .notSent {
            issues.packetsTaken(packets.taken(), now: now)
            if issues.state(row.id) != .notSent {
                sendErrors[row.id] = nil
                saveIssues()
                return
            }
        }
        var sent = issues
        let steps = sent.sendCard(row, only: only, in: rows, packet: AgentHandoff.packetName(now: now), now: now), jobs = steps.map(\.id)
        // What the card showed is what goes. A text that is built now is about the entries as they were before this send.
        let shown = !only && issues.state(row.id) == .asking ? cardPackets[row.id] : nil
        guard let packet = shown ?? packet(for: steps, in: status), !steps.isEmpty, let name = sent.entries[row.id]?.packet else { return }
        issues = sent
        for job in jobs { (cardPackets[job], sendErrors[job]) = (packet, nil) }
        if let error = saveIssues() { return sendEnded(jobs, .writeFail, error, isTaken: false) }
        let folder = packets, home = home, runner = client.runner, previous = lastSend
        lastSend = Task {
            if let previous {
                await previous.value
                // Another copy can have the notes by now.
                if let error = saveIssues() { return sendEnded(jobs, .writeFail, error, isTaken: false) }
            }
            let (event, error, isTaken) = await Blocking(priority: .userInitiated) { () -> (IssueEvent, CLIError?, Bool) in
                AgentHandoff.hand(packet.jsonText, name: name, folder: folder) { AgentHandoff.triggerAutomation(automation, home: home, runner: runner) }
            }.value
            sendEnded(jobs, event, error, isTaken: isTaken)
        }
    }

    private func sendEnded(_ jobs: [String], _ event: IssueEvent, _ error: CLIError?, isTaken: Bool) {
        for job in jobs {
            issues.sendEnded(event, job, isTaken: isTaken, in: rows, now: now)
            (sendErrors[job], cardPackets[job]) = (error, nil)
        }
        saveIssues()
        writePacketsAgain(in: status)
        status = status?.marked(with: issues)
    }

    // MARK: - What it means, and how to fix it

    /// Another program writes the notes, so an opened menu reads them again.
    @Published private var storyTurn = 0
    /// The job of the open question, on a Mac that sends to no bot.
    @Published var asksAgent: String?
    var previewNotes: [String: FollowNote] = [:]
    /// Claude Code opens its own links here. Asked once.
    private(set) lazy var opensClaude: Bool = previewLogs != nil || URL(string: "claude-cli://open").flatMap { NSWorkspace.shared.urlForApplication(toOpen: $0) } != nil
    private var storyCache: (id: String, issues: IssueBook, stories: [String: JobStory])?

    /// The failed jobs of this Mac. The logs and the notes are read once for each answer and each opened menu, not at each draw.
    var stories: [String: JobStory] {
        let id = "\(status?.checkedAt ?? "") \(topology?.generatedAt ?? "") \(storyTurn) \(watchAutomation == nil) \(onlyLooks)"
        if let storyCache, storyCache.id == id, storyCache.issues == issues { return storyCache.stories }
        let notes = previewLogs == nil ? FollowNote.all(in: FollowNote.dir(home: home)) : previewNotes
        let failed = rows.filter { $0.node.allows(.handToAgent) && ($0.isProblem || $0.lastRunState == .withAgent) }
        let stories = Dictionary(failed.map { ($0.id, makeStory(of: $0, notes)) }) { first, _ in first }
        storyCache = (id, issues, stories)
        return stories
    }

    private func makeStory(of row: CLIJobRow, _ notes: [String: FollowNote]) -> JobStory {
        // An agent can know a step by its ID too.
        var note = notes[row.name] ?? notes[row.id]
        // A send that went wrong after the note is the newer word.
        if [.notSent, .notSure].contains(row.issue), let sent = issues.entries[row.id]?.stateAt, let at = note?.at, at < sent { note = nil }
        return JobStory.of(row, log: logTail(for: row), note: note, now: now, disks: topology?.disks ?? [], services: topology?.services ?? [], run: runStep(row))
    }

    /// Here with a question first, or as a command on a Mac where Mini Host only looks.
    private func runStep(_ row: CLIJobRow) -> FixStep.Button? {
        guard !row.running else { return nil }
        if !onlyLooks { return JobRunAction.of(row, in: rows) == nil ? nil : .runAgain }
        return row.isRoot || row.isStage || !row.domain.hasPrefix("gui/") ? nil : .copy(JobStory.startCommand(row), to: "Run It")
    }

    /// Asks before a send in Orca, or before the text goes to the agent that the person has.
    func askAgent(_ row: CLIJobRow) {
        if watchAutomation != nil { return pressIssue(.request, row) }
        (asksAgent, showsPacketText) = (row.id, false)
    }

    private func askText(_ row: CLIJobRow, limit: Int = .max) -> String {
        JobStory.askText(row, story: stories[row.id] ?? makeStory(of: row, [:]), log: logTail(for: row), logPath: JobTable.logPath(for: row, in: rows), helper: client.binaryPath, limit: limit)
    }

    func copyForAgent(_ row: CLIJobRow) {
        copyCommand(askText(row), says: "Copied. Paste it to your agent.")
        asksAgent = nil
    }

    func openInClaude(_ row: CLIJobRow) {
        guard let link = JobStory.claudeLink(askText(row, limit: JobStory.claudeLimit)) else { return }
        NSWorkspace.shared.open(link)
        asksAgent = nil
    }

    func press(_ button: FixStep.Button, _ row: CLIJobRow) {
        switch button {
        case .storage:
            if isOnOtherNode { pickNode(nil) } // the card is about this Mac
            openSetup(.storage)
        case .privacy: openSettings("com.apple.preference.security?Privacy_AllFiles")
        case .network: selectedSection = .network
        case .runAgain: requestRun(for: row)
        case .openLog: if let path = JobTable.logPath(for: row, in: rows) { openLog(path) }
        case .copy(let command, _): copyCommand(command)
        }
    }

    private func openSettings(_ pane: String) {
        if let url = URL(string: "x-apple.systempreferences:\(pane)") { NSWorkspace.shared.open(url) }
    }

    func issueCard(_ row: CLIJobRow) -> IssueCard? {
        guard let story = stories[row.id] else { return sentCard(row) }
        if asksAgent == row.id { return IssueCard.give(row, story: story, lines: logTail(for: row).lines.count, hasClaude: opensClaude, now: now) }
        return sentCard(row)?.with(story, isNew: issues.state(row.id) == .none, givesText: watchAutomation == nil, now: now)
    }

    private func sentCard(_ row: CLIJobRow) -> IssueCard? {
        let card = IssueCard.of(row, in: issues, among: rows, errorLine: IssueCard.errorLine(in: logTail(for: row).lines), sendError: sendErrors[row.id], now: now)
        let sent = watchAutomation == nil ? card?.withoutSending() : card
        return onlyLooks ? sent?.withoutRunning() : sent
    }

    private var stepLogs: (jobs: [String], readAt: String?, paths: [String])?

    /// The logs of the steps of one card that are there, each once. The disk is asked once for a card and a read, not at each draw.
    func logs(of steps: [CLIJobRow]) -> [String] {
        let jobs = steps.map(\.id), readAt = status?.checkedAt
        if let stepLogs, stepLogs.jobs == jobs, stepLogs.readAt == readAt { return stepLogs.paths }
        let first = Dictionary(steps.compactMap { step in JobTable.logPath(for: step, in: rows).map { ($0, step) } }) { first, _ in first }
        let paths = first.filter { !logTail(for: $0.value).isMissing }.keys.sorted()
        stepLogs = (jobs, readAt, paths)
        return paths
    }

    func openOrca() {
        guard let app = NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.stablyai.orca") ?? ["/Applications/Orca.app"].filter(FileManager.default.fileExists).map({ URL(fileURLWithPath: $0) }).first else {
            notice = "Orca is not on this Mac"
            return
        }
        NSWorkspace.shared.openApplication(at: app, configuration: NSWorkspace.OpenConfiguration())
    }

    /// The app for logs, or for texts when the name does not end in .log. The file itself is not asked: one that ends in .command would start in Terminal.
    static func logApp(_ file: URL) -> URL {
        NSWorkspace.shared.urlForApplication(toOpen: file.pathExtension.lowercased() == "log" ? .log : .plainText) ?? URL(fileURLWithPath: "/System/Applications/TextEdit.app")
    }

    func openLog(_ path: String) {
        let file = URL(fileURLWithPath: (path as NSString).expandingTildeInPath)
        NSWorkspace.shared.open([file], withApplicationAt: Self.logApp(file), configuration: NSWorkspace.OpenConfiguration())
    }

    func openPasswordScript(_ path: String) {
        terminalNotices[path] = nil
        let turn = terminalTurns[path, default: ReadTurns()].begin()
        let runner = client.runner
        let dir = pendingDir
        let h = home
        Task {
            let res = await Blocking(priority: .userInitiated) {
                HostActions.openPasswordScript(scriptPath: path, allowedDir: dir, home: h, runner: runner)
            }.value
            guard terminalTurns[path]?.isLast(turn) == true else { return }
            if case .failure(let e) = res { terminalNotices[path] = TerminalNotice.of(e) }
        }
    }

    func openPrivacySettings() {
        guard let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Automation") else { return }
        NSWorkspace.shared.open(url)
    }

    func showFailedJobs() {
        opensOnFailedJobs = true
        selectedJobID = nil
        selectedSection = .jobs
    }

    /// A test has its own, so it never touches what the owner copied.
    var pasteboard = NSPasteboard.general

    func copyCommand(_ text: String, says: String? = "Copied command.") {
        pasteboard.clearContents()
        pasteboard.setString(text, forType: .string)
        notice = says
    }

    func logTail(for job: CLIJobRow) -> LogTail {
        guard job.node.allows(.readLog) else { return LogTail() }
        if let previewLogs {
            // A picture never shows a real log of this Mac.
            guard let sample = previewLogs[job.id] ?? previewLogs[job.name] else { return LogTail(isMissing: true) }
            return LogTail(lines: sample, writtenAt: JobRunFormatting.parseDate(job.lastRuns?.last?.start))
        }
        let rows = status?.groups.flatMap(\.rows) ?? []
        return LogTail.read(path: JobTable.logPath(for: job, in: rows))
    }

    func jumpToJob(_ jobID: String) {
        search = ""
        if !nodeJobs.rows.contains(where: { $0.id == jobID }) { pickedNode = nil }
        selectedJobID = jobID
        selectedSection = .jobs
    }

    private func dropMissingRoute() {
        selectedRouteID = DetailPane.keep(selectedRouteID, in: TopologyRoutes.build(topology).flatMap(\.routes).map(\.id))
    }

    private func dropMissingJob() {
        selectedJobID = DetailPane.keep(selectedJobID, in: nodeJobs.rows.map(\.id))
    }
}
