import Foundation
import MiniHostCore

/// What runs on this Mac, and on the machines that were added with `minihost add`. It is kept in memory only.
@MainActor
final class AppsStore: ObservableObject {
    @Published private(set) var report: CLIApps?
    @Published private(set) var added: CLIAdded?
    @Published private(set) var error: CLIError?
    @Published private(set) var isReading = false
    /// The page Apps: what is filtered, picked and opened. It stays while the person looks at another page.
    @Published var look = AppsLook()
    /// The sheet that adds a machine. Nil when it is closed.
    @Published var adding: AddMachineFlow?
    private var isReadingAdded = false
    private var at = Date.distantPast, addedAt = Date.distantPast
    private let client: () -> MinihostCLIClient

    init(client: @escaping () -> MinihostCLIClient) { self.client = client }

    /// For a picture or a test.
    func draw(_ report: CLIApps?, _ added: CLIAdded?, error: CLIError? = nil) { (self.report, self.added, self.error) = (report, added, error) }

    /// Somebody looks at a page that shows it.
    func readIfLate(every: TimeInterval, now: Date = Date()) {
        if !(0 ..< every).contains(now.timeIntervalSince(at)) { read() }
        // Another machine answers over the network, so it is asked less often.
        if !(0 ..< max(every, 300)).contains(now.timeIntervalSince(addedAt)) { readAdded() }
    }

    func read() {
        guard !isReading else { return }
        (isReading, at) = (true, Date())
        let c = client()
        Task {
            switch await Blocking(priority: .utility, operation: { c.fetchApps() }).value {
            case .success(let answer): (report, error) = (answer.value, nil)
            case .failure(let why): error = why
            }
            isReading = false
        }
    }

    func readAdded() {
        guard !isReadingAdded else { return }
        (isReadingAdded, addedAt) = (true, Date())
        let c = client(), isFirst = added == nil
        Task {
            // The first look shows what the last run saved, because another machine can need many seconds.
            if isFirst, case .success(let kept) = await Blocking(priority: .utility, operation: { c.fetchAdded(last: true) }).value { added = kept.value }
            if added?.machines.isEmpty != true, case .success(let answer) = await Blocking(priority: .utility, operation: { c.fetchAdded() }).value { added = answer.value }
            isReadingAdded = false
        }
    }

    func forget(_ id: String) async -> CLIAddAnswer? {
        let c = client()
        let answer = try? await Blocking(priority: .userInitiated, operation: { c.forgetMachine(id) }).value.get().value
        readAdded()
        return answer
    }

    func ask(_ host: String) async -> Result<CLIAddAnswer, CLIError> {
        let c = client()
        return await Blocking(priority: .userInitiated, operation: { c.askMachine(host) }).value.map(\.value)
    }

    func script(_ kind: String) async -> String {
        let c = client()
        switch await Blocking(priority: .userInitiated, operation: { c.readingScript(kind) }).value {
        case .success(let text): return text
        case .failure(let error): return error.message
        }
    }

    /// Reads the added machines again, and gives the one that was just added.
    func machine(_ id: String?) async -> CLIAdded.Machine? {
        let c = client()
        if case .success(let answer) = await Blocking(priority: .userInitiated, operation: { c.fetchAdded() }).value { added = answer.value }
        return added?.machines.first { $0.id == id }
    }

    func check(_ target: String) async -> Result<CLIAddAnswer, CLIError> {
        let c = client()
        return await Blocking(priority: .userInitiated, operation: { c.checkMachine(target) }).value.map(\.value)
    }
}

/// How the person looks at the page Apps.
struct AppsLook: Equatable {
    var onlyNeedLook = false, byMachine = false
    var order = AppsPage.Order.memory, isUp = false
    var opened: Set<String> = [], picked: String?
    mutating func sort(_ by: AppsPage.Order) { (order, isUp) = (by, order == by ? !isUp : false) }
}
