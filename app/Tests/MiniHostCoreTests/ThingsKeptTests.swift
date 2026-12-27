import Foundation
@testable import MiniHostCore
import XCTest

final class ThingsKeptTests: XCTestCase {
    private let now = JobRunFormatting.parseDate("2026-12-24T07:50:00Z")!
    private lazy var dir = NSTemporaryDirectory() + "things-\(UUID().uuidString)"
    private var things: KeptFile<ThingsKept> { .things(dir: dir) }
    private var told: KeptFile<ThingsTold> { .told(dir: dir) }

    override func tearDown() { try? FileManager.default.removeItem(atPath: dir) }

    private func answer(_ name: String, at time: Date) throws -> Result<CLIResponse<ThingsReport>, CLIError> {
        let old = try HomeSample.read(name).get().value.at
        return try HomeSample.read(name) { $0.replacingOccurrences(of: #""at":"\#(old)""#, with: #""at":"\#(ISO8601DateFormatter().string(from: time))""#) }
    }

    // MARK: The clock, note 1 of the review of pull request 7166

    func testAnAnswerOfTheFutureCountsFromTheAnswerOn() throws {
        var home = ThingsHome()
        try home.take(answer("found", at: now + 30 * 86400), of: .found, now: now)
        XCTAssertEqual(home.tracks[.found]?.at, now)
        XCTAssertEqual(PageState.of(needs: [.found], home: home, asked: true, now: now + 901), .old(at: now, isReading: false))
    }

    func testAKeptAnswerOfTheFutureCountsFromTheLoadOn() throws {
        var home = ThingsHome()
        try home.take(answer("found", at: now + 86400), of: .found, now: now + 86400)
        XCTAssertNil(things.save(ThingsKept(home, told: ThingsTold())))
        guard case .content(let kept) = things.load() else { return XCTFail("not kept") }
        let again = ThingsHome(kept: kept, now: now)
        XCTAssertEqual(again.tracks[.found]?.at, now)
        XCTAssertEqual(again.seen["machine:00:11:32:0a:0b:0c"]?.at, now)
    }

    func testEachLookForTheNextReadIsALookAtTheClock() {
        var home = ThingsHome()
        home.readers = [] // only what is asked for
        home.tracks[.found] = ThingsTrack(kept: now + 86400)
        XCTAssertNil(home.next(in: .open, asked: true, now: now))
        XCTAssertEqual(home.tracks[.found]?.at, now)
    }

    // MARK: What is kept

    func testTheLastGoodAnswersComeBack() throws {
        var home = try HomeSample.home()
        try home.take(HomeSample.read("crashed", exit: 4), of: .ports)
        XCTAssertNil(things.save(ThingsKept(home, told: ThingsTold())))
        guard case .content(let kept) = things.load() else { return XCTFail("not kept") }
        let again = ThingsHome(kept: kept, now: .distantFuture)
        // A thing known only by its address has no steady ID.
        XCTAssertEqual(again.things, home.things.filter { $0.id != "machine:192.0.2.44" })
        XCTAssertEqual(again.things.count, home.things.count - 1)
        XCTAssertEqual(again.tracks[.ports]?.at, home.tracks[.ports]?.at)
        let mode = try FileManager.default.attributesOfItem(atPath: things.path)[.posixPermissions] as? Int
        XCTAssertEqual(mode, 0o600)
    }

    /// New numbers alone wait for the next write. A thing that came or went does not.
    func testOnlyAThingThatCameOrWentIsNews() throws {
        var home = try HomeSample.home()
        let first = ThingsKept(home, told: ThingsTold())
        XCTAssertTrue(first.isNews(after: nil))
        try home.take(answer("found", at: now + 300), of: .found, now: now + 300)
        let later = ThingsKept(home, told: ThingsTold())
        XCTAssertNotEqual(later, first)
        XCTAssertFalse(later.isNews(after: first))
        let gone = try XCTUnwrap(home.answers[.found]?.things.first { $0.hasSteadyID }?.id)
        XCTAssertTrue(ThingsKept(home, told: ThingsTold(things: [gone: .init(isMine: false)])).isNews(after: later))
    }

    func testTheSameContentIsNotWrittenAgain() throws {
        let number = { try FileManager.default.attributesOfItem(atPath: self.told.path)[.systemFileNumber] as? Int }
        _ = try told.tell { $0.hasLookedAround = true }.get()
        let first = try number()
        _ = try told.tell { $0.hasLookedAround = true }.get()
        XCTAssertEqual(try number(), first)
        // Another mode is not the file that this app wrote.
        chmod(told.path, 0o644)
        _ = try told.tell { $0.hasLookedAround = true }.get()
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: told.path)[.posixPermissions] as? Int, 0o600)
        // The number of a file says nothing here: Linux gives the one of a file that is gone to the next one.
        _ = try told.tell { $0.things["nas"] = .init(isMine: false) }.get()
        XCTAssertTrue(try String(contentsOfFile: told.path, encoding: .utf8).contains(#""nas":{"isMine":false}"#))
    }

    func testEachFileHasALimit() throws {
        let large = String(repeating: "x", count: KeptFile<ThingsTold>.maxSize)
        XCTAssertEqual(told.save(ThingsTold(things: [large: .init(isMine: true)]))?.message, "told.json is too large")
        XCTAssertFalse(FileManager.default.fileExists(atPath: told.path))
        var home = ThingsHome()
        let thing = try JSONDecoder().decode(Thing.self, from: Data(#"{"id":"machine:a","kind":"machine","name":"A"}"#.utf8))
        for index in 0 ..< ThingsKept.mostSeen + 5 { home.seen["machine:\(index)"] = SeenThing(thing: thing, at: now + Double(index)) }
        let kept = ThingsKept(home, told: ThingsTold())
        XCTAssertEqual(kept.seen.count, ThingsKept.mostSeen)
        XCTAssertNil(kept.seen["machine:4"])
        XCTAssertNotNil(kept.seen["machine:5"])
        let named = ThingsKept(home, told: ThingsTold(things: ["machine:0": .init(isMine: true)]))
        XCTAssertNotNil(named.seen["machine:0"], "the oldest one, and the person said that it is theirs")
        XCTAssertNil(named.seen["machine:5"])
        XCTAssertEqual(named.seen.count, ThingsKept.mostSeen)
    }

    func testOnlyAReadThatWorkedMakesAThingOld() throws {
        var home = ThingsHome()
        try home.take(answer("found", at: now), of: .found, now: now)
        home.take(.failure(CLIError("no")), of: .found, now: now + 60)
        XCTAssertEqual(home.lost.map(\.thing.name), [])
        try home.take(answer("alone", at: now + 120), of: .found, now: now + 120)
        let nas = try XCTUnwrap(home.lost.first)
        XCTAssertEqual(home.lost.map(\.thing.name), ["Attic"])
        XCTAssertEqual(nas.at, now)
        XCTAssertEqual([nas.isGone(now: now + 14 * 86400 - 1), nas.isGone(now: now + 14 * 86400)], [false, true])
    }

    func testWhatIsNotMineIsForgotten() throws {
        let home = try HomeSample.home(), id = "machine:00:11:32:0a:0b:0c"
        let kept = ThingsKept(home, told: ThingsTold(things: [id: .init(isMine: false)]))
        XCTAssertNil(kept.seen[id])
        let steady = ["machine:192.0.2.44", "machine:192.0.2.44-2", "machine:00:11:32:0a:0b:0c"].map { Thing(id: $0, kind: "machine", name: "", on: nil, needs: nil, facts: nil).hasSteadyID }
        XCTAssertEqual(steady, [false, false, true])
        XCTAssertFalse(kept.answers.values.contains { $0.things.contains { $0.id == id } })
    }

    func testADamagedFileIsPutAside() throws {
        XCTAssertEqual(things.load(), .nothing)
        for (text, aside) in [("{", "things.json.damaged"), ("{}", "things.json.damaged-2"), (#"{"schema_version":0}"#, "things.json.damaged-3"), ("", "things.json.damaged-4")] {
            try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try text.write(toFile: things.path, atomically: true, encoding: .utf8)
            XCTAssertEqual(things.load(), .damaged(aside))
            XCTAssertEqual(things.load(), .nothing)
        }
        XCTAssertEqual(try ["", "-2"].map { try String(contentsOfFile: things.path + ".damaged" + $0, encoding: .utf8) }, ["{", "{}"], "an older one is never removed")
    }

    func testAFileThatCannotBeReadStaysAndNothingIsSaved() throws {
        // As with no free file descriptor: it is there, and nobody knows what is in it.
        try FileManager.default.createDirectory(atPath: told.path + "/x", withIntermediateDirectories: true)
        XCTAssertEqual(told.load(), .unread(CLIError("told.json cannot be read")))
        XCTAssertThrowsError(try told.tell { $0.hasLookedAround = true }.get())
        XCTAssertTrue(FileManager.default.fileExists(atPath: told.path + "/x"))
        try FileManager.default.removeItem(atPath: told.path)
        let newer = #"{"schema_version":3,"content":{"words":[]}}"#
        try newer.write(toFile: told.path, atomically: true, encoding: .utf8)
        XCTAssertThrowsError(try told.tell { $0.hasLookedAround = true }.get())
        XCTAssertEqual(try String(contentsOfFile: told.path, encoding: .utf8), newer)
    }

    func testADamagedListOfWordsIsToldOnce() throws {
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o755])
        try "{".write(toFile: told.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(told.tell { $0.hasLookedAround = true }.error, CLIError("told.json was damaged. It is kept as told.json.damaged"))
        XCTAssertNoThrow(try told.tell { $0.hasLookedAround = true }.get())
        XCTAssertEqual(try FileManager.default.attributesOfItem(atPath: dir)[.posixPermissions] as? Int, 0o700)
    }

    func testNoWordIsLostBetweenTwoWriters() {
        // Not all 40 in any case: with background priority one can wait longer than its second. What counts is that a success is in the file.
        let file = told, count = NSLock()
        nonisolated(unsafe) var saved: Set<String> = []
        DispatchQueue.concurrentPerform(iterations: 40) { n in
            if case .success = file.tell({ $0.things["\(n)"] = .init(isMine: true) }) { count.withLock { _ = saved.insert("\(n)") } }
        }
        guard case .content(let all) = told.load() else { return XCTFail("not kept") }
        XCTAssertFalse(saved.isEmpty)
        XCTAssertEqual(Set(all.things.keys), saved)
        let other = open(dir + "/told.lock", O_RDWR), start = Date()
        XCTAssertEqual(flock(other, LOCK_EX), 0)
        XCTAssertEqual(told.tell { $0.things = [:] }.error, CLIError("told.json cannot be locked"), "another copy hangs")
        XCTAssertLessThan(Date().timeIntervalSince(start), 5)
        close(other)
        XCTAssertNoThrow(try told.tell { $0.hasLookedAround = true }.get())
    }

    func testWhatThePersonSaidIsAddedToTheFile() throws {
        XCTAssertNoThrow(try told.tell { $0.hasLookedAround = true }.get())
        // Another copy of the app writes too: each change starts from the file.
        XCTAssertNoThrow(try told.tell { $0.things["a"] = .init(kind: "nas") }.get())
        let all = try told.tell { $0.things["b"] = .init(isMine: false) }.get()
        XCTAssertEqual(all, ThingsTold(hasLookedAround: true, things: ["a": .init(kind: "nas"), "b": .init(isMine: false)]))
        XCTAssertEqual(told.load(), .content(all))
        XCTAssertNotNil(KeptFile<ThingsTold>.told(dir: "/dev/null/x").save(all))
    }

    // MARK: Which reader runs next

    func testTheReadersComeFromTheAnswer() throws {
        var home = ThingsHome()
        try home.learn(HomeSample.read("readers", exit: 4) { $0.replacingOccurrences(of: #""readers":["#, with: #""readers":[{"reader":"machines","ok":false,"took_ms":0},"#) }.get().value)
        XCTAssertEqual(home.readers.map(\.rawValue), ["machines", "ports", "found", "inside", "copies", "use"])
        let part = try XCTUnwrap(home.readers.first)
        home.want([part])
        XCTAssertEqual(home.next(in: .open, asked: true, now: now), part)
        try home.take(HomeSample.read("inside") { $0.replacingOccurrences(of: #""reader":"inside""#, with: #""reader":"machines""#) }, of: part)
        XCTAssertTrue(home.things.contains { $0.kind == "vm" })
        home.learn(try HomeSample.read("all") { $0.replacingOccurrences(of: #"\"readers\":\[.*?\]"#, with: #""readers":[]"#, options: .regularExpression) }.get().value)
        XCTAssertEqual(home.readers.count, 6, "an answer without a reader says nothing")
    }

    private func order(_ window: HomeWindow, readEvery: TimeInterval = 60, after minutes: Double, _ home: ThingsHome) -> [String] {
        var home = home, names: [String] = []
        for part in home.readers { home.tracks[part] = ThingsTrack(kept: now) }
        for step in 0 ..< 20 { if let part = home.next(in: window, readEvery: readEvery, asked: true, byItself: true, now: now + minutes * 60 + Double(step)) { names.append(part.rawValue) } }
        return names
    }

    func testThePace() throws {
        XCTAssertTrue(ReadPace.runsByItself)
        let home = ThingsHome(), power = try HomeSample.home([.inside])
        var shy = home
        XCTAssertNil(shy.next(in: .open, asked: false, byItself: true, now: now), "not before Look Around")
        XCTAssertEqual(order(.open, after: 4, home), [])
        XCTAssertEqual(order(.open, after: 5, home), ["ports", "found", "inside"])
        XCTAssertEqual(order(.reports, after: 5, home), ["ports", "found", "inside", "use"])
        XCTAssertEqual(order(.open, readEvery: 900, after: 14, home), [])
        XCTAssertEqual(order(.closed, after: 14, home), ["inside"])
        XCTAssertEqual(order(.closed, after: 60, home), ["ports", "found", "inside", "copies"])
        XCTAssertEqual(order(.closed, after: 1, power), ["inside"])
        XCTAssertEqual(order(.open, after: 14, power), ["inside"])
        var stopped = home
        stopped.want(home.readers)
        stopped.stopWaiting(home.readers, now: now)
        XCTAssertNil(stopped.next(in: .open, asked: true, now: now + 1), "Stop holds for one pace")
        XCTAssertEqual(stopped.next(in: .open, asked: true, now: now + 300), .ports)
    }

    /// Seconds of the processor for one read, from the table in BUILD-PLAN.md, part 3.
    private let cost = ["ports": 0.13, "found": 0.13, "inside": 0.10, "copies": 1.0, "use": 0.02, "links": 0.32, "machines": 0.15]
    private func inAnHour(_ window: HomeWindow, onBattery: Bool) -> Double {
        cost.compactMap { name, each in ReadPace.seconds(HomePart(rawValue: name), window, onBattery: onBattery, readEvery: 0).map { 3600 / $0 * each } }.reduce(0, +)
            + 3600 / (onBattery ? ReadPace.sampleOnBattery : ReadPace.sampleEvery) * 0.23 // `things sample`
    }

    func testTheReadersStayUnderTheLimit() {
        XCTAssertEqual(Set(ReadPace.minutes.keys.map(\.rawValue)), Set(cost.keys), "a row without a measurement")
        for (window, onBattery) in [(HomeWindow.closed, false), (.open, false), (.reports, false), (.closed, true), (.reports, true)] {
            XCTAssertLessThan(inAnHour(window, onBattery: onBattery), 36, "\(window), on battery: \(onBattery)") // 1% of one core
        }
    }

    /// What each tick of `hours` reads, with a start at `now`.
    private func reads(_ window: HomeWindow, _ section: AppSection = .home, trouble: Set<HostPart> = [], every: TimeInterval = 60, hours: Double = 1) -> [HostPart: Int] {
        var pace = HostPace(), count: [HostPart: Int] = [:]
        pace.starts(Set(HostPart.allCases), at: now)
        for tick in 1 ... Int(hours * 3600 / every) {
            let parts = pace.due(window, on: section, trouble: trouble, readEvery: every, now: now + Double(tick) * every)
            pace.starts(parts, at: now + Double(tick) * every)
            for part in parts { count[part, default: 0] += 1 }
        }
        return count
    }

    func testThePaceOfTheHost() {
        XCTAssertEqual(reads(.closed, .setup), [.status: 60, .devices: 12, .topology: 1, .plan: 1])
        XCTAssertEqual(reads(.open), [.status: 60, .devices: 12, .topology: 12, .plan: 12])
        for page in [AppSection.setup, .needsYou] { XCTAssertEqual(reads(.open, page)[.doctor], 12) }
        XCTAssertEqual(reads(.closed, trouble: [.topology, .doctor]), [.status: 60, .devices: 12, .topology: 12, .plan: 1], "no internet, or a failed read")
        XCTAssertEqual(reads(.open, every: 900), [.status: 4, .devices: 4, .topology: 4, .plan: 4])
        XCTAssertEqual(reads(.closed, every: 900, hours: 2), [.status: 8, .devices: 8, .topology: 2, .plan: 2])
    }

    func testTheHostAfterTheWindowOpensOrASleep() {
        var pace = HostPace()
        func due(_ window: HomeWindow, _ minutes: Double) -> Set<HostPart> { pace.due(window, on: .setup, readEvery: 60, now: now + minutes * 60) }
        XCTAssertEqual(due(.closed, 0), [.status, .devices, .topology, .plan], "nothing was read yet")
        pace.starts([.status, .devices, .topology, .plan], at: now)
        XCTAssertEqual(due(.closed, 59), [.status, .devices])
        XCTAssertEqual(due(.open, 0.5), [.doctor])
        XCTAssertEqual(due(.open, 6), Set(HostPart.allCases))
        XCTAssertEqual(due(.closed, 8 * 60), [.status, .devices, .topology, .plan])
        XCTAssertEqual(due(.closed, -10), [.status, .devices, .topology, .plan], "the clock went back")
        var reads = HostReads()
        XCTAssertEqual([reads.maxAge(.topology), reads.maxAge(.plan)], [900, 900])
        reads.isWindowOpen = false
        XCTAssertEqual([reads.maxAge(.topology), reads.maxAge(.plan), reads.maxAge(.devices), reads.maxAge(.status)], [4500, 4500, 900, 300])
    }

    /// The end of a trouble is told as soon as its start, so a map or a plan with a fault is read every 5 minutes.
    func testAFaultInTheMapOrThePlanIsReadAgainSoon() throws {
        func fixture<T: CLIReport>(_ name: String, _ change: (inout [String: Any]) -> Void = { _ in }) throws -> T {
            let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/\(name).json")
            var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
            change(&object)
            return try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
        }
        func map(_ change: (inout [String: Any]) -> Void = { _ in }) throws -> CLITopologyReport { try fixture("topology", change) }
        XCTAssertFalse(try map().hasFault, "an old speed test and a full disk are no fault of the map")
        XCTAssertTrue(try map { $0["errors"] = ["asus probe failed"] }.hasFault)
        XCTAssertTrue(try map { $0["network"] = NSNull() }.hasFault)
        XCTAssertTrue(try map {
            var network = $0["network"] as? [String: Any] ?? [:], mesh = network["mesh"] as? [String: Any] ?? [:]
            mesh["state"] = "blind"
            network["mesh"] = mesh
            $0["network"] = network
        }.hasFault, "a silent router")
        XCTAssertFalse(try map {
            var net = $0["network"] as? [String: Any] ?? [:]
            net["mesh"] = (net["mesh"] as? [String: Any] ?? [:]).merging(["state": "blind", "nodes": [[String: Any]](), "reason": "not set up on this host"]) { $1 }
            net["dns"] = (net["dns"] as? [String: Any] ?? [:]).merging(["verdict": "unreachable"]) { $1 }
            $0["network"] = net
        }.hasFault, "no router is set up")

        let fine: CLIPlanReport = try fixture("plan") { $0["steps"] = [Any]() }, steps: CLIPlanReport = try fixture("plan")
        let bad: CLIPlanReport = try fixture("plan") { ($0["steps"], $0["errors"]) = ([Any](), ["df probe failed"]) }
        let ok: CLIApplyResult = try fixture("apply-dry-run-ok"), locked: CLIApplyResult = try fixture("apply-dry-run-ok") { $0["error_code"] = "lock_held" }
        XCTAssertEqual([fine.hasFault, steps.hasFault, bad.hasFault, ok.hasFault, locked.hasFault], [false, true, true, false, true])
    }

    /// The numbers of the lead, measured on the Mac mini on 24 December 2026. A tick costs 0.39 s with the internet and the disks, and each tenth one reads the slow parts again for 2.03 s.
    /// The goal is 50 s with the app itself, which took 11 s, so this is not there yet. The devices and the nodes have no number. The test only stops a step back.
    func testTheHostWithNoWindowGetsNoDearer() {
        let cost: [HostPart: Double] = [.status: (9 * 0.39 + 2.03) / 10, .topology: 1.80, .plan: 2.28, .doctor: 1.95]
        let host = reads(.closed).reduce(0) { $0 + (cost[$1.key] ?? 0) * Double($1.value) }
        XCTAssertLessThan(host + inAnHour(.closed, onBattery: false), 46)
    }

    func testReadsStartApartAndNeverTwice() {
        var home = ThingsHome()
        home.readers = [] // only what is asked for
        home.want([.found, .ports, .found])
        XCTAssertEqual(home.next(in: .open, asked: true, now: now), .found)
        XCTAssertNil(home.next(in: .open, asked: true, now: now + 1))
        home.want([.found])
        XCTAssertEqual(home.next(in: .open, asked: true, now: now + 2), .ports)
        XCTAssertNil(home.next(in: .open, asked: true, now: now + 4), "found still reads")
        home.take(.failure(CLIError("no")), of: .found, now: now + 5)
        XCTAssertEqual(home.next(in: .open, asked: true, now: now + 6), .found)
    }

    func testAnAnswerWithASleepInItIsDropped() throws {
        var home = ThingsHome()
        home.readers = [] // only what is asked for
        home.want([.found, .ports])
        XCTAssertEqual(home.next(in: .open, asked: true, now: now), .found)
        home.sleeps()
        home.wakes(now: now + 3600)
        try home.take(answer("found", at: now), of: .found, now: now + 3601)
        XCTAssertEqual(home.things, [])
        XCTAssertNil(home.tracks[.found]?.track.error)
        XCTAssertEqual(PageState.of(needs: [.found], home: home, asked: true, now: now + 3601), .firstScan(waiting: [.found]))
        XCTAssertNil(home.next(in: .open, asked: true, now: now + 3609), "the network needs a moment")
        XCTAssertEqual(home.next(in: .open, asked: true, now: now + 3610), .ports)
        XCTAssertEqual(home.next(in: .open, asked: true, now: now + 3612), .found)
        try home.take(answer("found", at: now + 3612), of: .found, now: now + 3613)
        XCTAssertFalse(home.things.isEmpty)
        home.want([.ports])
        XCTAssertNil(home.next(in: .open, asked: true, now: now + 3614), "ports still reads")
        home.want([.ports])
        home.stopWaiting([.ports], now: now + 3614)
        XCTAssertEqual(home.tracks[.ports]?.track.isReading, true, "the command has not ended, so no second one starts")
        home.sleeps()
        try home.take(answer("ports", at: now), of: .ports, now: now + 3615)
        XCTAssertNil(home.answers[.ports])
        XCTAssertEqual(home.wanted, [], "Stop is stronger than the sleep")
    }

    // MARK: The command

    /// Ends one second after it was asked to, as a reader that still saves what it has.
    private let slow = ["-c", "trap 'sleep 1; echo saved; exit 4' TERM; echo start; while :; do sleep 0.1; done"]

    func testTheCommandGetsTimeToEnd() {
        XCTAssertEqual(SystemProcessRunner(grace: 4).run("/bin/sh", args: slow, home: "/", timeout: 0.5).stdout, "start\nsaved\n")
        XCTAssertEqual(SystemProcessRunner().run("/bin/sh", args: slow, home: "/", timeout: 0.5).stdout, "start\n", "all others end as before")
    }

    func testStopEndsTheCommand() {
        let stop = CommandStop(), start = Date()
        DispatchQueue.global().asyncAfter(deadline: .now() + 0.8) { stop.pull() } // a second Stop is not the exit
        DispatchQueue.global().asyncAfter(deadline: .now() + 0.5) { stop.pull() }
        let out = SystemProcessRunner(grace: 4, stop: stop).run("/bin/sh", args: slow, home: "/", timeout: 30)
        XCTAssertEqual([out.stdout, "\(out.timedOut)"], ["start\nsaved\n", "false"])
        XCTAssertLessThan(Date().timeIntervalSince(start), 5)
        XCTAssertEqual(SystemProcessRunner(grace: 4, stop: stop).run("/bin/sh", args: ["-c", "sleep 20"], home: "/", timeout: 30).stdout, "", "pulled before the start")
        XCTAssertLessThan(Date().timeIntervalSince(start), 8)
    }
}
