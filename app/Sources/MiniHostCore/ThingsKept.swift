#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif
import Foundation

/// A thing of the home network as it was in the last scan that saw it.
public struct SeenThing: Codable, Equatable, Sendable {
    public let thing: Thing
    public internal(set) var at: Date

    /// Silent for 14 days.
    public func isGone(now: Date) -> Bool { now.timeIntervalSince(at) >= 14 * 86400 }
}

/// What `things.json` holds: the last good answer of each reader, and when each thing was last seen. The CLI keeps only the first time.
public struct ThingsKept: Codable, Equatable, Sendable {
    public let answers: [String: ThingsReport], seen: [String: SeenThing]
    /// Since when each UPS is seen on battery. Nil in a file of an older app.
    public let onBattery: [String: Date]?

    /// The ones with a word of the person, then those that were seen last. A home has far fewer, and each device with a new address would stay for ever.
    static let mostSeen = 1000
    /// The numbers in the answers are new each time, and at the next start the readers bring them again. So with nothing but new numbers the
    /// file is written this often, in seconds, and not after each of the 35 reads of an hour.
    public static let saveEvery: TimeInterval = 30 * 60

    /// A thing that came or went is worth a write at once.
    public func isNews(after old: ThingsKept?) -> Bool {
        guard let old, onBattery == old.onBattery, seen.keys == old.seen.keys, answers.keys == old.answers.keys else { return true }
        return answers.contains { part, answer in Set(answer.things.map(\.id)) != Set(old.answers[part]?.things.map(\.id) ?? []) }
    }

    /// Without the things that the person said are not theirs, and without those that have no steady ID.
    public init(_ home: ThingsHome, told: ThingsTold) {
        let isKept = { (thing: Thing) in told.things[thing.id]?.isMine != false && thing.hasSteadyID }
        let all = home.seen.filter { isKept($1.thing) }
        let isNamed = { (id: String) in told.things[id] != nil || told.devices["\(id.dropFirst("machine:".count))"] != nil }
        seen = all.count <= Self.mostSeen ? all : Dictionary(uniqueKeysWithValues: all.sorted { one, two in
            if isNamed(one.key) != isNamed(two.key) { return isNamed(one.key) }
            return (two.value.at, one.key) < (one.value.at, two.key)
        }.prefix(Self.mostSeen).map { ($0.key, $0.value) })
        onBattery = home.onBattery.filter { told.things[$0.key]?.isMine != false }
        answers = Dictionary(uniqueKeysWithValues: home.answers.map { part, answer in
            var answer = answer
            answer.things.removeAll { !isKept($0) }
            return (part.rawValue, answer)
        })
    }
}

/// What `told.json` holds: only what the person pressed. Without the file the app asks again.
public struct ThingsTold: Codable, Equatable, Sendable {
    public struct Word: Codable, Equatable, Sendable {
        public var kind: String?, isMine: Bool?
        public init(kind: String? = nil, isMine: Bool? = nil) { (self.kind, self.isMine) = (kind, isMine) }
    }

    /// Look Around was pressed once.
    public var hasLookedAround: Bool
    /// By the ID of the thing.
    public var things: [String: Word]
    /// Names of devices on the Wi-Fi, by their hardware address. Nil in a file of an older app. Without a decoder of our own, so a new field cannot be forgotten in it.
    private var named: [String: Device]?
    public var devices: [String: Device] {
        get { named ?? [:] }
        set { named = newValue.isEmpty ? nil : newValue }
    }
    /// The machines on the map in the order in which the person put them. Nil: nobody moved one.
    public var places: [String]?
    /// The place of a machine by its ID, when the person said one. Empty is Home.
    public var placed: [String: String]?
    public init(hasLookedAround: Bool = false, things: [String: Word] = [:]) { (self.hasLookedAround, self.things) = (hasLookedAround, things) }
}

extension ThingsTold {
    /// The new order of the machines that stand on the map now. One of `old` that does not stand there keeps its place.
    static func places(_ new: [String], in old: [String]?) -> [String] {
        let here = Set(new)
        var rest = new[...], out = (old ?? []).compactMap { here.contains($0) ? rest.popFirst() : $0 }
        out += rest
        return out
    }
}

/// What a file of the app can hold.
public protocol KeptContent: Codable, Sendable {
    /// The newest form that this app reads, and the form that this content needs.
    static var newest: Int { get }
    var form: Int { get }
}

extension ThingsKept: KeptContent {
    public static var newest: Int { 1 }
    public var form: Int { 1 }
}

extension ThingsTold: KeptContent {
    public static var newest: Int { 3 }
    /// An older app would drop the names of the devices, and the places, when it saves. Without one it can still read the file.
    public var form: Int { placed != nil ? 3 : devices.isEmpty ? 1 : 2 }
}

/// One small file of the app in `~/.local/state/minihost-app`, for this user only. It is always the old one or the new one, never a half.
public struct KeptFile<Content: KeptContent>: Sendable {
    public enum Loaded {
        case content(Content), nothing
        /// It is kept under this name.
        case damaged(String)
        /// It is there and may be good: it cannot be read now, or a newer app wrote it. It stays where it is, so do not save over it.
        case unread(CLIError)
    }

    private struct Envelope: Codable {
        let schemaVersion: Int, content: Content
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", content }
    }

    /// The number in the file is its form, not the version of the CLI. A new field needs a new number, or an older app drops it when it saves. `onBattery` and `places` have none: without them the time starts again, and the machines stand in their first order.
    public let dir, name: String
    public var path: String { "\(dir)/\(name)" }
    /// In bytes. A larger file is not read, so it is not written either.
    static var maxSize: Int { 16 << 20 }

    /// A damaged file is put aside as `<name>.damaged`, the next one as `<name>.damaged-2`. None is ever removed, only "Delete Measured Use..." takes those of `things.json`.
    public func load() -> Loaded {
        var facts = stat()
        if lstat(path, &facts) != 0, errno == ENOENT { return .nothing }
        let isEmpty = facts.st_mode & S_IFMT == S_IFREG && facts.st_size == 0 // damaged, and there is nothing in it to lose
        guard let data = isEmpty ? Data() : IssueFile.readSmall(path, maxSize: Self.maxSize) else { return .unread(CLIError("\(name) cannot be read")) }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        if let all = try? JSONSerialization.jsonObject(with: data) as? [String: Any], let version = all["schema_version"] as? Int, version > Content.newest { return .unread(CLIError("\(name) is from a newer Mini Host")) }
        if let file = try? decoder.decode(Envelope.self, from: data), (1 ... Content.newest).contains(file.schemaVersion) { return .content(file.content) }
        var aside = "\(name).damaged", number = 2
        while lstat("\(dir)/\(aside)", &facts) == 0 { (aside, number) = ("\(name).damaged-\(number)", number + 1) }
        return rename(path, "\(dir)/\(aside)") == 0 ? .damaged(aside) : .unread(CLIError("\(name) is damaged and could not be put aside"))
    }

    private func makeFolder() throws {
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir)
    }

    /// Nil when it was saved.
    public func save(_ content: Content) -> CLIError? {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        do {
            let data = try encoder.encode(Envelope(schemaVersion: content.form, content: content))
            guard data.count <= Self.maxSize else { throw CLIError("\(name) is too large") }
            try makeFolder()
            try IssueFile.replace(path, with: data, what: "\(name)")
            return nil
        } catch { return error as? CLIError ?? CLIError(error.localizedDescription) }
    }
}

extension KeptFile.Loaded: Equatable where Content: Equatable {}

extension KeptFile where Content == ThingsKept {
    public static func things(dir: String) -> Self { Self(dir: dir, name: "things.json") }
}

extension KeptFile where Content == ThingsTold {
    public static func told(dir: String) -> Self { Self(dir: dir, name: "told.json") }
    public func tell(_ change: (inout ThingsTold) -> Void) -> Result<ThingsTold, CLIError> { self.change(from: ThingsTold(), change) }
}

extension KeptFile {
    /// Starts from the file and not from memory, and one copy of the app after the other, so that no word is lost.
    /// `good` is what the app holds, with this change: it is written when the file is damaged or lost.
    /// A failure means that this change was not saved. After a damaged file it says so once, then the list starts new.
    /// It can wait one second for another copy that hangs, so never call it on the main thread.
    func change(from empty: Content, good: Content? = nil, _ change: (inout Content) -> Void) -> Result<Content, CLIError> {
        do { try makeFolder() } catch { return .failure(CLIError(error.localizedDescription)) }
        let lock = open("\(dir)/\(name.replacingOccurrences(of: ".json", with: ".lock"))", O_CREAT | O_RDWR | O_CLOEXEC, 0o600)
        defer { if lock >= 0 { close(lock) } }
        // By the clock and not by rounds: macOS makes each pause much longer when nobody looks at the app.
        let end = DispatchTime.now() + 1
        while lock < 0 || flock(lock, LOCK_EX | LOCK_NB) != 0 {
            guard lock >= 0, .now() < end else { return .failure(CLIError("\(name) cannot be locked")) }
            usleep(10000)
        }
        var content = empty
        switch load() {
        case .content(let there): content = there
        case .nothing where good != nil, .damaged where good != nil: return save(good!).map { .failure($0) } ?? .success(good!)
        case .nothing: break
        case .damaged(let aside): return .failure(CLIError("\(name) was damaged. It is kept as \(aside)"))
        case .unread(let error): return .failure(error)
        }
        change(&content)
        return save(content).map { .failure($0) } ?? .success(content)
    }
}
