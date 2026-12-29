#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif
import Foundation

public struct CommandOutput: Sendable, Equatable {
    public let exitCode: Int32
    public let stdout: String
    public let stderr: String
    public let timedOut: Bool

    public init(exitCode: Int32, stdout: String, stderr: String, timedOut: Bool = false) {
        self.exitCode = exitCode
        self.stdout = stdout
        self.stderr = stderr
        self.timedOut = timedOut
    }
}

public protocol CommandRunning: Sendable {
    func run(_ executable: String, args: [String], home: String, timeout: TimeInterval) -> CommandOutput
    /// `input` is what the command reads on standard input.
    func run(_ executable: String, args: [String], home: String, timeout: TimeInterval, input: String?) -> CommandOutput
}

extension CommandRunning {
    public func run(_ executable: String, args: [String], home: String, timeout: TimeInterval, input _: String?) -> CommandOutput {
        run(executable, args: args, home: home, timeout: timeout)
    }
}

/// Ends one command before its time. It counts once, also before the command starts.
public final class CommandStop: @unchecked Sendable {
    private let lock = NSLock()
    private var isPulled = false
    private var wake: DispatchSemaphore?, end: (() -> Void)?
    public init() {}

    public func pull() { lock.withLock { isPulled = true; wake?.signal() } }
    var wasPulled: Bool { lock.withLock { isPulled } }
    /// Ends the command at once, also one that does not react to `pull`.
    public func kill() { lock.withLock { end }?() }
    fileprivate func wakes(_ waiting: DispatchSemaphore, end: @escaping () -> Void) { lock.withLock { (wake, self.end) = (waiting, end); if isPulled { waiting.signal() } } }
}

public struct SystemProcessRunner: CommandRunning {
    /// Seconds between stop and kill.
    let grace: TimeInterval
    let stop: CommandStop?
    public init(grace: TimeInterval = 0.5, stop: CommandStop? = nil) { (self.grace, self.stop) = (grace, stop) }

    public func run(_ executable: String, args: [String], home: String, timeout: TimeInterval) -> CommandOutput {
        run(executable, args: args, home: home, timeout: timeout, input: nil)
    }

    public func run(_ executable: String, args: [String], home: String, timeout: TimeInterval, input: String?) -> CommandOutput {
        let boundedTimeout = max(timeout, 0.05)
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: executable)
        proc.arguments = args
        var env = ProcessInfo.processInfo.environment
        env["HOME"] = home
        env["PATH"] = "\(home)/.local/bin:/Applications/Orca.app/Contents/Resources/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
        proc.environment = env

        if let input {
            // A file and not a pipe: a command that does not read cannot stop the app. It has no name any more once it is open.
            let path = NSTemporaryDirectory() + "minihost-input-\(UUID().uuidString)"
            defer { try? FileManager.default.removeItem(atPath: path) }
            guard FileManager.default.createFile(atPath: path, contents: Data(input.utf8), attributes: [.posixPermissions: 0o600]), let file = FileHandle(forReadingAtPath: path) else {
                return CommandOutput(exitCode: 126, stdout: "", stderr: "the input of the command could not be written")
            }
            proc.standardInput = file
        }

        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe

        let exited = DispatchSemaphore(value: 0)
        // Its own semaphore: a Stop ends the first wait, and must not look like the exit of the command.
        let ready = DispatchSemaphore(value: 0)
        proc.terminationHandler = { _ in exited.signal(); ready.signal() }

        do {
            try proc.run()
        } catch {
            return CommandOutput(exitCode: 127, stdout: "", stderr: error.localizedDescription, timedOut: false)
        }

        let deadline = DispatchTime.now() + boundedTimeout
        let out = PipeReader(outPipe.fileHandleForReading)
        let err = PipeReader(errPipe.fileHandleForReading)

        stop?.wakes(ready) { if proc.isRunning { kill(proc.processIdentifier, SIGKILL) } }
        let isLate = ready.wait(timeout: deadline) == .timedOut
        if isLate || stop?.wasPulled == true && proc.isRunning {
            proc.terminate()
            if exited.wait(timeout: .now() + grace) == .timedOut {
                if proc.processIdentifier > 0 {
                    kill(proc.processIdentifier, SIGKILL)
                }
                _ = exited.wait(timeout: .now() + 0.5)
            }
            return CommandOutput(
                exitCode: 124,
                stdout: out.text(until: .now() + 0.5),
                stderr: isLate ? "command timed out after \(String(format: "%.1f", boundedTimeout))s" : "The read was stopped.",
                timedOut: isLate
            )
        }

        // A grandchild may still write after the exit, so read to the end, inside the same timeout.
        return CommandOutput(
            exitCode: proc.terminationStatus,
            stdout: out.text(until: deadline),
            stderr: err.text(until: deadline),
            timedOut: false
        )
    }
}

/// Reads one pipe to its end on a thread of its own. A shared queue can have no thread left on a busy Mac.
private final class PipeReader: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()
    private let ended = DispatchSemaphore(value: 0)

    init(_ handle: FileHandle) {
        Thread.detachNewThread { [self] in
            var buffer = [UInt8](repeating: 0, count: 65_536)
            while true {
                let count = read(handle.fileDescriptor, &buffer, buffer.count)
                if count < 0, errno == EINTR { continue }
                guard count > 0 else { break }
                lock.withLock { data.append(contentsOf: buffer[0 ..< count]) }
            }
            ended.signal()
        }
    }

    /// All the text, or what came in before `deadline`.
    func text(until deadline: DispatchTime) -> String {
        _ = ended.wait(timeout: deadline)
        return lock.withLock { String(decoding: data, as: UTF8.self) }
    }
}
