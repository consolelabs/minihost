import AppKit
import Combine
import Foundation
import MiniHostCore

/// What was read of the home, and the only place that starts a reader.
@MainActor
final class ThingsStore: ObservableObject {
    @Published private(set) var home: ThingsHome
    @Published private(set) var told = ThingsTold()
    /// Which ports were seen before, and which ones the person called fine.
    @Published private(set) var ports = PortBook()
    /// Why the book of ports was lost at the start. No save clears it.
    @Published private(set) var portsProblem: String?
    /// Why a file of the store could not be read, or the last answer or what the person said not saved.
    @Published private(set) var saveError: CLIError?
    @Published var openedUpdates: Set<String> = [] // the rows of Setup that are open, until the app ends
    @Published var openedCards: Set<SetupRow.Card> = [] // the cards of today on Setup, closed at first
    /// The card that a link opened. The page scrolls to it once.
    var linkedCard: SetupRow.Card?
    @Published var homeLook = HomeLook()
    let homePages = HomePages()
    /// The page Nearby devices: its tab, and what is picked and searched among the devices of the router.
    enum NearbyTab: String, CaseIterable { case mine = "Mine", new = "New", devices = "Home Devices", hidden = "Hidden" }
    @Published var nearbyTab = NearbyTab.new
    @Published var devicesLook = DevicesLook()
    /// Names and addresses of the devices of people. No file, report or log ever gets them, see DevicesRead.
    @Published private(set) var devices = DevicesRead()
    /// What the person looks at. It decides the pace.
    var window = HomeWindow.closed { didSet { if window != .closed, oldValue != window { home.sampling.isSeen() }; if window == .reports { home.want([.use]) }; if window == .reports || oldValue != window { look() } } }
    /// From the settings: no reader runs more often.
    var readEvery: TimeInterval = 60

    private let client: MinihostCLIClient
    private let runner: (CommandStop) -> CommandRunning
    private let clock: () -> Date
    private let workspace: NotificationCenter
    private let thingsFile: KeptFile<ThingsKept>
    private let toldFile: KeptFile<ThingsTold>
    private let portsFile: KeptFile<PortBook>
    /// What the person said is saved here, one after the other, because `tell` can wait for another copy of the app.
    private let saving = DispatchQueue(label: "told", qos: .userInitiated)
    private var unsaved = 0, unsavedPorts = 0
    private var stops: [HomePart: CommandStop] = [:]
    private var sampleStop: CommandStop?
    private var ticks: Task<Void, Never>?
    private var sleepWatch: [AnyCancellable] = []
    private var isStarted = false
    /// False when `things.json` is there and could not be read. Then nothing is saved over it.
    private var canKeep = true
    /// What this copy of the app wrote last.
    private var kept: (things: ThingsKept, at: Date)?

    init(
        client: MinihostCLIClient = MinihostCLIClient(),
        runner: @escaping (CommandStop) -> CommandRunning = { SystemProcessRunner(grace: ReadPace.grace, stop: $0) },
        workspace: NotificationCenter = NSWorkspace.shared.notificationCenter,
        clock: @escaping () -> Date = { Date() }
    ) {
        (self.client, self.runner, self.workspace, self.clock) = (client, runner, workspace, clock)
        let dir = "\(client.home)/.local/state/minihost-app"
        (thingsFile, toldFile, portsFile) = (.things(dir: dir), .told(dir: dir), .ports(dir: dir))
        home = ThingsHome()
        switch thingsFile.load() {
        case .content(let kept): home = ThingsHome(kept: kept, now: clock())
        case .nothing, .damaged: break // the readers give it again
        case .unread(let error): (saveError, canKeep) = (error, false)
        }
        switch toldFile.load() {
        case .content(let words): told = words
        case .nothing: break
        case .damaged(let aside): saveError = CLIError("told.json was damaged. It is kept as \(aside)")
        case .unread(let error): saveError = error
        }
        switch portsFile.load() {
        case .content(let book): ports = book
        case .nothing: break
        case .damaged(let aside): portsProblem = "ports.json was damaged. It is kept as \(aside)"
        case .unread(let error): portsProblem = error.message
        }
    }

    /// For a test or a picture that is not about the home: nothing was read, and no command runs.
    static func empty() -> ThingsStore {
        struct Nobody: CommandRunning {
            func run(_: String, args _: [String], home _: String, timeout _: TimeInterval) -> CommandOutput { CommandOutput(exitCode: 127, stdout: "", stderr: "") }
        }
        return ThingsStore(client: MinihostCLIClient(configPath: nil, home: NSTemporaryDirectory() + "minihost-nobody", runner: Nobody()), runner: { _ in Nobody() })
    }

    deinit { ticks?.cancel() }
    func draw(_ home: ThingsHome, _ told: ThingsTold) { (self.home, self.told) = (home, told) } // for the pictures, see DrawnThings
    func draw(_ devices: DevicesRead, _ look: DevicesLook) { (self.devices, devicesLook) = (devices, look) }

    func start() {
        guard !isStarted else { return }
        isStarted = true
        sleepWatch = [
            workspace.publisher(for: NSWorkspace.willSleepNotification).sink { [weak self] _ in MainActor.assumeIsolated { self?.home.sleeps() } },
            workspace.publisher(for: NSWorkspace.didWakeNotification).sink { [weak self] _ in MainActor.assumeIsolated { self?.wakes() } },
        ]
        let c = client(CommandStop())
        Task {
            // Before the first look, or a new reader would miss the first scan.
            if case .success(let answer) = await Blocking(priority: .utility, operation: { c.fetchReaders() }).value { home.learn(answer.value) }
            look()
        }
    }

    /// Look Around, Look for More at Home... and Try Again. `use` belongs to Reports.
    func lookAround() {
        tell { $0.hasLookedAround = true }
        home.want(home.readers.filter { $0 != .use })
        look()
    }

    func openDevices(_ look: DevicesLook) {
        devicesLook = look
        if devices.isLate(now: clock()) { readDevices() }
    }

    /// Only the open page and its button Refresh ask, never the clock.
    func readDevices() {
        guard devices.start() else { return }
        let c = client(CommandStop())
        Task {
            let answer = await Blocking(priority: .userInitiated) { c.fetchHomeDevices() }.value
            devices.take(answer, now: clock())
        }
    }

    /// The menu opened: what is late for an open window is read now, one after the other.
    func readLate() {
        guard isStarted else { return }
        if let part = home.next(in: .open, readEvery: readEvery, asked: told.hasLookedAround, now: clock()) { read(part) }
        look()
    }

    /// The switch in Settings. What is stored stays.
    func measure(_ isOn: Bool) {
        home.sampling.turn(on: isOn)
        if isOn { look() } else { sampleStop?.pull() }
    }

    /// The files of the CLI, and the last answer that was made of them. Nil when nothing is left.
    func deleteMeasuredUse() async -> CLIError? {
        let user = client.home
        let error = await Blocking(priority: .userInitiated) { MeasuredUse.delete(home: user) }.value
        home.forgetUse()
        if canKeep { keep(always: true) }
        return error ?? (canKeep ? saveError : CLIError("things.json cannot be changed, and it still has the last answer."))
    }

    /// Ends the reads that run and those that wait. A sample is no read, and it goes on.
    func stop() {
        home.stopWaiting(home.readers, now: clock())
        for stop in stops.values { stop.pull() }
    }

    /// The page shows it at once, and the file follows.
    func tell(_ change: @escaping @Sendable (inout ThingsTold) -> Void) {
        change(&told)
        unsaved += 1
        saving.async { [toldFile, weak self] in
            let result = toldFile.tell(change)
            DispatchQueue.main.async { MainActor.assumeIsolated { self?.saved(result) } }
        }
    }

    private func saved(_ result: Result<ThingsTold, CLIError>) {
        unsaved -= 1
        switch result {
        case .success(let words):
            saveError = nil
            if unsaved == 0 { told = words } // else it would take back what was said after it
        case .failure(let error): saveError = error
        }
    }

    private func keep(always: Bool = false) {
        let new = ThingsKept(home, told: told), age = kept.map { clock().timeIntervalSince($0.at) } ?? .infinity
        guard always || saveError != nil || new.isNews(after: kept?.things) || age < 0 || age >= ThingsKept.saveEvery else { return }
        saveError = Timing.shared.step("things.json") { thingsFile.save(new) }
        kept = saveError == nil ? (new, clock()) : nil
    }

    /// The same for the ports: a look at a new answer, It Is Fine and Put It Back.
    func changePorts(_ change: @escaping @Sendable (inout PortBook) -> Void) {
        change(&ports)
        unsavedPorts += 1
        saving.async { [portsFile, ports, weak self] in
            let result = portsFile.change(memory: ports, change)
            DispatchQueue.main.async { MainActor.assumeIsolated { self?.saved(result) } }
        }
    }

    private func saved(_ result: Result<PortBook, CLIError>) {
        unsavedPorts -= 1
        if case .failure(let error) = result { saveError = error } else if unsavedPorts == 0, case .success(let book) = result { ports = book }
    }

    private func wakes() {
        home.wakes(now: clock())
        look()
    }

    /// Looks at the clock now, then each second while something waits or just started, else each half minute.
    private func look() {
        guard isStarted else { return }
        ticks?.cancel()
        ticks = Task { [weak self] in
            while !Task.isCancelled, let seconds = self?.tick() { try? await Task.sleep(nanoseconds: seconds * 1_000_000_000) }
        }
    }

    private func tick() -> UInt64 {
        if let part = home.next(in: window, readEvery: readEvery, asked: told.hasLookedAround, now: clock()) { read(part) } else if home.nextSample(readEvery: readEvery, asked: told.hasLookedAround, now: clock()) { sample() }
        return home.wanted.isEmpty && !home.isQuiet(now: clock()) ? 30 : 1
    }

    /// A new one for each read: it finds the helper again after an install, and each read can be stopped alone.
    private func client(_ stop: CommandStop) -> MinihostCLIClient { MinihostCLIClient(configPath: client.configPath, home: client.home, runner: runner(stop)) }

    private func sample() {
        let stop = CommandStop(), c = client(stop)
        sampleStop = stop
        Task {
            let answer = await Blocking(priority: .utility) { c.sampleUse() }.value
            sampleStop = nil
            if home.sampling.ends(answer), window == .reports { home.want([.use]) }
            look()
        }
    }

    private func read(_ part: HomePart) {
        let stop = CommandStop(), c = client(stop)
        stops[part] = stop
        Task {
            let answer = await Blocking(priority: .utility) { c.fetchThings(part) }.value
            stops[part] = nil
            home.take(answer, of: part, now: clock())
            if canKeep, home.tracks[part]?.track.error == nil { keep() }
            if part == .ports, home.tracks[part]?.track.error == nil {
                let (seen, now) = (home, clock())
                changePorts { $0.look(seen, now: now) }
            }
            look()
        }
    }
}
