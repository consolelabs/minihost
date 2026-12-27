#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif
import Foundation

public struct AgentHandoffPayload: Codable, Equatable, Sendable {
    public let jobLabel, system, state, lastExit, host, timestamp: String
    public let lastRun, nextRun, logPath: String?
    public let lastDurationSec: Int?
    public var node: String? = "mini"
    /// Only in a second packet: the file name of the first one, which try this is, and when the first one was sent.
    public var firstPacket: String?
    public var tries: Int?
    public var firstSentAt: String?
    /// The other failed steps of the same parent and run, each with its own facts. Nil in a packet for one job.
    public var alsoFailed: [AgentHandoffPayload]?
    enum CodingKeys: String, CodingKey {
        case jobLabel = "job_label", system, state, lastExit = "last_exit"
        case lastRun = "last_run", nextRun = "next_run", lastDurationSec = "last_duration_sec"
        case host, timestamp, logPath = "log_path"
        case node, firstPacket = "first_packet", tries = "try", firstSentAt = "first_sent_at", alsoFailed = "also_failed"
    }
}

public struct AgentHandoffPacket: Identifiable, Equatable, Sendable {
    public let id: String
    public let payload: AgentHandoffPayload
    public let jsonText: String
    public var label: String { payload.jobLabel }
    public var subject: String { "Mini Host handoff: \(payload.jobLabel) (\(payload.state))" }

    public static func build(
        forJob row: CLIJobRow, system: String, host: String, allRows: [CLIJobRow],
        lastRun: String? = nil, nextRun: String? = nil, lastDurationSec: Int? = nil,
        timestamp: String = ISO8601DateFormatter().string(from: Date()), first: (packet: String, sentAt: Date, tries: Int)? = nil,
        failure: IssueBook.Failure? = nil
    ) -> AgentHandoffPacket {
        let rawPath = JobTable.logPath(for: row, in: allRows)
        let safePath = rawPath.flatMap { p in (!p.isEmpty && !HostActions.isProtectedPath(p)) ? p : nil }
        // The agent needs the failure, also when launchd forgot it.
        let kept = row.resultState == .failed ? nil : failure
        var payload = AgentHandoffPayload(
            jobLabel: row.name, system: system,
            state: kept != nil ? "failed" : row.state ?? (row.resultState == .failed ? "failed" : (row.running ? "running" : "ok")),
            lastExit: kept.map { $0.exit.map(String.init) ?? "unknown" } ?? row.lastExitCode.map(String.init) ?? row.lastExitText,
            host: host, timestamp: timestamp,
            lastRun: lastRun ?? kept.flatMap { $0.run ?? $0.at.map { ISO8601DateFormatter().string(from: $0) } } ?? row.lastRuns?.last?.start,
            nextRun: nextRun ?? row.nextRun,
            logPath: safePath,
            lastDurationSec: lastDurationSec ?? row.lastDurationSec
        )
        payload.node = row.node.id
        if let first { (payload.firstPacket, payload.tries, payload.firstSentAt) = (first.packet, first.tries, ISO8601DateFormatter().string(from: first.sentAt)) }
        return AgentHandoffPacket(id: "job:\(row.id)", payload: payload)
    }

    private init(id: String, payload: AgentHandoffPayload) {
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        (self.id, self.payload, jsonText) = (id, payload, String(decoding: (try? enc.encode(payload)) ?? Data("{}".utf8), as: UTF8.self))
    }

    /// One packet for several steps: the first one as in a packet of its own, the others in `also_failed`.
    public static func join(_ packets: [AgentHandoffPacket]) -> AgentHandoffPacket? {
        guard let first = packets.first, packets.count > 1 else { return packets.first }
        var payload = first.payload
        payload.alsoFailed = packets.dropFirst().map(\.payload)
        return AgentHandoffPacket(id: first.id, payload: payload)
    }
}

public enum AgentHandoff {
    public static func defaultHandoffDir(home: String = FileManager.default.homeDirectoryForCurrentUser.path) -> String {
        "\(home)/.local/state/minihost-app/handoff"
    }
    public static func newShortID() -> String { String(UUID().uuidString.replacingOccurrences(of: "-", with: "").prefix(8)).lowercased() }

    public static func resolveOrcaBinaryPath(
        environment: [String: String] = ProcessInfo.processInfo.environment,
        home: String = FileManager.default.homeDirectoryForCurrentUser.path,
        isExecutable: (String) -> Bool = { FileManager.default.isExecutableFile(atPath: $0) }
    ) -> String? {
        if let o = environment["ORCA_CLI_COMMAND"]?.trimmingCharacters(in: .whitespacesAndNewlines), !o.isEmpty { return o }
        for dir in (environment["PATH"] ?? "").split(separator: ":") where isExecutable("\(dir)/orca") { return "\(dir)/orca" }
        let fallbacks = ["/Applications/Orca.app/Contents/Resources/bin/orca", "\(home)/.local/bin/orca", "/opt/homebrew/bin/orca", "/usr/local/bin/orca"]
        return fallbacks.first(where: isExecutable)
    }

    public static func packetName(now: Date = Date(), shortID: String = newShortID()) -> String {
        let fmt = DateFormatter()
        fmt.calendar = Calendar(identifier: .gregorian); fmt.locale = Locale(identifier: "en_US_POSIX")
        fmt.timeZone = TimeZone(secondsFromGMT: 0); fmt.dateFormat = "yyyyMMdd'T'HHmmss'Z'"
        return "\(fmt.string(from: now))-\(shortID).json"
    }

    /// An older packet with the same name is replaced.
    public static func writePacketAtomically(_ jsonText: String, toDir dirPath: String, name finalName: String) -> Result<String, CLIError> {
        let fm = FileManager.default
        do { try fm.createDirectory(atPath: dirPath, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700]); chmod(dirPath, 0o700) }
        catch { return .failure(CLIError("failed to create handoff folder: \(error.localizedDescription)", exitCode: 1)) }
        let finalPath = (dirPath as NSString).appendingPathComponent(finalName)
        let tmpPath = (dirPath as NSString).appendingPathComponent(".\(finalName).tmp-\(UUID().uuidString)")
        do {
            guard fm.createFile(atPath: tmpPath, contents: nil, attributes: [.posixPermissions: 0o600]) else { throw CLIError("no temp file") }
            let handle = try FileHandle(forWritingTo: URL(fileURLWithPath: tmpPath))
            defer { try? handle.close() }
            try handle.write(contentsOf: Data(jsonText.utf8))
            // On the disk before it has its name, so a crash leaves no empty packet.
            try handle.synchronize()
        } catch {
            unlink(tmpPath)
            return .failure(CLIError("failed to write handoff temp file", exitCode: 1))
        }
        guard rename(tmpPath, finalPath) == 0 else {
            let err = String(cString: strerror(errno))
            unlink(tmpPath)
            return .failure(CLIError("failed to move handoff file into place: \(err)", exitCode: 1))
        }
        return .success(finalPath)
    }

    /// Writes the packet and starts the automation. Nothing starts when bot watch has the packet already, before or after the write.
    public static func hand(
        _ jsonText: String, name: String, folder: PacketFolder, start: () -> Result<String, CLIError>,
        write: (String, String, String) -> Result<String, CLIError> = { writePacketAtomically($0, toDir: $1, name: $2) }
    ) -> (IssueEvent, CLIError?, isTaken: Bool) {
        func isTaken() -> Bool { folder.taken().contains(name) }
        if isTaken() { return (.writeFail, nil, true) }
        if case .failure(let error) = write(jsonText, folder.dir, name) { return (.writeFail, error, false) }
        if isTaken() {
            // Taken in between: what was written now is a second copy.
            folder.delete(.unsent(name))
            return (.writeFail, nil, true)
        }
        guard case .failure(let error) = start() else { return (.sendOK, nil, isTaken()) }
        return (error.timedOut ? .sendTimeout : .sendFail, error, isTaken())
    }

    /// `id` comes from the settings of this host, see `CLIVersionReport.watchAutomation`.
    public static func triggerAutomation(
        _ id: String,
        environment: [String: String] = ProcessInfo.processInfo.environment,
        home: String = FileManager.default.homeDirectoryForCurrentUser.path,
        runner: CommandRunning = SystemProcessRunner(),
        isExecutable: (String) -> Bool = { FileManager.default.isExecutableFile(atPath: $0) },
        timeout: TimeInterval = 30
    ) -> Result<String, CLIError> {
        guard let orca = resolveOrcaBinaryPath(environment: environment, home: home, isExecutable: isExecutable) else {
            return .failure(CLIError("orca CLI not found (set ORCA_CLI_COMMAND or install Orca.app)", exitCode: 127))
        }
        let out = runner.run(orca, args: ["automations", "run", id], home: home, timeout: timeout)
        if out.timedOut { return .failure(CLIError("Not sure it was sent", exitCode: out.exitCode, timedOut: true)) }
        let msg = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        return out.exitCode == 0 ? .success("Sent handoff to bot:watch") : .failure(CLIError(msg.isEmpty ? "orca exited \(out.exitCode)" : msg, exitCode: out.exitCode))
    }
}
