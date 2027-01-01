import Foundation

/// The words and the choices of the sheet Add Machine. Mini Host itself signs in nowhere: the person runs one command in Terminal.
public enum AddMachine {
    public enum Way: String, CaseIterable, Identifiable, Sendable {
        case home, tailscale, ssh
        public var id: String { rawValue }
        public var title: String {
            switch self {
            case .home: "Same network"
            case .tailscale: "Tailscale"
            case .ssh: "SSH address"
            }
        }
        public var symbolName: String {
            switch self {
            case .home: "house"
            case .tailscale: "point.3.connected.trianglepath.dotted"
            case .ssh: "terminal"
            }
        }
    }

    /// A machine that can be picked. `host` is what this Mac calls up.
    public struct Candidate: Equatable, Sendable, Identifiable {
        public let id, name, detail, host: String, sign: DeviceShape.Sign
        public init(id: String, name: String, detail: String, host: String, sign: DeviceShape.Sign) { (self.id, self.name, self.detail, self.host, self.sign) = (id, name, detail, host, sign) }
    }

    /// The best way to a machine that is known already. Nil when nobody read an address of it.
    public static func reach(_ id: String, home: ThingsHome) -> (way: Way, host: String)? {
        let thing = home.things.first { $0.id == id }
        return thing?.text("tailscale_name").map { (.tailscale, $0) } ?? thing?.text("address").map { (.home, $0) }
    }

    /// The machines that this Mac knows and does not read yet. A machine that reads its own settings is not here.
    public static func candidates(_ way: Way, _ machines: MyMachines, home: ThingsHome) -> [Candidate] {
        guard way != .ssh else { return [] }
        let things = Dictionary(home.things.map { ($0.id, $0) }) { first, _ in first }
        let known = machines.mine.filter(\.canConnect).map { (id: $0.id, name: $0.name, sign: $0.sign) } + machines.new.map { (id: $0.id, name: $0.name, sign: $0.sign) }
        return known.compactMap { one in
            let thing = things[one.id]
            switch way {
            case .home: return thing?.text("address").map { Candidate(id: one.id, name: one.name, detail: "Answers at \($0)", host: $0, sign: one.sign) }
            case .tailscale: return thing?.text("tailscale_name").map { Candidate(id: one.id, name: one.name, detail: "On your tailnet as \($0)", host: $0, sign: one.sign) }
            case .ssh: return nil
            }
        }
    }

    /// A name, an address or `name@host:port`, and nothing that a shell or ssh would read as an option.
    public static func isPlain(_ text: String) -> Bool {
        text.range(of: #"^([A-Za-z0-9_][A-Za-z0-9._-]*@)?[A-Za-z0-9\[][A-Za-z0-9.:\[\]_-]*$"#, options: .regularExpression) != nil && text.count <= 200
    }

    /// `noa` and `kitchen-mac` give `noa@kitchen-mac`. What the person typed with a name of its own stays.
    public static func target(user: String, host: String) -> String { host.contains("@") || user.isEmpty ? host : "\(user)@\(host)" }

    public static func command(_ target: String, name: String, helper: String?) -> String {
        let plain = "\(OpenChange.name(of: helper)) add \(HostActions.shellQuoted(target))"
        return name.isEmpty || name == target ? plain : "\(plain) --name \(HostActions.shellQuoted(name))"
    }

    /// What happens when the command runs, before the person runs it.
    public static let steps: [(symbol: String, title: String, text: String)] = [
        ("key", "It makes a key only for this", "The key stays on this Mac."),
        ("person.badge.key", "It signs in once, the way you do", "Terminal asks for your password there, if it has one. Mini Host never sees it."),
        ("doc.text", "It puts one small script there", "The script reads apps, jobs and disks. It changes nothing."),
        ("lock", "It ties the key to that script", "Then it tries to do more with the key, and that has to fail."),
    ]

    public struct Trouble: Equatable, Sendable {
        public let title, text: String
        /// The command helps again.
        public let showsCommand: Bool
        public init(title: String, text: String, showsCommand: Bool) { (self.title, self.text, self.showsCommand) = (title, text, showsCommand) }
    }

    /// Nil when it is ready. An unknown state of a newer command is said as it came.
    public static func trouble(_ answer: CLIAddAnswer, name: String) -> Trouble? {
        func say(_ title: String, _ text: String, _ showsCommand: Bool = false) -> Trouble { Trouble(title: title, text: text, showsCommand: showsCommand) }
        switch answer.state {
        case "ready", "known": return nil
        case "no_answer": return say("\(name) does not answer", "It may be asleep, or this Mac cannot reach it. Wake it, then try again.")
        case "no_name": return say("Nobody knows \(name)", "This Mac finds no machine with that name. Check how it is written.")
        case "no_ssh": return say("\(name) does not let anybody sign in", "Turn on Remote Login there: System Settings, General, Sharing. On Linux, start its SSH server.")
        case "no_key": return say("The command was not run yet", "This Mac has no key for \(name). Run the command in Terminal, then check again.", true)
        case "refused": return say("\(name) refused the key", "It answers, but the key is not in its list. The command was not run to its end, or somebody took the line away.", true)
        case "host_changed": return say("This is not the same machine", "The host key of \(name) changed since you added it. If you did not set it up again, do not go on.")
        case "script_gone": return say("The reading script is gone", "Somebody took it away on \(name). Run the command again to put it back.", true)
        case "script_changed": return say("The reading script was changed", "It is not the one that Mini Host put on \(name). Look at it there first.")
        case "script_old": return say("The reading script is old", "Run the command again to put the new one on \(name).", true)
        case "not_held": return say("The key could do more than read", "So Mini Host deleted it here. \(name) does not keep the key to its one script.")
        case "barred": return say("\(name) is kept apart", "The settings of this host say that nobody may read it.")
        default: return say("\(name) cannot be added", answer.text ?? "The answer could not be read. Update Mini Host if it happens again.")
        }
    }

    /// "2 apps, 1 job, disk 61% full".
    public static func found(_ machine: CLIAdded.Machine?) -> String {
        guard let machine else { return "" }
        let disk = machine.machine?.diskUsedPct.map { "disk \(Int($0.rounded()))% full" }
        return [machine.apps.map { HomeWords.many($0.count, "app", "apps") }, machine.jobs.map { JobHealth.jobs($0.count) }, disk].compactMap { $0 }.joined(separator: ", ")
    }
}

extension MinihostCLIClient {
    /// The script that `minihost add` puts on the other machine, to read it before.
    public func readingScript(_ kind: String) -> Result<String, CLIError> {
        let out = runner.run(binaryPath, args: ["add", "script", "--kind", kind == "linux" ? "linux" : "mac"], home: home, timeout: 10)
        guard out.exitCode == 0, !out.stdout.isEmpty else { return .failure(CLIError(out.stderr.isEmpty ? "The script could not be shown." : out.stderr, exitCode: out.exitCode)) }
        return .success(out.stdout)
    }
}
