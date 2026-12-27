#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif
import Foundation

public enum PendingScriptValidator {
    public static func resolveAndValidate(scriptPath: String, allowedDir: String) -> Result<String, CLIError> {
        guard !scriptPath.isEmpty, !scriptPath.contains("\0"), !allowedDir.isEmpty, !allowedDir.contains("\0") else {
            return .failure(CLIError("invalid script path", exitCode: 2))
        }
        guard let resolvedDir = realPath(of: allowedDir) else {
            return .failure(CLIError("pending script directory unavailable", exitCode: 2))
        }
        guard let dirAttrs = try? FileManager.default.attributesOfItem(atPath: resolvedDir),
              (dirAttrs[.type] as? FileAttributeType) == .typeDirectory else {
            return .failure(CLIError("pending script directory is not a folder", exitCode: 2))
        }
        guard let resolvedScript = realPath(of: scriptPath) else {
            return .failure(CLIError("script not found", exitCode: 2))
        }
        guard resolvedScript.hasPrefix(resolvedDir + "/") else {
            return .failure(CLIError("refused script outside pending directory", exitCode: 3))
        }
        guard let fileAttrs = try? FileManager.default.attributesOfItem(atPath: resolvedScript),
              (fileAttrs[.type] as? FileAttributeType) == .typeRegular else {
            return .failure(CLIError("refused non-regular script file", exitCode: 3))
        }
        let name = (resolvedScript as NSString).lastPathComponent
        guard !name.hasPrefix("."), name.hasSuffix(".sh") else {
            return .failure(CLIError("refused script without .sh suffix", exitCode: 3))
        }
        if FileManager.default.fileExists(atPath: resolvedScript + ".done") {
            return .failure(CLIError("script is already marked done", exitCode: 3))
        }
        return .success(resolvedScript)
    }

    static func realPath(of path: String) -> String? {
        guard let cPtr = realpath(path, nil) else { return nil }
        defer { free(cPtr) }
        return String(cString: cPtr)
    }
}

/// Why a password script did not open in Terminal, on the card of that script.
public struct TerminalNotice: Equatable, Sendable {
    public let lead, text: String
    /// macOS keeps Mini Host from sending events to Terminal. Only its Privacy settings can change that.
    public let needsPermission: Bool

    public static func of(_ error: CLIError) -> TerminalNotice {
        // The number stands in the message in every language of macOS.
        if error.message.contains("-1743") {
            return TerminalNotice(lead: "macOS blocked Mini Host from opening Terminal.", text: "The script did not run. Allow it in Privacy settings.", needsPermission: true)
        }
        if error.timedOut {
            return TerminalNotice(lead: "macOS did not answer in 15 seconds.", text: "Look at Terminal before you try again.", needsPermission: false)
        }
        return TerminalNotice(lead: "The script did not run.", text: SheetEnd.detail(error.message), needsPermission: false)
    }
}

public enum TerminalCommand {
    public static func scriptCommand(for resolvedPath: String) -> String {
        "bash \(HostActions.shellQuoted(resolvedPath))"
    }

    public static func osascriptArguments(for resolvedPath: String) -> [String] {
        [
            "-e", "on run argv",
            "-e", "tell application \"Terminal\"",
            "-e", "activate",
            "-e", "do script (item 1 of argv)",
            "-e", "end tell",
            "-e", "end run",
            "--", scriptCommand(for: resolvedPath),
        ]
    }
}

public enum HostActions {
    /// One word for the shell, whatever is in it. A path and the name of a node can have a space, a quote or a `;`.
    static func shellQuoted(_ word: String) -> String { "'\(word.replacingOccurrences(of: "'", with: "'\\''"))'" }

    private static let protectedFilenames: Set<String> = [
        "secrets.env", ".connect-token", "1password-credentials.json",
        "fleet-connect-token", "fleet-hub-token", "fleet-watch-key",
    ]
    private static let allowedLabelCharset = CharacterSet(
        charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-"
    )

    public static func openPasswordScript(
        scriptPath: String,
        allowedDir: String,
        home: String = FileManager.default.homeDirectoryForCurrentUser.path,
        runner: CommandRunning = SystemProcessRunner(),
        timeout: TimeInterval = 15
    ) -> Result<String, CLIError> {
        let resolved: String
        switch PendingScriptValidator.resolveAndValidate(scriptPath: scriptPath, allowedDir: allowedDir) {
        case .success(let path): resolved = path
        case .failure(let err): return .failure(err)
        }
        let out = runner.run("/usr/bin/osascript", args: TerminalCommand.osascriptArguments(for: resolved), home: home, timeout: timeout)
        if out.timedOut {
            return .failure(CLIError("osascript timed out", exitCode: out.exitCode, timedOut: true))
        }
        guard out.exitCode == 0 else {
            let msg = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            return .failure(CLIError(msg.isEmpty ? "osascript exited \(out.exitCode)" : msg, exitCode: out.exitCode))
        }
        return .success(resolved)
    }

    public static func kickstartUserJob(
        _ job: CLIJobRow,
        userAgentsDir: String,
        home: String = FileManager.default.homeDirectoryForCurrentUser.path,
        uid: uid_t = getuid(),
        runner: CommandRunning = SystemProcessRunner(),
        timeout: TimeInterval = 15
    ) -> Result<Void, CLIError> {
        guard job.node.allows(.runJob) else {
            return .failure(CLIError("jobs of \(job.node.name) cannot be run from Mini Host", exitCode: 3))
        }
        if job.isRoot {
            return .failure(CLIError("root jobs cannot be run again from Mini Host", exitCode: 3))
        }
        if job.isStage {
            return .failure(CLIError("stage jobs run inside their parent runner", exitCode: 3))
        }
        guard job.canKickstart else {
            return .failure(CLIError("job cannot be kickstarted", exitCode: 3))
        }
        let label = job.name
        guard !label.isEmpty,
              !label.hasPrefix("."),
              !label.contains(".."),
              label.unicodeScalars.allSatisfy({ allowedLabelCharset.contains($0) }) else {
            return .failure(CLIError("invalid job label", exitCode: 2))
        }
        guard let resolvedDir = PendingScriptValidator.realPath(of: userAgentsDir) else {
            return .failure(CLIError("user LaunchAgents directory unavailable", exitCode: 2))
        }
        let candidate = (resolvedDir as NSString).appendingPathComponent("\(label).plist")
        guard let resolvedPlist = PendingScriptValidator.realPath(of: candidate),
              resolvedPlist.hasPrefix(resolvedDir + "/") else {
            return .failure(CLIError("not a user LaunchAgent plist inside LaunchAgents", exitCode: 3))
        }
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: resolvedPlist),
              (attrs[.type] as? FileAttributeType) == .typeRegular else {
            return .failure(CLIError("LaunchAgent plist is not a regular file", exitCode: 3))
        }
        let out = runner.run("/bin/launchctl", args: ["kickstart", "-k", "gui/\(uid)/\(label)"], home: home, timeout: timeout)
        if out.timedOut {
            return .failure(CLIError("launchctl kickstart timed out", exitCode: out.exitCode, timedOut: true))
        }
        guard out.exitCode == 0 else {
            let msg = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            return .failure(CLIError(msg.isEmpty ? "launchctl kickstart exited \(out.exitCode)" : msg, exitCode: out.exitCode))
        }
        return .success(())
    }

    public static func isProtectedPath(_ path: String) -> Bool {
        let lower = path.lowercased()
        let base = (lower as NSString).lastPathComponent
        return lower.hasSuffix(".xpl") || protectedFilenames.contains(base) || base.hasSuffix("-heartbeat-url")
    }

    public static func redactSecrets(_ line: String) -> String {
        let patterns = [
            #"(?:ghp_|gho_|ghs_|ghu_|github_pat_)[A-Za-z0-9_]+"#,
            #"sk-[A-Za-z0-9_-]{8,}"#,
            #"sk_(?:live|test)_[A-Za-z0-9_]+"#,
            #"xox[bpa]-[A-Za-z0-9-]+"#,
            #"ops_[A-Za-z0-9_-]{8,}"#,
            #"tskey-[A-Za-z0-9_-]+"#,
            #"AIza[A-Za-z0-9_-]{12,}"#,
            #"eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+"#,
            #"(?i)bearer\s+[A-Za-z0-9._~+/=-]+"#,
            #"(?i)basic\s+[A-Za-z0-9+/=]+"#,
            // The scheme has a limit, or one long line of letters takes seconds.
            #"\b[A-Za-z][A-Za-z0-9+.-]{1,15}://[^/\s:@]*:[^/\s@]+@"#,
            #"\bA(?:KI|SI)A[0-9A-Z]{16}\b"#,
            #"(?i)(?<=password|passwd|passphrase|secret|token|api_key|apikey|api-key|access_key|private_key)["']?\s{0,4}[=:]\s{0,4}(?!\[REDACTED\])(?:"[^"]*"|'[^']*'|[^\s"',;]+)"#,
            #"(?i)(?<=\s)--?(?:password|passwd|passphrase|secret|token|api_key|apikey|api-key|access_key|private_key)\s+(?!\[REDACTED\])(?:"[^"]*"|'[^']*'|[^\s"',;]+)"#,
        ]
        var result = line
        for pattern in patterns {
            if let regex = try? NSRegularExpression(pattern: pattern) {
                let range = NSRange(result.startIndex..<result.endIndex, in: result)
                result = regex.stringByReplacingMatches(in: result, range: range, withTemplate: "[REDACTED]")
            }
        }
        return result
    }

    public static func readRedactedLogTail(path: String?, maxLines: Int = 18) -> [String] {
        guard let path, !path.isEmpty, maxLines > 0 else { return [] }
        let expanded = (path as NSString).expandingTildeInPath
        guard !isProtectedPath(expanded) else {
            return ["[protected path hidden]"]
        }
        guard let handle = FileHandle(forReadingAtPath: expanded) else { return [] }
        defer { try? handle.close() }
        let maxBytes: UInt64 = 16_384
        let end = (try? handle.seekToEnd()) ?? 0
        let start = end > maxBytes ? end - maxBytes : 0
        try? handle.seek(toOffset: start)
        let data = handle.readDataToEndOfFile()
        let text = String(decoding: data, as: UTF8.self)
        let lines = text.split(whereSeparator: \.isNewline).map { redactSecrets(String($0)) }
        if lines.count <= maxLines { return lines }
        return Array(lines.suffix(maxLines))
    }
}

/// They run as they are and change nothing: each prints the words that the real command takes.
public enum DeviceCopyCommands {
    /// `helper`: the CLI of this app, because Terminal may not find `minihost`.
    public static func addCommand(_ helper: String?) -> String { "\(OpenChange.name(of: helper)) device add --help" }
    public static func removeCommand(_ helper: String?) -> String { "\(OpenChange.name(of: helper)) device remove --help" }
}
