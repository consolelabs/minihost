import Foundation

/// The answer of `minihost copy make`.
public struct CLICopyMade: CLIReport, Equatable {
    public struct Part: Codable, Equatable, Sendable {
        public let part: String, isTaken: Bool, count, leftOut: Int, notRead: String?
        enum CodingKeys: String, CodingKey { case part, count, isTaken = "is_taken", leftOut = "left_out", notRead = "not_read" }
    }
    public struct Files: Codable, Equatable, Sendable {
        public let fromGit, fromBackup: Int
        enum CodingKeys: String, CodingKey { case fromGit = "from_git", fromBackup = "from_backup" }
    }
    public let schemaVersion: Int, from: String, parts: [Part], savedTo: String?, files: Files, stops: Int
    enum CodingKeys: String, CodingKey { case from, parts, files, stops, schemaVersion = "schema_version", savedTo = "saved_to" }
}

/// The answer of `minihost copy look`.
public struct CLICopyLook: CLIReport, Equatable {
    public struct Step: Codable, Equatable, Sendable {
        public let number: Int, phase, title, text, state: String, detail, command: String?
    }
    public struct Waits: Codable, Equatable, Sendable { public let job: String, files: [String] }
    public let schemaVersion: Int, from: String, steps: [Step], byHand: [String], waitsForFiles: [Waits], error: String?
    enum CodingKeys: String, CodingKey { case from, steps, error, schemaVersion = "schema_version", byHand = "by_hand", waitsForFiles = "waits_for_files" }
}

/// The answer of `minihost copy compare`.
public struct CLICopyCompare: CLIReport, Equatable {
    public struct Part: Codable, Equatable, Sendable {
        public let part, state: String, same: Int, different, missing: [String]?
    }
    public let schemaVersion: Int, parts: [Part]
    enum CodingKeys: String, CodingKey { case parts, schemaVersion = "schema_version" }
}

extension MinihostCLIClient {
    /// Reads this Mac for the file. Without `file` nothing is written. The CLI ends itself before this stops to wait.
    public func copyMake(parts: [CopyPart], to file: String? = nil) -> Result<CLICopyMade, CLIError> {
        runJSON(["copy", "make", "--parts", parts.map(\.rawValue).joined(separator: ",")] + (file.map { ["--out", $0] } ?? []) + ["--json", "--timeout", "120s"], timeout: 130).map(\.value)
    }

    /// What a file would do on this Mac. It only reads.
    public func copyLook(_ file: String) -> Result<CLICopyLook, CLIError> {
        runJSON(["copy", "look", file, "--json", "--timeout", "120s"], timeout: 130).map(\.value)
    }

    /// This Mac against the file, part by part. It only reads.
    public func copyCompare(_ file: String) -> Result<CLICopyCompare, CLIError> {
        runJSON(["copy", "compare", file, "--json", "--timeout", "120s"], timeout: 130).map(\.value)
    }
}

private extension CLIError {
    /// The words for the page, without the name of the program in front.
    var words: String { message.hasPrefix("minihost: ") ? String(message.dropFirst(10)) : message }
}

/// What can go along, in the order of the page. The names are those of `--parts`.
public enum CopyPart: String, CaseIterable, Sendable {
    case tools, services, jobs, macos, names, web

    /// Web addresses only on request: until they move, they would open the wrong Mac.
    public static let first: Set<CopyPart> = [.tools, .services, .jobs, .macos, .names]
    public static func sorted(_ parts: Set<CopyPart>) -> [CopyPart] { allCases.filter(parts.contains) }

    public var title: String {
        switch self {
        case .tools: "Tools and apps"
        case .services: "Services"
        case .jobs: "Jobs"
        case .macos: "Settings of macOS"
        case .names: "Network names"
        case .web: "Web addresses"
        }
    }

    fileprivate func words(_ read: CLICopyMade.Part, on mac: String) -> String {
        let all = read.count + read.leftOut
        let count = read.leftOut == 0 ? "All \(all)" : "\(read.count) of \(all). The other \(read.leftOut == 1 ? "one stays" : "\(read.leftOut) stay") on \(mac)"
        switch self {
        case .services where all == 0, .jobs where all == 0: return "None on \(mac)"
        case .tools: return read.count == 0 ? "None on \(mac)" : "Homebrew packages and apps, \(read.count) in all"
        case .services, .jobs: return count
        case .macos: return "Sleep, time zone, users, what starts by itself"
        case .names: return "The new Mac gets a name of its own"
        case .web: return "They stay on \(mac) until you move them"
        }
    }
}

/// "Set up another Mac": what goes into the file. Pure: the view only draws it.
public struct CopyMakePage: Equatable, Sendable {
    public struct Row: Equatable, Sendable, Identifiable {
        public let part: CopyPart, words: String, isOn: Bool
        public var id: String { part.rawValue }
    }
    /// The state that the page is made from. `made` is the last good answer, `error` the last failure.
    public struct Read: Equatable, Sendable {
        public var picked = CopyPart.first, made: CLICopyMade?, error: CLIError?, isReading = false, isSaving = false
        /// The parts that `made` was asked for.
        public var asked: Set<CopyPart> = []
        public init() {}

        public mutating func toggle(_ part: CopyPart) { picked.formSymmetricDifference([part]) }
        public mutating func take(_ answer: Result<CLICopyMade, CLIError>, asked: Set<CopyPart>) {
            (isReading, isSaving, error) = (false, false, answer.error)
            if case .success(let made) = answer { (self.made, self.asked) = (made, asked) }
        }
    }

    public static let never: [HomePanel.Line] = [.init(name: "Passwords and keys", value: "The new Mac asks 1Password for them, after you sign in"), .init(name: "Your files", value: "They come from your backup or from git")]
    public static let title = "Set up another Mac"
    public static let fileWords = "One file you can read. Open it on the new Mac and Mini Host shows you the rest, step by step."
    public static let tryNeeds = "Needs a virtual Mac on this Mac, made with lume"
    /// A person types it in the virtual Mac. Nothing here runs it.
    public static let tryCommand = "minihost copy run \"New Mac.minihost\" --apply"
    public static let trySteps = "Put the file into the virtual Mac as \"New Mac.minihost\", open Terminal there and type this. The Mac in front of you does not change."

    public let subtitle, count, fileName: String
    public let rows: [Row], facts: [HomePanel.Line]
    public let error, savedTo: String?
    public let canSave: Bool

    public init(_ read: Read) {
        let mac = read.made?.from ?? "", name = mac.isEmpty ? "This Mac" : mac, isFresh = read.made != nil && read.asked == read.picked
        subtitle = "\(name) stays as it is. Nothing is changed on it"
        fileName = "\(mac.isEmpty ? "Mac" : mac.replacingOccurrences(of: "/", with: "-")).minihost"
        rows = CopyPart.allCases.map { part in
            let found = read.made?.parts.first { $0.part == part.rawValue }
            let words: String
            if let found, found.notRead == nil { words = part.words(found, on: name) }
            else if let found, let why = found.notRead { words = found.count == 0 ? "Not read. \(why)" : "\(found.count) read, not all. \(why)" }
            else { words = read.isReading ? "Reading..." : "Not read" }
            return Row(part: part, words: words, isOn: read.picked.contains(part))
        }
        count = "\(read.picked.count) of \(CopyPart.allCases.count)"
        // The last answer was for other parts: its numbers do not fit any more.
        let later = read.isReading ? "Reading..." : read.made == nil ? "Not read" : "Counted when you save"
        let stops = read.made?.stops ?? 0
        facts = [
            .init(name: "Holds", value: read.picked.count == 1 ? "1 part" : "\(read.picked.count) parts"), .init(name: "Passwords", value: "None"),
            .init(name: "Waits for you", value: isFresh ? stops == 1 ? "Once" : "\(stops) times" : later),
        ]
        error = read.error?.words
        savedTo = isFresh ? read.made?.savedTo : nil
        canSave = !read.picked.isEmpty && !read.isSaving && !read.isReading
    }
}

/// The page of the new Mac: what a file would do here, in eight steps.
public struct CopyLookPage: Equatable, Sendable {
    public struct Row: Equatable, Sendable, Identifiable {
        public enum Mark: Equatable, Sendable { case ok, needsYou, plain, failed }
        public let id: Int, title, words, state: String, mark: Mark
        /// For a person to type. Nothing here runs it.
        public let command: String?
        /// The app that this step waits for. Only these two: the name comes from a file of somebody else.
        public var app: String? { ["Tailscale", "1Password"].first { command == "open -a \($0)" } }
    }
    public struct Read: Equatable, Sendable {
        public let file: String
        public var look: CLICopyLook?, error: CLIError?, isReading = true, compared: CLICopyCompare?, isComparing = true
        public init(file: String) { self.file = file }
        public mutating func take(_ answer: Result<CLICopyLook, CLIError>) {
            (look, error, isReading) = (try? answer.get(), answer.error, false)
        }
        public mutating func take(compared answer: Result<CLICopyCompare, CLIError>) { (compared, isComparing) = (try? answer.get(), false) }
    }

    /// `copy run --apply` is closed on a real Mac. When the owner opens it, this sentence goes and a button comes.
    public static let closed = "Mini Host cannot set up a real Mac yet"
    public static let closedWords = "You see what the file would do here. Nothing was changed, and no button on this page changes it."
    public static let compareWords = "Both Macs side by side: what is the same, and what is not."
    public static let entry = "I have a file from another Mac"

    public let title = "New Mac"
    public let subtitle, head, summary: String
    public let rows: [Row], waits: [CLICopyLook.Waits], byHand: [String], facts: [HomePanel.Line]
    /// In place of `facts`.
    public let noFacts: String?
    /// Instead of the steps: the read is on its way, or the file was refused.
    public let cover, error: String?

    public init(_ read: Read) {
        let look = read.look
        subtitle = look.map { "What it takes to become like \($0.from)" } ?? URL(fileURLWithPath: read.file).lastPathComponent
        rows = (look?.steps ?? []).map { step in
            let (state, mark): (String, Row.Mark) = switch step.state {
            case "done": ("Done", .ok)
            case "nothing_to_do": ("Nothing to do", .ok)
            case "needs_you": ("Needs you", .needsYou)
            case "would_change": ("Would change", .plain)
            case "waits_for_files": ("Waits for files", .plain)
            case "waiting": ("Waits", .plain)
            case "failed": ("Failed", .failed)
            default: ("Not read", .plain)
            }
            let isUnknown = state == "Failed" || state == "Not read"
            return Row(id: step.number, title: step.title, words: isUnknown ? step.detail ?? step.text : step.text, state: state, mark: mark, command: step.command)
        }
        (waits, byHand) = (look?.waitsForFiles ?? [], look?.byHand ?? [])
        facts = (read.compared?.parts ?? []).map { part in
            let all = part.same + (part.different?.count ?? 0) + (part.missing?.count ?? 0)
            return .init(name: CopyPart(rawValue: part.part)?.title ?? part.part, value: part.state == "not_read" ? "Not read" : all == 0 ? "None in the file" : "\(part.same) of \(all) same")
        }
        noFacts = facts.isEmpty ? read.isComparing ? "Comparing..." : "Not compared" : nil
        summary = "\(rows.filter { $0.mark == .ok }.count) of \(rows.count) need nothing"
        head = rows.isEmpty ? "" : "\(rows.count) steps"
        error = read.error?.words ?? look?.error
        cover = read.isReading ? "Reading this Mac..." : rows.isEmpty ? "This file was not read" : nil
    }
}
