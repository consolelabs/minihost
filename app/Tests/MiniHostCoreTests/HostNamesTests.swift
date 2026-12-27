import Foundation
@testable import MiniHostCore
import XCTest

final class HostNamesTests: XCTestCase {
    override func tearDown() { HostNames.current = HostNames() }

    private func use(_ text: String) throws { HostNames.current = try JSONDecoder().decode(CLIVersionReport.self, from: Data(text.utf8)).names }

    private func looks(_ kind: String, _ name: String) -> String {
        if kind == "page" { return AppSection.named(name)?.subtitle ?? "no such page" }
        guard kind == "system" else { return kind == "job" ? HumanNaming.jobTitle(name) : HumanNaming.serviceTitle(name) }
        let title = HumanNaming.systemTitle(name), tile = SystemTile.of(title)
        return "\(title)\t\(tile.symbol) \(tile.colour.rawValue)"
    }

    func testTheWordsOfAHostComeFromItsSettings() throws {
        let names = [("page", "overview"), ("system", "Workload clusters / Photo shelf (Noa)"), ("job", "com.noa.photos.user"), ("job", "com.noa.host.photo-import"), ("job", "com.noa.nas-copy")]
        func all() -> [String] { names.map { looks($0.0, $0.1) } }
        try use(#"{"schema_version":2,"version":"x"}"#)
        XCTAssertEqual(all(), ["\(ThisMac.name), \(ThisMac.chip)", "Photo shelf (Noa)\tsquare.stack.3d.up.fill setup", "User", "Photo import", "Nas copy"], "an older CLI, or a host with no own words")
        try use(#"{"schema_version":2,"version":"x","say":{"page.overview":"Studio mini","system.Photo shelf (Noa)":"Photos","sign.photo":"feed","word.nas":"NAS"},"job_names":{"com.noa.photos.user":"com.noa.host.photo-import"}}"#)
        XCTAssertEqual(all(), ["Studio mini", "Photos\tbook.fill home", "Photo import", "Photo import", "NAS copy"])
        XCTAssertTrue(HostNames.current.isJob("com.noa.host.photo-import", "com.noa.photos.user"))
        XCTAssertFalse(HostNames.current.isJob("com.noa.nas-copy", "com.noa.photos.user"))
    }

    func testTheWordsOfAHostAreCleaned() throws {
        try use(#"{"schema_version":2,"version":"x","say":{"page.overview":"Studio\n\u202emini\u0007","system.Photos":"\#(String(repeating: "a", count: 900))","system.Music":"\u200f \n"}}"#)
        XCTAssertEqual(looks("page", "overview"), "Studio mini")
        XCTAssertEqual(HumanNaming.systemTitle("Photos"), String(repeating: "a", count: 200) + "...")
        XCTAssertEqual(HumanNaming.systemTitle("Music"), "Music", "nothing is left of its word")
    }

    /// A host checks its own words with this: the answer of `minihost version --json` on its settings, and lines of kind, name and what the app shows.
    func testTheTitlesOfThisHost() throws {
        let given = ProcessInfo.processInfo.environment
        guard let answer = given["MINIHOST_TITLES_ANSWER"], let list = given["MINIHOST_TITLES"] else { throw XCTSkip("no list of a host is given") }
        try use(String(contentsOfFile: answer, encoding: .utf8))
        let lines = try String(contentsOfFile: list, encoding: .utf8).split(separator: "\n").filter { !$0.hasPrefix("#") }
        XCTAssertGreaterThan(lines.count, 0)
        for line in lines {
            let part = line.split(separator: "\t", maxSplits: 2).map(String.init)
            XCTAssertEqual(looks(part[0], part[1]), part[2], part[1])
        }
    }
}
