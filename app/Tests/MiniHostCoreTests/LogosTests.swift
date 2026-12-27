import Foundation
@testable import MiniHostCore
import XCTest

/// Which logo a job, a service and a system get, and why. With the real signs.json.
final class LogosTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../docs/design/signs").standardizedFileURL
    private lazy var catalog = SignCatalog.read(folder)
    private let own = FileManager.default.temporaryDirectory.appendingPathComponent("logos-\(UUID().uuidString)")

    override func tearDown() {
        try? FileManager.default.removeItem(at: own)
        HostNames.current = HostNames()
    }

    private func job(_ name: String, isStage: Bool = false, _ evidence: [String: Any]? = nil) throws -> CLIJobRow {
        var raw: [String: Any] = ["id": "\(isStage ? "stage" : "user"):\(name)", "name": name, "domain": "gui/501", "last_exit_text": "0", "packaging": "direct", "is_stage": isStage, "is_root": false, "running": false, "can_kickstart": true]
        raw["evidence"] = evidence
        return try JSONDecoder().decode(CLIJobRow.self, from: JSONSerialization.data(withJSONObject: raw))
    }

    private func service(_ name: String, owner: String = "com.noa.x", _ evidence: [String: Any]? = nil) throws -> CLIService {
        var raw: [String: Any] = ["name": name, "bind": "127.0.0.1", "port": 80, "owner_job": owner, "healthy": true]
        raw["evidence"] = evidence
        return try JSONDecoder().decode(CLIService.self, from: JSONSerialization.data(withJSONObject: raw))
    }

    private func app(_ service: CLIService) -> HomeApp {
        var app = HomeApp(HumanNaming.serviceTitle(service.name))
        app.take(service)
        return app
    }

    private func check(_ logo: SignCatalog.Logo, _ picture: String?, _ step: SignCatalog.Step, _ fact: String?, line: UInt = #line) {
        XCTAssertEqual(logo.sign?.picture, picture, line: line)
        XCTAssertEqual(logo.step, step, line: line)
        XCTAssertEqual(logo.fact, fact, line: line)
    }

    // MARK: - the five steps

    func testTheAppComesBeforeTheProgram() throws {
        check(catalog.logo(of: .job(try job("com.noa.user", ["app": "so.console.watchkeeper", "app_name": "Watchkeeper", "programs": ["caddy"]]))), "watchkeeper", .app, "Watchkeeper.app")
        let unknown = catalog.logo(of: .job(try job("com.noa.user", ["app": "com.example.thing", "app_name": "Thing"])))
        check(unknown, nil, .app, "Thing.app")
        XCTAssertEqual(unknown.sign?.app, "Thing", "macOS has the icon of an app that is not in the list")
        XCTAssertNotNil(unknown.sign?.line, "the gray sign, when the app is not on this Mac")
        check(catalog.logo(of: .job(try job("com.noa.user", ["app": "com.example.thing"]))), nil, .none, nil)
    }

    func testAnAppCountsByItsIdAndNotByAWord() throws {
        let other = catalog.logo(of: .job(try job("com.noa.reader", ["app": "com.example.reader.orca", "app_name": "Orca"])))
        check(other, nil, .app, "Orca.app")
        XCTAssertEqual(other.sign?.app, "Orca", "macOS has its icon")
        check(catalog.logo(of: .job(try job("com.noa.reader", ["app": "com.example.reader.orca"]))), nil, .none, nil)
        check(catalog.logo(of: .job(try job("com.noa.reader", ["app": "com.stablyai.orca", "app_name": "Orca"]))), nil, .app, "Orca.app")
    }

    func testTheStarterOfMiniHostIsNoApp() throws {
        for id in ["so.console.minihost", "com.example.minihost"] {
            check(catalog.logo(of: .job(try job("com.noa.tidy", ["app": id, "app_name": "Mini Host", "programs": ["caddy"]]))), "caddy", .program, "caddy")
            check(catalog.logo(of: .job(try job("com.noa.tidy", ["app": id, "app_name": "Mini Host"]))), nil, .none, nil)
        }
    }

    func testTheProgramAndThenTheImage() throws {
        check(catalog.logo(of: .job(try job("com.noa.chat", ["programs": ["python3", "grafana-server"]]))), "grafana", .program, "grafana-server")
        check(catalog.logo(of: .job(try job("com.noa.chat", ["programs": ["docker"], "images": ["chatwoot/chatwoot"]]))), "chatwoot", .program, "chatwoot/chatwoot")
        for (image, picture) in ["nginx": "nginx", "library/redis": "redis", "grafana/grafana": "grafana", "eclipse-mosquitto": "mosquitto", "linuxserver/plex": "plex", "postgres": "postgresql"] {
            check(catalog.logo(of: .job(try job("com.noa.x", ["images": [image]]))), picture, .program, image)
        }
        XCTAssertNil(catalog.logo(of: .job(try job("com.noa.x", ["images": ["noa/redis-exporter"]]))).sign?.picture)
    }

    func testARuntimeIsNeverTheAnswer() throws {
        for name in ["docker", "Docker", "python3", "node", "containerd"] { check(catalog.logo(of: .job(try job("com.noa.tidy", ["programs": [name], "images": ["docker"]]))), nil, .none, nil) }
        XCTAssertEqual(catalog.sign(of: "docker")?.picture, "docker", "a package with that name is Docker")
    }

    func testTheStarterOfMiniHostAnswersOnlyForItsOwnJobs() throws {
        for id in ["so.console.minihost", "com.example.minihost"] {
            check(catalog.logo(of: .job(try job("\(id).refresh", ["app": id]))), "minihost", .app, "Mini Host.app")
            check(catalog.logo(of: .job(try job("\(id).caddy", ["app": id]))), "caddy", .name, "Caddy")
            check(catalog.logo(of: .job(try job("\(id)er.refresh", ["app": id]))), nil, .none, nil)
        }
        check(catalog.logo(of: .service(app(try service("web", ["programs": ["so.console.minihost.caddy"]])))), "caddy", .program, "so.console.minihost.caddy")
    }

    func testAHelperNeverDecides() throws {
        for name in ["gtimeout", "timeout", "sqlite3", "docker", "grep", "tail", "iostat", "limactl", "uvicorn", "gunicorn"] { check(catalog.logo(of: .job(try job("com.noa.tidy", ["programs": [name]]))), nil, .none, nil) }
        check(catalog.logo(of: .job(try job("com.noa.tidy", ["programs": ["gtimeout", "grafana-server", "caddy", "cloudflared"]]))), "grafana", .program, "grafana-server")
    }

    private func read(_ programs: [String], _ app: String? = nil) throws -> String? {
        let row = try job("com.noa.tidy", app.map { ["programs": programs, "app": $0] } ?? ["programs": programs])
        catalog.remember([row])
        return catalog.logo(of: .job(row)).sign?.picture
    }

    /// Helpers come and go between two reads.
    func testALogoStaysUntilTheJobChanges() throws {
        XCTAssertNil(try read(["tail"]))
        XCTAssertEqual(try read(["caddy"]), "caddy")
        XCTAssertEqual(try read(["grafana-server", "caddy"]), "grafana", "the product comes before its helper")
        for programs in [["tail"], [], ["caddy"], ["cloudflared", "grep"]] { XCTAssertEqual(try read(programs), "grafana", "\(programs)") }
        XCTAssertEqual(try read(["redis-server"]), "redis", "another product")
        XCTAssertNil(try read(["tail"], "com.example.new"), "the job itself changed")
        XCTAssertNil(try read(["tail"]))
        let web = try service("web", ["programs": ["caddy"]]), later = try service("web", ["programs": ["tail"]])
        catalog.remember([web])
        catalog.remember([later])
        check(catalog.logo(of: .service(app(later))), "caddy", .program, "caddy")
        catalog.remember([try service("web", owner: "com.noa.other")])
        XCTAssertNil(catalog.logo(of: .service(app(later))).sign?.picture)
    }

    /// Same label and same log, but the job starts something else now.
    func testANewProgramOfTheJobEndsTheKeptLogo() throws {
        XCTAssertEqual(try read(["redis-server"]), "redis")
        XCTAssertNil(try read(["mybot"]))
        XCTAssertNil(try read([]), "and it does not come back")
        // A script that starts Redis is the same job while Redis does not run.
        XCTAssertEqual(try read(["redis-server", "start.sh"]), "redis")
        for programs in [["start.sh"], ["curl", "start.sh"], ["redis-server", "start.sh"]] { XCTAssertEqual(try read(programs), "redis", "\(programs)") }
        XCTAssertNil(try read(["other.sh"]))
    }

    private let tools = ["gh": "github", "brew": "homebrew", "restic": "restic", "claude": "claude", "claude-code": "claude", "git": nil, "npm": nil, "npx": nil, "pnpm": nil, "yarn": nil, "rclone": nil]

    func testAToolThatAJobCallsNeverDecides() throws {
        XCTAssertNil(try read(["mybot"]))
        for tool in tools.keys { for programs in [["mybot", tool], [tool, "home-check.sh"], ["python3", tool]] { XCTAssertNil(try read(programs), "\(programs)") } }
        for helper in ["caddy", "cloudflared"] { XCTAssertNil(try read(["mybot", helper])) }
        XCTAssertNil(try read(["mybot", "redis-server"]), "only the first program of the job itself counts")
        XCTAssertEqual(try read(["rclone", "grafana-server", "gh"]), "grafana")
    }

    func testAToolIsTheAnswerWhenItIsTheJob() throws {
        for (tool, picture) in tools { XCTAssertEqual(catalog.logo(of: .job(try job("com.noa.tidy", ["programs": [tool]]))).sign?.picture, picture, tool) }
        check(catalog.logo(of: .job(try job("com.noa.restic", ["programs": ["home-backup.sh"]]))), "restic", .name, "restic")
        check(catalog.logo(of: .job(try job("com.noa.backup", ["programs": ["restic", "home-backup.sh"]]))), "restic", .name, "Backup")
    }

    func testHermesIsKnownByItsProgramsAndByAWholeWord() throws {
        for program in ["hermes_cli", "hermes-agent"] { check(catalog.logo(of: .job(try job("com.noa.chat", ["programs": ["python3", program]]))), "hermes", .program, program) }
        check(catalog.logo(of: .job(try job("com.noa.hermes"))), "hermes", .name, "Hermes")
        for label in ["com.noa.hermesian", "com.noa.thermes"] { check(catalog.logo(of: .job(try job(label))), nil, .none, nil) }
    }

    private func groups(_ name: String) throws -> [[String: Any]] {
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/\(name).json")
        return try XCTUnwrap(((JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])?["status"] as? [String: Any])?["groups"] as? [[String: Any]])
    }

    /// The app draws the jobs of the fixture that the CLI side keeps, and one job more.
    func testTheDrawnStateIsTheFixtureOfTheCLIWithHermes() throws {
        let real = try groups("jobs-logos"), drawn = try groups("states/jobs-logos").map { group in group.merging(["rows": (group["rows"] as? [[String: Any]] ?? []).filter { $0["name"] as? String != "com.noa.hermes" }]) { $1 } }
        XCTAssertEqual(drawn as NSArray, real as NSArray)
        XCTAssertEqual(try groups("states/jobs-logos").compactMap { $0["rows"] as? [Any] }.joined().count, 30)
    }

    /// The jobs of the drawing that the owner approved, with what the CLI says of them.
    func testTheJobsOfTheDrawing() throws {
        let groups = try groups("jobs-logos")
        let rows = try groups.map { try JSONDecoder().decode([CLIJobRow].self, from: JSONSerialization.data(withJSONObject: $0["rows"] as Any)) }
        let none = rows.joined().filter { catalog.logo(of: .job($0)).step == .none }.map { $0.name.split(separator: ".").last.map(String.init) ?? "" }
        XCTAssertEqual(none, ["nightly-build-check", "simulator-cleanup", "colima", "assistant", "assistant", "assistant-errors-forward", "memory-check", "domain-expiry-check", "router-dns-check", "disk-cleanup"])
        let systems = zip(groups, rows).map { catalog.logo(of: .system(HumanNaming.systemTitle($0["title"] as? String ?? ""), $1)).sign?.picture ?? "-" }
        // Handout has a made-up id here, and an app counts only by its own id.
        XCTAssertEqual(systems, ["-", "chatwoot", "-", "-", "-", "-", "-", "watchkeeper", "-", "-"])
    }

    /// The head of the panel has a large logo and the state, so the group is the first fact.
    func testTheGroupIsTheFirstFactOfAJob() throws {
        let row = try job("com.noa.photos"), now = Date(), jobs = NodeJobs(nil, nil, now: now)
        XCTAssertEqual(jobs.facts(row, group: "Home and family", now: now).prefix(2).map { "\($0.name): \($0.value)" }, ["Group: Home and family", "Type: \(HumanNaming.jobKind(row))"])
        XCTAssertEqual(jobs.facts(row, group: "", now: now).first?.name, "Type")
    }

    func testAProductNameInTheLabelIsAWholeWord() throws {
        for (label, picture) in [
            "com.noa.github-runner-check": "github", "com.noa.caddy-reload": "caddy", "so.console.runnerpool.places": "runnerpool", "com.noa.xai-login-check": "grok", "com.noa.google-login-check": "google",
            "com.noa.google-drive-pull": "googledrive", "com.noa.home-assistant-backup": "homeassistant", "com.noa.icloud-upload-check": "icloud", "so.console.watchkeeper.user": "watchkeeper", "homebrew.mxcl.postgresql": "postgresql",
        ] { XCTAssertEqual(catalog.logo(of: .job(try job(label))).sign?.picture, picture, label) }
        for label in ["com.noa.caddyshack", "com.noa.photo-check", "com.noa.simulator-cleanup", "com.noa.notionally", "com.noa.home-lights", "com.noa.home-assistants"] { check(catalog.logo(of: .job(try job(label))), nil, .none, nil) }
        check(catalog.logo(of: .job(try job("com.noa.github-runner-check"))), "github", .name, "GitHub")
    }

    func testTheLastPartOfTheLabelComesFirst() throws {
        check(catalog.logo(of: .job(try job("caddy.redis-check"))), "redis", .name, "Redis")
        check(catalog.logo(of: .job(try job("caddy.check"))), "caddy", .name, "Caddy")
        check(catalog.logo(of: .job(try job("com.noa.caddy-redis-check"))), "caddy", .name, "Caddy")
    }

    func testWhereAnAppCameFromIsNoProduct() throws {
        for label in SignCatalog.origins.map({ $0 + "noa.tidy" }) { check(catalog.logo(of: .job(try job(label))), nil, .none, nil) }
    }

    func testOfAStageOnlyThePartAfterTheSlashCounts() throws {
        check(catalog.logo(of: .job(try job("com.noa.caddy/photo-check", isStage: true))), nil, .none, nil)
        check(catalog.logo(of: .job(try job("com.noa.backup/redis-dump", isStage: true))), "redis", .name, "Redis")
    }

    func testAnOrdinaryWordCountsOnlyAtTheStartOrAsAWholePart() throws {
        check(catalog.logo(of: .job(try job("com.noa.circle-check"))), "circle", .name, "Circle")
        check(catalog.logo(of: .job(try job("so.console.circle.sync"))), "circle", .name, "Circle")
        for word in ["caddy", "brew", "hermes", "mongo", "circle", "plex", "redis"] {
            for label in ["com.noa.\(word)", "com.noa.\(word)-check", "com.\(word).sync"] { XCTAssertEqual(catalog.logo(of: .job(try job(label))).step, .name, label) }
            for label in ["com.noa.my-\(word)", "com.noa.my-\(word)-check", "\(word)-noa.sync"] { check(catalog.logo(of: .job(try job(label))), nil, .none, nil) }
        }
        for label in ["golf-caddy", "coffee-brew-timer", "hermes-parcel-tracking", "mongo-fruit", "circle-ci-runner", "circle-ci", "orca", "orca-slicer"] { check(catalog.logo(of: .job(try job("com.noa.\(label)"))), nil, .none, nil) }
        for label in ["com.noa.family-circle-mail", "com.noa.mail-to-claude", "com.noa.cinema-plex-list", "circle-noa.sync"] { check(catalog.logo(of: .job(try job(label))), nil, .none, nil) }
        XCTAssertNil(catalog.logo(of: .system("The orca family", [])).sign?.picture)
    }

    func testATitleOfTheListCountsOnlyAsAWhole() throws {
        XCTAssertEqual(catalog.logo(of: .job(try job("com.noa.backup"))).sign?.picture, "restic")
        for label in ["com.noa.backup.photos", "com.noa.photo-backup", "com.noa.backup-photos"] { XCTAssertNil(catalog.logo(of: .job(try job(label))).sign?.picture, label) }
        XCTAssertNil(catalog.logo(of: .system("Backup and host upkeep", [])).sign?.picture)
    }

    func testAJobWithANewLabelKeepsWhatTheOldOneSaid() throws {
        HostNames.current = HostNames(oldLabels: ["com.noa.host.checks": "so.console.watchkeeper.user"])
        XCTAssertEqual(catalog.logo(of: .job(try job("com.noa.host.checks"))).sign?.picture, "watchkeeper")
    }

    func testBrokenEvidenceHidesNoJob() throws {
        for broken in ["{}", "[]", "3", "\"x\"", "null", #"{"app":3,"programs":"caddy","images":[1]}"#] {
            let raw = #"{"id":"a","name":"com.noa.caddy","domain":"d","last_exit_text":"","packaging":"","is_stage":false,"is_root":false,"running":false,"can_kickstart":true,"evidence":\#(broken)}"#
            XCTAssertEqual(catalog.logo(of: .job(try JSONDecoder().decode(CLIJobRow.self, from: Data(raw.utf8)))).step, .name, broken)
        }
    }

    // MARK: - services and systems

    func testAServiceHasTheSameSteps() throws {
        check(catalog.logo(of: .service(app(try service("chat", ["images": ["chatwoot/chatwoot"]])))), "chatwoot", .program, "chatwoot/chatwoot")
        check(catalog.logo(of: .service(app(try service("1p-connect")))), "1password", .name, "1Password")
        check(catalog.logo(of: .service(app(try service("hub", owner: "so.console.runnerpool")))), "runnerpool", .name, "Runnerpool")
        let photos = catalog.logo(of: .service(app(try service("photos"))))
        XCTAssertEqual([photos.step == .none, photos.sign?.tile != nil], [true, true], "no logo, so its tile of Home")
        XCTAssertEqual(catalog.logo(of: .service(HomeApp("grafana.noa.example", symbol: "globe"))).step, .none, "an address keeps its globe")
    }

    func testASystemHasALogoWhenHalfOfItsJobsHaveIt() throws {
        let caddy = try job("com.noa.caddy"), other = try job("com.noa.tidy"), redis = try job("com.noa.redis")
        func logo(_ title: String, _ rows: [CLIJobRow]) -> String? { catalog.logo(of: .system(title, rows)).sign?.picture }
        XCTAssertNil(logo("The web", [caddy] + Array(repeating: other, count: 18)), "1 of 19")
        XCTAssertNil(logo("The web", [caddy, other, other]), "1 of 3")
        for rows in [[other, caddy, other, caddy], [caddy], [redis, caddy, other, caddy]] { XCTAssertEqual(logo("The web", rows), "caddy", "\(rows.count)") }
        for rows in [[caddy, redis], [redis, caddy, caddy, redis], [other], []] { XCTAssertNil(catalog.logo(of: .system("The web", rows)).sign) }
        XCTAssertEqual(logo("Estate monitor (Watchkeeper)", [caddy, redis]), "watchkeeper")
        XCTAssertEqual(logo("Grafana watch", [caddy]), "grafana", "its own title says more than its jobs")
    }

    /// "Half" is of all jobs of the system, so a search does not change its logo.
    func testASearchKeepsTheLogoOfASystem() throws {
        let rows = try ["com.noa.caddy", "com.noa.tidy", "com.noa.sweep"].map { try job($0) }
        let group = try XCTUnwrap(JobTable.groups([CLISystemGroup(id: "web", title: "The web", rows: rows)], pending: [], isFiltered: true) { $0.name == "com.noa.caddy" }.first)
        XCTAssertEqual(group.rows.map(\.name), ["com.noa.caddy"])
        XCTAssertNil(catalog.logo(of: .system(group.title, group.allRows)).sign)
        let view = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../Sources/MiniHostApp/JobsView.swift").standardizedFileURL
        XCTAssertTrue(try String(contentsOf: view, encoding: .utf8).contains("logo(of: .system(group.title, group.allRows))"))
    }

    // MARK: - the words of the panel

    func testThePanelSaysWhereItIsKnownFrom() throws {
        func words(_ label: String, _ evidence: [String: Any]? = nil) throws -> [String] { let row = catalog.logo(of: .job(try job(label, evidence))).words; return [row.name, row.value, row.fact ?? "-"] }
        XCTAssertEqual(try words("com.noa.x", ["app": "so.console.watchkeeper", "app_name": "Watchkeeper"]), ["Known from", "The app it belongs to", "Watchkeeper.app"])
        XCTAssertEqual(try words("com.noa.x", ["programs": ["grafana-server"]]), ["Known from", "The program that runs", "grafana-server"])
        XCTAssertEqual(try words("com.noa.github-check"), ["Known from", "The word in its name", "GitHub"])
        XCTAssertEqual(try words("com.noa.x"), ["Product", "None found, a script of yours", "-"])
        catalog.chosen = LogoChoices(["user:com.noa.x": "sign:github"])
        XCTAssertEqual(try words("com.noa.x"), ["GitHub", "Chosen by you", "-"])
    }

    func testThePickerFindsALogoByItsName() {
        XCTAssertEqual(catalog.pictures(matching: "").count, catalog.apps.count + catalog.logos.count)
        XCTAssertEqual(catalog.pictures(matching: " git ").map(\.title), ["Gitea", "GitHub"])
        XCTAssertEqual(catalog.pictures(matching: "zebra").count, 0)
        XCTAssertEqual(catalog.pictures(matching: "").map(\.title), catalog.pictures(matching: "").map(\.title).sorted { $0.lowercased() < $1.lowercased() })
    }

    // MARK: - the choice of the person

    private let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 1])
    private func file(_ name: String, _ data: Data) throws -> URL {
        try FileManager.default.createDirectory(at: own, withIntermediateDirectories: true)
        let url = own.appendingPathComponent(name)
        try data.write(to: url)
        return url
    }

    func testTheChoiceOfThePersonComesFirstAndCanGoBack() throws {
        let row = try job("com.noa.caddy", ["programs": ["caddy"]])
        catalog.chosen = LogoChoices()
        catalog.chosen?.choose("github", for: row.id)
        check(catalog.logo(of: .job(row)), "github", .chosen, nil)
        XCTAssertEqual(catalog.found(row).sign?.picture, "caddy", "what Mini Host would choose")
        catalog.chosen?.choose(nil, for: row.id)
        check(catalog.logo(of: .job(row)), "caddy", .program, "caddy")
        XCTAssertEqual(catalog.chosen?.byID, [:])
        catalog.chosen?.choose("no-such-logo", for: row.id)
        check(catalog.logo(of: .job(row)), "caddy", .program, "caddy")
    }

    func testAServiceTakesTheChoiceForItsJob() throws {
        catalog.chosen = LogoChoices(["root:com.noa.host.caddy": "sign:nginx"])
        check(catalog.logo(of: .service(app(try service("caddy", owner: "com.noa.host.caddy")))), "nginx", .chosen, nil)
        catalog.chosen = LogoChoices(["root:com.noa.host.caddy": "sign:nginx", "service:caddy": "sign:github"])
        check(catalog.logo(of: .service(app(try service("caddy", owner: "com.noa.host.caddy")))), "github", .chosen, nil)
    }

    func testAPictureOfThePersonIsCopiedAndFallsBackWhenItIsGone() throws {
        let row = try job("com.noa.caddy"), kept = own.appendingPathComponent("kept")
        catalog.chosen = LogoChoices(folder: kept)
        XCTAssertNil(catalog.chosen?.add(try file("cat.png", png), for: row.id))
        let copy = try XCTUnwrap(catalog.logo(of: .job(row)).sign?.file)
        XCTAssertEqual([copy.deletingLastPathComponent().path, copy.pathExtension], [kept.path, "png"])
        XCTAssertEqual(catalog.logo(of: .job(row)).words.name, "Your picture")
        try FileManager.default.removeItem(at: copy)
        check(catalog.logo(of: .job(row)), "caddy", .name, "Caddy")
    }

    func testAPictureThatNobodyUsesGoesAway() throws {
        let kept = own.appendingPathComponent("kept")
        var choices = LogoChoices(folder: kept)
        for id in ["a", "a", "b"] { XCTAssertNil(choices.add(try file("cat.png", png), for: id)) }
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: kept.path).count, 2)
        choices.choose(nil, for: "a")
        choices.choose("github", for: "b")
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: kept.path), [])
    }

    func testOnlyASmallPictureIsTaken() throws {
        var choices = LogoChoices(folder: own.appendingPathComponent("kept"))
        for (name, data) in ["a.png": png, "a.jpg": Data([0xFF, 0xD8, 0xFF, 0]), "a.icns": Data("icns1234".utf8)] { XCTAssertNil(choices.add(try file(name, data), for: name), name) }
        for (name, data) in ["big.png": png + Data(count: 1_048_576), "text.png": Data("hello".utf8), "a.gif": Data("GIF89a".utf8), "a.svg": Data(#"<svg xmlns="http://www.w3.org/2000/svg"/>"#.utf8), "empty.png": Data()] {
            XCTAssertNotNil(choices.add(try file(name, data), for: name), name)
            XCTAssertNil(choices.byID[name])
        }
        XCTAssertNotNil(choices.add(own.appendingPathComponent("none.png"), for: "none"))
        XCTAssertNotNil(choices.add(try file("broken.png", png), for: "broken") { _ in false })
    }

    /// A damaged setting without a name means the folder itself.
    func testAnEmptyNameIsNoPicture() throws {
        let kept = own.appendingPathComponent("kept")
        var choices = LogoChoices(folder: kept)
        XCTAssertNil(choices.add(try file("cat.png", png), for: "a"))
        choices = LogoChoices(choices.byID.merging(["b": "file:"]) { $1 }, folder: kept)
        XCTAssertNil(choices.file(for: "b"))
        choices.choose("github", for: "b")
        XCTAssertNotNil(choices.file(for: "a"), "the picture of another job is still there")
    }

    func testEveryLogoOfTheListIsPlain() throws {
        for file in try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil) where file.pathExtension == "svg" {
            let text = try String(contentsOf: file, encoding: .utf8).lowercased().replacingOccurrences(of: #"\sxmlns(:\w+)?="[^"]*""#, with: "", options: .regularExpression)
            for word in ["http", "script", "foreignobject", "@import", "<!entity"] { XCTAssertFalse(text.contains(word), "\(file.lastPathComponent) \(word)") }
        }
    }

    func testTheChoicesLiveInTheSettingsOfTheApp() throws {
        let name = "logos-test-\(UUID().uuidString)", store = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { store.removePersistentDomain(forName: name) }
        XCTAssertEqual(AppPreferences(store).logos, [:])
        AppPreferences(store).logos = ["user:a": "sign:github"]
        XCTAssertEqual(AppPreferences(store).logos, ["user:a": "sign:github"])
    }

    // MARK: - one thing, one logo

    /// Jobs, the panel of a machine, the shelf under it, the panel of a service and the pages of addresses.
    func testOneThingHasOneLogoOnEveryPage() throws {
        let fixtures = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
        let map = try JSONDecoder().decode(CLITopologyReport.self, from: Data(contentsOf: fixtures.appendingPathComponent("topology.json")))
        catalog.chosen = LogoChoices(["user:com.noa.orca": "sign:github"])
        let page = HomePage(ThingsHome(), told: ThingsTold(hasLookedAround: true), map: map, mapTrack: nil, look: HomeLook(picked: Thing.thisMac), logos: catalog, now: Date())
        let shelf = try XCTUnwrap(page.rows.items.first { $0.id == Thing.thisMac }).apps, panel = try XCTUnwrap(page.panel).parts.flatMap(\.apps)
        XCTAssertFalse(shelf.isEmpty)
        XCTAssertEqual(shelf.map(\.own), panel.map(\.own))
        var seen: [String: String] = [:]
        for service in map.services {
            let own = HumanNaming.serviceTitle(service.name), row = try job(service.ownerJob), places = (shelf + panel).filter { $0.own == own }
            let one = HomePage(ThingsHome(), told: ThingsTold(hasLookedAround: true), map: map, mapTrack: nil, look: HomeLook(picked: places[0].key(on: Thing.thisMac)), logos: catalog, now: Date())
            let logos = (places + [try XCTUnwrap(one.panel?.app)]).map { catalog.logo(of: .service($0)) }
            XCTAssertEqual(Set(logos.map { $0.sign?.picture }).count, 1, own)
            let its = catalog.logo(of: .job(row))
            if its.step != .none { XCTAssertEqual(logos[0].sign?.picture, its.sign?.picture, own) }
            seen[own] = logos[0].sign?.picture
        }
        XCTAssertEqual(seen, ["Caddy": "caddy", "1Password Connect": "1password", "Models": "ollama", "Orca": "github", "Runnerpool Hub": "runnerpool"])
    }

    /// The app does not build here, so this reads its text: no view decides on a logo in its own way.
    func testEveryViewAsksTheOneFunction() throws {
        let app = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../Sources/MiniHostApp").standardizedFileURL
        for (file, asks) in ["JobsView": [".job(row)", ".system("], "OverviewView": [".job("], "Wide/ThingPanel": [".service(app)"], "LogoPicker": [".job(row)"], "Wide/AgentPage": [".title(\"Claude\")"]] {
            let text = try String(contentsOf: app.appendingPathComponent("\(file).swift"), encoding: .utf8)
            for ask in asks { XCTAssertTrue(text.contains("logo(of: \(ask)"), "\(file) \(ask)") }
            XCTAssertFalse(text.contains("catalog.sign("), file)
        }
        // The page "All groups" draws the services of this Mac as the map does, from the same page with the choices in it.
        for (file, needs) in [("GroupsView", "HomeAppIcon(app: app"), ("HomeView", "logos: host.logos"), ("HomeView", "HomeAppIcon(app: app")] {
            XCTAssertTrue(try String(contentsOf: app.appendingPathComponent("Wide/\(file).swift"), encoding: .utf8).contains(needs), "\(file) \(needs)")
        }
    }
}

final class DayStripWordsTests: XCTestCase {
    func testTheNameOfAFailedJobNeverLiesOverTheWordNow() {
        for width in [240.0, 493, 771] {
            for now in stride(from: 0.0, through: 1, by: 0.01) {
                for slot in stride(from: 0, to: DayStrip.slots, by: 3) where DayStrip.place(slot) <= now + 0.01 {
                    for name in [20.0, 60, 130, 260, 900] {
                        let place = DayStrip.words(mark: DayStrip.place(slot) * width, now: now * width, word: 21, name: name, width: width), said = "\(width) \(now) \(slot) \(name): \(place)"
                        let word = place.now ... place.now + 21, its = place.name ... place.name + place.nameWidth
                        XCTAssertFalse(word.overlaps(its), said)
                        XCTAssertFalse(its.contains(now * width), said)
                        XCTAssertTrue(place.now >= 0 && word.upperBound <= width && place.name >= 0 && its.upperBound <= width + 0.001, said)
                        XCTAssertGreaterThanOrEqual(place.nameWidth, min(name, width / 2 - 40), said)
                    }
                }
            }
        }
    }

    func testTheNameStandsLeftOfItsMarkWhenThereIsRoom() {
        XCTAssertEqual(DayStrip.words(mark: 200, now: 220, word: 21, name: 60, width: 493).name, 133)
        XCTAssertEqual(DayStrip.words(mark: 10, now: 220, word: 21, name: 60, width: 493).name, 15)
    }
}
