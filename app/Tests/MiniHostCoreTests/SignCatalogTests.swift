@testable import MiniHostCore
import XCTest

/// The real signs.json, not a copy.
final class SignCatalogTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../docs/design/signs").standardizedFileURL
    private lazy var catalog = SignCatalog.read(folder)

    func testEveryNameOfTheListHasItsPictureAndStandsThereOnce() {
        XCTAssertFalse(catalog.apps.isEmpty || catalog.logos.isEmpty)
        var names: [String] = []
        for (picture, own) in Array(catalog.apps) + Array(catalog.logos) {
            XCTAssertNotNil(SignCatalog.file(of: picture, in: folder), picture)
            for name in catalog.programs[picture] ?? [] { XCTAssertEqual(catalog.sign(of: name)?.picture, picture) }
            for name in Set(own + (catalog.programs[picture] ?? [])) {
                XCTAssertEqual(catalog.sign(ofJob: name)?.picture, picture)
                names.append(name.lowercased())
            }
        }
        XCTAssertEqual(names.count, Set(names).count)
        XCTAssertTrue(Set(catalog.programs.keys).isSubset(of: Set(catalog.apps.keys).union(catalog.logos.keys)), "a program without a picture")
        let words = catalog.kinds.values.flatMap(\.words)
        XCTAssertEqual(words.count, Set(words).count, "a word with two lines")
    }

    /// Each picture stands in both lists, with its source and its licence. One without a licence never comes back by itself.
    func testEveryPictureHasALicence() throws {
        let notices = try String(contentsOf: folder.appendingPathComponent("../../../../THIRD_PARTY_NOTICES.md").standardizedFileURL, encoding: .utf8)
        let sources = try String(contentsOf: folder.appendingPathComponent("README.md"), encoding: .utf8)
        func named(_ text: String, _ start: String) -> [String] {
            text.components(separatedBy: start).dropFirst().joined().split(separator: "\n").filter { $0.hasPrefix("| ") }.flatMap { $0.split(separator: "|")[0].split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) } }.sorted()
        }
        let files = try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil).filter { ["png", "svg"].contains($0.pathExtension) }.map { $0.deletingPathExtension().lastPathComponent }.sorted()
        XCTAssertEqual(files, (Array(catalog.apps.keys) + Array(catalog.logos.keys)).sorted())
        XCTAssertEqual(named(notices, "| Logos | From | License of the drawing |"), files)
        XCTAssertEqual(named(sources, "| Picture | From, and the licence |"), files)
    }

    func testPlainNamesOfPackagesAndProcesses() {
        for (name, picture) in ["restic": "restic", "caddy": "caddy", "ollama": "ollama", "postgres": "postgresql", "docker-desktop": "docker", "brew": "homebrew", "tailscaled": "tailscale", "1password": "1password"] {
            XCTAssertEqual(catalog.sign(of: name)?.picture, picture, name)
        }
    }

    func testAPartOfAWordIsNoName() {
        for name in ["", "caddyshack", "resticprofile", "docker-compose", "photoanalysisd", "Photos Helper", "hassle", "1Password Connect", "my caddy", "Ollama models", "claudette"] { XCTAssertNil(catalog.sign(of: name), name) }
        XCTAssertNil(catalog.sign(ofJob: "Caddyshack sync")?.picture)
        XCTAssertEqual(catalog.sign(ofJob: "Reload Grafana")?.picture, "grafana", "a product counts in the middle too")
        XCTAssertNil(catalog.sign(ofJob: "Reload Caddy")?.picture, "an everyday word does not")
    }

    func testOnlyAProgramOrTheNameOfAnAppAsksMacOS() {
        XCTAssertEqual(catalog.sign(of: "docker"), .init(app: "Docker", picture: "docker"))
        XCTAssertEqual(catalog.sign(of: "claude-code"), .init(app: "Claude", picture: "claude"))
        XCTAssertEqual(catalog.sign(ofJob: "Backup"), .init(app: "restic", picture: "restic"), "it does not ask for an app with the name Backup")
        for title in ["backup", "Upgrade check", "Drive pull", "Family mail pull", "Runner node"] { XCTAssertNil(catalog.sign(of: title), "only a job: \(title)") }
        XCTAssertEqual(catalog.sign(ofProgram: "Safari"), .init(app: "Safari"))
        XCTAssertEqual(catalog.sign(ofProgram: "ollama").picture, "ollama")
    }

    func testPhotosHasTheTileOfHomeOnEveryPage() {
        for name in ["photos", "Photos"] {
            XCTAssertEqual(catalog.sign(of: name), .init(tile: HomeApp(name)))
            XCTAssertEqual(catalog.sign(ofProgram: name), .init(app: name, tile: HomeApp(name)), "the app Photos of a Mac keeps its own icon")
        }
        XCTAssertEqual(["photos", "hass"].map { HomeApp($0).symbol }, ["photo.fill", "house.fill"], "without the list")
        XCTAssertEqual(["immich", "hass", "Home Assistant"].map { catalog.sign(of: $0)?.picture }, ["immich", "homeassistant", "homeassistant"])
    }

    func testAJobHasTheSignOfTheBoards() throws {
        XCTAssertEqual(catalog.sign(ofJob: "Caddy apply")?.picture, "caddy")
        XCTAssertEqual(catalog.sign(ofJob: "Runner node")?.picture, "runnerpool")
        XCTAssertEqual(catalog.sign(ofJob: HumanNaming.jobTitle("so.console.spacedown"))?.picture, "spacedown")
        for (job, kind) in ["Photo check": "check", "Weekly report": "report", "Disk space check": "check", "Report sync": "sync", "Garden watcher": "settings", "Synchrotron": "settings"] {
            XCTAssertEqual(catalog.sign(ofJob: job), .init(line: try XCTUnwrap(catalog.kinds[kind]).draw), job)
        }
    }

    func testOverviewHasTheSignOfTheJobAndNotOfTheSentence() throws {
        let row = CLIJobRow(id: "a", name: "caddy-apply", domain: "gui/501", isStage: false, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: nil, canKickstart: true, packaging: "direct", state: "failed")
        let line = try XCTUnwrap(IssueLine.of(row, system: "Backup", entry: nil, now: Date()))
        XCTAssertEqual([line.name, line.title], ["Caddy apply", "Caddy apply failed"])
        XCTAssertEqual(catalog.sign(ofJob: line.name)?.picture, "caddy")
        let script = NeedsYouItem(id: "a", kind: .script(CLIPendingScript(name: "caddy-apply.sh", path: "/x", reason: "")), title: "Caddy apply", subtitle: "")
        XCTAssertEqual(script.signName.flatMap { catalog.sign(ofJob: $0) }?.picture, "caddy")
        XCTAssertNil(NeedsYouItem(id: "b", kind: .manual(command: nil), title: "Manual step", subtitle: "").signName)
        XCTAssertEqual(catalog.sign(ofJob: "Disk"), .init(line: try XCTUnwrap(catalog.kinds["disk"]).draw))
    }

    func testAServiceOfAnAppHasItsLogo() {
        XCTAssertEqual(["1Password Connect", "Runnerpool Hub"].map { catalog.logo(of: .service(HomeApp($0))).sign?.picture }, ["1password", "runnerpool"])
    }

    func testWithoutTheFileNothingChanges() {
        let none = SignCatalog.read(URL(fileURLWithPath: "/nowhere"))
        XCTAssertNil(none.sign(of: "caddy"))
        XCTAssertNil(none.sign(ofJob: "Photo check"))
    }
}
