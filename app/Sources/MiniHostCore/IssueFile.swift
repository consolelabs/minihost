#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif
import Foundation

/// Held by the one copy of the app that may change the notes, for as long as it runs. The kernel frees it when the app dies.
public final class IssueLock: Sendable {
    private let file: Int32
    fileprivate init(_ file: Int32) { self.file = file }

    /// False when somebody removed or replaced the lock file. Then another copy can hold a lock on the new one.
    fileprivate func isHeld(at path: String) -> Bool {
        var mine = stat(), there = stat()
        return fstat(file, &mine) == 0 && stat(path, &there) == 0 && mine.st_ino == there.st_ino && mine.st_dev == there.st_dev
    }
    deinit { close(file) }
}

/// `~/.local/state/minihost-app/issues.json`. It is not in `handoff/`, because bot watch reads every `.json` there.
public struct IssueFile: Sendable {
    public enum Loaded: Equatable, Sendable {
        case entries([IssueEntry])
        /// The file was damaged, is from another version, or is there and cannot be read. It is kept once as `issues.json.damaged`.
        case lost
    }

    public enum SaveFailure: Error, Equatable, Sendable {
        /// Another copy of the app may keep the notes now, so this one stops.
        case lockLost
        case failed(String)
    }

    /// For the screen, when this copy does not have the lock.
    public static let otherCopyText = "Another copy of Mini Host is open and keeps the notes about sent jobs. This one sends nothing."

    private struct Content: Codable {
        let schemaVersion: Int
        let entries: [IssueEntry]
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", entries }
    }

    public static let schema = 1
    /// The same job on two nodes has two entries. Only jobs of the Mini can be sent today.
    static let node = "mini/"
    /// More than every job of a Mac with every packet it ever had.
    static let maxSize = 1 << 20
    public let dir: String
    public var path: String { "\(dir)/issues.json" }
    /// A full start makes the lock. It stays when a damaged file was put aside.
    public var wasMade: Bool { [path, lockPath].contains { (file: String) in FileManager.default.fileExists(atPath: file) } }
    private var lockPath: String { "\(dir)/issues.lock" }
    private var damagedPath: String { "\(path).damaged" }
    public init(dir: String) { self.dir = dir }

    /// Nil when another copy of the app holds it. The folder is for this user only, also when an older app made it.
    public func hold() -> Result<IssueLock?, CLIError> {
        do {
            try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        } catch { return .failure(CLIError(error.localizedDescription)) }
        // Orca is started from here, and must not keep the lock.
        let file = open(lockPath, O_CREAT | O_RDWR | O_CLOEXEC, 0o600)
        guard file >= 0, chmod(dir, 0o700) == 0 else {
            let why = String(cString: strerror(errno))
            if file >= 0 { close(file) }
            return .failure(CLIError("the folder of the notes cannot be used: \(why)"))
        }
        if flock(file, LOCK_EX | LOCK_NB) == 0 { return .success(IssueLock(file)) }
        let busy = errno == EWOULDBLOCK
        close(file)
        return busy ? .success(nil) : .failure(CLIError("the notes about sent jobs cannot be locked"))
    }

    /// A damaged file is moved away only by the copy with the lock. It stays lost until a good file is saved, also when the app ends before that.
    public func load(holding lock: IssueLock?) -> Loaded {
        // lstat sees a dangling link too. Only a name that is not there at all means that nothing was sent.
        var facts = stat()
        if lstat(path, &facts) != 0, errno == ENOENT { return lstat(damagedPath, &facts) == 0 ? .lost : .entries([]) }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        if let data = Self.readSmall(path), let content = try? decoder.decode(Content.self, from: data), content.schemaVersion == Self.schema,
           Set(content.entries.map(\.job)).count == content.entries.count, content.entries.allSatisfy({ $0.job.hasPrefix(Self.node) && $0.state != .none && $0.state != .asking }) {
            return .entries(content.entries.map { entry in
                var entry = entry
                entry.job = String(entry.job.dropFirst(Self.node.count))
                return entry
            })
        }
        guard let lock, lock.isHeld(at: lockPath) else { return .lost }
        // An older one can be a folder or a link, which a rename does not replace.
        try? FileManager.default.removeItem(atPath: damagedPath)
        _ = rename(path, damagedPath)
        return .lost
    }

    static func readSmall(_ path: String, maxSize: Int = maxSize) -> Data? {
        // Not blocking, or a pipe with this name would stop the app.
        let file = open(path, O_RDONLY | O_NONBLOCK | O_CLOEXEC)
        guard file >= 0 else { return nil }
        let handle = FileHandle(fileDescriptor: file, closeOnDealloc: true)
        var facts = stat()
        guard fstat(file, &facts) == 0, facts.st_mode & S_IFMT == S_IFREG, facts.st_size <= maxSize else { return nil }
        return try? handle.read(upToCount: maxSize + 1)
    }

    /// Written next to the old file, synced, then renamed over it. A crash leaves the old one. Only the copy with the lock can save.
    public func save(_ entries: [IssueEntry], holding lock: IssueLock) -> Result<Void, SaveFailure> {
        guard lock.isHeld(at: lockPath) else { return .failure(.lockLost) }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        do {
            let data = try encoder.encode(Content(schemaVersion: Self.schema, entries: entries.sorted { $0.job < $1.job }.map { entry in
                var entry = entry
                entry.job = Self.node + entry.job
                return entry
            }))
            // A larger file would count as damaged at the next start.
            guard data.count <= Self.maxSize else { throw CLIError("the notes about sent jobs are too large") }
            try Self.replace(path, with: data, what: "the notes about sent jobs")
            return .success(())
        } catch {
            return .failure(.failed((error as? CLIError)?.message ?? error.localizedDescription))
        }
    }

    /// The same bytes are not written again: the notes are saved after each read of the jobs, and most of these change nothing.
    static func replace(_ path: String, with data: Data, what: String) throws {
        var facts = stat()
        if lstat(path, &facts) == 0, facts.st_mode & (S_IFMT | 0o777) == S_IFREG | 0o600, facts.st_size == data.count, readSmall(path, maxSize: data.count) == data { return }
        let temp = "\((path as NSString).deletingLastPathComponent)/.\((path as NSString).lastPathComponent).tmp-\(UUID().uuidString)"
        guard FileManager.default.createFile(atPath: temp, contents: nil, attributes: [.posixPermissions: 0o600]) else { throw CLIError("\(what) could not be written") }
        do {
            let handle = try FileHandle(forWritingTo: URL(fileURLWithPath: temp))
            try handle.write(contentsOf: data)
            try handle.synchronize()
            try handle.close()
            guard rename(temp, path) == 0 else { throw CLIError("\(what) could not be moved into place") }
        } catch {
            try? FileManager.default.removeItem(atPath: temp)
            throw error
        }
    }
}

/// The folder of the packets, `handoff/`, and what bot watch already took, `handoff/taken/`.
public struct PacketFolder: Sendable {
    public struct Note: Equatable, Sendable {
        public let label, file: String
        public let sentAt: Date
        public let isTaken: Bool
    }

    public let dir: String
    public init(dir: String) { self.dir = dir }

    public func taken() -> Set<String> { Set(names("\(dir)/taken")) }

    /// In neither folder. False when a folder cannot be looked at, because then nobody knows.
    public func isGone(_ name: String) -> Bool {
        [dir, "\(dir)/taken"].allSatisfy { folder in
            var facts = stat()
            return lstat("\(folder)/\(name)", &facts) != 0 && errno == ENOENT
        }
    }

    /// Only a plain file name. The names come from a file that anybody can change.
    static func isPlain(_ name: String) -> Bool { name.hasSuffix(".json") && !name.hasPrefix(".") && !name.contains("/") }

    /// Bot watch never empties `taken/`. The newest 200 stay for 90 days, and one that an entry still names stays with it.
    static let keptFor: TimeInterval = 90 * 86400, most = 200

    public func tidyTaken(except used: Set<String>, now: Date) {
        let time = Self.sendTime()
        let sent = taken().compactMap { name in time.date(from: String(name.prefix(16))).map { (name, $0) } }.sorted { $0.1 > $1.1 }
        for (place, (name, at)) in sent.enumerated() where !used.contains(name) && (place >= Self.most || now.timeIntervalSince(at) > Self.keptFor) {
            unlink("\(dir)/taken/\(name)")
        }
    }

    private static func sendTime() -> DateFormatter {
        let time = DateFormatter()
        (time.locale, time.timeZone, time.dateFormat) = (Locale(identifier: "en_US_POSIX"), TimeZone(secondsFromGMT: 0), "yyyyMMdd'T'HHmmss'Z'")
        return time
    }

    public func delete(_ file: IssueBook.OldFile) {
        let (name, folders): (String, [String]) = switch file {
        case .unsent(let name): (name, [dir])
        case .everywhere(let name): (name, [dir, "\(dir)/taken"])
        }
        guard Self.isPlain(name) else { return }
        // Never a folder with such a name.
        for folder in folders { unlink("\(folder)/\(name)") }
    }

    /// Every packet that is still there, the oldest first. The name starts with the time of the send.
    public func notes() -> [Note] {
        let time = Self.sendTime()
        return [(dir, false), ("\(dir)/taken", true)].flatMap { folder, isTaken in
            names(folder).flatMap { name -> [Note] in
                guard let sent = time.date(from: String(name.prefix(16))), let data = IssueFile.readSmall("\(folder)/\(name)"),
                      let packet = try? JSONDecoder().decode(AgentHandoffPayload.self, from: data) else { return [] }
                return ([packet] + (packet.alsoFailed ?? [])).map { Note(label: $0.jobLabel, file: name, sentAt: sent, isTaken: isTaken) }
            }
        }.sorted { $0.sentAt < $1.sentAt }
    }

    private func names(_ folder: String) -> [String] { ((try? FileManager.default.contentsOfDirectory(atPath: folder)) ?? []).filter(Self.isPlain) }
}
