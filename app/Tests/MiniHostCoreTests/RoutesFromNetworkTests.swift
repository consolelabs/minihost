import Foundation
@testable import MiniHostCore
import XCTest

/// The page Topology is gone, and its Routes list opens from Network.
final class RoutesFromNetworkTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")

    private func json(_ name: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name)
    }

    func testTopologyIsNoPageAndItsOldNameOpensHome() {
        XCTAssertNil(AppSection(rawValue: "topology"))
        XCTAssertEqual(AppSection.named("topology"), .home, "a section that an older version saved")
        XCTAssertEqual(AppSection.pages.map { (page: AppSection) in AppSection.named(page.rawValue) }, AppSection.pages)
        XCTAssertNil(AppSection.named("menu"))
        XCTAssertEqual(SidebarPage.all.count, AppSection.pages.count + FootPage.allCases.count, "the arrow keys go over the same pages")
    }

    func testTheSearchFindsAnAddressThatAnswersOnlyInAVPN() throws {
        let state = try json("states/network-routes.json")
        let whole = try json("topology.json").merging(XCTUnwrap(state["topology"] as? [String: Any])) { (_: Any, new: Any) in new }
        let map = try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: whole))
        let all = TopologyRoutes.build(map), picked = try XCTUnwrap(state["route"] as? String)
        XCTAssertEqual(all.map(\.title), ["Public, Cloudflare tunnels", "Tailnet only", "On this Mac only"])
        for words in ["192.0.2.10:8820", "notes", " NOTES "] {
            let found = TopologyRoutes.matching(words, in: all)
            XCTAssertEqual(found.map(\.title), ["Tailnet only"], words)
            XCTAssertEqual(found.flatMap(\.routes).map(\.id), [picked], words)
        }
        // This is why the list stays: the page Network itself has no row for such an address.
        let home = WaysIn.home(ThingsHome(), map: map, track: nil, readEvery: 60), now = try XCTUnwrap(JobRunFormatting.parseDate(map.generatedAt))
        let page = WaysIn.page(home, map: map, asked: true, mac: "Mac mini", more: MoreRows.group(home, map.network, nil, [], NodeJobs(nil, nil, now: now), reads: HostReads(topology: map), now: now), now: now)
        XCTAssertFalse(page.groups.flatMap { (group: NetGroup) in group.rows + group.more }.contains { (row: NetRow) in "\(row.title) \(row.text)".contains("8820") })
        XCTAssertEqual(page.groups[2].rows.suffix(2).map(\.opens), [.ports, .routes], "the row that opens the list")
    }

    func testTheRowNamesTheVPNOnlyWhenTheListHasSuchAnAddress() throws {
        var whole = try json("topology.json")
        func text() throws -> String { try TopologyRoutes.rowText(JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: whole))) }
        XCTAssertEqual(try text(), "Also those that only the home or the VPN can use")
        whole["services"] = try XCTUnwrap(whole["services"] as? [[String: Any]]).filter { (service: [String: Any]) in service["bind"] as? String == "127.0.0.1" }
        XCTAssertEqual(try text(), TopologyRoutes.subtitle)
        XCTAssertEqual(TopologyRoutes.rowText(nil), TopologyRoutes.subtitle, "nobody read the list")
    }

    // MARK: - the review of the first version

    private func map(_ change: (inout [String: Any]) -> Void = { (_: inout [String: Any]) in }) throws -> CLITopologyReport {
        var whole = try json("topology.json")
        change(&whole)
        return try JSONDecoder().decode(CLITopologyReport.self, from: JSONSerialization.data(withJSONObject: whole))
    }

    /// The map with one tunnel, changed.
    private func map(tunnel: [String: Any]) throws -> CLITopologyReport {
        try map { (whole: inout [String: Any]) in
            guard var network = whole["network"] as? [String: Any], let first = (network["tunnels"] as? [[String: Any]])?.first else { return XCTFail("no tunnel in the sample") }
            network["tunnels"] = [first.merging(tunnel) { (_: Any, new: Any) in new }]
            whole["network"] = network
        }
    }

    func testTheListOfThisMacIsCoveredUntilItWasReadAlsoWithAnotherNodePicked() throws {
        let fleet = try JSONDecoder().decode(CLIFleetReport.self, from: Data(contentsOf: folder.appendingPathComponent("fleet.json")))
        let now = try XCTUnwrap(JobRunFormatting.parseDate(fleet.checkedAt)), air = NodeJobs(nil, fleet, picked: "air", now: now), mini = NodeJobs(nil, nil, now: now)
        XCTAssertEqual(air.other?.id, "air")
        let rows: [(String, HostReads, PageCover?)] = [
            ("the first read runs", HostReads(), .reading),
            ("the first read failed", HostReads(errors: [.topology: CLIError("x", exitCode: 2)]), .nothing),
            ("no helper", HostReads(errors: [.topology: CLIError("x", exitCode: 127, kind: .missing)]), .noHelper),
            ("read", HostReads(topology: try map()), nil),
            ("an old answer stays", HostReads(topology: try map(), errors: [.topology: CLIError("x", exitCode: 2)]), nil),
        ]
        for (name, reads, cover) in rows {
            XCTAssertEqual(reads.cover(for: .network, air, showsRoutes: true), cover, name)
            XCTAssertEqual(reads.cover(for: .network, mini, showsRoutes: true), cover, name)
            XCTAssertNil(reads.cover(for: .network, air, showsRoutes: false), "the page of another node waits for nothing: \(name)")
        }
    }

    func testTheListClaimsNothingThatNobodyRead() throws {
        XCTAssertNil(TopologyRoutes.note(nil, search: "notes"), "no address was read, so none is still here")
        XCTAssertNil(TopologyRoutes.note(nil, search: ""))
        XCTAssertNil(TopologyRoutes.unread(nil), "the cover says it")
        let whole = try map()
        XCTAssertNil(TopologyRoutes.note(whole, search: " SSH "))
        XCTAssertEqual(TopologyRoutes.note(whole, search: "nothing"), .noMatch)
        XCTAssertNil(TopologyRoutes.unread(whole))

        let noNetwork = try map { (whole: inout [String: Any]) in whole["network"] = nil }
        XCTAssertNotNil(TopologyRoutes.unread(noNetwork), "the public group is missing")
        XCTAssertNil(TopologyRoutes.note(noNetwork, search: ""))
        let nothing = try map { (whole: inout [String: Any]) in (whole["network"], whole["services"]) = (nil, [Any]()) }
        XCTAssertNotNil(TopologyRoutes.unread(nothing))
        XCTAssertNil(TopologyRoutes.note(nothing, search: ""), "not known, so not none")
        XCTAssertNil(TopologyRoutes.note(nothing, search: "notes"))
        let none = try map { (whole: inout [String: Any]) in
            whole["services"] = [Any]()
            whole["network"] = (whole["network"] as? [String: Any])?.merging(["tunnels": [Any]()]) { (_: Any, new: Any) in new }
        }
        XCTAssertEqual(TopologyRoutes.note(none, search: ""), .noRoutes)
        XCTAssertEqual(TopologyRoutes.emptyTitle, "No addresses found", "the word of the title")
        XCTAssertEqual(TopologyRoutes.note(none, search: "notes"), .noRoutes, "there are no others that are still here")
    }

    func testOnlyATunnelThatIsDownIsCalledDown() throws {
        for (word, state) in [("up", RouteState.up), ("down", .down), ("unknown", .unknown), ("", .unknown), ("DEGRADED", .unknown)] {
            let map = try map(tunnel: ["state": word]), now = try XCTUnwrap(JobRunFormatting.parseDate(map.generatedAt))
            XCTAssertEqual(Set(TopologyRoutes.build(map)[0].routes.map(\.state)), [state], word)
            XCTAssertEqual(NetworkTrouble.line(topology: map, status: nil, offlineSince: nil, now: now) != nil, state == .down, "the line above the list: \(word)")
        }
    }

    func testNamesOfOthersAreCleanAndEachRowHasItsOwnId() throws {
        let marks = "a\u{202E}b\u{0007}c\u{200F}\n"
        let names = try map(tunnel: ["name": marks + String(repeating: "x", count: 480), "routes": ["one\u{202E}.noa.home", "one.noa.home", String(repeating: "y", count: 480)]])
        let routes = TopologyRoutes.build(names)[0].routes
        XCTAssertEqual(routes.count, 3)
        for text in routes.flatMap({ (route: TopologyRoute) in [route.address, route.service, route.jobTitle, route.impact] + route.tunnelAddresses }) {
            XCTAssertLessThanOrEqual(text.count, 203)
            XCTAssertFalse(text.unicodeScalars.contains { (scalar: Unicode.Scalar) in [.control, .format].contains(scalar.properties.generalCategory) }, text)
        }
        XCTAssertTrue(routes[0].service.hasPrefix("abc x"))
        let now = try XCTUnwrap(JobRunFormatting.parseDate(names.generatedAt))
        let down = try map(tunnel: ["name": marks + String(repeating: "x", count: 480), "state": "down"])
        let line = try XCTUnwrap(NetworkTrouble.line(topology: down, status: nil, offlineSince: nil, now: now))
        XCTAssertTrue(line.lead.hasPrefix("Tunnel abc x") && line.lead.contains("... is down, seen at "), line.lead)

        let twice = try map { (whole: inout [String: Any]) in
            guard let services = whole["services"] as? [[String: Any]] else { return XCTFail("no service in the sample") }
            whole["services"] = services + services
        }
        for map in [names, twice] {
            let ids = TopologyRoutes.build(map).flatMap(\.routes).map(\.id)
            XCTAssertEqual(Set(ids).count, ids.count)
        }
        XCTAssertEqual(TopologyRoutes.build(names)[0].routes[0].id, "one.noa.home|\(routes[0].service)", "the first one keeps its id")
    }
}
