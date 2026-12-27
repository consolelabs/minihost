import Foundation

/// One thing that a person has to look at. `id` is the one of its row on the page `section`.
public struct AttentionRow: Identifiable, Equatable, Sendable {
    public let id: String
    public let section: AppSection
    public let title: String
    /// Nil for the Mac that the app runs on.
    public let machine: String?
    /// The second line in the menu: what a press shows.
    public var hint = "Show what to do"
    /// What it means and who is on it. Only for a job of this Mac.
    public var story: JobStory?
    /// Says where it is only when that is another machine and the sentence does not name it.
    public var menuTitle: String {
        guard let machine, title.range(of: "(?<![\\w-])\(NSRegularExpression.escapedPattern(for: machine))(?![\\w-])", options: [.regularExpression, .caseInsensitive]) == nil else { return title }
        return "\(title), \(machine)"
    }
}

/// The number in the menu bar, the rows of its menu, the numbers of the sidebar and the first list of Overview.
public struct AttentionList: Equatable, Sendable {
    public let rows: [AttentionRow]
    public var count: Int { rows.count }
    /// The jobs where an agent needs the owner, and the rest of the rows.
    public var waiting: (jobs: Int, others: Int) {
        let jobs = rows.filter { $0.story?.waits == true }.count
        return (jobs, rows.count - jobs)
    }
    /// Failed jobs that somebody works on, also the ones that are no row because an agent has them.
    public let working: Int
    public func count(in section: AppSection) -> Int { rows.filter { $0.section == section }.count }

    /// Of the picked nodes.
    public init(_ nodes: NodeJobs, book: IssueBook = IssueBook(), stories: [String: JobStory] = [:], hasAgent: Bool = false, network: NetworkAttentionSummary, needsYou: NeedsYouList, now: Date) {
        // A job that an agent has is no work for the owner, until the agent says that it waits.
        let jobs = nodes.rows.filter { $0.isProblem || stories[$0.id]?.waits == true }.map { row in
            let story = stories[row.id], title = IssueLine.of(row, system: "", entry: book.entries[row.id], story: story, now: now)?.title ?? "\(HumanNaming.jobTitle(row.name)) failed"
            return AttentionRow(id: row.id, section: .jobs, title: title, machine: row.node == .mini ? nil : row.node.name, hint: story?.who(hasAgent: hasAgent, issue: row.isIssueUnsure ? .notSure : row.issue, now: now) ?? "Show what happened", story: story)
        }
        working = nodes.rows.filter { stories[$0.id]?.waits != true && (JobTable.state($0, pending: []) == .withAgent || $0.isProblem && stories[$0.id]?.note != nil) }.count
        let net = nodes.showsMini ? network.issues.map { AttentionRow(id: $0.id, section: .network, title: $0.title, machine: nil, hint: "Show it in Network") } : []
        rows = jobs + net + needsYou.items.map { AttentionRow(id: $0.id, section: .needsYou, title: $0.title, machine: $0.machine, hint: $0.menuHint) }
    }
}

/// `id` is the row of the page Network that shows it.
public struct NetworkIssue: Identifiable, Equatable, Sendable {
    public let id, title, text: String

    /// These two can have no row of their own. Then the group is the row.
    private static let tunnel = "more:tunnels", apart = "more:apart"
    /// The row of the page for an ID.
    public static func row(of id: String) -> String { [tunnel, apart].contains(id) ? "more" : id }

    /// " and 1 more" for a part of the network where more than one thing is wrong. The part counts once.
    static func more(_ count: Int) -> String { count > 1 ? " and \(count - 1) more" : "" }

    /// Only what a person can do something about. What was not read stands on the page as "Not read".
    static func internet(_ network: CLINetworkBlock) -> NetworkIssue? {
        switch network.internet {
        case .silent: NetworkIssue(id: "internet", title: "This Mac has no internet", text: "Jobs still run, but public addresses do not answer. Check the box of your provider.")
        case .noLink: NetworkIssue(id: "internet", title: "The router says that it has no internet link", text: "The internet answers this Mac. Look at the internet in the app of your router.")
        case .up, .noAddress, .notRead: nil
        }
    }

    static func mesh(_ mesh: CLIMeshInfo) -> NetworkIssue {
        let bad = mesh.nodes.filter(\.needsLook)
        guard mesh.state != "blind", let first = bad.first else {
            return mesh.state == "blind"
                ? NetworkIssue(id: "router", title: "The router is not answering", text: "Mini Host cannot see the Wi-Fi of your home. Wi-Fi may still work.")
                : NetworkIssue(id: "more:mesh", title: "The home Wi-Fi needs a look", text: "The router says that something is wrong. Open its page.")
        }
        let name = "Wi-Fi point \(first.alias.tidy(40))"
        let (title, text) = !first.online ? ("\(name) does not answer", "Devices near it can lose Wi-Fi. Check its power and its cable.")
            : first.updatePending ? ("\(name) waits for an update", "Install it in the app of your router.")
            : ("\(name) has a weak signal", "Devices near it can be slow. Move it closer to the router.")
        return NetworkIssue(id: first.updatePending && first.online ? "more:point:\(first.id)" : "point:\(first.id)", title: title + more(bad.count), text: text)
    }

    static func tailnet(_ bad: [CLITailnetNode]) -> NetworkIssue? {
        guard let first = bad.first else { return nil }
        let name = first.name.tidy(40)
        return first.running
            ? NetworkIssue(id: "more:own:\(first.id)", title: "\(name) takes routes from other machines\(more(bad.count))", text: "Traffic of this Mac can go the wrong way. Turn it off in Tailscale.")
            : NetworkIssue(id: "more:own:\(first.id)", title: "\(name) is off Tailscale\(more(bad.count))", text: "Other machines cannot reach this Mac by that name. Start Tailscale.")
    }

    /// `seen`: the tunnels that the page lists. Another one leads to the group.
    static func tunnels(_ bad: [CLITunnelInfo], seen: [CLITunnelInfo]) -> NetworkIssue? {
        guard let first = bad.first else { return nil }
        let isUp = first.state == "up"
        return NetworkIssue(
            id: seen.contains { $0.id == first.id } ? "more:tunnel:\(first.id)" : tunnel, title: "Tunnel \(first.name.tidy(40)) \(isUp ? "lost its connection" : "is not up")\(more(bad.count))",
            text: isUp ? "It works again. Look at its log if it happens often." : "Its public addresses may not answer. Look at its job."
        )
    }

    static func devices(_ report: CLIDeviceListReport?, isApart: Bool) -> NetworkIssue? {
        // A page without the list of rules has no row for them, so the group itself is chosen.
        if !isApart { return NetworkIssue(id: report?.isolationRules.isEmpty == false ? "more:isolation" : apart, title: "Two machines can reach each other", text: "The settings say that they must not. Look at the network of both.") }
        let off = (report?.devices ?? []).filter { $0.state == "joined" && $0.online == false }
        return off.first.map { NetworkIssue(id: "more:node:\($0.id)", title: "\($0.id.tidy(40)) is offline\(more(off.count))", text: "Mini Host cannot reach it. Check that it is on.") }
    }
}

extension CLIMeshNode {
    /// By cable the Wi-Fi signal does not matter.
    var isWeak: Bool { signalGrade == "weak" && backhaul != "wired" }
    var needsLook: Bool { !online || updatePending || isWeak }
}

extension CLINetworkBlock {
    enum Internet { case up, silent, noLink, noAddress, notRead }

    /// One answer for the menu, Home and the page Network. The reader says "down" when it found no public address. A delay is an answer.
    var internet: Internet {
        switch wan.state {
        case "up": .up
        case "degraded": .noLink
        case "down": (latency.cloudflareMS ?? latency.preferredDERPMS) == nil ? .silent : .noAddress
        default: .notRead
        }
    }
}

extension NeedsYouItem {
    /// What it is, why it matters and the one next step. An action of the planner is never shown by its own name.
    static func of(_ step: CLIPlanStep, disk: CLITopologyDisk?) -> NeedsYouItem {
        let command = step.commandHint.flatMap { $0.isEmpty ? nil : $0 }, name = step.subject.tidy(60), job = HumanNaming.jobTitle(step.subject)
        let root = "It runs as administrator, so Mini Host may not change it."
        // The map can miss the disk, and the summary of the planner says "/ is 84% used".
        let full = disk.map { "\($0.usedPct)%" } ?? step.summary.split(separator: " ").first { $0.last == "%" && $0.dropLast().allSatisfy(\.isNumber) }.map(String.init)
        // The last word is what to do when there is no command to copy.
        let (title, why, byHand): (String, String, String) = switch step.action {
        case "reclaim_internal_disk": ("The disk of this Mac is \(full.map { "\($0) full" } ?? "too full")", "A full disk stops updates, backups and jobs.", "Delete what you do not need.")
        case "mount_volume": (step.subject == "/" ? "The disk of this Mac was not read" : "The disk \(name) is not connected", "Jobs that use it fail.", "Connect it, then check again.")
        case "fix_disk_bus": ("The disk \(name) has the wrong connection", "It can be slower than it should be.", "Use the cable and the port that your settings name.")
        case "enable_volume_owners": ("The disk \(name) ignores who owns a file", "Every user of this Mac can change its files.", "Turn ownership on for it.")
        case "enable_volume_encryption": ("The disk \(name) is not encrypted", "Whoever takes it can read it.", "Encrypt it in Finder.")
        case "start_tailscale_node": ("\(name) is off Tailscale", "Other machines cannot reach this Mac by that name.", "Start Tailscale, then check again.")
        case "disable_accept_routes": ("Tailscale takes routes from other machines", "Traffic of this Mac can go the wrong way.", "Turn it off in Tailscale.")
        case "fix_lan_ip": ("This Mac has a new address at home", "Devices that use the old one do not find it.", "Set the address in System Settings, Network.")
        case "bootstrap_user": ("The user \(name) is not set up", "Its jobs cannot run.", "Set the user up in System Settings.")
        case "install_formula", "install_cask": ("The program \(name) is missing", "Jobs that use it fail.", "Install it.")
        case "restore_pins_file": ("The list of fixed versions is missing", "An update can replace a program that has to stay.", "Put the file back.")
        case "harden_root_wall": ("An administrator file is not protected", "Another program could change what runs as administrator.", "Protect it, then check again.")
        case "install_estate_root": ("The administrator helper is missing", "Steps that need an administrator cannot run.", "Install it.")
        case "stage_job": ("\(job) waits to be installed", root, "Install it.")
        case "update_job": ("\(job) waits for an update", root, "Update it.")
        case "bootstrap_job": ("\(job) waits to be started", root, "Start it.")
        case "restart_job": ("\(job) waits for a restart", root, "Restart it.")
        default: (waits, step.summary, "Do it by hand, then check again.")
        }
        let cleans = step.action == "reclaim_internal_disk" ? HostNames.current.say["note.disk"] : nil
        return NeedsYouItem(id: "step:\(step.action)|\(step.subject)", kind: .manual(command: command), title: title, subtitle: "\(why.isEmpty || why.hasSuffix(".") ? why : why + ".") \(cleans ?? next(command, byHand))", disk: disk)
    }

    static let waits = "A step on this Mac waits for you"
    static func next(_ command: String?, _ byHand: String) -> String { command == nil ? byHand : "Copy the command and run it in Terminal." }

    static func of(_ script: CLIPendingScript) -> NeedsYouItem {
        NeedsYouItem(id: "script:\(script.path)", kind: .script(script), title: "\(script.title) waits for your password", subtitle: "Only an administrator may run it. Open it in Terminal and type your password.")
    }
}

extension CLIPendingScript {
    var title: String { HumanNaming.jobTitle(name.replacingOccurrences(of: ".sh", with: "")) }
}
