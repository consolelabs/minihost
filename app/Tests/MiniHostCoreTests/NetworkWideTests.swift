import Foundation
@testable import MiniHostCore
import XCTest

/// The words, rows and order of the Network page and of "Ports on this Mac", from the made-up home of Noa.
final class NetworkWideTests: UTCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")

    private func map(_ change: (String) -> String = { $0 }) throws -> CLITopologyReport {
        let state = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("states/network-cert.json"))) as? [String: Any])
        var whole = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("topology.json"))) as? [String: Any])
        try whole.merge(XCTUnwrap(state["topology"] as? [String: Any])) { $1 }
        let text = String(decoding: try JSONSerialization.data(withJSONObject: whole, options: [.sortedKeys]), as: UTF8.self)
        return try JSONDecoder().decode(CLITopologyReport.self, from: Data(change(text).utf8))
    }

    private func home(_ file: String? = "ports.certificate", map: CLITopologyReport? = nil, track: ReadTrack? = nil, _ change: (String) -> String = { $0 }) throws -> ThingsHome {
        var home = ThingsHome()
        for (part, name) in [(HomePart.ports, file), (.found, "found")] {
            guard let name else { continue }
            let text = change(try String(contentsOf: folder.appendingPathComponent("noa/\(name).json"), encoding: .utf8))
            home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: part, now: now)
        }
        return WaysIn.home(home, map: map, track: track, readEvery: 60)
    }

    private func network(_ home: ThingsHome, _ map: CLITopologyReport?, asked: Bool = true, at time: Date? = nil) -> NetPage { WaysIn.page(home, map: map, asked: asked, mac: "Mac mini", now: time ?? now) }
    private func clock(_ minutes: Double = 0) -> String { HumanNaming.clock(now - minutes * 60) }
    private func lines(_ group: NetGroup) -> [String] { group.rows.map { [$0.title, $0.text, $0.state?.word, $0.help?.button, $0.link].compactMap { $0 }.joined(separator: " | ") } }

    func testTheBoardOfTheCertificate() throws {
        let map = try map(), page = network(try home(map: map), map)
        XCTAssertEqual(page.subtitle, "Seen from Studio mini, checked \(clock())")
        XCTAssertNil(page.line)
        XCTAssertEqual(page.groups.map(\.title), ["Internet", "Ways in from the internet", "Open to your home", "Router and Wi-Fi"])
        XCTAssertEqual(page.groups.map(\.detail), ["", "2 sites. The ring counts the days of a certificate", "1 port", "21 devices"])
        XCTAssertEqual(lines(page.groups[0]), ["Your provider answers | 29 ms, 940 Mbps down, measured \(clock(5)) | Up"])
        XCTAssertEqual(lines(page.groups[1]), [
            "photos.noa.home | The certificate ends about 6 January | Show How to Fix",
            "wiki.noa.home | A guess: nobody has tried it from outside yet | Try It",
        ])
        XCTAssertEqual(lines(page.groups[2]), [
            "Port 11434, Ollama | A guess: everyone at home can use it. The router was not asked | Home only",
            "All ports of this Mac | Also those that only this Mac can use | Show",
            "All addresses | Also those that only the home or the VPN can use | Show",
        ])
        XCTAssertEqual(lines(page.groups[3]), ["Router | Main router | 12 devices", "Upstairs | -58 dBm to the router | 9 devices"])
        XCTAssertEqual(page.groups[3].rows.map(\.bars), [nil, 3], "nobody read a signal of the router itself")
    }

    func testTheRingAt14And7And0Days() throws {
        func first(_ days: String, _ look: String? = "") throws -> NetRow {
            let page = try network(home {
                let text = $0.replacingOccurrences(of: #""name":"days_left","value":14"#, with: #""name":"days_left","value":"# + days).replacingOccurrences(of: "ends in 14 days", with: look ?? "")
                return look == nil ? text.replacingOccurrences(of: #""look":"The cert"#, with: #""x":"The cert"#) : text
            }, nil)
            return try XCTUnwrap(page.groups[1].rows.first { $0.title == "photos.noa.home" })
        }
        XCTAssertEqual(try first("14").sign, .ring(days: 14, part: 14.0 / 90, isLow: true))
        XCTAssertEqual(try first("7").sign, .ring(days: 7, part: 7.0 / 90, isLow: true))
        XCTAssertEqual(try first("0", "ends in less than 2 days").text, "The certificate ends in less than 2 days")
        XCTAssertEqual(try first("0", "has ended").text, "The certificate has ended")
        XCTAssertEqual(try first("-3", "has ended").sign, .ring(days: 0, part: 0, isLow: true))
        XCTAssertEqual(try first("200", nil).sign, .ring(days: 200, part: 1, isLow: false))
        XCTAssertEqual(try first("5", nil).help?.button, "Try It", "a certificate that lives only a few days is no trouble")
        let unknown = try first("null", nil)
        XCTAssertEqual(unknown.sign, .unknown, "days that nobody read give no ring")
        XCTAssertFalse(unknown.spoken.contains("day"))
    }

    func testOnlyAPlainNameGoesIntoACopiedLine() throws {
        let fix = try XCTUnwrap(network(home(), nil).groups[1].rows[0].help)
        XCTAssertEqual(fix.copy, "echo | openssl s_client -connect 127.0.0.1:443 -servername photos.noa.home 2>/dev/null | openssl x509 -noout -dates")
        let bad = try network(home { $0.replacingOccurrences(of: ".noa.home", with: "$(x).home") }, nil).groups[1].rows
        XCTAssertNil(bad[0].help?.copy)
        XCTAssertNil(bad[1].help)
    }

    func testAWeakPointStandsFirstAndHasNoGuessedLink() throws {
        let weak = try map { $0.replacingOccurrences(of: #""signal_grade":"good""#, with: #""signal_grade":"weak""#) }
        XCTAssertEqual(network(try home("ports", map: weak), weak).groups.map(\.title), ["Internet", "Router and Wi-Fi", "Ways in from the internet", "Open to your home"])
        let both = network(try home(map: weak), weak)
        XCTAssertEqual(both.groups[1].title, "Ways in from the internet", "a certificate has a date")
        XCTAssertEqual(both.groups[3].rows[1].state, .init(word: "Weak signal", tone: .warn))
        XCTAssertEqual(both.groups[3].rows[1].bars, 1)
        let wired = try map { $0.replacingOccurrences(of: "5G wireless", with: "wired").replacingOccurrences(of: #""signal_grade":"good""#, with: #""signal_grade":"weak""#) }
        let row = network(try home(map: wired), wired).groups[3].rows[1]
        XCTAssertEqual([row.text, row.state?.word], ["By cable to the router", "9 devices"])
        XCTAssertNil(row.bars)
        let away = try map { $0.replacingOccurrences(of: #""online":true"#, with: #""online":false"#) }
        XCTAssertEqual(network(try home(map: away), away).groups[3].rows[1].state?.word, "No answer")
    }

    func testWithoutItsAccountTheRouterHasNoNumbers() throws {
        let blind = try map { $0.replacingOccurrences(of: #""state":"ok""#, with: #""state":"blind""#) }
        let group = network(try home(map: blind), blind).groups[3]
        XCTAssertEqual([group.detail] + lines(group), ["", "Router | Mini Host sees the router, not what is behind it. | Not connected"])
        for (reason, row) in [("asus_mesh returned no nodes", "Router |  | Not read"), ("asus-mesh: could not read op://example/Router/username: ", "Router | Mini Host sees the router, not what is behind it. | Not connected"), ("not set up on this host", "Router |  | Not set up")] {
            let failed = try map { $0.replacingOccurrences(of: #""state":"ok""#, with: #""state":"blind","reason":"\#(reason)""#) }
            XCTAssertEqual(lines(network(try home(map: failed), failed).groups[3]), [row], reason)
        }
    }

    func testTheDelayAndTheSpeedKeepTheirOwnTime() throws {
        func text(_ change: (String) -> String) throws -> String { let map = try map(change); return network(try home(map: map), map).groups[0].rows[0].text }
        XCTAssertEqual(try text { $0.replacingOccurrences(of: #""cached_at":"2026-12-23T07:45"#, with: #""cached_at":"2026-12-23T07:20"#) }, "29 ms, measured \(clock(5)). 940 Mbps down, measured \(clock(30))")
        XCTAssertEqual(try text { $0.replacingOccurrences(of: "cloudflare_1", with: "x") }, "940 Mbps down, measured \(clock(5))")
        XCTAssertEqual(try text { $0.replacingOccurrences(of: "download_mbps", with: "x").replacingOccurrences(of: "cloudflare_1", with: "x") }, "The delay and the speed were not measured")
    }

    func testTheStatesOfThePage() throws {
        let map = try map(), timedOut = CLIError("x", exitCode: 124, kind: .timedOut)
        XCTAssertEqual(network(WaysIn.home(ThingsHome(), map: nil, track: nil, readEvery: 60), nil, asked: false).cover, .invite)
        XCTAssertEqual(network(WaysIn.home(ThingsHome(), map: nil, track: ReadTrack(error: CLIError("x", kind: .missing)), readEvery: 60), nil).cover, .noHelper)
        let none = network(WaysIn.home(ThingsHome(), map: nil, track: ReadTrack(error: timedOut), readEvery: 60), nil)
        XCTAssertEqual(none.line, .init(lead: "Nothing was read.", text: "The latest check timed out.", button: .tryAgain))
        XCTAssertEqual(none.groups.flatMap(\.rows).map(\.state?.word), ["Not read", "Not read", nil, nil, "Not read"])
        var scan = WaysIn.home(ThingsHome(), map: nil, track: nil, readEvery: 60)
        scan.want([.ports])
        XCTAssertEqual(network(scan, nil).line?.button, .stop)
        XCTAssertEqual(network(scan, nil).groups[1].rows[0].state?.word, "Looking...")

        let old = network(try home(map: map), map, at: now + 3 * 3600)
        XCTAssertEqual(old.subtitle, "All of this is from \(clock()), 3 hours old")
        XCTAssertEqual(old.line?.button, .lookAgain)
        XCTAssertEqual(old.groups[2].rows.suffix(2).map(\.opens), [.ports, .routes], "an old row still opens its page")
        for row in old.groups.flatMap(\.rows) {
            XCTAssertTrue(row.isPale && row.bars == nil && row.help == nil && row.state?.tone != .ok && row.state?.tone != .warn, row.title)
            if case .ring(let days, _, _) = row.sign { XCTAssertNil(days) }
        }
        let failed = network(try home(map: map, track: ReadTrack(hasValue: true, error: timedOut)), map)
        XCTAssertEqual(failed.line, .init(lead: "Mini Host could not read the internet and the router.", text: "The latest check timed out.", button: .tryAgain))
        XCTAssertEqual(failed.groups.map { $0.rows[0].isPale }, [true, false, false, true])
        XCTAssertEqual(failed.groups[0].detail, "From \(clock()), just now")
        let unread = network(WaysIn.home(ThingsHome(), map: map, track: nil, readEvery: 60), map, asked: false)
        XCTAssertEqual(unread.line, .init(lead: "Mini Host has not read the ports of this Mac yet.", text: "", button: .lookAround))
    }

    func testTheClosedGroupKeepsWhatThePageOfBeforeShows() throws {
        func read<T: Decodable>(_ text: String) throws -> T { try JSONDecoder().decode(T.self, from: Data(text.utf8)) }
        let state = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("states/network-more.json"))) as? [String: Any])
        func part(_ key: String, _ base: String) throws -> Data {
            let whole = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(base))) as? [String: Any])
            return try JSONSerialization.data(withJSONObject: whole.merging(XCTUnwrap(state[key] as? [String: Any])) { $1 })
        }
        let map = try JSONDecoder().decode(CLITopologyReport.self, from: part("topology", "topology.json")), status = try JSONDecoder().decode(CLIStatusSnapshot.self, from: part("status", "status.json"))
        let devices = try JSONDecoder().decode(CLIDeviceListReport.self, from: part("devices", "device-list.json"))
        func more(_ map: CLITopologyReport?, _ devices: CLIDeviceListReport?, at time: Date) throws -> NetGroup {
            let reads = HostReads(status: status, topology: map, devices: devices, plan: nil, doctor: nil, errors: [:]), things = try home(map: map)
            let page = WaysIn.page(things, map: map, asked: true, mac: "x", more: MoreRows.group(things, map?.network, devices, status.tailnet, NodeJobs(status, nil, now: time), reads: reads, now: time), now: time)
            return try XCTUnwrap(page.groups.last)
        }
        let group = try more(map, devices, at: now)
        XCTAssertEqual([group.title] + lines(group), ["More about this network", "DNS, Tailscale, tunnels and machines | Also the speed test, and more about the router | Show"])
        XCTAssertEqual(group.more.compactMap(\.heading), ["Internet", "DNS", "Home Wi-Fi mesh, ASUS AiMesh", "Tailscale peers, 2 peers", "Cloudflare tunnels, 1 tunnel", "Machines"])
        XCTAssertEqual(group.more.map { [$0.title, $0.text, $0.state?.word].compactMap { $0 }.joined(separator: " | ") }, [
            "Public address 203.0.113.7 | This Mac, en0 192.0.2.10", "940 Mbps down, 880 Mbps up | Gateway RTT 2.1 ms, 1.1.1.1 RTT 29.2 ms, DERP tok not read",
            "Router 192.0.2.1, DoT on, DNSSEC off | Local resolvers: 192.0.2.1 | Healthy",
            "Router (main router) | CPU 4.0%, RAM 210/512 MB, Uptime 12d, 21 devices online, 3 offline | Online", "Router | Main router | No update seen", "Upstairs | -58 dBm good | No update seen",
            "studio-mini | This Mac, 192.0.2.10, accept-routes=false | Running", "noa-macbook | 192.0.2.21, 11 ms | Direct", "osaka-box | 192.0.2.22 | DERP tok",
            "home | wiki.noa.home, kix01, 0 restarts | Up",
            "studio-mini | host, studio, 192.0.2.10 | Online", "osaka-box | client, osaka, 192.0.2.22 | Joined",
            "\(DeviceCopyCommands.addCommand(nil)) | Device changes stay CLI-only in this release. Copy a command to run in Terminal", "\(DeviceCopyCommands.removeCommand(nil)) | Device changes stay CLI-only in this release. Copy a command to run in Terminal",
        ])
        XCTAssertEqual(group.more.compactMap(\.action), [.speedTest, .copy(DeviceCopyCommands.addCommand(nil)), .copy(DeviceCopyCommands.removeCommand(nil))])
        XCTAssertEqual(Set(group.more.map(\.id)).count, group.more.count)
        let down: CLITopologyReport = try read(String(decoding: JSONEncoder().encode(map), as: UTF8.self).replacingOccurrences(of: #""state":"up""#, with: #""state":"down""#))
        XCTAssertEqual(try more(down, devices, at: now).rows[0].state?.word, "Needs a look", "a closed group hides no trouble")
        let old = try more(map, devices, at: now + 3 * 3600)
        XCTAssertEqual(old.more[0].heading, "Internet, from \(clock()), 3 hours old")
        XCTAssertTrue(old.more.dropLast(2).allSatisfy(\.isPale))
        XCTAssertNil(old.rows[0].state)
        let late: CLITopologyReport = try read(String(decoding: JSONEncoder().encode(map), as: UTF8.self).replacingOccurrences(of: #""stale":false"#, with: #""stale":true"#).replacingOccurrences(of: #""cached_at":"2026-12-23T07:45:00Z""#, with: #""cached_at":"2026-12-20T07:45:00Z""#))
        XCTAssertEqual(try more(late, devices, at: now).more[1].state, .init(word: "Measured 3 days ago", tone: .muted), "gray: an old speed test is no problem")
        XCTAssertEqual(try more(nil, nil, at: now).more.compactMap(\.state?.word), ["Running", "Not read", "Not read yet"])
    }

    func testAFileThatCouldNotBeReadIsNoEmptyList() throws {
        let gaps = #""gaps":[{"what":"the Caddyfile","why":"This user may not read it."},{"what":"some ports of this user","why":"It did not answer in time."}]}"#
        let bare = #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"ports","ok":true}],"things":[],"#
        let page = network(try home { $0.contains("found") ? $0 : bare + gaps }, nil)
        XCTAssertEqual(lines(page.groups[1]), ["The ports of this Mac were not read | Not read: the tunnels, all sites, what the router lets in", "The Caddyfile | This user may not read it. | Not read"])
        let ports = PortRows.page(try home { $0.contains("found") ? $0 : bare + gaps }, asked: true, now: now)
        XCTAssertNil(ports.none)
        XCTAssertEqual(ports.subtitle, "Not read. Looked at \(clock())")
        XCTAssertEqual(lines(ports.groups[0]).first, "Some ports of your user | It did not answer in time.")
        let none = PortRows.page(try home { $0.contains("found") ? $0 : bare + #""gaps":[]}"# }, asked: true, now: now)
        XCTAssertEqual([none.subtitle, none.none], ["No open port found. Looked at \(clock())", "Of all programs of your user, none listens. Looked at \(clock())."])
        XCTAssertNotNil(none.note)
    }

    func testThePortsOfThisMac() throws {
        let page = PortRows.page(try home("ports"), asked: true, now: now)
        XCTAssertEqual(page.subtitle, "4 open ports. Looked at \(clock())")
        XCTAssertEqual(page.groups.map(\.title), ["Open to your home", "Only this Mac", "What Mini Host could not see"])
        XCTAssertEqual(lines(page.groups[0]), ["Caddy | One site: photos.noa.home. A guess: the internet can reach it", "Ollama | A guess: everyone at home can use it"])
        XCTAssertEqual(page.groups[1].rows.map(\.port), [2342, 5432])
        XCTAssertEqual(lines(page.groups[2])[0], "Ports of the system and of other users | macOS shows them only to the administrator | Look with Your Password...")
        XCTAssertNil(page.note)
        // Many of them stand behind Show, a VPN is a group of its own, and a word that this app does not know is not "this Mac".
        let port = { (n: Int, reach: String) in #"{"id":"port:\#(n):x","kind":"port","name":"x","facts":[{"name":"port","value":\#(n),"sure":"read","source":"lsof","at":"2026-12-23T07:50:00Z","max_age_ns":0},{"name":"reach","value":"\#(reach)","sure":"read","source":"lsof","at":"2026-12-23T07:50:00Z","max_age_ns":0}]},"# }
        let more = port(1, "this_mac") + port(2, "this_mac") + port(3, "tailnet") + port(4, "moon")
        let many = PortRows.page(try home("ports") { $0.contains("lsof") ? $0.replacingOccurrences(of: #""things":["#, with: #""things":["# + more) : $0 }, asked: true, now: now)
        XCTAssertEqual(many.groups.map(\.title), ["Open to your home", "Open to your VPN", "Only this Mac", "Not known who can use it", "What Mini Host could not see"])
        XCTAssertEqual([many.groups[2].rows.map(\.port), many.groups[2].more.map(\.port)], [[2342], [1, 2, 5432]])
    }

    // MARK: - the review of 60c1f4c17

    /// What the readers answer when a command of theirs failed: false, "ok" and "down", with the reason in `errors`.
    private func closed(_ error: String?, node: String = #""running":false,"accept_routes":false"#, rule: String = "ok", _ change: (String) -> String = { $0 }) throws -> NetGroup {
        func part<T: Decodable>(_ base: String, _ other: String) throws -> T {
            let whole = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(base))) as? [String: Any])
            let more = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(other.utf8)) as? [String: Any])
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole.merging(more) { $1 }))
        }
        let errors = error.map { "\"\($0)\"" } ?? "", map = try map(change)
        let status: CLIStatusSnapshot = try part("status.json", #"{"checked_at":"2026-12-23T07:50:00Z","errors":[\#(errors)],"tailnet":[{"name":"studio-mini","ip":"192.0.2.10","interface":"",\#(node)}]}"#)
        let devices: CLIDeviceListReport = try part("device-list.json", #"{"checked_at":"2026-12-23T07:50:00Z","errors":[\#(errors)],"devices":[],"isolation_rules":[{"from":"a","to":"b","expected":"absent","status":"\#(rule)"}]}"#)
        let reads = HostReads(status: status, topology: map, devices: devices, plan: nil, doctor: nil, errors: [:])
        return MoreRows.group(try home(map: map), map.network, devices, status.tailnet, NodeJobs(nil, nil, now: now), reads: reads, now: now)
    }
    private func line(_ group: NetGroup, _ title: String) -> String? {
        group.more.first { $0.title == title }.map { [$0.title, $0.text, $0.state?.word].compactMap { $0 }.joined(separator: " | ") }
    }

    func testANodeThatWasNotReadIsNotStopped() throws {
        let failed = try closed("mini-tailnet-doctor probe failed")
        XCTAssertEqual(line(failed, "studio-mini"), "studio-mini | This Mac, 192.0.2.10 | Not read")
        XCTAssertNil(failed.rows[0].state, "nothing that was read needs a look")
        let stopped = try closed(nil)
        XCTAssertEqual(line(stopped, "studio-mini"), "studio-mini | This Mac, 192.0.2.10, accept-routes=false | Not running")
        XCTAssertEqual(stopped.rows[0].state?.word, "Needs a look")
        // It was cut short after it saw these.
        XCTAssertEqual(line(try closed("mini-tailnet-doctor probe failed", node: #""running":true,"accept_routes":true"#), "studio-mini"), "studio-mini | This Mac, 192.0.2.10, accept-routes=true | Running")
    }

    func testIsolationThatWasNotCheckedIsNotRead() throws {
        for error in ["tailscale brew status failed: x", "netstat probe failed: x"] {
            XCTAssertEqual(line(try closed(error), "Isolation of the machines"), "Isolation of the machines |  | Not read", error)
            XCTAssertEqual(line(try closed(error, rule: "violated"), "Isolation of the machines"), "Isolation of the machines |  | Isolation violation", "what one of them saw stays")
        }
        // The check does not ask the app of Tailscale.
        for error in [nil, "tailscale app status failed: x"] { XCTAssertEqual(line(try closed(error), "Isolation of the machines"), "Isolation of the machines |  | Kept apart") }
    }

    /// Nobody read it: no alarm, no "Kept apart" and no "Joined". The menu names it among what was not read.
    func testAMachineAndARuleThatWereNotReadSayNotRead() throws {
        func report(_ online: String, _ rule: String) throws -> CLIDeviceListReport {
            func read<T: Decodable>(_ text: String) throws -> T { try JSONDecoder().decode(T.self, from: Data(text.utf8)) }
            let device = #"{"id":"far-box","role":"client","roles":[],"state":"joined","tailnet":"","tailscale_name":"","tailscale_ip":"","ssh_alias":"","ssh_user":"","primary_host":false,"expected_services":[]\#(online)}"#
            return try read(#"{"schema_version":2,"checked_at":"2026-12-23T07:50:00Z","errors":[],"devices":[\#(device)],"isolation_rules":[{"from":"a","to":"b","expected":"absent","status":"\#(rule)"}]}"#)
        }
        for (online, rule, word, apart, title) in [
            ("", "not_read", "Not read", "Not read", nil), (#","online":false"#, "ok", "Joined", "Kept apart", "far-box is offline"),
            (#","online":true"#, "violated", "Online", "Isolation violation", "Two machines can reach each other"), (#","online":true"#, "ok", "Online", "Kept apart", nil),
        ] as [(String, String, String, String, String?)] {
            let devices = try report(online, rule), map = try map(), reads = HostReads(status: nil, topology: map, devices: devices)
            let group = MoreRows.group(try home(map: map), map.network, devices, [], NodeJobs(nil, nil, now: now), reads: reads, now: now)
            XCTAssertEqual(group.more.first { $0.title == "far-box" }?.state?.word, word)
            XCTAssertEqual(group.more.first { $0.title == "Isolation of the machines" }?.state?.word, apart)
            XCTAssertEqual(NetworkAttentionSummary.evaluate(topology: nil, devices: devices, status: nil, now: now).issues.first?.title, title)
            XCTAssertEqual(devices.isPartUnread, word == "Not read")
        }
    }

    func testOnlyTunnelsThatWereSeenCount() throws {
        func tunnels(_ list: String) throws -> [String] {
            let group = try closed(nil) { $0.replacingOccurrences(of: #""tunnels":[]"#, with: "\"tunnels\":[\(list)]") }
            return group.more.filter { $0.id.contains("tunnel") }.map { [$0.heading, $0.title, $0.text, $0.state?.word].compactMap { $0 }.joined(separator: " | ") }
        }
        let fixed = { (state: String) in #"{"name":"t","job":"j","subjob":"s","state":"\#(state)","restarts":0,"routes":["fixed.example"],"source":"other","mode":"live"}"# }
        let found = #"{"name":"home","job":"j","subjob":"h","state":"down","restarts":2,"routes":[],"source":"cloudflare-tunnel-run","mode":"live"}"#
        XCTAssertEqual(try tunnels(fixed("down")), ["Cloudflare tunnels | No tunnel was seen on this Mac | "])
        XCTAssertEqual(try tunnels(fixed("down") + "," + found), ["Cloudflare tunnels, 1 tunnel | home | 2 restarts | Down"])
        XCTAssertEqual(try tunnels(fixed("up")), ["Cloudflare tunnels, 1 tunnel | t |  | Up"], "its route is written in the reader")
    }

    func testAnyDelayIsAnAnswerOfTheInternet() throws {
        let map = try map { $0.replacingOccurrences(of: #""state":"up""#, with: #""state":"down""#).replacingOccurrences(of: "cloudflare_1", with: "x").replacingOccurrences(of: #""latency":{"#, with: #""latency":{"preferred_derp_ms":35,"#) }
        let row = network(try home(map: map), map).groups[0].rows[0]
        XCTAssertEqual(row.state?.word, "Not read")
        XCTAssertTrue(row.text.hasPrefix("35 ms to a relay of Tailscale, "), "what was measured is said: \(row.text)")
        XCTAssertEqual(network(try home(map: map), map).groups.flatMap(\.rows).filter { $0.sign == .none }.map(\.id), [], "the column of signs has no hole")
    }

    // MARK: - the review of 42097f949

    private func more(_ map: CLITopologyReport, _ devices: CLIDeviceListReport? = nil) throws -> [String] {
        let reads = HostReads(status: nil, topology: map, devices: devices, plan: nil, doctor: nil, errors: [:])
        return MoreRows.group(try home(map: map), map.network, devices, [], NodeJobs(nil, nil, now: now), reads: reads, now: now).more.map { [$0.title, $0.text, $0.state?.word].compactMap { $0 }.joined(separator: " | ") }
    }
    private func bare(_ gaps: String = "", _ things: String = "") throws -> ThingsHome {
        try home { $0.contains("found") ? $0 : #"{"schema_version":1,"at":"2026-12-23T07:50:00Z","readers":[{"reader":"ports","ok":true}],"things":["# + things + #"],"gaps":["# + gaps + "]}" }
    }
    private let cut = #"{"what":"some ports of this user","why":"It did not answer in time."}"#
    private func site(_ name: String) -> String { #"{"id":"site:x","kind":"site","name":"\#(name)","facts":[]}"# }

    func testNotReadIsNotNoneFound() throws {
        XCTAssertNil(PortRows.page(try bare(cut), asked: true, now: now).note, "lsof did not answer")
        XCTAssertNil(PortRows.page(try bare(), asked: true, now: now + 3 * 3600).note, "an old empty answer has no card")
        XCTAssertNotNil(PortRows.page(try bare(), asked: true, now: now).note)
    }

    func testARouterThatWasNotAskedIsNotRead() throws {
        let map = try map { $0.replacingOccurrences(of: #""state":"ok""#, with: #""state":"blind""#).replacingOccurrences(of: "gateway_ms", with: "x") }
        XCTAssertEqual(lines(network(try home(map: map), map).groups[3]), ["Router |  | Not read"])
    }

    func testTheInternetAnswersWhenItGaveADelay() throws {
        let down = { (text: String) in text.replacingOccurrences(of: #""state":"up""#, with: #""state":"down""#) }
        let answers = try map(down), silent = try map { down($0).replacingOccurrences(of: "cloudflare_1", with: "x") }
        XCTAssertEqual(lines(network(try home(map: answers), answers).groups[0]), ["The internet answers, but the public address was not read | 29 ms, 940 Mbps down, measured \(clock(5)) | Not read"])
        XCTAssertTrue(lines(network(try home(map: silent), silent).groups[0])[0].hasPrefix("Nothing on the internet answers this Mac"))
    }

    func testWhatWasNotReadIsNamedBesideTheSites() throws {
        let page = network(try bare(cut + #",{"what":"the certificate of x.home","why":"This Mac did not give a certificate for the name."}"#, site("x.home")), nil)
        XCTAssertEqual(lines(page.groups[1]).dropFirst(), ["Some ports of this user | It did not answer in time. | Not read", "The certificate of x.home | This Mac did not give a certificate for the name. | Not read"])
        let open = #"{"id":"port:9","kind":"port","name":"x","facts":[{"name":"port","value":9,"sure":"read","source":"lsof","at":"2026-12-23T07:50:00Z","max_age_ns":0},{"name":"reach","value":"internet","sure":"guess","source":"lsof","at":"2026-12-23T07:50:00Z","max_age_ns":0}]}"#
        XCTAssertEqual(lines(network(try bare("", open), nil).groups[1])[0], "Port 9, X | A guess: the internet can reach it | Open")
        let late = try home { $0.replacingOccurrences(of: #""name":"days_left","value":14"#, with: #""at":"x","name":"days_left","value":14"#).replacingOccurrences(of: #"(?<="value":14,)(.*?)"at":"[^"]*""#, with: "$1\"y\":0", options: .regularExpression) }
        XCTAssertFalse(lines(network(late, nil).groups[1])[0].contains("less than 2 days"))
    }

    func testSmallAndMissingNumbersStayHonest() throws {
        func text(_ change: (String) -> String) throws -> String { let map = try map(change); return network(try home(map: map), map).groups[0].rows[0].text }
        XCTAssertEqual(try text { $0.replacingOccurrences(of: #""download_mbps":940"#, with: #""download_mbps":0.4"#) }, "29 ms, 0.4 Mbps down, measured \(clock(5))")
        XCTAssertEqual(try text { $0.replacingOccurrences(of: "download_mbps", with: "x") }, "29 ms, measured \(clock(5)). The speed test gave no number")
        XCTAssertEqual(try text { $0.replacingOccurrences(of: "download_mbps", with: "x").replacingOccurrences(of: "cached_at", with: "y") }, "29 ms, measured \(clock(5)). No speed test yet")
        let empty = try map { $0.replacingOccurrences(of: #""nodes":[{"#, with: #""nodes":[],"x":[{"#) }
        XCTAssertEqual(network(try home(map: empty), empty).groups[3].detail, "")
    }

    /// The reader has the provider, the double NAT and the modem written in it, and says "off" of a router that it could not log in to.
    func testTheClosedGroupTellsOnlyWhatWasRead() throws {
        let all = try more(map { $0.replacingOccurrences(of: #""isp":"""#, with: #""isp":"Fixed Telecom""#).replacingOccurrences(of: #""double_nat":false"#, with: #""double_nat":true"#).replacingOccurrences(of: #""ont_model":"""#, with: #""ont_model":"Fixed box""#) })
        XCTAssertFalse(all.contains { $0.contains("Fixed") || $0.contains("NAT") }, "nobody read these")
        XCTAssertTrue(all.contains("No tunnel was seen on this Mac | "))
        let blind = try more(map { $0.replacingOccurrences(of: #""state":"ok""#, with: #""state":"blind""#).replacingOccurrences(of: #""verdict":"ok""#, with: #""verdict":"unreachable""#) })
        XCTAssertTrue(blind.contains("DNS of the router, DoT and DNSSEC not read |  | Not read"), "\(blind)")
        let none = try more(map { $0.replacingOccurrences(of: #""state":"ok""#, with: #""state":"blind","reason":"not set up on this host""#).replacingOccurrences(of: #""verdict":"ok""#, with: #""verdict":"unreachable""#) })
        XCTAssertTrue(none.contains("DNS of the router |  | Not set up"), "\(none)")
        let bare = try map { $0.replacingOccurrences(of: #""schema_version":1"#, with: #""not_set_up":["tunnel"],"schema_version":1"#) }
        XCTAssertFalse(bare.hasTunnels)
        let quiet: CLIStatusSnapshot = try JSONDecoder().decode(CLIStatusSnapshot.self, from: Data(#"{"schema_version":1,"checked_at":"2026-12-23T07:50:00Z","host":"mini","status":"green","core_count":8,"metrics":{"load1":1,"load5":1,"load15":1,"swap_used_mb":0,"swap_total_mb":0},"checks":{"passes":[],"failures":[]},"disks":[],"tailnet":[],"groups":[],"pending_scripts":[],"errors":[],"not_set_up":["tailnet"]}"#.utf8))
        let rows = MoreRows.group(try home(map: bare), bare.network, nil, [], NodeJobs(nil, nil, now: now), reads: HostReads(status: quiet, topology: bare), now: now).more
        XCTAssertEqual(rows.filter { $0.state?.word == "Not set up" }.map(\.title), ["This Mac on Tailscale", "The tunnels of this Mac"])
        let half = try more(map { $0.replacingOccurrences(of: #""dot_enabled":"#, with: #""dot_not_read":true,"dot_enabled":"#) })
        XCTAssertTrue(half.contains { $0.contains(", DoT not read, DNSSEC o") }, "an empty setting is not off: \(half)")
        let list = Data(#"{"schema_version":2,"checked_at":"2026-12-23T07:50:00Z","devices":[],"isolation_rules":[],"errors":[]}"#.utf8)
        XCTAssertFalse(try more(map(), JSONDecoder().decode(CLIDeviceListReport.self, from: list)).contains { $0.contains("isolated") }, "no rule was checked")
    }

    func testTheTextOfOthersIsClean() throws {
        let long = String(repeating: "x", count: 5000)
        let rows = network(try bare("", site(#"a\u001b[2J\u202eb\u200f\u2028c"# + long)), nil).groups[1].rows
        XCTAssertTrue(rows[0].title.hasPrefix("a[2Jb c"), rows[0].title.prefix(9).description)
        XCTAssertLessThan(rows[0].title.count + rows[0].text.count, 700)
        XCTAssertNil(network(try bare("", site(#"a.home\n"#)), nil).groups[1].rows[0].help, "a line break ends a line in Terminal")
        XCTAssertNil(network(try bare("", site(long)), nil).groups[1].rows[0].help)
        let twins = try map { $0.replacingOccurrences(of: #""alias":"Upstairs""#, with: #""alias":"Router""#).replacingOccurrences(of: #""role":"node""#, with: #""role":"root""#) }
        XCTAssertEqual(Set(network(try home(map: twins), twins).groups[3].rows.map(\.id)).count, 2, "two points with one name")
    }

    func testStopStandsOnlyWhereItStopsSomething() throws {
        var track = ReadTrack()
        _ = track.start()
        let page = network(WaysIn.home(ThingsHome(), map: nil, track: track, readEvery: 60), nil)
        XCTAssertEqual(page.line?.lead, "Looking...")
        XCTAssertNil(page.line?.button)
    }
}
