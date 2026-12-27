import Foundation

/// Where one port stands. The table of all moves is in PortBookTests.
public enum PortState: Equatable, Sendable { case unknown, known, new, fine, gone }

/// The same program, port and reach is the same port, also after a restart.
public struct PortID: Codable, Hashable, Sendable {
    /// macOS gives a number from here up at each start of a program, so it says nothing about the program.
    static let given = 49152
    /// Nil for a given number: all such ports of one program with one reach are one.
    public let program: String, port: Int?, reach: String
    /// The job of launchd that starts it. Nil says nothing: `launchctl` can fail, and a child of a job has none.
    public fileprivate(set) var label: String?

    /// Nil when its number was not read.
    init?(_ thing: Thing) {
        guard thing.kind == "port", let port = thing.whole("port") else { return nil }
        self.init(program: thing.name, port: port, reach: thing.said("reach"), label: thing.said("started_by"))
    }
    init(program: String, port: Int?, reach: String, label: String = "") {
        (self.program, self.port, self.reach, self.label) = (program, port.flatMap { $0 < Self.given ? $0 : nil }, reach, label.isEmpty ? nil : PortStarter.steady(label))
    }
    public init(from decoder: Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self) // form 1 holds each number
        self.init(program: try box.decode(String.self, forKey: .program), port: try box.decodeIfPresent(Int.self, forKey: .port), reach: try box.decode(String.self, forKey: .reach), label: try box.decodeIfPresent(String.self, forKey: .label) ?? "")
    }

    fileprivate var plain: PortID { var id = self; id.label = nil; return id }
    /// Others than this Mac and the VPN can use it.
    var isBeyond: Bool { ["home", "internet"].contains(reach) }
    fileprivate var width: Int { ["this_mac", "tailnet", "home", "internet"].firstIndex(of: reach) ?? -1 }
}

public struct SeenPort: Codable, Equatable, Sendable {
    public enum Word: String, Codable, Sendable { case known, new, fine }
    public fileprivate(set) var id: PortID, first: Date
    public fileprivate(set) var last: Date, word: Word, isThere: Bool
}

/// What `ports.json` holds: each port that was seen, and what the person said about it.
public struct PortBook: Codable, Equatable, Sendable {
    /// More than this are kept only when they all listen now. The reader takes 256 KB of text at most.
    static let limit = 1000
    static let forgets: TimeInterval = 90 * 86400
    public private(set) var ports: [SeenPort] = [], hasLooked = false
    public init() {}

    /// Without a label on one of the two sides, the rest decides.
    private func index(of id: PortID) -> Int? {
        ports.firstIndex { $0.id == id } ?? ports.firstIndex { $0.id.plain == id.plain && (id.label == nil && $0.isThere || $0.id.label == nil) } ?? (id.label == nil ? ports.firstIndex { $0.id.plain == id } : nil)
    }
    func seen(_ id: PortID) -> SeenPort? { index(of: id).map { ports[$0] } }
    func state(of id: PortID) -> PortState {
        guard let port = seen(id) else { return .unknown }
        return !port.isThere ? .gone : port.word == .new ? .new : port.word == .fine ? .fine : .known
    }

    /// Only a new answer counts. The first one marks nothing. A list that was cut tells what is there, never what is gone.
    public mutating func look(_ home: ThingsHome, now: Date) {
        guard let answer = home.answers[.ports], let track = home.tracks[.ports], track.isGood(now: now), let at = track.at else { return }
        let isWhole = PortRows.sawAll(answer), wasCut = !ports.isEmpty
        // IPv4 and IPv6 are one port, and the widest reach counts.
        var here: [String: PortID] = [:]
        for thing in answer.things {
            guard let id = PortID(thing), let number = thing.whole("port") else { continue }
            if let other = here["\(number) \(id.program)"], other.width >= id.width { continue }
            here["\(number) \(id.program)"] = id
        }
        let seen = known(Set(here.values)), arrived = seen.subtracting(ports.filter(\.isThere).map(\.id)), taken = Set(arrived.compactMap(\.port))
        // Another program or another reach took its port, so its word ends. Nobody takes a given number.
        // A cut list ends nothing: the next whole one does, also for who came with the cut one.
        let there = ports.filter { seen.contains($0.id) }
        ports.removeAll { gone in
            guard isWhole, !seen.contains(gone.id), let port = gone.id.port else { return false }
            return taken.contains(port) || there.contains { $0.id.port == port && $0.first > gone.last }
        }
        for index in ports.indices {
            let isSeen = seen.contains(ports[index].id)
            if isSeen || isWhole { ports[index].isThere = isSeen }
            if isSeen { ports[index].last = at }
        }
        let old = Set(ports.map(\.id))
        ports += seen.subtracting(old).map { SeenPort(id: $0, first: at, last: at, word: hasLooked && $0.isBeyond ? .new : .known, isThere: true) }
        ports.removeAll { !seen.contains($0.id) && now.timeIntervalSince($0.last) > Self.forgets }
        ports.sort { ($0.isThere ? 0 : 1, $1.last, $0.id.port ?? PortID.given, $0.id.program) < ($1.isThere ? 0 : 1, $0.last, $1.id.port ?? PortID.given, $1.id.program) }
        ports = Array(ports.prefix(max(Self.limit, seen.count)))
        // One cut list can miss most of the ports. When the next one is cut too, that is all there is to see.
        hasLooked = hasLooked || isWhole || wasCut
    }

    /// The same ports by their IDs in the book. An entry without a label takes the label that is read now, and no label at all is no other program.
    private mutating func known(_ read: Set<PortID>) -> Set<PortID> {
        var seen = read.filter { $0.label != nil }
        for id in seen where !ports.contains(where: { $0.id == id }) {
            if var port = ports.first(where: { $0.id == id.plain }) { port.id = id; ports.append(port) }
        }
        let told = Set(seen.map(\.plain))
        ports.removeAll { told.contains($0.id) }
        for id in read where id.label == nil && !told.contains(id) {
            let there = ports.filter { $0.id.plain == id && $0.isThere }
            seen.formUnion(there.isEmpty ? [self.seen(id)?.id ?? id] : there.map(\.id))
        }
        return seen
    }

    /// It Is Fine and Put It Back. Nothing happens to a port that has no question.
    public mutating func say(isFine: Bool, _ id: PortID) {
        guard let index = index(of: id), ports[index].word != .known else { return }
        ports[index].word = isFine ? .fine : .new
    }
}

extension PortBook: KeptContent {
    public static var newest: Int { 3 }
    public var form: Int { 3 }

    /// Form 1 has one entry for each given number. They become one, and none of it is a new question: fine stays fine, and what was known stays known.
    public init(from decoder: Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self), order = [SeenPort.Word.new, .known, .fine]
        hasLooked = try box.decode(Bool.self, forKey: .hasLooked)
        for port in try box.decode([SeenPort].self, forKey: .ports) {
            guard let index = ports.firstIndex(where: { $0.id == port.id }) else { ports.append(port); continue }
            ports[index].first = min(ports[index].first, port.first)
            ports[index].last = max(ports[index].last, port.last)
            ports[index].isThere = ports[index].isThere || port.isThere
            ports[index].word = [ports[index].word, port.word].max { order.firstIndex(of: $0)! < order.firstIndex(of: $1)! }!
        }
    }
}

extension KeptFile where Content == PortBook {
    public static func ports(dir: String) -> Self { Self(dir: dir, name: "ports.json") }
    /// `memory` is the book of the app, with this change. It takes the place of a file that is damaged or lost.
    public func change(memory: PortBook = PortBook(), _ change: (inout PortBook) -> Void) -> Result<PortBook, CLIError> { self.change(from: PortBook(), good: memory.hasLooked ? memory : nil, change) }
}

/// Who starts the program of a port, by the label that launchd gives it. All of it is text to read: Mini Host runs none of it.
enum PortStarter: Equatable {
    case homebrew(String), app(String), macOS(String), job(String), container(String), notKnown

    /// The label without what is another one at each start: the numbers behind the name of an app.
    static func steady(_ label: String) -> String {
        label.hasPrefix("application.") ? label.replacingOccurrences(of: "(\\.[0-9]+){1,2}\\z", with: "", options: .regularExpression) : label
    }

    init(program: String, label: String) {
        // These hold the ports of their containers and machines.
        if let box = ["OrbStack", "Docker", "com.docker"].first(where: { program.lowercased().hasPrefix($0.lowercased()) }) { self = .container(box == "OrbStack" ? box : "Docker"); return }
        // Only such a name goes into a line that a person copies into Terminal.
        guard label.range(of: "\\A[A-Za-z0-9][A-Za-z0-9@+_.-]{0,200}\\z", options: .regularExpression) != nil else { self = .notKnown; return }
        let brew = "homebrew.mxcl.", app = "application."
        // The name behind it must not look like an option, or be nothing.
        if let start = [brew, app].first(where: label.hasPrefix), label.dropFirst(start.count).first.map({ $0.isLetter || $0.isNumber }) != true { self = .notKnown; return }
        if label.hasPrefix(brew) { self = .homebrew(String(label.dropFirst(brew.count))) }
        else if label.hasPrefix(app) { self = .app(String(Self.steady(label).dropFirst(app.count))) }
        else { self = label.hasPrefix("com.apple.") ? .macOS(label) : .job(label) }
    }

    /// Before "first seen today". The short word only when nothing is left to prove.
    func short(_ place: String) -> String? { sentence(place) == words.sentence ? words.short : sentence(place) }

    /// `short` stands before "first seen today".
    var words: (short: String?, sentence: String) {
        switch self {
        case .homebrew: ("Homebrew", "Homebrew starts it")
        case .app: ("An app", "An app starts it")
        case .macOS: ("Part of macOS", "macOS starts it")
        case .job(let label): (label, "A job of launchd starts it")
        case .container(let box): ("Container, \(box)", "\(box) holds it for a container")
        case .notKnown: (nil, "Who starts it is not known")
        }
    }

    /// Its label or its name is the word of the program itself. `place` is where its file lies, and only that proves it.
    func sentence(_ place: String) -> String {
        switch self {
        case .macOS where place != "macos": "Its label says that \(words.sentence)"
        case .container(let box) where place != box.lowercased(): "Its name says that \(words.sentence)"
        default: words.sentence
        }
    }

    func help(_ port: Int, place: String = "", button: String = "Show How to Close It", back: PortID? = nil) -> NetHelp {
        let sentence = sentence(place)
        let (text, steps, copy): (String, [String], String?) = switch self {
        case .homebrew(let name): ("\(sentence), as its service \(name).", ["This line stops it. Homebrew does not start it again at the next login."], "brew services stop \(name)")
        case .app(let id): ("\(sentence): \(id).", ["Look in the settings of the app for a switch.", "This line asks the app to quit. When the app opens again, the port can open again."], "osascript -e 'quit app id \"\(id)\"'")
        case .macOS("com.apple.controlcenter") where [5000, 7000].contains(port): ("\(sentence), for AirPlay.", ["Open System Settings, General, AirDrop & Handoff, and turn AirPlay Receiver off."], nil)
        case .macOS(let label): ("\(sentence), as \(label). Mini Host does not know which setting closes it.", ["Look in System Settings, General, at Sharing and at AirDrop & Handoff."], nil)
        case .job(let label): ("\(sentence): \(label).", ["This line ends the job. launchd starts it again at the next login, as long as its file is there."], "launchctl bootout gui/$(id -u)/\(label)")
        case .container(let box): ("\(sentence) or a virtual machine. Mini Host does not know which one.", ["Stop that container in \(box), or take the port out of its settings.", "This line only shows the container:"], "docker ps --filter publish=\(port)")
        case .notKnown: ("Mini Host does not know who starts it, so it has no command that closes it.", ["Look for a switch in the program itself.", "This line only shows the program:"], "/usr/sbin/lsof -nP -iTCP:\(port) -sTCP:LISTEN")
        }
        return NetHelp(button: button, title: "How to close port \(port)", text: text, steps: (back == nil ? [] : ["You said that this port is fine. Put It Back asks again."]) + steps, copy: copy, back: back)
    }
}
