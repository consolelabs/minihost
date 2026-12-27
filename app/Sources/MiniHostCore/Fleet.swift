import Foundation

// MARK: - fleet status --json

public struct CLIFleetReport: CLIReport, Equatable {
    public let schemaVersion: Int
    public let checkedAt: String
    public let nodes: [CLIFleetNode]
    public let groups: [CLIFleetGroup]
    /// Why the command failed, and what it could not check.
    public let errors: [String]
    /// The names of the other nodes whose record could not be read. One of them must not hide the others, and the Mini has its own answer.
    public private(set) var broken: [String] = []
    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", checkedAt = "checked_at", nodes, groups, errors }

    /// The answer has only `errors`. That does not mean that there are no nodes.
    public private(set) var isWithoutNodes = false
    /// The nodes are there, and why their jobs are not. Nil when they are.
    public private(set) var jobsError: String?

    private struct Record: Decodable {
        private enum Keys: String, CodingKey { case id, name, access }
        let node: CLIFleetNode?
        let name: String
        let isMini: Bool
        init(from decoder: Decoder) {
            let values = try? decoder.container(keyedBy: Keys.self)
            func word(_ key: Keys) -> String? { values.flatMap { try? $0.decode(String.self, forKey: key) } }
            (node, name) = (try? CLIFleetNode(from: decoder), word(.name) ?? word(.id) ?? "One machine")
            isMini = word(.id) == JobNode.mini.id || word(.access) == NodeAccess.full.rawValue
        }
    }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        errors = try values.decodeIfPresent([String].self, forKey: .errors) ?? []
        // Without a reason a missing part is damage. With one, the nodes that are there stay.
        let some = errors.isEmpty ? try values.decode([Record].self, forKey: .nodes) : try values.decodeIfPresent([Record].self, forKey: .nodes)
        let jobs = errors.isEmpty ? try values.decode([CLIFleetGroup].self, forKey: .groups) : try values.decodeIfPresent([CLIFleetGroup].self, forKey: .groups)
        let records = some ?? []
        isWithoutNodes = records.isEmpty && (some == nil || jobs == nil)
        schemaVersion = try values.decode(Int.self, forKey: .schemaVersion)
        checkedAt = isWithoutNodes ? (try? values.decode(String.self, forKey: .checkedAt)) ?? "" : try values.decode(String.self, forKey: .checkedAt)
        groups = jobs ?? []
        jobsError = jobs == nil ? errors.first : nil
        nodes = records.compactMap(\.node)
        broken = records.filter { $0.node == nil && !$0.isMini }.map(\.name)
    }
}

public struct CLIFleetNode: Codable, Equatable, Sendable, Identifiable {
    public let id, name, access, state: String
    public let reason, readAt, asOf: String?
    /// Only for an isolated host: the last word of Watchkeeper.
    public let alive: Bool?
    public let cliVersion: String?
    public let load: CLIFleetLoad?
    public let disks: [CLIFleetDisk]?
    public let runner: CLIFleetRunner?
    let use: CLIFleetUse?
    /// The reason or the last word of Watchkeeper had a wrong type, so nobody knows the state.
    public private(set) var isDamaged = false
    enum CodingKeys: String, CodingKey { case id, name, access, state, reason, readAt = "read_at", asOf = "as_of", alive, cliVersion = "cli_version", load, disks, runner, use }
}

public struct CLIFleetLoad: Codable, Equatable, Sendable { public let load1: Double }

public struct CLIFleetDisk: Codable, Equatable, Sendable {
    public let usedPct: Int
    enum CodingKeys: String, CodingKey { case usedPct = "used_pct" }
}

/// What Runnerpool Hub says about a CI node.
public struct CLIFleetRunner: Codable, Equatable, Sendable {
    public let state: String
    /// False: the Hub knows the node and cannot reach it.
    public let connected: Bool?
    public let lastContact, disk: String?
    public let runningJobs: Int?
    /// The Hub cannot use it, or not as it should.
    var isNotReady: Bool { connected == false || !["ready", "busy", "draining", "paused", "snoozed", "pending"].contains(state) }
    enum CodingKeys: String, CodingKey { case state, connected, lastContact = "last_contact", disk, runningJobs = "running_jobs" }
}

extension CLIFleetNode {
    /// A wrong type drops only its part, never the node with its failed jobs.
    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        name = try values.decode(String.self, forKey: .name)
        access = try values.decode(String.self, forKey: .access)
        state = try values.decode(String.self, forKey: .state)
        let reason = Result { try values.decodeIfPresent(String.self, forKey: .reason) }, alive = Result { try values.decodeIfPresent(Bool.self, forKey: .alive) }
        (self.reason, self.alive) = ((try? reason.get()) ?? nil, (try? alive.get()) ?? nil)
        for part in [reason.map { _ in }, alive.map { _ in }] { if case .failure = part { isDamaged = true } }
        // It was read, at a time that nobody can read.
        do { readAt = try values.decodeIfPresent(String.self, forKey: .readAt) } catch { readAt = "?" }
        asOf = try? values.decodeIfPresent(String.self, forKey: .asOf)
        cliVersion = try? values.decodeIfPresent(String.self, forKey: .cliVersion)
        load = try? values.decodeIfPresent(CLIFleetLoad.self, forKey: .load)
        disks = try? values.decodeIfPresent([CLIFleetDisk].self, forKey: .disks)
        runner = try? values.decodeIfPresent(CLIFleetRunner.self, forKey: .runner)
        use = try? values.decodeIfPresent(CLIFleetUse.self, forKey: .use)
    }
}

public struct CLIFleetGroup: Codable, Equatable, Sendable {
    public let id, title: String
    public let rows: [CLIFleetRow]
}

public struct CLIFleetRow: Codable, Equatable, Sendable {
    public let node: String
    /// Nil for a record that could not be read. One bad job must not hide the others.
    public let job: CLIJobRow?
    enum CodingKeys: String, CodingKey { case node, job }

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        (node, job) = (try values.decode(String.self, forKey: .node), try? values.decode(CLIJobRow.self, forKey: .job))
    }
}

// MARK: - what the app shows of a node

/// The gray, amber or red line above the rows of a node.
public struct NodeLine: Equatable, Sendable, Identifiable {
    public enum Kind: Equatable, Sendable { case quiet, warn, down }
    public let id: String
    public let kind: Kind
    public let lead, text: String
    public var canTryAgain = true
}

/// One node next to the Mini, in the words of the screen. The states are the ones of sm-node, STATE-MACHINES.md section 11.
public struct FleetNode: Equatable, Sendable, Identifiable {
    public let id, name: String
    public let access: NodeAccess
    /// The time its rows are from, or when Watchkeeper last heard it.
    public let asOf: String?
    /// The word in the node menu. Nil when the number of its jobs says enough.
    public let word: String?
    public let kind: NodeLine.Kind
    /// Nil when there is nothing to say.
    public let line: NodeLine?
    /// `isCurrent`: its last answer is from now. For an isolated host that is the answer of Watchkeeper.
    public let isCurrent, isAsleep, isRefused: Bool
    /// The CLI has a state that this app does not know.
    public let isUnknown: Bool
    let record: CLIFleetNode
    /// What the owner types to end a refusal. Nil when there is no one command for it.
    public let command: String?
    /// When Watchkeeper last heard it. Empty when it never did.
    let heardText: String
    let pushCommand: String
    /// Turns on that its use is measured. The owner types it.
    let measureCommand: String
    /// Why it cannot be called up. Nil for a node that is up now.
    public let troubleText: String?

    /// `helper`: the CLI of this app, because Terminal may not find `minihost`.
    init(_ node: CLIFleetNode, hasRows: Bool, now: Date, maxAge: TimeInterval, helper: String? = nil) {
        record = node
        let push = "\(OpenChange.name(of: helper)) fleet push", isPlain = node.id.range(of: "^[A-Za-z0-9][A-Za-z0-9._-]*$", options: .regularExpression) != nil
        pushCommand = "\(push) \(HostActions.shellQuoted(node.id)) --apply"
        measureCommand = "\(push) \(isPlain ? node.id : HostActions.shellQuoted(node.id)) --measure on --apply"
        command = ["cli_missing", "schema_differs"].contains(node.reason) && node.access == "jobs" ? pushCommand : nil
        id = node.id; name = node.name; access = NodeAccess(rawValue: node.access) ?? .none; asOf = node.asOf
        let name = node.name, when = HumanNaming.dayOrTime(node.asOf, now: now), hasTime = JobRunFormatting.parseDate(node.asOf) != nil
        func line(_ kind: NodeLine.Kind, _ lead: String, _ text: String = "", again: Bool = true) -> NodeLine { NodeLine(id: node.id, kind: kind, lead: lead, text: text, canTryAgain: again) }
        let isWatched = access == .liveness, isCI = access == .runnerpool
        let from = !hasRows ? "No rows yet." : !hasTime ? "Nobody knows from when its rows are." : isCI ? "\(name) is from \(when)." : "Its rows are from \(when)."
        let readAt = JobRunFormatting.parseDate(node.readAt)
        // An answer that does not say from when it is, is not from now.
        let isLate = readAt.map { now.timeIntervalSince($0) > maxAge } ?? ["up", "isolated"].contains(node.state)
        let lateText = readAt == nil ? "Nobody knows when \(name) was read" : "\(name) was not read since \(HumanNaming.dayOrTime(node.readAt, now: now))"
        isCurrent = !isLate && (isWatched ? node.state == "isolated" && node.reason == nil && node.alive != nil && !node.isDamaged : node.state == "up")
        heardText = hasTime ? "Watchkeeper last heard it at \(when)." : ""
        isAsleep = node.state == "away"
        isUnknown = !["unread", "up", "away", "old", "refused"].contains(node.state) && !(node.state == "isolated" && isWatched)
        isRefused = node.state == "refused" || node.reason == "watch_key_refused"

        switch node.state {
        case "isolated" where isWatched:
            let last = node.alive.map { "\(name) was \($0 ? "up" : "down")\(hasTime ? " at \(when)" : "")." } ?? "Nothing is known about \(name) yet."
            let isDown = node.alive == false, wasDown = hasTime ? "Down at \(when)" : "Was down"
            if node.isDamaged, !isDown {
                (word, kind) = ("Not known", .warn)
                self.line = line(.warn, "A part of the answer about \(name) could not be read.", "Update Mini Host if it happens again.")
            } else if let reason = node.reason {
                word = reason == "watch_key_refused" && !isDown ? "Refused" : isDown ? wasDown : node.alive == nil || !hasTime ? "Not known" : "Up at \(when)"
                kind = isDown ? .down : .warn
                self.line = reason == "watch_key_refused"
                    ? line(kind, "Watchkeeper refused our key.", "Check ~/.config/minihost/fleet-watch-key. \(last)", again: false) : line(kind, "Watchkeeper did not answer.", last)
            } else if isLate {
                (word, kind) = (isDown ? wasDown : "Not known", isDown ? .down : .warn)
                self.line = line(kind, readAt == nil ? "Nobody knows when Watchkeeper was asked." : "Watchkeeper was not asked since \(HumanNaming.dayOrTime(node.readAt, now: now)).", last)
            } else if isDown {
                (word, kind) = ("Down", .down)
                self.line = line(.down, "\(name) is down.", heardText, again: false)
            } else {
                (word, kind) = (node.alive == true ? "Up" : "Not known", .quiet)
                self.line = nil
            }
        case "up" where isLate:
            (word, kind) = ("Old", .warn)
            self.line = line(.warn, "\(lateText).", from)
        case "up" where node.isDamaged:
            (word, kind) = ("Not known", .warn)
            self.line = line(.warn, "A part of the record of \(name) could not be read.", "Update Mini Host if it happens again. \(from)")
        case "up" where isCI && node.runner?.isNotReady == true:
            (word, kind) = ("Not ready", .warn)
            self.line = line(.warn, node.runner?.connected == false ? "\(name) is not connected to Runnerpool Hub." : "Runnerpool Hub says that \(name) is \(node.runner?.state ?? "")." , from)
        case "up":
            // The Hub answered, and what it said about the node could not be read.
            (word, kind, self.line) = (isCI && node.runner == nil ? "Not known" : nil, .quiet, nil)
        case "away":
            (word, kind) = (hasTime ? "Asleep, \(when)" : "Asleep", .quiet)
            self.line = line(.quiet, "\(name) is asleep.", from)
        case "old":
            (word, kind) = ("No answer", .warn)
            let lead = switch node.reason {
            case "awake_no_answer": "\(name) is awake, but did not answer."
            case "hub_silent" where !isCI: "\(name) did not answer, and neither did Runnerpool Hub."
            case "connect_unreachable": "1Password Connect did not answer, so \(name) was not asked."
            default: isCI ? "Runnerpool Hub did not answer." : "\(name) did not answer."
            }
            self.line = line(.warn, lead, from)
        case "refused":
            (word, kind) = ("Refused", .warn)
            // Another read does not help, so the line says what the person has to do. Then Refresh reads again.
            let (lead, help): (String, String) = switch node.reason {
            case "key_refused": ("Our key for \(name) does not work.", "Check it in 1Password, and its line in authorized_keys on \(name).")
            case "host_key_changed": ("The key of \(name) changed.", "Look on \(name) if that is right. Then put the new key into ~/.config/minihost/fleet_known_hosts.")
            case "cli_missing": ("\(name) has no minihost command.", "Copy the command on Needs You and run it in Terminal.")
            case "schema_differs" where !isCI: ("\(name) has another version of minihost.", "Copy the command on Needs You and run it in Terminal.")
            case "answer_too_large" where !isCI: ("The answer of \(name) was too large.", "Run minihost node status on \(name) and look why.")
            case "hub_refused": ("Runnerpool Hub refused the read.", "Check ~/.config/minihost/fleet-hub-token and the certificate of the Hub.")
            default: isCI ? ("The answer of Runnerpool Hub cannot be used.", "Look in the Hub if \(name) is there once. If it is, update Mini Host.") : ("\(name) refused the read.", "Type minihost fleet status in Terminal to see why.")
            }
            self.line = line(.warn, lead, "\(help) \(from)", again: false)
        case "unread":
            (word, kind) = ("Not read yet", .quiet)
            self.line = line(.quiet, "Reading \(name).", from, again: false)
        default:
            (word, kind) = ("Not known", .warn)
            self.line = line(.warn, "Mini Host does not know the state of \(name).", "Update Mini Host. \(from)", again: false)
        }

        let last = hasTime ? " at \(when)" : ""
        troubleText = if kind == .down { "\(name) \(isCurrent ? "is down" : "was down\(last)")" }
            else if isWatched { isCurrent ? nil : node.alive == true && !node.isDamaged ? "\(name) was up\(last)" : "\(name) is not known" }
            else if isRefused { isCI ? "\(name) was not read" : "\(name) refused the read" }
            else if isAsleep { "\(name) is asleep" }
            else if isUnknown { "\(name) is not known" }
            else if node.state == "old" { isCI ? "\(name) was not read" : "\(name) did not answer" }
            else if node.state == "unread" { "\(name) was not read yet" }
            else if isLate { readAt == nil ? "nobody knows when \(name) was read" : lateText }
            else { word == nil ? nil : word == "Not ready" ? "\(name) is not ready" : "\(name) is not known" }
    }
}

/// The Mini and the nodes next to it, for the menu of nodes and for the Jobs page.
/// Every page and the menu bar read it. `issues.json` never does: it knows the Mini only.
public struct NodeJobs: Equatable, Sendable {
    /// Without the Mini. Empty with an older CLI and with a config of one Mac, and then the app shows no trace of nodes.
    public let others: [FleetNode]
    /// The systems of the picked nodes. The key of a row is its node and its job: `air/user:x`. A job of the Mini keeps the id of the CLI,
    /// which has no node in it and so never equals one of another node. `issues.json` adds `mini/` on the disk.
    public let groups: [CLISystemGroup]
    /// Nil for all nodes.
    public let picked: String?
    public let counts: [String: Int]
    /// About the answer as a whole: the command failed, or a record was damaged.
    public let answerLines: [NodeLine]
    let isMiniRead: Bool
    /// The Mini has no jobs to show, because nobody set them up.
    let hasMiniJobs: Bool
    let isMiniOld: Bool
    /// The jobs of every node, also of the ones that are not picked.
    let everyRow: [CLIJobRow]
    /// The version of the CLI that gave the answer.
    public let miniVersion: String?
    /// The last read failed, in part or as a whole.
    private let trouble: String?
    private let broken: [String]

    public init(_ status: CLIStatusSnapshot?, _ fleet: CLIFleetReport?, picked: String? = nil, now: Date, maxAge: TimeInterval = 15 * 60, error: String? = nil, isMiniOld: Bool = false, helper: String? = nil) {
        self.isMiniOld = isMiniOld && status != nil
        let broken = fleet?.broken ?? []
        self.broken = broken
        let jobsError = fleet.flatMap { report in report.nodes.contains { $0.access != "full" } ? report.jobsError : nil }
        isMiniRead = status != nil
        hasMiniJobs = status?.hasJobs != false
        trouble = error != nil ? "the machines could not be read" : jobsError != nil ? "the jobs of the machines could not be read" : nil
        miniVersion = fleet?.nodes.first { $0.access == "full" }?.cliVersion
        answerLines = [
            error.map { NodeLine(id: "nodes", kind: .warn, lead: "The machines could not be read.", text: SheetEnd.detail($0)) },
            jobsError.map { NodeLine(id: "jobs", kind: .warn, lead: "The jobs of the machines could not be read.", text: SheetEnd.detail($0)) },
            broken.isEmpty ? nil : NodeLine(id: "broken", kind: .warn, lead: "\(HostReads.joined(broken)) could not be read.", text: "Its record is damaged. Update Mini Host if it happens again."),
        ].compactMap { $0 }
        let records = fleet?.groups.flatMap(\.rows) ?? []
        // `none` is only named in the config. A host that Watchkeeper was never asked about is not set up. Neither is a node here.
        others = (fleet?.nodes ?? []).filter { node in
            guard let access = NodeAccess(rawValue: node.access), access != .none, access != .full else { return false }
            return access != .liveness || node.readAt != nil
        }.map { node in FleetNode(node, hasRows: records.contains { $0.node == node.id }, now: now, maxAge: maxAge, helper: helper) }
        let known = picked == JobNode.mini.id ? !others.isEmpty : others.contains { $0.id == picked }
        self.picked = known ? picked : nil

        let mini = status?.groups ?? []
        var counts = [JobNode.mini.id: JobHealth(status).total]
        var every = mini.flatMap(\.rows)
        var out = self.picked == nil || self.picked == JobNode.mini.id ? mini : []
        for group in fleet?.groups ?? [] {
            var rows: [CLIJobRow] = [], unreadable = 0
            for record in group.rows {
                guard let node = others.first(where: { $0.id == record.node }), NodeRights.allows(node.access, .seeJobs) || NodeRights.allows(node.access, .seeRunner) else { continue }
                // Nobody can say what a damaged record from before was about.
                guard record.job != nil || node.isCurrent else { continue }
                counts[node.id, default: 0] += 1
                let job = record.job.map { $0.on(JobNode(id: node.id, name: node.name, access: node.access, isCurrent: node.isCurrent)) }
                if let job { every.append(job) }
                guard self.picked == nil || self.picked == node.id else { continue }
                if let job { rows.append(job) } else { unreadable += 1 }
            }
            guard !rows.isEmpty || unreadable > 0 else { continue }
            if let index = out.firstIndex(where: { $0.id == group.id }) {
                out[index] = CLISystemGroup(id: group.id, title: out[index].title, rows: out[index].rows + rows, unreadable: out[index].unreadable + unreadable)
            } else {
                out.append(CLISystemGroup(id: group.id, title: mini.first { $0.id == group.id }?.title ?? group.title, rows: rows, unreadable: unreadable))
            }
        }
        (groups, self.counts, everyRow) = (out, counts, every)
    }

    public var rows: [CLIJobRow] { groups.flatMap(\.rows) }
    public var hasOthers: Bool { !others.isEmpty }
    public var showsMini: Bool { picked == nil || picked == JobNode.mini.id }
    /// The picked node, when it is not the Mini.
    public var other: FleetNode? { others.first { $0.id == picked } }
    /// Another node has a few jobs only, so its page needs no closed groups.
    public var opensAll: Bool { other != nil && rows.count <= 20 }
    /// The column of the nodes stands only where rows of more than one node can.
    public var hasColumn: Bool { hasOthers && picked == nil }

    /// What stands above the rows. A host that is up says so only on its own page.
    public var lines: [NodeLine] {
        if let other, other.access == .liveness, other.line == nil {
            return answerLines + [NodeLine(id: other.id, kind: .quiet, lead: other.word == "Up" ? "\(other.name) is up." : "Nothing is known about \(other.name) yet.", text: other.heardText, canTryAgain: false)]
        }
        return answerLines + others.filter { picked == nil || picked == $0.id }.compactMap(\.line)
    }

    /// Under the name in the head of the sidebar. Nil for the Mini, which shows its chip there.
    public var pickedText: String? {
        if let other {
            switch other.access {
            case .liveness: return "Up or down only"
            case .runnerpool: return "CI part, view only"
            default: return "View only"
            }
        }
        return picked == nil ? allText("\(nodeCount) machines") : nil
    }

    private func allText(_ count: String, word: (String) -> String = { $0 }) -> String {
        // Only a machine that sleeps is away. One that gave no answer can be awake.
        let parts = stateCounts.filter { $0.word != "up" }.map { isMiniOld && $0 == ("old", 1) ? "Mini is old" : "\($0.count) \($0.word == "asleep" ? "away" : word($0.word))" } + (trouble == nil ? [] : ["last read failed"])
        return ([count] + parts).joined(separator: ", ")
    }

    /// `pickedText`, with the number of machines that the page "All groups" says. A node whose state nobody knows is a known machine, so its word is "not read".
    public func headText(_ home: ThingsHome, told: ThingsTold, now: Date) -> String? {
        let machines = MachineCount(home, Machine.all(home, told, now: now), nodes: self, now: now)
        guard picked == nil, !home.answers.isEmpty else { return pickedText }
        return allText(machines.counted) { $0 == "not known" ? "not read" : $0 }
    }

    /// The machines of the settings that no reader saw: not by their ID, and not by their name.
    func unseen(in machines: [Machine]) -> Int {
        let seen = Set(machines.flatMap { [$0.thing.id, $0.name.lowercased()] })
        return others.filter { !seen.contains("machine:\($0.id)") && !seen.contains($0.name.lowercased()) }.count + broken.filter { !seen.contains("machine:\($0)") }.count
            + (seen.contains(Thing.thisMac) ? 0 : 1)
    }

    /// With the Mini, and with a node whose record could not be read.
    public var nodeCount: Int { others.count + broken.count + 1 }

    /// How many nodes are in each state, for the head of the sidebar and for the head of the nodes on Overview.
    var stateCounts: [(word: String, count: Int)] {
        let words = [miniWord.lowercased()] + others.map(\.headWord) + broken.map { _ in "not known" }
        // "Down at 20:20" is a word of its own.
        let order = ["up", "down"] + Set(words.filter { $0.hasPrefix("down at") }).sorted() + ["refused", "no answer", "not ready", "old", "asleep", "not read", "not known"]
        return (order + Set(words).subtracting(order).sorted()).compactMap { word in
            let count = words.filter { $0 == word }.count
            return count == 0 ? nil : (word, count)
        }
    }

    /// What `FleetNode.stateWord` is for the others.
    public var miniWord: String { isMiniOld ? "Old" : isMiniRead ? "Up" : "Not read" }

    /// Why the page cannot say that all is well, although nothing failed. Nil when every node on it has an answer from now, and every job a result.
    public var gapText: String? {
        // Of all rows on the page, whatever node they are from. With one Mac the menu has them.
        let jobs = !hasOthers ? [] : [
            health.notKnown > 0 ? "\(JobHealth.jobs(health.notKnown)) not known" : nil, health.waiting > 0 ? "\(JobHealth.jobs(health.waiting)) waiting" : nil,
            health.total == 0 ? other.flatMap { $0.isUp && $0.access != .liveness ? "\($0.name) sent no jobs" : nil } : nil,
        ]
        return Self.joined((jobs + nodeGaps).compactMap { $0 })
    }

    /// The jobs on the page.
    public var health: JobHealth { JobHealth(rows, unreadable: groups.reduce(0) { $0 + $1.unreadable }) }

    /// For the jobs on Overview.
    public var okText: String { isNotSetUp ? NotSetUp.word : health.okText }
    public var isNotSetUp: Bool { groups.isEmpty && showsMini && !hasMiniJobs }
    /// How many jobs the Mini has.
    public var miniJobs: String { hasMiniJobs ? JobHealth.jobs(counts[JobNode.mini.id] ?? 0) : NotSetUp.word }

    /// The part of it that is about the nodes and not about their jobs.
    private var nodeGaps: [String?] {
        guard hasOthers || !answerLines.isEmpty else { return [] }
        let mini = !showsMini || miniWord == "Up" ? nil : isMiniOld ? "the numbers of the Mini are old" : "the Mini was not read"
        let all = (picked == JobNode.mini.id ? [] : [trouble]) + (picked == nil ? broken.map { "\($0) could not be read" } : [])
        return [mini] + all + others.filter { picked == nil || picked == $0.id }.map(\.troubleText)
    }

    /// Needs You when nothing is on it. A refusal belongs there, so without an answer from now nobody can say that there is none.
    /// Nil when the words of the Mini alone are right.
    public var nothingNeeded: (title: String, text: String, isKnown: Bool)? {
        if let gap = picked == JobNode.mini.id ? nil : Self.joined(nodeGaps.compactMap { $0 }) {
            return (gap.prefix(1).uppercased() + gap.dropFirst(), "Nobody can say now if \(other?.name ?? "a machine") needs you.", false)
        }
        return other.map { ("Nothing on \($0.name) needs you", "Password scripts and manual steps exist on the Mini only.", true) }
    }

    /// Two facts are whole, and the rest is a number.
    static func joined(_ facts: [String]) -> String? {
        facts.isEmpty ? nil : (facts.prefix(2) + (facts.count > 2 ? ["and \(facts.count - 2) more"] : [])).joined(separator: ", ")
    }

    /// The words next to a node in the menu.
    public func menuText(_ node: FleetNode) -> String {
        node.word.flatMap { $0 == "Up" ? "Up or down only" : $0 } ?? JobHealth.jobs(counts[node.id] ?? 0)
    }

    /// "67 jobs on 3 machines". Nil when the page has the words of one Mac.
    public var subtitle: String? {
        guard hasOthers else { return nil }
        if let other { return other.access == .liveness ? "No jobs of \(other.name) show here" : "\(JobHealth.jobs(counts[other.id] ?? 0)) on \(other.name)" }
        if picked != nil { return "\(miniJobs) on \(JobNode.mini.name)" }
        let nodes = counts.values.filter { $0 > 0 }.count
        return "\(JobHealth.jobs(counts.values.reduce(0, +))) on \(nodes) \(nodes == 1 ? "machine" : "machines")"
    }
}

extension CLIJobRow {
    /// The jobs of the same node. A parent, a step or a log is never one of another node.
    func neighbours(_ rows: [CLIJobRow]) -> [CLIJobRow] { rows.filter { $0.node.id == node.id } }
}
