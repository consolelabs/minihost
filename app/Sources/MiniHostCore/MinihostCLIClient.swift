import Foundation

public struct CLIResponse<T: Sendable>: Sendable {
    public let value: T
    public let exitCode: Int32
    /// The answer as it came, with the fields this app does not read.
    public let text: String

    public init(value: T, exitCode: Int32, text: String = "") {
        self.value = value
        self.exitCode = exitCode
        self.text = text
    }
}

public struct CLIError: Error, Sendable, Equatable {
    public enum Kind: Sendable, Equatable {
        case stopped, timedOut, badData, wrongVersion, missing
    }

    public let message: String
    public let exitCode: Int32
    public let kind: Kind
    public var timedOut: Bool { kind == .timedOut }

    public init(_ message: String, exitCode: Int32 = 1, kind: Kind = .stopped) {
        self.message = message
        self.exitCode = exitCode
        self.kind = kind
    }

    public init(_ message: String, exitCode: Int32 = 1, timedOut: Bool) {
        self.init(message, exitCode: exitCode, kind: timedOut ? .timedOut : .stopped)
    }

    /// The app reads exactly one version of each answer. The app holds its own CLI, so a new install fits both.
    static func versionMessage(found: Int, wanted: Int) -> String? {
        if found == wanted { return nil }
        return found > wanted
            ? "Mini Host is older than its CLI. Install the app again."
            : "The CLI is older than Mini Host. Install the app again."
    }
}

extension Result where Failure == CLIError {
    public var error: CLIError? { if case .failure(let error) = self { error } else { nil } }
}

private struct SchemaOnly: Decodable {
    let schemaVersion: Int
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version" }
}

public struct MinihostCLIClient: Sendable {
    public let binaryPath: String
    public let configPath: String?
    public let home: String
    public let runner: CommandRunning

    public init(
        binaryPath: String = MinihostCLIClient.resolveBinaryPath(),
        configPath: String? = ProcessInfo.processInfo.environment["MINIHOST_CONFIG_PATH"],
        home: String = FileManager.default.homeDirectoryForCurrentUser.path,
        runner: CommandRunning = SystemProcessRunner()
    ) {
        self.binaryPath = binaryPath
        self.configPath = configPath?.isEmpty == true ? nil : configPath
        self.home = home
        self.runner = runner
    }

    /// The places `resolveBinaryPath` looks in, as a person reads them.
    public static func searchedPlaces(environment: [String: String] = ProcessInfo.processInfo.environment) -> [String] {
        if let override = environment["MINIHOST_CLI_PATH"], !override.isEmpty { return [override] }
        return ["Mini Host.app/Contents/Helpers/minihost-cli", "~/.local/bin/minihost"] + systemPaths
    }

    private static let systemPaths = ["/usr/local/bin/minihost", "/opt/homebrew/bin/minihost"]

    public static func resolveBinaryPath(
        environment: [String: String] = ProcessInfo.processInfo.environment,
        bundleURL: URL? = Bundle.main.bundleURL,
        executablePath: String? = CommandLine.arguments.first,
        home: String = FileManager.default.homeDirectoryForCurrentUser.path,
        isExecutable: (String) -> Bool = { FileManager.default.isExecutableFile(atPath: $0) }
    ) -> String {
        if let override = environment["MINIHOST_CLI_PATH"], !override.isEmpty {
            return override
        }
        if let bundleURL {
            let helper = bundleURL.appendingPathComponent("Contents/Helpers/minihost-cli").path
            if isExecutable(helper) { return helper }
        }
        if let executablePath, !executablePath.isEmpty {
            let exeDir = URL(fileURLWithPath: executablePath).deletingLastPathComponent()
            let helper = exeDir.appendingPathComponent("../Helpers/minihost-cli").standardizedFileURL.path
            if isExecutable(helper) { return helper }
        }
        for candidate in ["\(home)/.local/bin/minihost"] + systemPaths where isExecutable(candidate) {
            return candidate
        }
        return "\(home)/.local/bin/minihost"
    }

    public func fetchVersion() -> Result<CLIResponse<CLIVersionReport>, CLIError> { runJSON(["version", "--json"], timeout: 10) }

    /// `kept`: a slow part may come from an earlier read. Only for a read that no person asked for.
    public func fetchStatus(kept: Bool = false, timeout: TimeInterval = 30) -> Result<CLIResponse<CLIStatusSnapshot>, CLIError> {
        runJSON(["status", "--json"] + (kept ? ["--kept"] : []) + ["--timeout", cliDuration(for: timeout, margin: 5)], timeout: timeout)
    }

    /// What the CLI knows of every node. `miniStatus` is an answer of `fetchStatus`, so the CLI does not read the Mini a second time.
    /// `last` prints what the last run saved and asks no node. The CLI ends itself after 27 seconds.
    public func fetchFleet(last: Bool = false, miniStatus: String? = nil, timeout: TimeInterval = 35) -> Result<CLIResponse<CLIFleetReport>, CLIError> {
        let answer: Result<CLIResponse<CLIFleetReport>, CLIError> = runJSON(["fleet", "status", "--json"] + (last ? ["--last"] : miniStatus == nil ? [] : ["--mini-status", "-"]), timeout: timeout, input: last ? nil : miniStatus)
        // With 2 the command itself failed. Its answer has no nodes then, which does not mean that there are none.
        if case .success(let report) = answer, report.exitCode == 2 || report.value.isWithoutNodes { return .failure(CLIError(report.value.errors.first ?? "The command gave no reason.", exitCode: 2, kind: .badData)) }
        return answer
    }

    public func fetchDoctor(loginItems: Bool = false, timeout: TimeInterval = 45) -> Result<CLIResponse<CLIDoctorReport>, CLIError> {
        var args = ["doctor", "--no-sudo"]
        if loginItems { args.append("--login-items") }
        // Here --timeout is the limit of one probe. A whole run gets 4 times that, and has to answer before this app stops waiting.
        args.append(contentsOf: ["--json", "--timeout", cliDuration(for: timeout / 4, margin: 0)])
        return runJSON(args, timeout: timeout)
    }

    public func fetchTopology(speedTest: Bool = false, timeout: TimeInterval? = nil) -> Result<CLIResponse<CLITopologyReport>, CLIError> {
        let effective = timeout ?? (speedTest ? 120 : 60)
        var args = ["topology"]
        if speedTest { args.append("--speed-test") }
        args.append(contentsOf: ["--json", "--timeout", cliDuration(for: effective, margin: speedTest ? 10 : 5)])
        return runJSON(args, timeout: effective)
    }

    /// One reader of the home. The CLI gives it 45 seconds and 3 more to end, so this waits a little longer.
    public func fetchThings(_ part: HomePart, timeout: TimeInterval = 55) -> Result<CLIResponse<ThingsReport>, CLIError> {
        runJSON(["things", "--only", part.rawValue, "--json", "--timeout", cliDuration(for: timeout, margin: 10)], timeout: timeout)
    }

    /// The devices at home. A word about a failure names no device: a part of the answer never gets into it.
    public func fetchHomeDevices(timeout: TimeInterval = 40) -> Result<CLIHomeDevices, CLIError> {
        let answer: Result<CLIResponse<CLIHomeDevices>, CLIError> = runJSON(["home-devices", "--json", "--timeout", cliDuration(for: timeout, margin: 10)], timeout: timeout)
        return answer.map(\.value).mapError { [.missing, .wrongVersion].contains($0.kind) ? $0 : CLIError($0.timedOut ? "The router gave no answer in time." : "The answer of the router could not be read.", exitCode: $0.exitCode, kind: $0.kind) }
    }

    /// An answer with the name of each reader. A nanosecond is too short for a reader to start.
    public func fetchReaders() -> Result<CLIResponse<ThingsReport>, CLIError> { runJSON(["things", "--json", "--timeout", "1ns"], timeout: 10) }

    /// One sample of the use for Reports. The CLI stops a source that hangs after 5 seconds, and all of them after 20.
    public func sampleUse(timeout: TimeInterval = 30) -> Result<CLIResponse<UseSampled>, CLIError> {
        runJSON(["things", "sample", "--json", "--timeout", cliDuration(for: timeout, margin: 10)], timeout: timeout)
    }

    /// What is kept about the inside disk, with the free space of now. It measures no place.
    public func fetchStorage() -> Result<CLIResponse<CLIStorageReport>, CLIError> { runJSON(["storage", "--json"], timeout: 20) }

    /// The one measurement of a day. The CLI gives each place 60 seconds, or up to 8 minutes after a try that was too short, takes them one after the other, and ends when this app is gone.
    public func measureStorage() -> Result<CLIResponse<CLIStorageReport>, CLIError> { runJSON(["storage", "measure", "--json"], timeout: 2 * 3600) }

    /// The list of Clean Up. It checks each folder, and changes none but those that a broken run left on their way out. A large Mac needs some minutes.
    public func listClean(_ way: CleanUpWay) -> Result<CLIClean, CLIError> {
        runJSON(["storage", "clean", "--json"] + (way == .trash ? ["--to-trash"] : []), timeout: 3600).map { (answer: CLIResponse<CLIClean>) in answer.value }
    }

    /// Does what that list said, for the things in `only`. Its record says what happened, see `cleanRecord`. A reason only when it was refused.
    public func clean(_ id: String, _ way: CleanUpWay, only: [String]) -> CLIError? {
        let args = ["storage", "clean", "--apply", "--plan-id", id, "--json"] + (way == .trash ? ["--to-trash"] : []) + only.flatMap { ["--only", $0] } + (configPath.map { ["--config", $0] } ?? [])
        let out = runner.run(binaryPath, args: args, home: home, timeout: 6 * 3600)
        return out.exitCode == 0 ? nil : CLIError(out.stderr.isEmpty ? "The command gave no reason" : out.stderr, exitCode: out.exitCode)
    }

    public var cleanRecord: Data? { FileManager.default.contents(atPath: "\(home)/.local/state/minihost/clean.json") }

    public func fetchDevices(live: Bool = true, timeout: TimeInterval = 30) -> Result<CLIResponse<CLIDeviceListReport>, CLIError> {
        var args = ["device", "list"]
        if live { args.append("--live") }
        args.append(contentsOf: ["--json", "--timeout", cliDuration(for: timeout, margin: 5)])
        return runJSON(args, timeout: timeout)
    }

    public func fetchPlan(target: String = "all", timeout: TimeInterval = 30) -> Result<CLIResponse<CLIPlanReport>, CLIError> {
        runJSON(["plan", "--target", target, "--json", "--timeout", cliDuration(for: timeout, margin: 5)], timeout: timeout)
    }

    public func previewApply(target: String = "all", timeout: TimeInterval = 30) -> Result<CLIResponse<CLIApplyResult>, CLIError> {
        runJSON(["apply", "--dry-run", "--target", target, "--json", "--timeout", cliDuration(for: timeout, margin: 5)], timeout: timeout)
    }

    public func executeApply(
        confirmedPlanID: String,
        preview: CLIApplyResult,
        target: String = "all",
        timeout: TimeInterval = 90
    ) -> Result<CLIResponse<CLIApplyResult>, CLIError> {
        guard !confirmedPlanID.isEmpty, confirmedPlanID == preview.planID else {
            return .failure(CLIError("apply refused: confirmed plan id does not match preview", exitCode: 3))
        }
        guard !preview.steps.isEmpty else {
            return .failure(CLIError("apply refused: plan has no steps to run", exitCode: 3))
        }
        guard preview.humanGate == nil else {
            return .failure(CLIError("apply refused: plan requires manual human gate", exitCode: 5))
        }
        guard preview.errorCode == nil else {
            return .failure(CLIError("apply refused: dry-run reported \(preview.errorCode ?? "error")", exitCode: 3))
        }
        return runJSON(["apply", "--apply", "--plan-id", confirmedPlanID, "--target", target, "--json", "--timeout", cliDuration(for: timeout, margin: 5)], timeout: timeout)
    }

    public func previewRollbackLatest(timeout: TimeInterval = 30) -> Result<CLIResponse<CLIRollbackResult>, CLIError> {
        runJSON(["rollback", "--latest", "--dry-run", "--json", "--timeout", cliDuration(for: timeout, margin: 5)], timeout: timeout)
    }

    public func executeRollbackLatest(
        confirmedPlanID: String,
        preview: CLIRollbackResult,
        timeout: TimeInterval = 90
    ) -> Result<CLIResponse<CLIRollbackResult>, CLIError> {
        guard !confirmedPlanID.isEmpty, confirmedPlanID == preview.planID else {
            return .failure(CLIError("rollback refused: confirmed plan id does not match preview", exitCode: 3))
        }
        guard !preview.reverted.isEmpty else {
            return .failure(CLIError("rollback refused: no steps to revert", exitCode: 3))
        }
        guard preview.humanGate == nil else {
            return .failure(CLIError("rollback refused: rollback requires manual human gate", exitCode: 5))
        }
        guard preview.errorCode == nil else {
            return .failure(CLIError("rollback refused: dry-run reported \(preview.errorCode ?? "error")", exitCode: 3))
        }
        return runJSON(["rollback", "--latest", "--apply", "--plan-id", confirmedPlanID, "--json", "--timeout", cliDuration(for: timeout, margin: 5)], timeout: timeout)
    }

    private func cliDuration(for timeout: TimeInterval, margin: TimeInterval) -> String {
        let secs = max(1, Int((timeout - margin).rounded(.down)))
        return "\(secs)s"
    }

    func runJSON<T: CLIReport>(_ baseArgs: [String], timeout: TimeInterval, input: String? = nil) -> Result<CLIResponse<T>, CLIError> {
        var args = baseArgs
        if let configPath {
            args.append(contentsOf: ["--config", configPath])
        }
        let out = runner.run(binaryPath, args: args, home: home, timeout: timeout, input: input)
        if out.timedOut {
            return .failure(CLIError(out.stderr.isEmpty ? "minihost timed out" : out.stderr, exitCode: out.exitCode, timedOut: true))
        }
        if out.exitCode == 127, !FileManager.default.isExecutableFile(atPath: binaryPath) {
            return .failure(CLIError("Mini Host cannot find its helper", exitCode: 127, kind: .missing))
        }
        let trimmed = out.stdout.trimmingCharacters(in: .whitespacesAndNewlines)
        // Plain text after a failure is the reason, not an answer that this app is too old to read.
        if out.exitCode != 0, !trimmed.isEmpty, (try? JSONSerialization.jsonObject(with: Data(trimmed.utf8))) == nil {
            let errText = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            return .failure(CLIError(errText.isEmpty ? String(trimmed.prefix(300)) : errText, exitCode: out.exitCode))
        }
        if !trimmed.isEmpty, let data = trimmed.data(using: .utf8) {
            if let found = try? JSONDecoder().decode(SchemaOnly.self, from: data),
               let message = CLIError.versionMessage(found: found.schemaVersion, wanted: T.schema) {
                return .failure(CLIError(message, exitCode: out.exitCode, kind: .wrongVersion))
            }
            do {
                let decoded = try JSONDecoder().decode(T.self, from: data)
                return .success(CLIResponse(value: decoded, exitCode: out.exitCode, text: trimmed))
            } catch {
                let errText = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
                let msg = errText.isEmpty ? "failed to decode minihost JSON: \(error.localizedDescription)" : errText
                return .failure(CLIError(msg, exitCode: out.exitCode, kind: .badData))
            }
        }
        let errText = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        return .failure(CLIError(errText.isEmpty ? "minihost exited \(out.exitCode) with empty output" : errText, exitCode: out.exitCode))
    }
}
