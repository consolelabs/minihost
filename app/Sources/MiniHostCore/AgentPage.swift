import Foundation

/// What `minihost agent connect --json` says: how Claude Code stands to this Mini Host, and what connects it.
public struct CLIAgentConnection: CLIReport, Equatable {
    public let state, command, settings: String
    public let ran: Bool
    public let error: String?
}

/// A part that an agent may read. Each has a switch, and the names are the ones of `minihost agent serve`. `logs` counts only while `jobs` is on.
public enum AgentPart: String, CaseIterable, Sendable {
    case machines, jobs, logs, services, backups
    case devices = "devices_at_home"

    public var title: String {
        switch self {
        case .machines: "Machines and how they are"
        case .jobs: "Jobs and how they went"
        case .logs: "The end of a log"
        case .services: "Services and web addresses"
        case .backups: "Backups"
        case .devices: "Devices at home"
        }
    }

    func words(isOn: Bool) -> String {
        switch self {
        case .machines: "Names, state, disks, memory"
        case .jobs: "Last run, result, how long it took"
        case .logs: isOn ? "On: lines that look like a password stay here, others go out" : "Off: a log can hold a password"
        case .services: "What runs where, what needs what"
        case .backups: "How old each copy is"
        case .devices: isOn ? "On: the agent sees names and makers of devices at home" : "Off: they are the phones of people"
        }
    }
}

/// agent.json: what a person switched on. The server reads it again for each question, so a switch counts at once.
/// Without a file that can be read nothing goes out. Fixtures/agent-settings.json holds this and the server to one rule.
public struct AgentSettings: Equatable, Sendable {
    public var read: Set<AgentPart> = [.machines, .jobs, .services, .backups]
    public var prepares = false
    /// The file is there and nobody can read it.
    public private(set) var isBroken = false
    /// There is no file yet: `read` is what the first press on Connect or Copy will share.
    public fileprivate(set) var isNew = false
    /// What an agent gets now.
    public var shared: Set<AgentPart> { isNew ? [] : read.contains(.jobs) ? read : read.subtracting([.logs]) }

    /// Nil: there is no file yet.
    public init(_ file: Data?) {
        guard let file else {
            isNew = true
            return
        }
        guard Self.isPlain(file), let raw = try? JSONDecoder().decode(File.self, from: file), raw.schema_version == 1 else {
            (read, isBroken) = ([], true)
            return
        }
        (read, prepares) = (Set(AgentPart.allCases.filter { raw.read?[$0.rawValue] == true }), raw.prepare ?? false)
    }

    /// Go and Swift differ in which of two equal names counts, so both refuse them. A backslash could write a name in another way.
    private static func isPlain(_ file: Data) -> Bool {
        guard let text = String(data: file, encoding: .utf8), !file.starts(with: [0xEF, 0xBB, 0xBF]), !text.contains("\\") else { return false }
        return (["schema_version", "read", "prepare"] + AgentPart.allCases.map(\.rawValue)).allSatisfy { text.components(separatedBy: "\"\($0)\"").count <= 2 }
    }

    public var json: String {
        let file = File(schema_version: 1, read: Dictionary(uniqueKeysWithValues: AgentPart.allCases.map { ($0.rawValue, read.contains($0)) }), prepare: prepares)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        return (try? encoder.encode(file)).map { String(decoding: $0, as: UTF8.self) + "\n" } ?? ""
    }

    private struct File: Codable {
        let schema_version: Int
        let read: [String: Bool]?
        let prepare: Bool?
    }
}

/// agent-change.json: what an agent wants the person to look at. Nothing of it ran, and Mini Host never runs it: only Apply in Setup changes the Mac.
public struct AgentChange: Codable, Equatable, Sendable {
    public struct Step: Codable, Equatable, Sendable { let action, subject, summary: String }
    let schema_version: Int
    public let id, at, title, why: String
    public let steps: [Step]

    public init?(_ file: Data?) {
        guard let file, let read = try? JSONDecoder().decode(Self.self, from: file), read.schema_version == 1, !read.steps.isEmpty else { return nil }
        self = read
    }

    /// A newer plan has none of these steps any more. A name that the server had to shorten cannot be looked up, so it still waits.
    func isOver(_ plan: CLIPlanReport?) -> Bool {
        guard let plan, let read = JobRunFormatting.parseDate(plan.generatedAt), let made = JobRunFormatting.parseDate(at), read > made, plan.errors.isEmpty else { return false }
        return !steps.contains { step in
            step.subject.contains(".../") || step.subject.contains("[left out") || plan.steps.contains { $0.action == step.action && $0.subject == step.subject }
        }
    }

    /// A quote of the agent could end ours.
    private static func bare(_ text: String) -> String { 
        text.filter { !"\"\u{201C}\u{201D}\u{201E}\u{201F}\u{00AB}\u{00BB}\u{2033}\u{FF02}\u{275D}\u{275E}".contains($0) }
            .split { $0.isWhitespace || $0 == "\u{2800}" || $0 == "\u{3164}" }.joined(separator: " ")
    }

    /// Our own words come first. The why of the agent stands on a line of its own, and never long.
    public var item: NeedsYouItem {
        NeedsYouItem(id: "agent-change", kind: .prepared, title: "An agent prepared a change",
                     subtitle: "\(steps.count == 1 ? "1 step" : "\(steps.count) steps") of the plan in Setup, nothing ran. \u{201C}\(Self.bare(title).tidy(80))\u{201D}\nThe agent says: \(Self.bare(why).tidy(200))")
    }
}

/// The three files that the page and the server share. The server writes the two others.
public struct AgentFiles: Sendable {
    let folder: String
    public init(home: String) { folder = "\(home)/.local/state/minihost" }

    private func path(_ name: String) -> String { "\(folder)/\(name)" }
    /// Nil only when there is no file. One that cannot be opened is empty, so it is broken and not new.
    private func read(_ name: String) -> Data? {
        var info = stat()
        if lstat(path(name), &info) != 0, errno == ENOENT { return nil }
        return FileManager.default.contents(atPath: path(name)) ?? Data()
    }

    public var settings: AgentSettings { AgentSettings(read("agent.json")) }
    public var change: AgentChange? { AgentChange(read("agent-change.json")) }
    /// The last line of the log: which tool, which part and when. The content was never written.
    public var asked: AgentPage.Asked { read("agent-asked.jsonl").map(AgentPage.Asked.init) ?? .nobody }

    public func save(_ settings: AgentSettings) -> CLIError? { AgentHandoff.writePacketAtomically(settings.json, toDir: folder, name: "agent.json").error }

    /// A press on a switch. Before the first Connect or Copy it changes only what the page shows, so it shares nothing.
    /// The file is read first, so a press never brings back what another copy of the app switched off.
    public func press(_ shown: AgentSettings, _ change: (inout AgentSettings) -> Void) -> (settings: AgentSettings, error: CLIError?) {
        var next = settings
        let isDraft = next.isNew
        if isDraft { (next, next.isNew) = (shown, true) }
        change(&next)
        if isDraft { return (next, nil) }
        let error = save(next)
        return (settings, error)
    }

    /// The first press on Connect or Copy writes what the page shows. A file that is there stays as it is.
    public func share(_ shown: AgentSettings) -> CLIError? { settings.isNew ? save(shown) : nil }

    /// Only the one that the person saw: an agent can write a new one at any time.
    public func dismiss(_ seen: AgentChange) { if change?.id == seen.id { try? FileManager.default.removeItem(atPath: path("agent-change.json")) } }
}

extension MinihostCLIClient {
    /// Without `apply` it only looks. With it the CLI runs the command that the answer without it showed.
    public func agentConnect(apply: Bool = false) -> Result<CLIAgentConnection, CLIError> {
        runJSON(["agent", "connect"] + (apply ? ["--apply"] : []) + ["--json"], timeout: 100).map { (answer: CLIResponse<CLIAgentConnection>) in answer.value }
    }

    /// The facts as Markdown, only the parts that are switched on.
    public func agentText() -> Result<String, CLIError> {
        let out = runner.run(binaryPath, args: ["agent", "text"] + (configPath.map { ["--config", $0] } ?? []), home: home, timeout: 200)
        guard out.exitCode == 0, !out.timedOut, !out.stdout.isEmpty else { return .failure(CLIError(out.stderr.isEmpty ? "Mini Host gave no text" : out.stderr, exitCode: out.exitCode, timedOut: out.timedOut)) }
        return .success(out.stdout)
    }
}

/// Every word of the page "For AI agents".
public struct AgentPage: Equatable, Sendable {
    public enum Asked: Equatable, Sendable {
        case nobody, unread, last(part: String, at: String)

        init(_ file: Data) {
            struct Line: Decodable { let at, part: String }
            guard let last = String(decoding: file, as: UTF8.self).split(separator: "\n").last, let line = try? JSONDecoder().decode(Line.self, from: Data(last.utf8)) else {
                self = .unread
                return
            }
            self = .last(part: line.part, at: line.at)
        }
    }

    /// What was read. `connection` is nil until the CLI said something.
    public struct Read: Equatable, Sendable {
        public var settings = AgentSettings(nil)
        public var asked = Asked.nobody
        public var connection: CLIAgentConnection?
        public var error: String?
        public var isConnecting = false, isCopying = false
        /// The row whose text is in the clipboard now.
        public var copied: Way?
        public init() {}

        /// A drawn state of Fixtures/states.
        public init(drawn raw: [String: Any]) throws {
            func data(_ value: Any) throws -> Data { try (value as? String).map { Data($0.utf8) } ?? JSONSerialization.data(withJSONObject: value) }
            settings = AgentSettings(try raw["settings"].map(data))
            asked = try raw["asked"].map { Asked(try data($0)) } ?? .nobody
            connection = try raw["connection"].map { try JSONDecoder().decode(CLIAgentConnection.self, from: data($0)) }
            error = raw["error"] as? String
            (isConnecting, isCopying) = (raw["isConnecting"] != nil, raw["isCopying"] != nil)
            copied = (raw["copied"] as? String).flatMap(Way.init)
        }

        public mutating func take(_ answer: Result<CLIAgentConnection, CLIError>) {
            isConnecting = false
            switch answer {
            case .success(let connection): (self.connection, error) = (connection, connection.error)
            case .failure(let failure): (connection, error) = (nil, failure.message)
            }
        }
    }

    public struct Row: Equatable, Sendable, Identifiable {
        public let part: AgentPart
        public let words: String
        public let isOn: Bool
        /// The end of a log without Jobs: nothing to press.
        public let canPress: Bool
        public var id: AgentPart { part }
    }

    /// A line of "It may do".
    public struct Choice: Equatable, Sendable, Identifiable {
        public let title, words: String
        public let prepares, isOn: Bool
        public var id: Bool { prepares }
    }

    public enum Way: String, CaseIterable, Sendable { case claude = "Claude Code", other = "Another agent", text = "As text" }
    public struct WayRow: Equatable, Sendable, Identifiable {
        public let way: Way
        public let words: String
        /// Nil: there is nothing to press.
        public var button: String?
        public var canPress = true
        public var id: Way { way }
    }

    public struct Line: Equatable, Sendable { public let ask, answer, small: String; public var button: String? }

    public static let title = "For AI agents"
    public static let subtitle = "An agent asks Mini Host, not your Mac. It gets the same facts as you"
    public static let never = (title: "Passwords and keys", words: "Never, there is no switch for it")
    public static let broken = "Nothing is shared: Mini Host cannot read its settings file"
    public static let nothingYet = "Nothing is shared yet"
    public static let sheetTitle = "Connect Claude Code"
    public static let sheetWords = "Mini Host runs this command for you. It adds Mini Host to the list of Claude Code, for you on this Mac. The same click shares the parts that are on."
    public static let undo = "To take it back: claude mcp remove --scope user mini-host"
    /// Made up, and the page says so. The second one is the change of needs-you-agent.json: a test of the planner holds that the plan has its step.
    public static let example = [
        Line(ask: "Why did the photo job fail?", answer: "It ended with exit 1 at 03:10. The disk of Studio mini is 83% full now. The log is not shared, so I cannot say more.", small: "Read: Jobs, Machines, 4 minutes ago"),
        Line(ask: "Run it again.", answer: "I prepared 1 step of the plan. It waits for you in Needs You.", small: "Nothing is changed yet", button: "Look at it"),
    ]

    public let rows: [Row]
    public let choices: [Choice]
    public let ways: [WayRow]
    public let asked: String
    public let warning, error: String?
    /// The switches show what will be shared, in gray, until the first press.
    public let isNew: Bool
    /// The command stands on the sheet before it runs. Nil: there is nothing to add.
    public let command: String?

    public init(_ read: Read, now: Date) {
        let settings = read.settings, state = read.connection?.state
        rows = AgentPart.allCases.map { Row(part: $0, words: $0.words(isOn: settings.read.contains($0)), isOn: settings.read.contains($0), canPress: $0 != .logs || settings.read.contains(.jobs)) }
        choices = [Choice(title: "Only look", words: "It answers and changes nothing", prepares: false, isOn: !settings.prepares),
                   Choice(title: "Prepare a change, you say yes", words: "You see what will change before anything happens", prepares: true, isOn: settings.prepares)]
        command = state == "not_added" ? read.connection?.command : nil
        let claude: String = switch state {
        case "not_added": "On this Mac"
        case "connected": "Connected"
        case "added": "Added, not checked yet"
        case "not_working": "Added, but it does not start"
        case "another": "Its name is taken there"
        case "no_claude": "Not found on this Mac"
        case nil where read.error == nil: "Reading..."
        default: "Not read"
        }
        ways = [WayRow(way: .claude, words: claude, button: read.isConnecting ? "Connecting..." : command == nil ? nil : "Connect", canPress: !read.isConnecting),
                WayRow(way: .other, words: "With its MCP settings", button: read.copied == .other ? "Copied" : "Copy", canPress: read.connection != nil),
                WayRow(way: .text, words: "Paste it into any chat", button: read.isCopying ? "Reading..." : read.copied == .text ? "Copied" : "Copy", canPress: !read.isCopying)]
        asked = switch read.asked {
        case .nobody: "No agent asked yet"
        case .unread: "Asked last: Not read"
        case .last(let part, let at): "Asked last: \(Self.name(part)), \(HumanNaming.ago(at, now: now))"
        }
        (warning, error, isNew) = (settings.isBroken ? Self.broken : nil, read.error, settings.isNew)
    }

    private static func name(_ part: String) -> String {
        switch part {
        case "machines": "Machines"
        case "jobs": "Jobs"
        case "services": "Services"
        case "backups": "Backups"
        case "devices_at_home": "Devices at home"
        case "plan": "Plan"
        default: "Not read"
        }
    }
}
