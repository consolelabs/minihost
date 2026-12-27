import Foundation
@testable import MiniHostCore
import XCTest

/// When the app takes a sample for Reports, by a clock that the test turns, and what the delete touches.
final class UseSamplingTests: XCTestCase {
    private let start = JobRunFormatting.parseDate("2026-12-23T00:00:00Z")!
    private let good = CLIResponse(value: UseSampled(schemaVersion: 1, stored: true, stopped: nil, error: nil, gaps: []), exitCode: 0)
    private func bad(_ why: String, of what: String = "Load of the GPU", stored: Bool = false) -> CLIResponse<UseSampled> {
        CLIResponse(value: UseSampled(schemaVersion: 1, stored: stored, stopped: nil, error: nil, gaps: [ThingGap(what: what, why: why, right: nil)]), exitCode: 4)
    }
    /// One look at the clock each half minute, as the app does it. A sample takes 5 seconds. Gives the minutes in which one started.
    private func run(_ home: inout ThingsHome, _ minutes: Range<Int>, asked: Bool = true) -> [Int] {
        (minutes.lowerBound * 2 ..< minutes.upperBound * 2).compactMap { half in
            let now = start + Double(half) * 30
            guard home.nextSample(asked: asked, now: now) else { return nil }
            XCTAssertFalse(home.nextSample(asked: asked, now: now + 4), "never two at once")
            XCTAssertTrue(home.sampling.ends(.success(good)))
            return half / 2
        }
    }
    private func answer(_ reader: String, _ things: String) throws -> CLIResponse<ThingsReport> {
        let text = #"{"schema_version":1,"at":"2026-12-23T00:00:00Z","readers":[{"reader":"\#(reader)","ok":true}],"gaps":[],"things":[\#(things)]}"#
        return CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)
    }
    private func onBattery(_ isOn: Bool) throws -> CLIResponse<ThingsReport> {
        try answer("inside", #"{"id":"ups:one","kind":"ups","name":"UPS","facts":[{"name":"on_battery","value":\#(isOn),"sure":"read","source":"pmset","at":"2026-12-23T00:00:00Z","max_age_ns":0}]}"#)
    }
    func testADay() {
        var home = ThingsHome()
        XCTAssertEqual(run(&home, 0 ..< 10, asked: false), [], "nothing before Look Around")
        XCTAssertEqual(run(&home, 10 ..< 24 * 60), Array(stride(from: 10, to: 24 * 60, by: 5)))
    }
    func testOnBattery() throws {
        var home = ThingsHome()
        home.take(.success(try onBattery(true)), of: .inside, now: start)
        XCTAssertEqual(run(&home, 0 ..< 60), [0, 15, 30, 45])
        home.take(.success(try onBattery(false)), of: .inside, now: start)
        XCTAssertEqual(run(&home, 60 ..< 71), [60, 65, 70])
        XCTAssertFalse(home.nextSample(readEvery: 900, asked: true, now: start + 80 * 60), "the lowest pace of the settings counts too")
        XCTAssertTrue(home.nextSample(readEvery: 900, asked: true, now: start + 85 * 60))
    }
    func testSleep() {
        var home = ThingsHome()
        XCTAssertEqual(run(&home, 0 ..< 7), [0, 5])
        home.sleeps()
        XCTAssertEqual(run(&home, 7 ..< 120), [], "also when macOS wakes for a moment in the night")
        home.wakes(now: start + 120 * 60)
        XCTAssertFalse(home.nextSample(asked: true, now: start + 120 * 60 + 9), "not before the reads")
        XCTAssertEqual(run(&home, 120 ..< 126), [120, 125], "one after it, then the pace")
        // A sleep in the middle of a sample: its end is no fault, whatever it says.
        XCTAssertTrue(home.nextSample(asked: true, now: start + 131 * 60))
        for _ in 0 ..< 3 {
            home.sampling.isRunning = true
            home.sleeps()
            XCTAssertFalse(home.sampling.ends(.failure(CLIError("late", kind: .timedOut))))
        }
        XCTAssertNil(home.sampling.trouble)
        XCTAssertEqual(run(&home, 140 ..< 150), [], "macOS never told the wake")
        home.sampling.isSeen()
        XCTAssertEqual(run(&home, 150 ..< 151), [150])
    }
    func testTheSwitch() {
        var home = ThingsHome()
        XCTAssertEqual(run(&home, 0 ..< 6), [0, 5])
        home.sampling.turn(on: false)
        XCTAssertEqual(run(&home, 6 ..< 60), [])
        home.sampling.turn(on: true)
        XCTAssertEqual(run(&home, 60 ..< 66), [60, 65])
        for isOn in [false, true, false, true] { home.sampling.turn(on: isOn) }
        XCTAssertEqual(run(&home, 66 ..< 68), [], "to press it often makes no more samples")
    }
    func testTheClockWentBack() {
        var home = ThingsHome()
        XCTAssertEqual(run(&home, 600 ..< 606), [600, 605])
        XCTAssertEqual(run(&home, 300 ..< 311), [300, 305, 310], "it does not wait five hours")
    }
    func testASampleRunsAlone() {
        var home = ThingsHome()
        home.readers = [] // only what is asked for
        home.want([.ports, .found])
        XCTAssertFalse(home.nextSample(asked: true, now: start), "what the person waits for goes first")
        XCTAssertEqual(home.next(in: .open, asked: true, now: start), .ports)
        XCTAssertEqual(home.next(in: .open, asked: true, now: start + 2), .found)
        home.take(.failure(CLIError("no")), of: .ports, now: start + 3)
        XCTAssertFalse(home.nextSample(asked: true, now: start + 4), "found still reads")
        home.take(.failure(CLIError("no")), of: .found, now: start + 5)
        XCTAssertTrue(home.nextSample(asked: true, now: start + 5))
        home.want([.ports])
        XCTAssertNil(home.next(in: .open, asked: true, now: start + 9), "no read beside a sample")
        _ = home.sampling.ends(.success(good))
        XCTAssertEqual(home.next(in: .open, asked: true, now: start + 10), .ports)
    }
    func testThreeFailuresInARowSayWhy() throws {
        var home = ThingsHome()
        let catalog = SignCatalog.read(URL(fileURLWithPath: #filePath).appendingPathComponent("../../../docs/design/signs").standardizedFileURL)
        func lead() -> String? { UseReport.of(.summary, home: home, catalog: catalog, now: start).line?.lead }
        home.take(.success(try answer("use", "")), of: .use, now: start)
        for why in ["one", "two"] { XCTAssertFalse(home.sampling.ends(.success(bad(why)))) }
        XCTAssertNil(home.sampling.trouble ?? lead())
        _ = home.sampling.ends(.success(bad("ioreg did not answer in time")))
        XCTAssertEqual(home.sampling.trouble, "Load of the GPU: ioreg did not answer in time")
        XCTAssertEqual(lead(), "Mini Host could not measure three times in a row.")
        _ = home.sampling.ends(.success(good))
        XCTAssertNil(home.sampling.trouble ?? lead())
        for _ in 0 ..< 3 { _ = home.sampling.ends(.success(CLIResponse(value: UseSampled(schemaVersion: 1, stored: false, stopped: nil, error: nil, gaps: []), exitCode: 4))) }
        XCTAssertNil(home.sampling.trouble, "the first look at the counters stores nothing, and that is no fault")
        XCTAssertTrue(home.sampling.ends(.success(bad("ps ended with error 127", of: UseSampled.programs, stored: true))), "the disks are stored")
        XCTAssertTrue(home.sampling.hasFailed, "and Reports gets no program from it")
        home.sampling.turn(on: false)
        XCTAssertEqual(lead(), "Mini Host does not measure now.")
        home.sampling.turn(on: true)
        home.sampling.isAsked = false
        XCTAssertEqual(lead(), "Mini Host does not measure yet.")
    }
    func testASampleThatHangsHasAnEnd() throws {
        let home = try folder(), cli = "\(home)/minihost"
        try "#!/bin/sh\ntrap '' TERM\necho \"$@\" > '\(home)/args'\nwhile :; do sleep 0.1; done\n".write(toFile: cli, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli)
        let began = Date()
        let answer = MinihostCLIClient(binaryPath: cli, configPath: nil, home: home, runner: SystemProcessRunner(grace: 0.2)).sampleUse(timeout: 1)
        XCTAssertLessThan(Date().timeIntervalSince(began), 5)
        XCTAssertEqual(answer.error?.kind, .timedOut)
        XCTAssertEqual(try String(contentsOfFile: "\(home)/args", encoding: .utf8), "things sample --json --timeout 1s\n")
        var all = ThingsHome()
        XCTAssertTrue(all.nextSample(asked: true, now: start))
        XCTAssertFalse(all.sampling.ends(answer))
        XCTAssertFalse(all.nextSample(asked: true, now: start + 60), "a fault is tried again with the next one, not at once")
        XCTAssertTrue(all.nextSample(asked: true, now: start + 300))
    }
    private func folder() throws -> String {
        let path = NSTemporaryDirectory() + "use-\(UUID().uuidString)"
        try FileManager.default.createDirectory(atPath: path, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        return path
    }
    private func write(_ paths: String...) throws {
        for path in paths {
            try FileManager.default.createDirectory(atPath: (path as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
            try "x".write(toFile: path, atomically: false, encoding: .utf8)
        }
    }
    private func all(_ home: String) throws -> [String] { try FileManager.default.subpathsOfDirectory(atPath: home).filter { !$0.hasPrefix(".local/state/minihost/use/lock") && $0.contains(".") }.filter { !FileManager.default.fileExists(atPath: "\(home)/\($0)/.") }.sorted() }
    func testDeleteTouchesOnlyWhatTheCLIWrote() throws {
        let home = try folder(), use = MeasuredUse.folder(home: home), near = "\(home)/.local/state/minihost"
        XCTAssertNil(MeasuredUse.delete(home: home), "nothing there is no fault")
        XCTAssertFalse(FileManager.default.fileExists(atPath: near), "and nothing is made")
        try write("\(use)/2026-12-23.jsonl", "\(use)/2026-12-22.jsonl.new", "\(use)/2026-12-23.v2.jsonl", "\(use)/2026-12-22.v2.jsonl.new", "\(use)/last.json", "\(use)/last.json.new")
        let others = ["\(use)/notes.txt", "\(use)/last.json\n", "\(use)/2026-12-23.jsonl.txt", "\(use)/old/2026-12-23.jsonl", "\(near)/found.json", "\(near)/2026-12-23.jsonl", "\(near)/use-old/last.json", "\(home)/secret.jsonl"]
        for path in others { try write(path) }
        // A link with a name of ours goes, and the file behind it stays.
        try FileManager.default.createSymbolicLink(atPath: "\(use)/2026-12-01.jsonl", withDestinationPath: "\(home)/secret.jsonl")
        let sample = open("\(use)/lock", O_CREAT | O_RDWR, 0o600), before = try all(home)
        XCTAssertEqual(flock(sample, LOCK_EX), 0)
        XCTAssertEqual(MeasuredUse.delete(home: home, wait: 0.1)?.message, "A sample is running. Try again in a minute.")
        XCTAssertEqual(try all(home), before)
        close(sample)
        XCTAssertNil(MeasuredUse.delete(home: home))
        XCTAssertEqual(try all(home), others.map { String($0.dropFirst(home.count + 1)) }.sorted())
    }
    func testDeleteTakesWhatTheAppPutAside() throws {
        let home = try folder(), app = "\(home)/.local/state/minihost-app", stay = ["issues.json.damaged", "things.json", "things.json.damaged-2.txt", "told.json.damaged"]
        for name in stay + ["things.json.damaged", "things.json.damaged-2"] { try write("\(app)/\(name)") }
        XCTAssertNil(MeasuredUse.delete(home: home), "also when the CLI stored nothing")
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: app).sorted(), stay)
        try write("\(MeasuredUse.folder(home: home))/last.json", "\(app)/things.json.damaged/a.txt")
        XCTAssertEqual(MeasuredUse.delete(home: home)?.message, "1 of 1 files in \(app) could not be deleted.")
    }
    func testDeleteWithoutALockDeletesNothing() throws {
        let home = try folder(), use = MeasuredUse.folder(home: home), aside = "\(home)/.local/state/minihost-app/things.json.damaged"
        try write("\(home)/secret.txt", "\(use)/last.json", aside)
        try FileManager.default.createSymbolicLink(atPath: "\(use)/lock", withDestinationPath: "\(home)/secret.txt")
        XCTAssertEqual(MeasuredUse.delete(home: home)?.message, "The measured use cannot be locked, so nothing was deleted.")
        XCTAssertEqual(["\(use)/last.json", aside, "\(home)/secret.txt"].map { try? String(contentsOfFile: $0, encoding: .utf8) }, ["x", "x", "x"])
    }
    func testDeleteNeverFollowsALink() throws {
        let home = try folder(), other = try folder(), use = MeasuredUse.folder(home: home)
        try write("\(other)/2026-12-23.jsonl", "\(home)/.local/state/minihost/found.json")
        try FileManager.default.createSymbolicLink(atPath: use, withDestinationPath: other)
        XCTAssertNotNil(MeasuredUse.delete(home: home))
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: other), ["2026-12-23.jsonl"], "not even a lock is made there")
    }
    func testDeleteForgetsTheKeptAnswerToo() throws {
        var home = ThingsHome()
        let use = try answer("use", "")
        home.take(.success(use), of: .use, now: start)
        home.forgetUse()
        XCTAssertEqual([home.answers[.use] == nil, home.tracks[.use] == nil], [true, true])
        // A read that began before the delete brings the old numbers.
        home.readers = []
        home.want([.use])
        XCTAssertEqual(home.next(in: .reports, asked: true, now: start), .use)
        home.forgetUse()
        home.take(.success(use), of: .use, now: start + 1)
        XCTAssertNil(home.answers[.use])
        XCTAssertEqual(home.wanted, [.use])
    }
    /// The limit in Settings is the one that the CLI keeps.
    func testTheLimitIsTheOneOfTheCLI() throws {
        let go = URL(fileURLWithPath: #filePath).appendingPathComponent("../../../../internal/things").standardizedFileURL
        let store = try String(contentsOf: go.appendingPathComponent("use/store.go"), encoding: .utf8), sample = try String(contentsOf: go.appendingPathComponent("use/sample.go"), encoding: .utf8)
        XCTAssertTrue(store.contains("maxStore            = \(MeasuredUse.most >> 20) << 20"))
        XCTAssertTrue(try String(contentsOf: go.appendingPathComponent("home/home.go"), encoding: .utf8).contains(#"filepath.Join(home, ".local", "state", "minihost", "use")"#))
        XCTAssertTrue(sample.contains("{\"\(UseSampled.programs)\", \"ps\""))
        let step = try XCTUnwrap(sample.range(of: #"const maxStep = \d+"#, options: .regularExpression).flatMap { Double(sample[$0].dropFirst(16)) })
        XCTAssertLessThan(ReadPace.sampleOnBattery + 60, step * 60, "or nothing counts as measured on battery")
    }
}
