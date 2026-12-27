import Foundation

/// Who works on a failed job, as an agent wrote it with `minihost follow`. The app only reads it.
///
///   from      what happens                                to
///   none      an agent writes `working`                   working
///   none      an agent writes `waits`                     waits
///   working   it needs the owner                          waits
///   waits     the owner did it, and the agent goes on     working
///   any       the job works again, `clear`, or a week     none
public struct FollowNote: Equatable, Sendable {
    public enum State: String, Codable, Sendable { case working, waits }
    public struct Line: Equatable, Sendable {
        public let at: Date
        public let text: String
    }
    public let job: String
    public let state: State
    public let by: String
    public let cause, todo: String?
    public let steps: [String]
    public let since, at: Date
    public var says: [Line]
    /// Nobody works on one failure for longer without a word, and an old good run falls out of what the CLI knows.
    static let keptFor: TimeInterval = 7 * 86400

    private struct File: Decodable {
        struct Line: Decodable { let at, text: String }
        let schemaVersion: Int
        let job: String, state: State, by: String, since: String, at: String
        let cause, todo: String?
        let steps: [String]?, says: [Line]?
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", job, state, by, since, at, cause, todo, steps, says }
    }

    /// The words come from another program, so each one is one clean line of a known length.
    public static func decode(_ data: Data) -> FollowNote? {
        guard let raw = try? JSONDecoder().decode(File.self, from: data), raw.schemaVersion == 1, !raw.job.isEmpty,
              let since = JobRunFormatting.parseDate(raw.since), let at = JobRunFormatting.parseDate(raw.at) else { return nil }
        func some(_ text: String?, _ most: Int) -> String? {
            let line = text.map { HostActions.redactSecrets($0.tidy(most)).trimmingCharacters(in: .whitespaces) }
            return line?.isEmpty == false ? line : nil
        }
        return FollowNote(
            job: raw.job, state: raw.state, by: some(raw.by, 60) ?? "An agent", cause: some(raw.cause, 80), todo: some(raw.todo, 120), steps: raw.steps?.prefix(6).compactMap { some($0, 120) } ?? [],
            since: since, at: at, says: raw.says?.suffix(5).compactMap { line in JobRunFormatting.parseDate(line.at).flatMap { at in some(line.text, 120).map { Line(at: at, text: $0) } } } ?? []
        )
    }

    public static func dir(home: String) -> String { "\(home)/.local/state/minihost-app/follow" }

    /// Every note of the folder by its job, the newest when two name one job. Only small plain files count.
    public static func all(in dir: String) -> [String: FollowNote] {
        let files = ((try? FileManager.default.contentsOfDirectory(atPath: dir)) ?? []).filter { $0.hasSuffix(".json") && !$0.hasPrefix(".") }.sorted().prefix(1000)
        let notes = files.compactMap { name -> FollowNote? in
            let path = "\(dir)/\(name)"
            guard let facts = try? FileManager.default.attributesOfItem(atPath: path), facts[.type] as? FileAttributeType == .typeRegular, (facts[.size] as? Int ?? .max) <= 16_384 else { return nil }
            return FileManager.default.contents(atPath: path).flatMap(decode)
        }
        return Dictionary(notes.map { ($0.job, $0) }) { $0.at >= $1.at ? $0 : $1 }
    }

    /// The note about this failure. A run that worked after the note ends it, also when the agent forgot to, and what was said before that run is about an older failure.
    func about(_ row: CLIJobRow, now: Date) -> FollowNote? {
        guard now.timeIntervalSince(at) < Self.keptFor else { return nil }
        guard let worked = row.lastGoodRun else { return self }
        guard worked < at else { return nil }
        var note = self
        note.says = says.filter { $0.at > worked }
        return note
    }
}

extension CLIJobRow {
    /// `last_good` is the one that the CLI does not forget. The others are newer when a step ran since.
    var lastGoodRun: Date? {
        let steps = (lastRuns ?? []).filter { JobRunFormatting.dotTone(for: $0) == .ok }.map { $0.end ?? $0.start }
        let day = (dayRuns ?? []).filter { $0.status == "ok" }.map(\.to)
        let last = lastResult.flatMap { $0.status == "ok" ? $0.seenAt : nil }
        return (steps + day + [last, lastGood].compactMap { $0 }).compactMap { JobRunFormatting.parseDate($0) }.max()
    }

    /// Not before this did the failed run write its log. For a job the CLI knows only when it saw the end, so the log may be a day older than that.
    var failedRunBegan: Date? {
        if let start = lastRuns?.last?.start { return JobRunFormatting.parseDate(start) }
        let seen = dayRuns?.last { $0.status == "failed" }?.to ?? lastResult.flatMap { $0.status == "failed" ? $0.seenAt : nil }
        guard let end = JobRunFormatting.parseDate(seen) else { return nil }
        return max(end.addingTimeInterval(-86400), lastGoodRun.flatMap { $0 < end ? $0 : nil } ?? .distantPast)
    }
}
