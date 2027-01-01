#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif
import Foundation
#if os(macOS)
import IOKit
#endif

/// The panes of the window Settings.
public enum SettingsPane: String, CaseIterable, Identifiable, Sendable {
    case thisMac, general, appearance, menuBar, machines, reading, agents, about
    public var id: String { rawValue }
    /// The rows of the sidebar, with a space between two groups. This Mac stands above them and About at the foot.
    public static let groups: [[SettingsPane]] = [[.general, .appearance, .menuBar], [.machines, .reading], [.agents]]

    public var title: String {
        switch self {
        case .thisMac: "This Mac"
        case .general: "General"
        case .appearance: "Appearance"
        case .machines: "Machines"
        case .menuBar: "Menu Bar"
        case .reading: "Reading & Privacy"
        case .agents: "AI Agents"
        case .about: "About"
        }
    }
    public var symbolName: String {
        switch self {
        case .thisMac: "macmini"
        case .general: "gearshape"
        case .appearance: "circle.lefthalf.filled"
        case .machines: "macmini"
        case .menuBar: "menubar.rectangle"
        case .reading: "hand.raised"
        case .agents: "sparkles"
        case .about: "info"
        }
    }

    /// The names of the rows on it, for the search.
    public var rows: [String] {
        switch self {
        case .thisMac: ["State of this Mac", "Command line tool", "Settings file", "What Mini Host uses"]
        case .general: ["Open at login", "Show in Dock", "Welcome screen", "Set up another Mac like this", "Clean Up, Trash"]
        case .appearance: ["Colours, light and dark", "Style, Classic and Glass"]
        case .machines: ["My machines", "Add Machine", "Ways to reach them, Tailscale"]
        case .menuBar: ["Number of things that need you", "Processor and memory next to the icon", "Parts of the panel"]
        case .reading: ["Read this Mac, how often", "Measure use for Activity"]
        case .agents: ["What an agent may read", "What an agent may do", "Connect Claude Code"]
        case .about: ["Version", "Source code and help", "Report a problem"]
        }
    }

    /// The rows that hold every typed word, below the pane where they are.
    public static func found(_ text: String) -> [(pane: SettingsPane, rows: [String])] {
        let words = text.lowercased().split(separator: " ")
        guard !words.isEmpty else { return [] }
        return allCases.compactMap { pane in
            let rows = pane.rows.filter { row in words.allSatisfy { "\(pane.title) \(row)".lowercased().contains($0) } }
            return rows.isEmpty ? nil : (pane, rows)
        }
    }
}

/// The panes that were open before and after the one that is open.
public struct SettingsTrail: Equatable, Sendable {
    public private(set) var back: [SettingsPane] = [], forward: [SettingsPane] = []
    private var isWalking = false
    public init() {}

    public mutating func went(from old: SettingsPane, to new: SettingsPane) {
        defer { isWalking = false }
        guard !isWalking, old != new else { return }
        back.append(old)
        forward = []
    }

    /// The pane to open now. `went` comes after it and then keeps the trail.
    public mutating func walk(isBack: Bool, from pane: SettingsPane) -> SettingsPane? {
        guard let next = isBack ? back.popLast() : forward.popLast() else { return nil }
        if isBack { forward.append(pane) } else { back.append(pane) }
        isWalking = next != pane
        return next
    }
}

/// `minihost version --json`: its build, and where it finds the settings of this host.
public struct CLIVersionReport: CLIReport, Equatable {
    public static var schema: Int { 2 }
    public let schemaVersion: Int
    public let version: String
    /// Missing from older CLIs.
    public let configPath: String?
    public let configFound: Bool?
    /// Why they cannot be used: "missing", "not_readable", "not_valid" or "pointer".
    public let configError: String?
    /// host-tools.toml when the mistake is there. Missing when it is in configPath.
    public let configErrorFile: String?
    /// The settings that the app itself uses. Missing when they cannot be read, and from older CLIs.
    public let pendingDir: String?
    public let say, jobNames: [String: String]?
    /// The Orca automation that gets a failed job. Without it the app has no button that sends.
    public let watchAutomation: String?
    /// No file is set and none was found. That is no problem: the CLI reads what it sees of this Mac.
    public let noSettings: Bool?
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", version, configPath = "config_path", configFound = "config_found", configError = "config_error", configErrorFile = "config_error_file"
        case pendingDir = "pending_dir", say, jobNames = "job_names", watchAutomation = "watch_automation", noSettings = "no_settings"
    }

    public init(schemaVersion: Int, version: String, configPath: String? = nil, configFound: Bool? = nil, configError: String? = nil, configErrorFile: String? = nil, pendingDir: String? = nil, say: [String: String]? = nil, jobNames: [String: String]? = nil, watchAutomation: String? = nil, noSettings: Bool? = nil) {
        (self.schemaVersion, self.version, self.configPath, self.configFound, self.configError, self.configErrorFile) = (schemaVersion, version, configPath, configFound, configError, configErrorFile)
        (self.pendingDir, self.say, self.jobNames, self.watchAutomation, self.noSettings) = (pendingDir, say, jobNames, watchAutomation, noSettings)
    }

    public var names: HostNames { HostNames(say: say ?? [:], oldLabels: jobNames ?? [:], showsLabels: noSettings == true) }

    /// Why the settings of this host cannot be used, as a word and a sentence. Nil when they can, or when the CLI does not say it.
    public var settingsProblem: (word: String, text: String)? {
        guard configFound == false, noSettings != true else { return nil }
        let wait = "Setup and checks wait for it, jobs still run."
        guard configError != "pointer", let path = (configErrorFile ?? configPath) as NSString?, path.length > 0 else { return ("Not valid", "\(HostSettingsFile.shortPath) cannot be used. \(wait)") }
        let name = path.lastPathComponent, folder = Self.withTilde(path.deletingLastPathComponent)
        switch configError {
        case "not_readable": return ("Not readable", "\(name) in \(folder) cannot be read. \(wait)")
        case "not_valid": return ("Not valid", "\(name) in \(folder) has a mistake in it. \(wait)")
        default: return ("Missing", "\(name) is not in \(folder). \(wait)")
        }
    }

    /// `~` in place of the home folder.
    static func withTilde(_ path: String, home: String = NSHomeDirectory()) -> String {
        #if os(macOS)
        return (path as NSString).abbreviatingWithTildeInPath
        #else
        return path == home || path.hasPrefix(home + "/") ? "~" + path.dropFirst(home.count) : path
        #endif
    }

    /// "22 Dec 2026, 07515b2a3" for the build name 20261222.103000-07515b2a3.
    public var shortText: String {
        let parts = version.split(separator: "-", maxSplits: 1).map(String.init)
        let read = DateFormatter(), write = DateFormatter()
        (read.locale, write.locale) = (Locale(identifier: "en_US_POSIX"), Locale(identifier: "en_US_POSIX"))
        read.timeZone = TimeZone(identifier: "UTC")
        (read.dateFormat, write.dateFormat) = ("yyyyMMdd.HHmmss", "d MMM yyyy")
        guard parts.count == 2, let date = read.date(from: parts[0]) else { return version == "unknown" ? "Unknown build" : version }
        return "\(write.string(from: date)), \(parts[1])"
    }
}

/// How often the app reads this Mac.
public enum ReadEvery: Int, CaseIterable, Identifiable, Sendable {
    case minute = 60, fiveMinutes = 300, quarterHour = 900
    public var id: Int { rawValue }
    public var title: String {
        switch self {
        case .minute: return "Every minute"
        case .fiveMinutes: return "Every 5 minutes"
        case .quarterHour: return "Every 15 minutes"
        }
    }
    /// The other machines are read with the devices, never more often than every 5 minutes, see `HostPace`.
    public var others: String { max(self.rawValue, Self.fiveMinutes.rawValue) == rawValue ? title : Self.fiveMinutes.title }
}

/// Auto follows macOS.
public enum Brightness: String, CaseIterable, Identifiable, Sendable {
    case auto, light, dark
    public var id: String { rawValue }
    public var title: String { rawValue.capitalized }
}

/// Classic has solid grounds. Glass lets the desktop through.
public enum PageStyle: String, CaseIterable, Identifiable, Sendable {
    case classic, glass
    public var id: String { rawValue }
    public var title: String { rawValue.capitalized }
}

/// When the app has an icon in the Dock. Its icon in the menu bar is always there.
public enum DockWhen: String, CaseIterable, Identifiable, Sendable {
    case window, always, never
    public var id: String { rawValue }
    public var title: String { [.window: "While a window is open", .always: "Always", .never: "Never"][self] ?? "" }
}

/// The three parts of the panel in the menu bar.
public enum PanelPart: String, CaseIterable, Identifiable, Sendable {
    case needsYou, machines, hardest
    public var id: String { rawValue }
    public var title: String { [.needsYou: "Needs you", .machines: "My machines", .hardest: "Working the hardest"][self] ?? "" }
}

/// What a person sets in the app. It lives in the preferences of this user.
public struct AppPreferences {
    private let store: UserDefaults
    public init(_ store: UserDefaults = .standard) { self.store = store }

    public var showsProblemCount: Bool {
        get { store.object(forKey: "showsProblemCount") as? Bool ?? true }
        nonmutating set { store.set(newValue, forKey: "showsProblemCount") }
    }

    /// Light or dark, and how the window looks.
    public var brightness: Brightness {
        get { store.string(forKey: "brightness").flatMap(Brightness.init) ?? .auto }
        nonmutating set { store.set(newValue.rawValue, forKey: "brightness") }
    }
    public var style: PageStyle {
        get { store.string(forKey: "windowStyle").flatMap(PageStyle.init) ?? .classic }
        nonmutating set { store.set(newValue.rawValue, forKey: "windowStyle") }
    }

    public var dockWhen: DockWhen {
        get { store.string(forKey: "dockWhen").flatMap(DockWhen.init) ?? .window }
        nonmutating set { store.set(newValue.rawValue, forKey: "dockWhen") }
    }
    /// The processor and the memory of this Mac beside the icon in the menu bar.
    public var showsLoad: Bool {
        get { store.bool(forKey: "showsLoad") }
        nonmutating set { store.set(newValue, forKey: "showsLoad") }
    }
    /// What the person turned off in the panel, so that a new part is there at first.
    public var panelOff: Set<PanelPart> {
        get { Set((store.stringArray(forKey: "panelOff") ?? []).compactMap(PanelPart.init)) }
        nonmutating set { store.set(newValue.map(\.rawValue).sorted(), forKey: "panelOff") }
    }

    /// Samples of the use for Activity.
    public var measuresUse: Bool {
        get { store.object(forKey: "measuresUse") as? Bool ?? true }
        nonmutating set { store.set(newValue, forKey: "measuresUse") }
    }

    /// The last good answer had other nodes. Nil when there never was one.
    public var hasNodes: Bool? {
        get { store.object(forKey: "hasNodes") as? Bool }
        nonmutating set { store.set(newValue, forKey: "hasNodes") }
    }

    public var readEvery: ReadEvery {
        get { ReadEvery(rawValue: store.integer(forKey: "readEverySeconds")) ?? .minute }
        nonmutating set { store.set(newValue.rawValue, forKey: "readEverySeconds") }
    }

    /// The logos that the person chose, as `LogoChoices.byID`.
    public var logos: [String: String] {
        get { store.dictionary(forKey: "logos") as? [String: String] ?? [:] }
        nonmutating set { store.set(newValue, forKey: "logos") }
    }

    /// How Clean Up removes. The default is at once.
    public var cleanUpWay: CleanUpWay {
        get { CleanUpWay.of(store.object(forKey: "cleanUpWay").map { $0 as? String ?? "" }) }
        nonmutating set { store.set(newValue.rawValue, forKey: "cleanUpWay") }
    }

    /// What a person sets, and where the windows stand.
    static let known = ["showsProblemCount", "cleanUpWay", "hasNodes", "readEverySeconds", "logos", "brightness", "windowStyle", "dockWhen", "showsLoad", "panelOff", "NSWindow Frame main", "NSWindow Frame details"]

    /// macOS keeps preferences for each app id. After a change of the id this copies them once. The old ones stay, for the way back.
    @discardableResult
    public static func takeOver(from old: String?, to new: String?, store: UserDefaults = .standard) -> Bool {
        guard let old, let new, old != new, let before = store.persistentDomain(forName: old) else { return false }
        let mine = store.persistentDomain(forName: new) ?? [:]
        guard !known.contains(where: { mine[$0] != nil }) else { return false }
        for key in known { if let value = before[key] { store.set(value, forKey: key) } }
        return true
    }
}

/// `~/.config/minihost/config.toml`, the small file that tells the CLI where minihost.toml is.
public enum HostSettingsFile {
    public static let shortPath = "~/.config/minihost/config.toml"

    /// What stood there before a choice.
    public struct Old: Sendable {
        let file: String
        let before: Data?
        let written: Data

        /// False when it could not be written, or when somebody changed the file in between.
        public func putBack() -> Bool {
            guard FileManager.default.contents(atPath: file) == written else { return false }
            do {
                if let before { try before.write(to: URL(fileURLWithPath: file), options: .atomic) } else { try FileManager.default.removeItem(atPath: file) }
                return true
            } catch { return false }
        }
    }

    /// Points the CLI to another minihost.toml. The other lines stay. The caller asks the CLI if it took it.
    public static func choose(_ path: String, home: String) -> Result<Old, CLIError> {
        guard path.hasSuffix(".toml"), !path.contains(where: \.isNewline) else { return .failure(CLIError("That is not a .toml file.")) }
        let dir = "\(home)/.config/minihost", file = "\(dir)/config.toml"
        var before: Data?, old = ""
        if FileManager.default.fileExists(atPath: file) {
            before = FileManager.default.contents(atPath: file)
            guard let text = before.flatMap({ String(data: $0, encoding: .utf8) }) else { return .failure(CLIError("\(shortPath) cannot be read, so it stays as it is.")) }
            old = text
        }
        let kept = old.split(separator: "\n", omittingEmptySubsequences: false).filter { line in
            line.split(separator: "=").first?.trimmingCharacters(in: CharacterSet(charactersIn: " \t\"'")) != "manifest_path"
        }
        let value = path.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
        let text = "manifest_path = \"\(value)\"\n" + kept.joined(separator: "\n").trimmingCharacters(in: .newlines)
        let written = Data((text.hasSuffix("\n") ? text : text + "\n").utf8)
        do {
            try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try written.write(to: URL(fileURLWithPath: file), options: .atomic)
            return .success(Old(file: file, before: before, written: written))
        } catch {
            return .failure(CLIError(error.localizedDescription))
        }
    }

    /// Nil when the CLI now reads the chosen file. Otherwise why not.
    public static func refusal(_ answer: CLIVersionReport?, chosen path: String) -> String? {
        guard let answer else { return "The command line tool gave no answer." }
        if let problem = answer.settingsProblem, answer.configError == "pointer" || answer.configPath == path {
            return problem.text.components(separatedBy: " Setup and checks").first
        }
        return answer.configPath == path && answer.configFound == true ? nil : "The command line tool still reads another file."
    }
}

/// The name and the chip of the Mac that the app runs on.
public enum ThisMac {
    /// "Mac mini", or "This Mac" when macOS does not say it, as in a virtual machine.
    public static let name: String = {
        #if os(macOS)
        let entry = IORegistryEntryFromPath(kIOMainPortDefault, "IODeviceTree:/product")
        guard entry != 0 else { return shortName(nil) }
        defer { IOObjectRelease(entry) }
        let data = IORegistryEntryCreateCFProperty(entry, "product-name" as CFString, kCFAllocatorDefault, 0)?.takeRetainedValue() as? Data
        return shortName(data.map { String(decoding: $0.prefix { $0 != 0 }, as: UTF8.self) })
        #else
        return shortName(nil)
        #endif
    }()

    public static var sign: DeviceShape.Sign { name.hasPrefix("MacBook") ? .book : .mini }

    /// The top of the sidebar: the name that a reader told, as on the pages, with the model below it. `name` is the word of today.
    public static func head(_ name: String, _ text: String, told: String?, model: String = ThisMac.name) -> (name: String, text: String) {
        guard let told, told != model else { return (name, text) }
        return (told, model == shortName(nil) ? text : "\(model), \(text)")
    }

    /// "Mac mini (2024)" is "Mac mini".
    static func shortName(_ product: String?) -> String {
        let name = (product ?? "").components(separatedBy: " (")[0].trimmingCharacters(in: .whitespaces)
        return name.isEmpty ? "This Mac" : name
    }

    public static let chip: String = {
        #if os(macOS)
        var size = 0
        guard sysctlbyname("machdep.cpu.brand_string", nil, &size, nil, 0) == 0, size > 0 else { return "Apple silicon" }
        var bytes = [CChar](repeating: 0, count: size)
        sysctlbyname("machdep.cpu.brand_string", &bytes, &size, nil, 0)
        return String(cString: bytes).replacingOccurrences(of: "Apple ", with: "")
        #else
        return "Unknown chip"
        #endif
    }()
}

/// The text of Copy details: versions and which reads failed. No log, no path, no address, no name.
public enum ProblemReport {
    public static func text(app: String, cli: String, system: String, chip: String, errors: [HostPart: CLIError], silentProbes: Int) -> String {
        let failed = HostPart.allCases.compactMap { part in errors[part].map { "\(part): \($0.kind), exit \($0.exitCode)" } }
        return (["Mini Host \(app)", "minihost \(cli)", "macOS \(system), \(chip)"] + (failed.isEmpty ? ["No read failed."] : failed) + (silentProbes > 0 ? ["\(silentProbes) probes did not answer."] : [])).joined(separator: "\n")
    }
}
