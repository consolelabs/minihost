import Foundation
#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif

/// The section "Mini Host itself" in Settings: its words. A number that nobody read has no row.
public struct OwnUse: Equatable, Sendable {
    public struct Row: Equatable, Sendable { public let title, text, value: String }
    public static let title = "Mini Host itself"
    /// Seconds. The start of the app is much work, so before `soonest` the part of one core says nothing. Up to `long` the row says the time.
    static let soonest = 300.0, long = 3600.0
    public private(set) var rows: [Row] = []

    public init(work: OwnWork?, space: OwnSpace?) {
        // 1024, because Activity Monitor counts memory like that. The space of files counts by 1000, as in Finder.
        if let memory = work?.memory { rows.append(Row(title: "Memory", text: "The app, now", value: "\(Int((Double(memory) / 1_048_576).rounded())) MB")) }
        if let work, let seconds = work.seconds { rows.append(Self.processor(seconds, of: work.running)) }
        if let row = space.flatMap(Self.space) { rows.append(row) }
    }

    /// "Mini Host uses 38 MB of memory, 1.0% of one core and 21 MB of disk." The rows say how each was measured.
    public var line: String {
        let words = ["Memory": " of memory", "Processor": "", "Space on this Mac": " of disk"]
        let parts = rows.filter { $0.value != Self.notYet }.map { $0.value + (words[$0.title] ?? "") }
        guard let last = parts.last else { return "" }
        return "Mini Host uses \(parts.count == 1 ? last : parts.dropLast().joined(separator: ", ") + " and " + last)."
    }
    static let notYet = "Not measured yet"

    private static func processor(_ seconds: Double, of running: Double) -> Row {
        let isShort = running >= soonest && running < long, part = seconds / max(running, 1) * 100
        let text = "The app and its helper, \(isShort ? "in its first \(Int(running / 60)) minutes awake" : "since the app started")"
        return Row(title: "Processor", text: text, value: running < soonest ? notYet : part < 0.05 ? "under 0.1% of one core" : "\(String(format: "%.1f", part))% of one core")
    }

    private static func space(_ space: OwnSpace) -> Row? {
        let parts = [("the app", space.app), ("what it measured", space.measured), ("its other files", space.other)]
        let read = parts.compactMap { name, bytes in bytes.map { (name, $0) } }, missing = parts.filter { $0.1 == nil }.map(\.0)
        guard !read.isEmpty else { return nil }
        var text = [sentence(read.map { "\($0) \(UseReport.data(Double($1)))" }.joined(separator: ", "))]
        // An older version kept more. The next samples make it small, so until then the limit is not true.
        if let measured = space.measured, measured <= MeasuredUse.most { text.append("It keeps what it measured under \(UseReport.data(Double(MeasuredUse.most))).") }
        if !missing.isEmpty { text.append(sentence("\(missing.joined(separator: " and ")) could not be read")) }
        return Row(title: "Space on this Mac", text: text.joined(separator: " "), value: (missing.isEmpty ? "" : "at least ") + UseReport.data(Double(read.map(\.1).reduce(0, OwnSpace.sum))))
    }
    private static func sentence(_ text: String) -> String { text.prefix(1).uppercased() + text.dropFirst() + "." }
}

/// What macOS says of the app and of the commands that it ran. Nil: it did not say.
public struct OwnWork: Equatable, Sendable, Decodable {
    /// Bytes of the app now, the number that Activity Monitor shows.
    public let memory: Int64?
    /// Of the processor since the start: the app, and each command that ended with what it waited for. One that runs now counts when it ends.
    public let seconds: Double?
    /// Seconds since the app started, without the time asleep.
    public let running: Double

    public init(memory: Int64?, seconds: Double?, running: Double) { (self.memory, self.seconds, self.running) = (memory, seconds, running) }

    /// The clock that stands still while the Mac sleeps, at the first look. `main` looks first of all.
    public static let started = ProcessInfo.processInfo.systemUptime

    public static func read() -> OwnWork {
        let start = started
        return OwnWork(memory: footprint(), seconds: used(), running: ProcessInfo.processInfo.systemUptime - start)
    }

    static func used() -> Double? {
        // The numbers of RUSAGE_SELF and RUSAGE_CHILDREN, whose types differ between macOS and Linux.
        var sum = 0.0
        for who: Int32 in [0, -1] {
            var use = rusage()
            guard getrusage(who, &use) == 0 else { return nil }
            for time in [use.ru_utime, use.ru_stime] { sum += Double(time.tv_sec) + Double(time.tv_usec) / 1e6 }
        }
        return sum
    }

    private static func footprint() -> Int64? {
        #if canImport(Darwin)
        var info = task_vm_info_data_t(), count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<natural_t>.size)
        let size = Int(count)
        let result = withUnsafeMutablePointer(to: &info) { $0.withMemoryRebound(to: integer_t.self, capacity: size) { task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count) } }
        return result == KERN_SUCCESS && info.phys_footprint > 0 ? Int64(info.phys_footprint) : nil
        #else
        return nil // Linux builds only the rules
        #endif
    }
}

/// How many bytes the files of Mini Host have. Only sums: no name of a file leaves this. Nil: not all of that part could be read.
public struct OwnSpace: Equatable, Sendable, Decodable {
    /// Nil for a build that is no app, as in development.
    public let app: Int64?
    /// The samples for Reports.
    public let measured: Int64?
    public let other: Int64?

    public init(app: Int64?, measured: Int64?, other: Int64?) { (self.app, self.measured, self.other) = (app, measured, other) }

    /// Looks only into the app and the two folders of Mini Host, and follows no link.
    public static func read(app: String?, home: String) -> OwnSpace {
        let use = MeasuredUse.folder(home: home), states = ["minihost", "minihost-app"].map { size("\(home)/.local/state/\($0)", without: use) }
        return OwnSpace(app: app.flatMap { $0.hasSuffix(".app") ? size($0) : nil }, measured: size(use), other: states.contains(nil) ? nil : states.compactMap { $0 }.reduce(0, sum))
    }

    /// A file with holes can say 8 EB, so two of them are more than a number holds. Then it is the largest number.
    static func sum(_ one: Int64, _ more: Int64) -> Int64 { let all = one.addingReportingOverflow(more); return all.overflow ? .max : all.partialValue }
    /// 0 when nothing is there. A file that goes away during the look counts as gone.
    static func size(_ path: String, without left: String? = nil) -> Int64? {
        var info = stat()
        if path == left { return 0 }
        guard lstat(path, &info) == 0 else { return errno == ENOENT ? 0 : nil }
        guard info.st_mode & S_IFMT == S_IFDIR else { return Int64(info.st_size) }
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: path) else { return nil }
        var all: Int64 = 0
        for name in names {
            guard let one = size("\(path)/\(name)", without: left) else { return nil }
            all = sum(all, one)
        }
        return all
    }
}
