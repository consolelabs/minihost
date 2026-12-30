import Foundation
#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif

/// `minihost things sample --json`.
public struct UseSampled: CLIReport, Equatable {
    public static var schema: Int { 1 }
    public let schemaVersion: Int, stored: Bool, stopped: Bool?, error: String?, gaps: [ThingGap]
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", stored, stopped, error, gaps }

    static let programs = "Processor time of each program"
    /// Why no program was measured, in the words of the CLI. Without `ps` only the disks are stored. The first look at the counters stores nothing and is no fault.
    var failure: String? {
        if stored, !gaps.contains(where: { $0.what == Self.programs }) { return nil }
        if stopped == true { return "The sample was stopped" }
        return error ?? gaps.first.map { "\($0.what): \($0.why)" }
    }
}

/// When the app measures the use for Reports. `ThingsHome` holds it, so that a sample and the reads never run together.
public struct UseSampling: Equatable, Sendable {
    /// The switch in Settings.
    public private(set) var isOn = true
    /// Look Around was pressed once.
    public internal(set) var isAsked = true
    public internal(set) var isRunning = false
    /// The CLI's words of the last one that failed, only after three in a row.
    public var trouble: String? { failures >= 3 ? reason : nil }
    public var hasFailed: Bool { failures > 0 }
    /// Seconds between two samples.
    public internal(set) var every = ReadPace.sampleEvery
    private var lastStart: Date?, failures = 0, reason: String?, isAsleep = false, hasSlept = false
    public mutating func turn(on: Bool) { (isOn, failures) = (on, 0) }
    mutating func sleeps() { (isAsleep, hasSlept) = (true, isRunning) }
    /// The next one starts at once.
    mutating func wakes() { (isAsleep, lastStart) = (false, nil) }
    /// The person opened the window, so the Mac is awake, also when macOS never told it.
    public mutating func isSeen() { isAsleep = false }
    fileprivate mutating func starts(at now: Date) -> Bool {
        // A start in the future: the clock went back.
        let isDue = lastStart.map { now < $0 || now.timeIntervalSince($0) >= every } ?? true
        guard isOn, isAsked, !isAsleep, !isRunning, isDue else { return false }
        (isRunning, lastStart) = (true, now)
        return true
    }
    /// True when it was stored. One that the switch or a sleep cut off says nothing about the CLI.
    public mutating func ends(_ result: Result<CLIResponse<UseSampled>, CLIError>) -> Bool {
        let isCut = hasSlept || !isOn
        (isRunning, hasSlept) = (false, false)
        let answer = try? result.get().value, failure = answer == nil ? result.error?.message : answer?.failure
        if let failure, !isCut { (failures, reason) = (failures + 1, failure) } else if failure == nil { failures = 0 }
        return answer?.stored == true
    }
}

extension ThingsHome {
    /// True: a sample starts now. Ask after `next`: what a person waits for goes first, and a sample runs alone.
    public mutating func nextSample(readEvery: TimeInterval = 60, asked: Bool, now: Date) -> Bool {
        clockIs(now)
        sampling.isAsked = asked
        sampling.every = max(isOnBattery ? ReadPace.sampleOnBattery : ReadPace.sampleEvery, readEvery)
        guard now >= quietUntil, wanted.isEmpty, !tracks.values.contains(where: \.track.isReading), sampling.starts(at: now) else { return false }
        quietUntil = now + ReadPace.apart
        return true
    }
    /// Nothing starts now, so a sample that is due can still wait.
    public func isQuiet(now: Date) -> Bool { now < quietUntil }
    /// After the measured use was deleted: the kept answer holds it too. A read that runs now is dropped when it ends, and starts again.
    public mutating func forgetUse() {
        answers[.use] = nil
        let isReading = tracks[.use]?.track.isReading == true
        tracks[.use] = isReading ? ThingsTrack() : nil
        if isReading { _ = tracks[.use]?.start(); tracks[.use]?.sleeps() }
    }
}

/// What `things sample` stored. The names and the limit are those of `internal/things/use/store.go`, and a test compares them.
public enum MeasuredUse {
    /// The limit of all samples together, in bytes. The CLI makes old days small before it is reached.
    static let most: Int64 = 15 << 20
    public static let title = "Measure use for Activity", button = "Delete Measured Use..."
    public static let text = "Which program used how much. It stays on this Mac."
    public static let question = "Delete the measured use?", yes = "Delete"
    public static let warning = "Activity loses every number it has. This cannot be undone."
    public static func folder(home: String) -> String { "\(home)/.local/state/minihost/use" }
    /// Deletes the files that the CLI wrote and the damaged `things.json` files that the app put aside, by their names, and nothing else: no link is followed, no folder is opened or removed. The empty lock stays, or two samples could run at once. Nil when nothing is left.
    public static func delete(home: String, wait: TimeInterval = 5) -> CLIError? {
        let folder = open(folder(home: home), O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard folder >= 0 else { return errno == ENOENT ? removeAside(home: home) : CLIError("The folder of the measured use cannot be opened.") }
        defer { close(folder) }
        let lock = openat(folder, "lock", O_CREAT | O_RDWR | O_NOFOLLOW | O_CLOEXEC, 0o600)
        defer { if lock >= 0 { close(lock) } }
        guard lock >= 0 else { return CLIError("The measured use cannot be locked, so nothing was deleted.") }
        // A sample that was stopped needs a moment to end.
        let end = DispatchTime.now() + wait
        while flock(lock, LOCK_EX | LOCK_NB) != 0 {
            guard .now() < end else { return CLIError("A sample is running. Try again in a minute.") }
            usleep(50000)
        }
        let (error, aside) = (remove(#"^([0-9]{4}-[0-9]{2}-[0-9]{2}(\.v2)?\.jsonl|last\.json)(\.new)?\z"#, at: Self.folder(home: home)), removeAside(home: home))
        return error ?? aside
    }
    private static func removeAside(home: String) -> CLIError? { remove(#"^things\.json\.damaged(-[0-9]+)?\z"#, at: "\(home)/.local/state/minihost-app") }
    private static func remove(_ pattern: String, at path: String) -> CLIError? {
        let folder = open(path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        if folder < 0, errno == ENOENT { return nil }
        defer { if folder >= 0 { close(folder) } }
        guard folder >= 0, let names = try? FileManager.default.contentsOfDirectory(atPath: path) else { return CLIError("\(path) cannot be read, and what is in it stays.") }
        let ours = names.filter { $0.range(of: pattern, options: .regularExpression) != nil }
        let left = ours.filter { unlinkat(folder, $0, 0) != 0 && errno != ENOENT }
        return left.isEmpty ? nil : CLIError("\(left.count) of \(ours.count) files in \(path) could not be deleted.")
    }
}
