import Foundation

/// A private network of this Mac, as `minihost topology` tells it.
public struct CLIPrivateNetwork: Codable, Equatable, Sendable {
    public struct Member: Codable, Equatable, Sendable {
        /// Nil in a sample.
        let id: String?, node: String, isThisMac, online: Bool, path: String, rttMS: Double?, lastSeen: String, os: String?, onLAN: Bool?, sameSpot: [String]?
        enum CodingKeys: String, CodingKey { case id, node, isThisMac = "is_this_mac", online, path, rttMS = "rtt_ms", lastSeen = "last_seen", os, onLAN = "on_lan", sameSpot = "same_spot" }
    }

    public let id, kind: String, clients: [String]?, membersReadable: Bool, readAt: String
    public internal(set) var isWayOut: Bool
    public internal(set) var name, state: String, members: [Member]
    enum CodingKeys: String, CodingKey { case id, kind, clients, membersReadable = "members_readable", isWayOut = "is_way_out", readAt = "read_at", name, state, members }

    var isOn: Bool { state == "on" }
    /// Its members are known, now or from the last good answer.
    var hasMembers: Bool { membersReadable && (isOn || state == "unread") }
    var title: String { ["tailscale": "Tailscale", "wireguard": "WireGuard"][kind] ?? "VPN" }
}

extension CLITopologyReport {
    /// A client that gives no answer keeps its last picture, with the time of that one.
    public func keeping(_ old: CLITopologyReport?) -> CLITopologyReport {
        guard let all = network?.privateNetworks, let before = old?.network?.privateNetworks else { return self }
        var out = self, once = Set<String>()
        out.network?.privateNetworks = all.compactMap { new in
            guard new.state == "unread", let client = new.clients?.first, var kept = before.first(where: { $0.clients?.contains(client) == true && $0.hasMembers }) else { return new }
            if all.contains(where: { $0.id == kept.id && $0.state != "unread" }) { return nil } // the other client told it
            // Its members are from before, and the way out is from now.
            (kept.state, kept.isWayOut) = ("unread", new.isWayOut)
            return once.insert(kept.id).inserted ? kept : nil // both clients had it, and both are silent
        }
        return out
    }
}

/// The private networks, and which machine of the home is in which. A member that is not surely a machine of the home stays a thing of its own.
struct HomeNetworks: Equatable, Sendable {
    typealias Network = CLIPrivateNetwork
    static let panelID = "networks", prefix = "network:", peer = "peer:", away = "away"

    private(set) var all: [Network] = [], peers: [HomeItem] = []
    private var way: String?
    /// By the ID of the thing, then by the one of the network.
    private var member: [String: [String: Network.Member]] = [:]

    init(_ block: CLINetworkBlock?, _ items: [HomeItem], told: ThingsTold, now: Date) {
        (all, way) = ((block?.privateNetworks ?? []).map { net in var net = net; net.name = net.name.shown(max: 40); return net }, block?.wayOut)
        for net in all where net.hasMembers {
            for one in net.members {
                let isTwin = net.members.filter { $0.node == one.node }.count > 1 // then nobody knows which of them it is
                if let id = isTwin && !one.isThisMac ? nil : Self.match(one, items) { member[id, default: [:]][net.id] = one; continue }
                let peer = Self.item(one, in: net, told, now: now)
                member[peer.id, default: [:]][net.id] = one
                if told.things[peer.id]?.isMine != false { peers.append(peer) }
            }
        }
        // What the person put somewhere stays there, also while nobody reads its network.
        for id in (told.placed ?? [:]).keys.sorted() where id.hasPrefix(Self.peer) && told.things[id]?.isMine != false && !peers.contains(where: { $0.id == id }) {
            let name = HumanNaming.serviceTitle(String(id.dropFirst(Self.peer.count).prefix { $0 != "@" && $0 != "#" })).shown()
            peers.append(HomeItem(id: id, name: name, sign: Self.sign(id, told) ?? .any, light: .off, word: "Not read", isOld: true, hangsOn: ""))
        }
        for i in peers.indices {
            peers[i].place = told.placed?[peers[i].id] ?? ""
            if peers[i].place.isEmpty { peers[i].part = .away }
        }
    }

    /// The rules of `HomeRows.linked`: the name in the settings, else the one that the thing says at home. A name that two have links nothing.
    private static func match(_ one: Network.Member, _ items: [HomeItem]) -> String? {
        if one.isThisMac { return Thing.thisMac }
        let name = one.node.lowercased(), known = items.filter { $0.thing?.text("tailscale_name")?.lowercased() == name }
        if !known.isEmpty { return known.count == 1 ? known[0].id : nil }
        let near = items.filter { item in item.thing.map { $0.text("tailscale_name") == nil && HomeRows.hosts($0).contains(name) } ?? false }
        // One that stands here now, and one that is off or comes from another address, are two.
        guard near.count == 1, near[0].id != Thing.thisMac, one.online && one.onLAN != false || near[0].isOld else { return nil }
        return near[0].id
    }

    private static func sign(_ id: String, _ told: ThingsTold) -> DeviceShape.Sign? { told.things[id]?.kind.flatMap(HomeAct.init)?.sign }

    private static func item(_ one: Network.Member, in net: Network, _ told: ThingsTold, now: Date) -> HomeItem {
        let id = "\(peer)\(one.node)\(one.id.map { "#\($0)" } ?? "")@\(net.id)", name = HumanNaming.serviceTitle(one.node).shown(), guess = DeviceKind(name: one.node, maker: "").sign
        var item = HomeItem(id: id, name: name.isEmpty ? "No name" : name, sign: guess == .any && ["iOS", "android"].contains(one.os ?? "") ? .phone : guess, light: one.online && net.isOn ? .up : .off, word: one.online ? "Up" : off(one, now: now), isOld: !net.isOn, hangsOn: "")
        item.thing = Thing(id: id, kind: "peer", name: item.name, on: nil, needs: nil, facts: nil)
        item.sign = sign(id, told) ?? item.sign
        return item
    }

    // MARK: - words

    private static func off(_ one: Network.Member, now: Date) -> String { JobRunFormatting.parseDate(one.lastSeen).map { "Off, seen \(HomeWords.day($0, now: now))" } ?? "Off" }
    private static func word(_ one: Network.Member, now: Date) -> String {
        if one.isThisMac { return "This Mac" }
        if !one.online { return off(one, now: now) }
        return (one.path == "direct" ? "Direct" : "Relay") + (one.rttMS.map { ", \(max(1, Int($0.rounded()))) ms" } ?? "")
    }
    private static func awayWord(_ one: Network.Member) -> String { one.path == "direct" ? "Away, direct" : "Away, through a relay" }
    private static func time(_ net: Network, now: Date) -> String { JobRunFormatting.parseDate(net.readAt).map { HomeWords.time($0, now: now) } ?? "before" }

    private func isIn(_ item: HomeItem, _ net: Network) -> Bool { ([item.id] + item.holds).contains { member[$0]?[net.id] != nil } }

    /// For "About": one row for each network that it is in.
    func lines(_ item: HomeItem, now: Date) -> [HomePanel.Line] {
        all.compactMap { net in
            let old = net.isOn ? "" : ", at \(Self.time(net, now: now))"
            if let one = member[item.id]?[net.id] { return HomePanel.Line(name: net.name, value: Self.word(one, now: now) + old) }
            let its = item.holds.filter { member[$0]?[net.id]?.online == true }.count
            return isIn(item, net) ? HomePanel.Line(name: net.name, value: "\(its) of \(item.holds.count) up\(old)") : nil
        }
    }

    /// The network that this Mac sees a place through. Empty when it was seen in none.
    func through(_ items: [HomeItem]) -> String { all.first { net in items.contains { isIn($0, net) } }.map { "Seen through \($0.name)" } ?? "" }

    /// The map and the panel ask only this. Away is a rented server, a device that only a network knows, and what a network saw on another LAN while no scan hears it here.
    /// A machine that nobody heard is at home: there the map draws it.
    func isAway(_ item: HomeItem) -> Bool {
        if item.part == .server || item.thing?.flag("alive") != nil { return true }
        let says = ([item.id] + item.holds).flatMap { (member[$0] ?? [:]).values.compactMap(\.onLAN) }
        if says.contains(true) { return false }
        return item.id.hasPrefix(Self.peer) || says.contains(false) && (item.isOld || item.thing?.text("address") == nil)
    }

    /// The names of what comes from the same public address. The address itself never leaves the CLI.
    func sameSpot(_ item: HomeItem, _ items: [HomeItem]) -> [String] {
        let nodes = Set(all.flatMap { net in (member[item.id]?[net.id]?.sameSpot ?? []).map { "\($0)@\(net.id)" } })
        var once = Set<String>()
        return (items + peers).filter { other in member[other.id]?.contains { nodes.contains("\($1.node)@\($0)") } == true }.map(\.name).filter { once.insert($0).inserted }
    }

    // MARK: - the question "Private networks"

    /// The first one that is on, until the person picks one.
    func picked(_ id: String?) -> Network? { all.first { $0.id == id } ?? all.first(where: \.isOn) ?? all.first }

    /// What the map says of each thing now: who is in the picked network, and where the others are. A network without readable members says it of nobody.
    func draw(_ items: [HomeItem], in net: Network, now: Date) -> [HomeItem] {
        let items = items.map { item in
            var item = item
            if item.part == .home, item.place.isEmpty, isAway(item) { item.part = .away }
            return item
        }
        guard net.hasMembers else { return items }
        let canSayNone = all.allSatisfy { $0.hasMembers || ["off", "signed_out"].contains($0.state) }
        return items.map { item -> HomeItem in
            var item = item
            if [.router, .point].contains(item.part) { return item }
            let others = all.filter { $0.id != net.id && isIn(item, $0) }.map(\.name)
            guard isIn(item, net) else {
                (item.isOut, item.light, item.short) = (true, .off, "Not in it")
                item.word = others.count > 1 ? "Only in \(others.count) others" : others.first.map { "Only in \($0)" } ?? (canSayNone ? "In no network" : "Not in \(net.name)")
                return item
            }
            item.more = others.isEmpty ? "" : "Also in \(others.count > 1 ? "\(others.count) more" : others[0])"
            guard let one = member[item.id]?[net.id] else {
                item.short = "\(item.holds.filter { member[$0]?[net.id]?.online == true }.count) of \(item.holds.count)"
                (item.word, item.light) = ("\(item.brief) up", net.isOn ? .up : .off)
                return item
            }
            (item.word, item.light) = (item.part == .away && one.online ? Self.awayWord(one) : Self.word(one, now: now), one.online && net.isOn ? .up : .off)
            item.short = one.isThisMac || item.part == .away ? nil : !one.online ? "Off" : one.path != "direct" ? "Relay" : one.rttMS == nil ? "Direct" : String(item.word.dropFirst("Direct, ".count))
            return item
        } + peers.compactMap { item in
            guard item.part == .away, isAway(item), let one = member[item.id]?[net.id], one.online else { return nil }
            var item = item
            item.word = Self.awayWord(one)
            return item
        }
    }

    /// The cables with a dotted line: to each member that is on, and the way to it.
    func lit(_ items: [HomeItem], in net: Network) -> Set<String> {
        guard net.isOn || net.hasMembers else { return [] }
        let on = items.filter { item in item.id == Thing.thisMac || ([item.id] + item.holds).contains { member[$0]?[net.id]?.online == true } }
        return Set(on.map(\.id) + on.filter { !$0.place.isEmpty }.map { HomeLayout.placeID + $0.place } + ["internet"] + (on.contains { $0.part == .away } ? [Self.away] : []))
    }

    /// `drawn`: the IDs that stand on the map.
    func panel(_ net: Network, _ items: [HomeItem], drawn: Set<String>, now: Date) -> HomePanel {
        let rows = all.map { one -> HomePanel.Row in
            let says = one.isOn ? (one.hasMembers ? HomeWords.many(one.members.count, "device", "devices") : "on") : one.state == "off" ? "off" : one.state == "signed_out" ? "signed out" : one.hasMembers ? "from \(Self.time(one, now: now))" : "not read"
            return HomePanel.Row(id: Self.prefix + one.id, name: one.name, detail: "\(one.title), \(says)", opens: Self.prefix + one.id, isPicked: one.id == net.id)
        }
        let note = switch net.state {
        case "on": net.hasMembers ? "" : "Who is in it cannot be read. macOS only says that it is on."
        case "signed_out": "\(net.title) is signed out on this Mac, so nobody knows who is in it."
        case "off": "It is off, so nobody knows who is in it now."
        default: "\(net.title) gives no answer. " + (net.hasMembers ? "This is from \(Self.time(net, now: now))." : "Nobody knows who is in it.")
        }
        var once = drawn
        let rest = (net.hasMembers ? items + peers : []).compactMap { item in
            member[item.id]?[net.id].flatMap { one in once.insert(item.id).inserted ? HomePanel.Row(id: item.id, name: item.name, value: Self.word(one, now: now), opens: item.id) : nil }
        }
        let ways = all.filter(\.isWayOut).map(\.name), way = !ways.isEmpty ? HostReads.joined(ways) : self.way == "own" ? "Your own internet" : "Not known"
        return HomePanel(HomeItem(id: Self.panelID, name: "Private networks", sign: .any, light: .off, word: ""), text: "Pick one to see who is in it", parts: [
            HomePanel.Part("", list: rows),
            note.isEmpty ? nil : HomePanel.Part(net.name, words: note),
            rest.isEmpty ? nil : HomePanel.Part("Not on the map", list: rest, count: rest.count, limit: 4),
            HomePanel.Part("Way out", list: [HomePanel.Row(id: "way", name: items.first { $0.id == Thing.thisMac }?.name ?? ThisMac.name, value: way)]),
        ].compactMap { $0 })
    }
}
