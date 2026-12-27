import Foundation
@testable import MiniHostCore
import XCTest

/// The drawn states. StateFixture opens them in the app; here each one is read with the models, so a broken file is seen on Linux too.
final class StateFilesTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")

    private func object(_ name: String) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent(name))) as? [String: Any], name)
    }

    func testEveryStateIsRead() throws {
        let undo = "rollback-result.json", files = try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states").filter { $0.hasSuffix(".json") }
        XCTAssertGreaterThan(files.count, 100)
        for file in files {
            let state = try object("states/" + file)
            func read<T: CLIReport>(_ key: String, _: T.Type, _ base: String) throws {
                guard let changes = state[key], !(changes is NSNull) else { return }
                let whole = try object(base).merging(XCTUnwrap(changes as? [String: Any], "\(file): \(key)")) { $1 }
                XCTAssertNoThrow(try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: whole)), "\(file): \(key)")
            }
            try read("status", CLIStatusSnapshot.self, "status.json")
            try read("doctor", CLIDoctorReport.self, "doctor.json")
            try read("loginItems", CLIDoctorReport.self, "doctor-login-items.json")
            try read("topology", CLITopologyReport.self, "topology.json")
            try read("devices", CLIDeviceListReport.self, "device-list.json")
            try read("plan", CLIPlanReport.self, "plan.json")
            try read("applyDryRun", CLIApplyResult.self, "apply-dry-run.json")
            try read("again", CLIApplyResult.self, "apply-dry-run-ok.json")
            try read("rollback", CLIRollbackResult.self, "rollback-dry-run.json")
            try read("made", CLICopyMade.self, "copy/made.json")
            try read("look", CLICopyLook.self, "copy/look.json")
            try read("compare", CLICopyCompare.self, "copy/compare.json")
            try read("fleet", CLIFleetReport.self, "fleet.json")
            if state["sheet"] as? String == "rollback" { try read("answer", CLIRollbackResult.self, undo) } else { try read("answer", CLIApplyResult.self, "apply-result.json") }
            let section = try XCTUnwrap(state["section"] as? String, file)
            XCTAssertTrue(["menu", "first", "home", "machines", "reports", "copy", "agent"].contains(section) || AppSection(rawValue: section) != nil || FootPage(rawValue: section) != nil, "\(file): no page \(section)")
        }
    }

    /// A state can bring its own nodes and take the jobs of fleet.json, or the other way round.
    func testEachFleetRowBelongsToANodeOfItsState() throws {
        for file in try FileManager.default.contentsOfDirectory(atPath: folder.path + "/states") where file.hasSuffix(".json") {
            guard let changes = try object("states/" + file)["fleet"] as? [String: Any] else { continue }
            let whole = try object("fleet.json").merging(changes) { $1 }
            let fleet = try JSONDecoder().decode(CLIFleetReport.self, from: JSONSerialization.data(withJSONObject: whole))
            XCTAssertEqual(Set(fleet.groups.flatMap(\.rows).map(\.node)).subtracting(fleet.nodes.map(\.id)), [], file)
        }
    }
}
