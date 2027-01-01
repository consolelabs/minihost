import Foundation

/// The closed group "More about this network": what the page Network of before showed and no board has, in its words.
public enum MoreRows {
    public static func group(_ home: ThingsHome, _ network: CLINetworkBlock?, _ devices: CLIDeviceListReport?, _ tailnet: [CLITailnetNode], _ nodes: NodeJobs, reads: HostReads, helper: String? = nil, now: Date) -> NetGroup {
        let mapAt = home.isOld(.map, now) ? home.tracks[.map]?.at : nil
        let devicesAt = reads.isOld(.devices, now: now) ? JobRunFormatting.parseDate(devices?.checkedAt) : nil
        // The nodes of this Mac on Tailscale come from another answer than its peers, so they say their own time when it is the older one.
        let ownAt = reads.readAt(.status, on: .network), pageAt = home.tracks[.map]?.at
        let read = JobRunFormatting.parseDate(ownAt).map { at in pageAt.map { at < $0 } ?? true } == true ? "read \(HumanNaming.dayOrTime(ownAt, now: now))" : ""
        let onlyLooks = reads.onlyLooks // then nothing stands here that this Mac does not have
        let own = reads.status?.hasTailnet == false ? onlyLooks ? [] : [notSetUp("more:own", "This Mac on Tailscale")] : tailnet.map { ownNode($0, isRead: !failed(reads.status?.errors, ["mini-tailnet-doctor"]), read) }.map { reads.isOld(.status, now: now) ? $0.old : $0 }
        var rows = [NetRow]()
        func add(_ title: String, detail: String = "", _ part: [NetRow], old at: Date? = nil) {
            guard !part.isEmpty else { return }
            let first = rows.count
            rows += at == nil ? part : part.map(\.old)
            rows[first].heading = [title, at.map { WaysIn.age($0, now) } ?? detail].filter { !$0.isEmpty }.joined(separator: ", ")
        }
        if let network {
            add("Internet", internet(network, now), old: mapAt)
            if !onlyLooks || !network.mesh.isNotSetUp { add("DNS", [dns(network)], old: mapAt) }
            if network.mesh.state != "blind" { add("Home Wi-Fi mesh, ASUS AiMesh", mesh(network.mesh), old: mapAt) }
            let peers = network.tailscalePeers.isEmpty ? onlyLooks ? [] : [NetRow(id: "more:no-peer", sign: .none, title: "No peer was seen", text: "")] : network.tailscalePeers.map(peer)
            add("Tailscale peers", detail: mapAt.map { WaysIn.age($0, now) } ?? (network.tailscalePeers.isEmpty ? "" : NetPage.count(peers.count, "peer")), own + peers.map { mapAt == nil ? $0 : $0.old })
            let tunnels = network.seenTunnels
            // An empty list also comes from a reader that failed, so it is not "none".
            let none = reads.topology?.hasTunnels == false ? notSetUp("more:no-tunnel", "The tunnels of this Mac") : NetRow(id: "more:no-tunnel", sign: .none, title: "No tunnel was seen on this Mac", text: "")
            add("Cloudflare tunnels", detail: tunnels.isEmpty ? "" : NetPage.count(tunnels.count, "tunnel"), tunnels.isEmpty ? onlyLooks ? [] : [none] : tunnels.map(tunnel), old: mapAt)
        } else {
            add(onlyLooks ? "Internet" : "Internet, DNS, Tailscale and tunnels", own + [WaysIn.notRead("more:map", .none, "The map of the network", home, .map)])
        }
        if !onlyLooks { add("Machines", self.nodes(devices, nodes), old: devicesAt) }
        rows += onlyLooks ? [] : [DeviceCopyCommands.addCommand(helper), DeviceCopyCommands.removeCommand(helper)].map {
            NetRow(id: "more:\($0)", sign: .none, title: $0, text: "Device changes stay CLI-only in this release. Copy a command to run in Terminal", action: .copy($0))
        }
        // A closed group must not hide a trouble. An update is none.
        let needsLook = rows.contains { !$0.id.hasPrefix("more:point:") && [.warn, .bad].contains($0.state?.tone) }
        let lead = NetRow(id: "more", sign: .more, title: onlyLooks ? "The addresses and the speed of this Mac" : "DNS, Tailscale, tunnels and machines", text: onlyLooks ? "Also the speed test" : "Also the speed test, and more about the router", state: needsLook ? .init(word: "Needs a look", tone: .warn) : nil, link: "Show")
        return NetGroup(title: "More about this network", detail: "", rows: [lead], more: rows, isClosed: true)
    }

    private static func notSetUp(_ id: String, _ title: String, _ text: String = "") -> NetRow { NetRow(id: id, sign: .none, title: title, text: text, state: .init(word: NotSetUp.word, tone: .muted)) }

    private static func internet(_ net: CLINetworkBlock, _ now: Date) -> [NetRow] {
        let wan = net.wan, speed = net.speed
        func ms(_ name: String, _ value: Double?) -> String { "\(name) \(value.map { String(format: "%.1f ms", $0) } ?? "not read")" }
        let times = [ms("Gateway RTT", net.latency.gatewayMS), ms("1.1.1.1 RTT", net.latency.cloudflareMS), ms(joined(["DERP", wan.preferredDERP], " "), net.latency.preferredDERPMS)]
        let speeds = [speed.downloadMbps.map { "\(NetPage.number($0)) Mbps down" }, speed.uploadMbps.map { "\(NetPage.number($0)) Mbps up" }].compactMap { $0 }
        let test = speeds.isEmpty ? WaysIn.noSpeed(speed) : joined(speeds)
        // `isp`, `double_nat` and `ont_model` are written in the reader ("fixed" in its `sources`). Nobody read them, so they are not told.
        return [
            NetRow(id: "more:wan", sign: .none, title: wan.publicIP.isEmpty ? "Public address not read" : "Public address \(wan.publicIP)", text: wan.lanIP.isEmpty ? "" : joined(["This Mac", joined([wan.lanInterface, wan.lanIP], " ")])),
            NetRow(id: "more:speed", sign: .none, title: test, text: times.joined(separator: ", "), state: speed.stale && speed.cachedAt != nil ? .init(word: "Measured \(HumanNaming.ago(speed.cachedAt, now: now))", tone: .muted) : nil, action: .speedTest),
        ]
    }

    /// "unreachable" is also the word before anything was asked, and DoT and DNSSEC are only known with the account of the router.
    private static func dns(_ network: CLINetworkBlock) -> NetRow {
        let dns = network.dns, isRead = dns.verdict != "unreachable", isInside = network.mesh.state != "blind"
        let resolvers = dns.localResolvers.isEmpty ? "" : "Local resolvers: \(dns.localResolvers.joined(separator: ", "))"
        if network.mesh.isNotSetUp { return notSetUp("more:dns", "DNS of the router", resolvers) }
        func setting(_ isOn: Bool, _ notRead: Bool?) -> String { notRead == true ? "not read" : isOn ? "on" : "off" }
        let words = dns.verdict.replacingOccurrences(of: "_", with: " "), isOK = dns.verdict == "ok"
        return NetRow(id: "more:dns", sign: .none, title: (isRead ? "Router \(dns.routerIP)" : "DNS of the router") + (isInside ? ", DoT \(setting(dns.dotEnabled, dns.dotNotRead)), DNSSEC \(setting(dns.dnssecEnabled, dns.dnssecNotRead))" : ", DoT and DNSSEC not read"),
                      text: resolvers, state: !isRead ? .init(word: "Not read", tone: .muted) : .init(word: isOK ? "Healthy" : upper(words), tone: isOK ? .ok : .warn))
    }

    private static func mesh(_ mesh: CLIMeshInfo) -> [NetRow] {
        let parts = [
            mesh.cpuPct.map { String(format: "CPU %.1f%%", $0) }, mesh.ramUsedMB.flatMap { used in mesh.ramTotalMB.map { "RAM \(used)/\($0) MB" } }, mesh.uptimeSec.map { "Uptime \($0 / 86400)d" },
            "\(mesh.onlineClientsTotal) devices online, \(mesh.offlineClientsKnown) offline",
        ].compactMap { $0 }
        return [NetRow(id: "more:mesh", sign: .none, title: "\(mesh.mainRouter) (main router)", text: joined(parts), state: .init(word: mesh.state == "ok" ? "Online" : upper(mesh.state), tone: mesh.state == "ok" ? .ok : .warn))]
            + mesh.nodes.map { node in
                let signal = node.rssiDBM.map { joined(["\($0) dBm", node.signalGrade ?? ""], " ") } ?? ""
                return NetRow(id: "more:point:\(node.id)", sign: .none, title: node.alias, text: node.role == "root" ? "Main router" : signal, state: .init(word: node.updatePending ? "Update" : "No update seen", tone: node.updatePending ? .warn : .muted))
            }
    }

    /// A reader that failed still gives false or "ok". Its reason stands in `errors`, and each begins with the name of what failed.
    private static func failed(_ errors: [String]?, _ names: [String]) -> Bool { (errors ?? []).contains { error in names.contains { error.hasPrefix($0) } } }

    private static func ownNode(_ node: CLITailnetNode, isRead: Bool, _ read: String) -> NetRow {
        let routes = isRead || node.acceptRoutes ? "accept-routes=\(node.acceptRoutes)" : ""
        let state: NetRow.State = isRead || node.running ? .init(word: node.running ? "Running" : "Not running", tone: node.running && !node.acceptRoutes ? .ok : .warn) : .init(word: "Not read", tone: .muted)
        return NetRow(id: "more:own:\(node.id)", sign: .none, title: node.name, text: joined(["This Mac", node.ip, routes, read]), state: state)
    }

    private static func peer(_ peer: CLITailscalePeer) -> NetRow {
        let isDirect = peer.path == "direct", state = !peer.online ? ("Offline", NetRow.Tone.muted) : isDirect ? ("Direct", .ok) : ("DERP \(peer.relay)", .info)
        return NetRow(id: "more:peer:\(peer.id)", sign: .none, title: peer.node, text: joined([peer.ip, peer.rttMS.map { String(format: "%.0f ms", $0) } ?? ""]), state: .init(word: state.0, tone: state.1))
    }

    private static func tunnel(_ tunnel: CLITunnelInfo) -> NetRow {
        // The route of the other source is written in the reader, and it counts no restarts.
        let isFound = tunnel.source == "cloudflare-tunnel-run"
        let text = joined((isFound ? tunnel.routes ?? [] : []) + [tunnel.edgeColo ?? "", isFound ? NetPage.count(tunnel.restarts, "restart") : ""])
        return NetRow(id: "more:tunnel:\(tunnel.id)", sign: .none, title: tunnel.name, text: text, state: .init(word: upper(tunnel.state), tone: tunnel.state == "up" ? .ok : .warn))
    }

    private static func nodes(_ report: CLIDeviceListReport?, _ nodes: NodeJobs) -> [NetRow] {
        func others(_ list: [FleetNode], _ word: String? = nil) -> [NetRow] {
            list.map { node in
                let tone: NetRow.Tone = word != nil ? .muted : node.kind == .down ? .bad : node.kind == .warn ? .warn : node.isUp ? .ok : .muted
                return NetRow(id: "more:node:\(node.id)", sign: .none, title: node.name, text: node.networkText(pool: report?.devices.first { $0.id == node.id }?.runnerpoolState), state: .init(word: word ?? node.stateWord, tone: tone))
            }
        }
        let apart = others(nodes.others.filter { $0.access == .liveness }, "No path used")
        guard let report else { return [NetRow(id: "more:devices", sign: .none, title: "The list of machines", text: "", state: .init(word: "Not read yet", tone: .muted))] + apart }
        let isApart = !report.isolationRules.contains(where: \.isBroken)
        // The check looks at these two. What one of them saw stays true when the other one failed.
        let isChecked = !isApart || !report.isolationRules.contains(where: \.isUnread) && !failed(report.errors, ["tailscale brew", "netstat"])
        let isolation = NetRow(id: "more:isolation", sign: .none, title: "Isolation of the machines", text: "", state: !isChecked ? .init(word: "Not read", tone: .muted) : .init(word: isApart ? "Kept apart" : "Isolation violation", tone: isApart ? .ok : .bad))
        // Without a rule nothing was checked.
        return (report.isolationRules.isEmpty ? [] : [isolation]) + report.devices.flatMap { device -> [NetRow] in
            if nodes.hasOthers, device.primaryHost {
                let tone: NetRow.Tone = nodes.miniWord == "Up" ? .ok : nodes.miniWord == "Old" ? .warn : .muted
                return [NetRow(id: "more:node:\(device.id)", sign: .none, title: JobNode.mini.name, text: joined(["This Mac", device.sshAlias, device.tailscaleIP]), state: .init(word: nodes.miniWord, tone: tone))]
            }
            if let node = nodes.others.first(where: { $0.id == device.id }) { return node.access == .liveness ? [] : others([node]) }
            let pool = device.runnerpoolState.flatMap { $0.isEmpty ? nil : "pool: \($0)" } ?? "", isOnline = device.online ?? false
            return [NetRow(id: "more:node:\(device.id)", sign: .none, title: device.id, text: joined([device.role, device.sshAlias, device.tailscaleIP, pool]), state: .init(word: isOnline ? "Online" : device.isUnread ? "Not read" : upper(device.state), tone: isOnline ? .ok : .muted))]
        } + apart
    }

    private static func upper(_ text: String) -> String { text.prefix(1).uppercased() + text.dropFirst() }
    private static func joined(_ parts: [String], _ by: String = ", ") -> String { parts.filter { !$0.isEmpty }.joined(separator: by) }
}
