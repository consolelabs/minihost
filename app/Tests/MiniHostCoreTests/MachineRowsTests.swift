import Foundation
@testable import MiniHostCore
import XCTest

private extension ThingsHome {
    /// As if these reads had just ended. A reader with neither an answer nor an error waits for its turn.
    init(answers: [HomePart: ThingsReport], errors: [HomePart: CLIError] = [:], now: Date) {
        self.init()
        if answers[.machines] != nil { readers.append(.machines) }
        for (part, answer) in answers { take(.success(CLIResponse(value: answer, exitCode: 0)), of: part, now: now) }
        for (part, error) in errors { take(.failure(error), of: part, now: now) }
        want(readers.filter { answers[$0] == nil && errors[$0] == nil && $0 != .use })
    }
}

/// The page Machines on the home of Noa: rows, words, order and what is pale.
final class MachineRowsTests: XCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa")
    private let morning = "2026-12-23T07:50:00Z", evening = "2026-12-23T21:40:00Z"

    /// - Parameter change: old and new text in the file of a reader, for a case that Noa does not have.
    private func answers(_ scene: String, change: [(HomePart, String, String)] = []) throws -> [HomePart: ThingsReport] {
        let scenes = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("scenes.json"))) as? [String: [String: Any]])
        var all: [HomePart: ThingsReport] = [:]
        for (name, file) in try XCTUnwrap(scenes[scene]?["answers"] as? [String: String]) {
            var text = try String(contentsOf: folder.appendingPathComponent(file), encoding: .utf8)
            for (part, old, new) in change where part.rawValue == name {
                XCTAssertTrue(text.contains(old), "\(file) has no \(old)")
                text = text.replacingOccurrences(of: old, with: new)
            }
            all[HomePart(rawValue: name)] = try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8))
        }
        return all
    }

    private func page(_ answers: [HomePart: ThingsReport], errors: [HomePart: CLIError] = [:], asked: Bool = true, at: String, now: String? = nil, told: [String: ThingsTold.Word] = [:]) throws -> MachinesPage {
        let read = try XCTUnwrap(JobRunFormatting.parseDate(at)), seen = try XCTUnwrap(JobRunFormatting.parseDate(now ?? at))
        return MachinesPage(home: ThingsHome(answers: answers, errors: errors, now: read), told: ThingsTold(hasLookedAround: asked, things: told), jobs: 48, now: seen)
    }

    private func lines(_ page: MachinesPage, _ id: String) throws -> [String] {
        try XCTUnwrap(page.panel(id)).groups.map { ([$0.title] + $0.lines.map { "\($0.name): \($0.value)" } + [$0.text]).filter { !$0.isEmpty }.joined(separator: "; ") }
    }

    func testTheMorningHasTheOrderAndTheWordsOfTheBoard() throws {
        let page = try page(answers("machines"), at: morning)
        XCTAssertEqual(page.words, "6 machines, 1 not known. Checked \(HumanNaming.dayOrTime(morning, now: page.now))")
        XCTAssertEqual(page.atHome.map { [$0.name, $0.word] }, [
            ["Studio mini", "Up"], ["A Linux computer", "Which one is it?"], ["Build", "Up"], ["Attic NAS", "Up"], ["Noa's MacBook Air", "Up"], ["garage-ups", "On mains power"],
        ])
        XCTAssertEqual([page.atHome[3].detail, page.atHome[5].detail], ["Storage box, Synology DS923+", "38 minutes, 86% charged"])
        XCTAssertEqual(page.atHome.map(\.sign), [.mini, .any, .mini, .nas, .book, .ups])
        XCTAssertEqual(page.rented.map { [$0.name, $0.word] }, [["Osaka", "Up"]])
        XCTAssertEqual(page.atHome[0].spoken, "Studio mini, Up, 48 jobs, 3 virtual machines")
        XCTAssertEqual(page.picked(nil)?.id, Thing.thisMac)

        let panel = try XCTUnwrap(page.panel(Thing.thisMac)), bar = try XCTUnwrap(panel.bar)
        XCTAssertEqual(panel.sentence, "It is a Mac, with three more machines inside.")
        XCTAssertEqual([bar.title] + bar.parts.map(\.label) + [bar.free ?? "-"], ["Memory, 64 GB", "24", "12", "8", "20 free"])
        XCTAssertNil(panel.button)
        // Which one runs, what fits and where the copy is are guesses, and they say so.
        XCTAssertEqual(try lines(page, Thing.thisMac), [
            "Home server: 24 GB, runs; Windows: 12 GB, runs; Test: 8 GB, asleep", "One more; One of 16 GB fits, a guess. macOS needs the rest.",
            "How sure; Whether one is running is a guess from its files.", "Backups; Newest: 2 hours, on itself, a guess",
        ])
        XCTAssertEqual(try lines(page, "machine:90:09:d0:00:00:12"), ["Disks; Space: Not read", "Backups; Newest: Not read"])
    }

    func testTheEveningNeedsALook() throws {
        let page = try page(answers("machines-evening"), at: evening)
        XCTAssertTrue(page.words.hasPrefix("2 machines need a look. Checked "), page.words)
        XCTAssertEqual(page.atHome.map(\.word), ["Memory is full", "Which one is it?", "Up", "Up", "Asleep", "On mains power", "Up"])
        XCTAssertEqual(page.rented.map { [$0.word, "\($0.tone)"] }, [["Down", "err"]])
        XCTAssertFalse(page.rented[0].spoken.contains("old"), page.rented[0].spoken)
        let panel = try XCTUnwrap(page.panel(Thing.thisMac))
        XCTAssertEqual(panel.sentence, "Windows takes more than the other two together.")
        XCTAssertEqual(panel.bar?.parts.map(\.ink), [.high, .first, .later])
        XCTAssertNil(panel.bar?.free)
        guard case .makeRoom? = panel.button else { return XCTFail("no button to make room") }
        XCTAssertEqual(page.panel("machine:noa-osaka")?.button, .tryAgain)
        XCTAssertEqual(try lines(page, "machine:home-hub.local"), ["Rooms; All rooms: Not read"])
    }

    func testTheMachineButtonHasTheDrawingAndTheModelOfItsMachine() throws {
        let now = try XCTUnwrap(JobRunFormatting.parseDate(morning)), home = try ThingsHome(answers: answers("machines"), now: now)
        let faces = ["noa-osaka", "air", "nobody"].map { home.face(of: $0, told: ThingsTold(), now: now) }
        XCTAssertEqual(faces.map { $0.sign }, [.vps, .book, .any])
        XCTAssertEqual([faces[0].model, faces[2].model], ["Rented server", ""])
    }

    func testAnOldNumberOfTheBatteryIsNotShown() throws {
        let row = try XCTUnwrap(page(answers("machines"), at: morning, now: "2026-12-23T07:52:00Z").atHome.first { $0.sign == .ups })
        XCTAssertEqual([row.word, row.detail], ["Not read", ""])
        XCTAssertEqual(row.tone, .muted)
    }

    func testNoneAndNotReadAreTwoThings() throws {
        var answers = try answers("machines")
        answers[.inside] = try JSONDecoder().decode(ThingsReport.self, from: Data(#"{"schema_version":1,"at":"\#(morning)","readers":[{"reader":"inside","ok":true}],"things":[],"gaps":[]}"#.utf8))
        XCTAssertEqual(try lines(page(answers, at: morning), Thing.thisMac), ["Memory; All of it: Not read", "Virtual machines: None", "Backups; Newest: 2 hours, on itself, a guess"])
        XCTAssertNil(try page(answers, at: morning).atHome.first { $0.sign == .ups }, "a home without a battery has no row for it")
        answers[.inside] = nil
        XCTAssertEqual(try lines(page(answers, errors: [.inside: CLIError("x", kind: .timedOut)], at: morning), Thing.thisMac)[1], "Virtual machines: Not read")
    }

    func testARentedServerThatNobodyHeardIsNeverDown() throws {
        let silent = try page(answers("machines", change: [(.machines, "\"alive\"", "\"other\"")]), at: morning)
        XCTAssertFalse((silent.atHome + silent.rented).contains { $0.word == "Down" })
        // Its last word is kept with its time, and it is pale.
        let old = try page(answers("machines-evening", change: [(.machines, "2026-12-23T21:28", "2026-12-20T21:28")]), at: evening).rented[0]
        XCTAssertEqual(old.word, "Down")
        XCTAssertTrue(old.spoken.contains(", Down, old"), "it differs only by its colour, so VoiceOver says it: \(old.spoken)")
        XCTAssertTrue(old.isPale)
        XCTAssertEqual(old.tone, .muted)
    }

    func testTheLaptopTakesTheNameOfTheHomeNetworkAsAGuess() throws {
        XCTAssertTrue(try lines(page(answers("machines"), at: morning), "machine:air").contains("How sure; Matched to Noa's MacBook Air on your network by name. A guess."))
        // The laptop of the morning has the new helper, the one of the evening the older one.
        func laptop(_ page: MachinesPage) throws -> String { try lines(page, "machine:air").joined(separator: "; ") }
        let told = try laptop(page(answers("machines"), at: morning)), older = try laptop(page(answers("machines-evening"), at: evening))
        XCTAssertTrue(told.contains("Memory: 41% free; Virtual machines: dev; ") && told.hasSuffix("Newest: 1 day"), told)
        XCTAssertTrue(older.contains("Memory: Not read; Virtual machines: Not read; ") && older.hasSuffix("Newest: Not read"), older)
        XCTAssertTrue(try laptop(page(answers("machines", change: [(.machines, #"["dev"]"#, "[]")]), at: morning)).contains("Virtual machines: None"))
        var both = try answers("machines-evening")
        both[.found] = try answers("machines", change: [(.found, morning, evening)])[.found]
        let page = try page(both, at: evening)
        XCTAssertEqual(page.atHome.filter { $0.sign == .book }.count, 1)
        XCTAssertEqual(page.panel("machine:air")?.sentence, "Two answers disagree. The Hub says it sleeps, but something on the home network answers with its name.")
    }

    func testTheWordOfThePersonWins() throws {
        let linux = "machine:a0:e7:0b:00:00:21"
        XCTAssertEqual(try page(answers("machines"), at: morning, told: [linux: .init(kind: "nas")]).atHome.first { $0.id == linux }?.sign, .nas)
        XCTAssertNil(try page(answers("machines"), at: morning, told: [linux: .init(isMine: false)]).atHome.first { $0.id == linux })
    }

    func testTheEightStates() throws {
        let all = try answers("machines"), needs: [HomePart] = [.found, .inside, .copies]
        func failed(_ kind: CLIError.Kind) -> [HomePart: CLIError] { Dictionary(uniqueKeysWithValues: needs.map { ($0, CLIError("x", kind: kind)) }) }
        XCTAssertEqual(try page([:], asked: false, at: morning).state, .invite)
        XCTAssertEqual(try page([:], errors: failed(.missing), at: morning).state, .noHelper)
        XCTAssertEqual(try page([:], errors: failed(.timedOut), at: morning).trouble?.lead, "Nothing was read.")
        XCTAssertEqual(try page([.inside: XCTUnwrap(all[.inside])], at: morning).words, "Looking around. Nothing is changed")

        let part = try page(all.filter { $0.key != .found }, errors: [.found: CLIError("x", kind: .timedOut)], at: morning)
        XCTAssertEqual(part.trouble?.lead, "The home network was not read.")
        XCTAssertNil(part.atHome.first { $0.sign == .nas })

        let old = try page(all, at: morning, now: "2026-12-23T10:50:00Z")
        XCTAssertTrue(old.words.hasSuffix(", 3 hours old"), old.words)
        XCTAssertTrue((old.atHome + old.rented).allSatisfy { $0.isPale && $0.word == ($0.isRented ? "Up at \(time("2026-12-23T07:48:00Z", old))" : "Seen 3 hours ago") })
        XCTAssertNil(old.panel(Thing.thisMac)?.bar)

        var held = try answers("seen")
        held[.found] = try JSONDecoder().decode(ThingsReport.self, from: Data(#"{"schema_version":1,"at":"\#(morning)","readers":[{"reader":"found","ok":true}],"things":[],"gaps":[{"what":"The home network","why":"nothing answered","right":"Local Network"}]}"#.utf8))
        let alone = try page(held, at: morning)
        guard case .onlyThisMac = alone.state else { return XCTFail("\(alone.state)") }
        XCTAssertEqual(alone.atHome.map(\.id), [Thing.thisMac])
        XCTAssertNil(alone.trouble)
    }

    private func row(_ page: MachinesPage, _ id: String) throws -> MachineRow { try XCTUnwrap((page.atHome + page.rented).first { $0.id == id }) }
    private func time(_ at: String, _ page: MachinesPage) -> String { HumanNaming.dayOrTime(at, now: page.now) }
    /// An answer of one reader, as the CLI writes it.
    private func answer(_ reader: String, at: String, things: String = "", gaps: String = "") throws -> ThingsReport {
        try JSONDecoder().decode(ThingsReport.self, from: Data(#"{"schema_version":1,"at":"\#(at)","readers":[{"reader":"\#(reader)","ok":true}],"things":[\#(things)],"gaps":[\#(gaps)]}"#.utf8))
    }

    func testAMachineWasSeenWhenItWasHeardAndNotWhenTheReaderRan() throws {
        let page = try page(answers("machines-evening"), at: evening, now: "2026-12-23T22:00:00Z"), osaka = "machine:noa-osaka", air = "machine:air"
        let heard = (osaka: time("2026-12-23T21:28:00Z", page), air: time("2026-12-23T18:52:00Z", page))
        XCTAssertEqual([try row(page, osaka).word, try row(page, osaka).detail], ["Down", "Seen \(heard.osaka)"])
        XCTAssertEqual(page.panel(osaka)?.sentence, "It gave its last answer at \(heard.osaka).")
        XCTAssertEqual([try row(page, air).word, try row(page, air).detail], ["Seen 3 hours ago", "Disk 74% full. Seen \(heard.air)"])
        XCTAssertEqual(page.panel(air)?.sentence, "It gave its last answer at \(heard.air).")
        XCTAssertTrue(try row(page, osaka).isPale && row(page, air).isPale)
    }

    func testAMachineOfTheConfigSaysWhyItWasNotRead() throws {
        func thing(_ id: String, _ name: String, _ facts: String = "") -> String { #"{"id":"machine:\#(id)","kind":"machine","name":"\#(name)","facts":[\#(facts)]}"# }
        func fact(_ name: String, _ value: String) -> String { #"{"name":"\#(name)","value":\#(value),"sure":"read","source":"x","at":"\#(morning)","max_age_ns":0}"# }
        var all = try answers("machines")
        all[.machines] = try answer("machines", at: morning, things: [
            thing("air", "Air", fact("state", #""unread""#)), thing("far", "Far"), thing("shut", "Shut"), thing("old", "Old", fact("alive", "false")), thing("part", "Part", fact("state", #""up""#) + "," + fact("memory_free", "41")),
        ].joined(separator: ","), gaps: [
            #"{"what":"The state of Air","why":"There is no saved answer that can be used, `minihost fleet status` makes a new one"}"#,
            #"{"what":"The saved answer of Far","why":"Its time is ahead of the clock of this Mac, so the word of Watchkeeper does not count"}"#,
            #"{"what":"The state of Shut","why":"The settings give Mini Host no right to read it"}"#, #"{"what":"The last sign of life of Old","why":"Watchkeeper never heard it"}"#,
        ].joined(separator: ","))
        let page = try page(all, at: morning)
        XCTAssertEqual(try ["air", "far", "shut", "old", "part"].map { try row(page, "machine:" + $0) }.map { [$0.word, $0.detail] }, [
            ["Not read", "There is no saved answer that can be used"], ["Not read", "Its time is ahead of the clock of this Mac"], ["Not read", "The settings give Mini Host no right to read it"],
            ["Down", "Watchkeeper never heard it"], ["Up", "Seen \(time(morning, page))"],
        ])
        XCTAssertEqual(page.rented.map(\.name), ["Far", "Old"])
        XCTAssertEqual(page.panel("machine:air")?.sentence, "There is no saved answer that can be used, minihost fleet status makes a new one.")
        XCTAssertEqual(page.panel("machine:shut")?.sentence, "The settings give Mini Host no right to read it.")
        XCTAssertEqual(page.panel("machine:far")?.sentence, "Its time is ahead of the clock of this Mac, so the word of Watchkeeper does not count.")
    }

    func testWhatWasReadBeforeAFailedReadIsNotShownAsNew() throws {
        let later = "2026-12-23T10:50:00Z", now = try XCTUnwrap(JobRunFormatting.parseDate(later))
        for (inside, hasMemory) in [(try XCTUnwrap(answers("machines")[.inside]), true), (try answer("inside", at: morning), false)] {
            var all = try answers("machines", change: [(.found, morning, later)])
            (all[.inside], all[.found]) = (inside, nil)
            var home = ThingsHome(answers: all, now: try XCTUnwrap(JobRunFormatting.parseDate(morning)))
            for part in [HomePart.inside, .copies] { home.take(.failure(CLIError("x", kind: .timedOut)), of: part, now: now) }
            home.take(.success(CLIResponse(value: try XCTUnwrap(answers("machines", change: [(.found, morning, later)])[.found]), exitCode: 0)), of: .found, now: now)
            let page = MachinesPage(home: home, told: ThingsTold(hasLookedAround: true), jobs: 48, now: now), old = "Not read since \(time(morning, page))"
            XCTAssertEqual(try row(page, Thing.thisMac).detail, "48 jobs")
            XCTAssertNil(page.panel(Thing.thisMac)?.bar)
            XCTAssertEqual(try lines(page, Thing.thisMac), ["Memory; All of it: \(hasMemory ? old : "Not read")", "Virtual machines: \(old)", "Backups; Newest: \(old)"])
            XCTAssertFalse(page.words.contains("all fine"), page.words)
        }
        // The page is still new after 6 minutes, but the numbers of the memory and the word if a machine runs are not.
        let page = try page(answers("machines"), at: morning, now: "2026-12-23T07:56:00Z")
        XCTAssertEqual(page.panel(Thing.thisMac)?.bar?.free, "Not read")
        XCTAssertTrue(try lines(page, Thing.thisMac)[0].hasPrefix("Home server: 24 GB, ran at \(time(morning, page)); "))
    }

    func testAListThatCanMissSomeSaysSo() throws {
        var all = try answers("machines", change: [(.machines, #""gaps":[]"#, #""gaps":[{"what":"The virtual machines of Air","why":"not all"}]"#)])
        all[.inside] = try answer("inside", at: morning, things: #"{"id":"vm:a","kind":"vm","name":"dev"}"#, gaps: #"{"what":"virtual machines of OrbStack","why":"slow"}"#)
        let page = try page(all, at: morning)
        XCTAssertEqual(try row(page, Thing.thisMac).detail, "48 jobs, 1 or more virtual machines")
        XCTAssertEqual(page.panel(Thing.thisMac)?.sentence, "It is a Mac, with one or more machines inside.")
        XCTAssertTrue(try lines(page, Thing.thisMac).contains("dev: Memory not read, not known if it runs; Others: Not read"))
        XCTAssertTrue(try lines(page, "machine:air")[0].contains("Virtual machines: dev, others not read"))
        // One part failed: what is there is fine, but nobody knows it of all.
        all[.found] = nil
        all[.machines] = nil
        XCTAssertFalse(try self.page(all, errors: [.found: CLIError("x", kind: .timedOut)], at: morning).words.contains("all fine"))
    }

    func testNamesOfOthersAreCleanAndNotTooLong() throws {
        let long = String(repeating: "x", count: 40)
        let page = try page(answers("machines", change: [
            (.inside, #""name":"Windows""#, #""name":"\#(long)end""#), (.inside, #""name":"Test""#, #""name":"a\u202eb\u200f\u0007""#), (.found, #""name":"Attic NAS""#, #""name":"\#(String(repeating: "y", count: 300))\u202e""#),
            (.machines, #"["dev"]"#, "[" + (1 ... 100).map { #""vm\#($0)""# }.joined(separator: ",") + "]"),
        ]), at: morning)
        let names = try XCTUnwrap(page.panel(Thing.thisMac)).groups[0].lines.map(\.name)
        XCTAssertEqual(names, ["Home server", "xxxxxxxxxxxx...xxxxxend", "ab"])
        XCTAssertEqual(try row(page, "machine:90:09:d0:00:00:12").name.count, 63)
        XCTAssertTrue(try lines(page, "machine:air")[0].contains("Virtual machines: vm1, vm2, vm3, vm4, vm5 and 95 more"))
    }

    /// The reader worked at 07:50, but it never told this. So nobody read it at 07:50 either.
    func testATimeStandsOnlyByWhatWasReadThen() throws {
        let read = try XCTUnwrap(JobRunFormatting.parseDate(morning)), nas = "machine:90:09:d0:00:00:12"
        var all = try answers("machines")
        func after(_ part: HomePart) -> MachinesPage {
            var home = ThingsHome(answers: all, now: read)
            home.take(.failure(CLIError("x", kind: .timedOut)), of: part, now: read + 60)
            return MachinesPage(home: home, told: ThingsTold(hasLookedAround: true), jobs: 48, now: read + 60)
        }
        for id in [nas, "machine:build"] { XCTAssertEqual(try lines(after(.copies), id).last, "Backups; Newest: Not read") }
        all[.inside] = try answer("inside", at: morning, gaps: #"{"what":"virtual machines of orbstack","why":"slow"}"#)
        XCTAssertEqual(try lines(after(.inside), Thing.thisMac).prefix(2), ["Memory; All of it: Not read", "Virtual machines: Not read"])
        // "None" was read then: it looked everywhere.
        all[.copies] = try answer("copies", at: morning)
        XCTAssertEqual(try lines(after(.copies), Thing.thisMac).last, "Backups; Newest: Not read since \(time(morning, after(.copies)))")
    }

    func testANameIsNeverEmptyAndAnEmojiStaysWhole() {
        XCTAssertEqual(MachinesPage.name("\u{202E}\u{200F} ", 20), "No name")
        let family = "\u{1F468}\u{200D}\u{1F469}\u{200D}\u{1F467}"
        XCTAssertEqual(MachinesPage.name(family, 20), family)
        XCTAssertEqual(MachinesPage.name(String(repeating: family, count: 30), 5), String(repeating: family, count: 3) + "..." + String(repeating: family, count: 2))
        XCTAssertEqual(MachinesPage.name("a\u{200D}b", 20), "ab")
        XCTAssertLessThan(MachinesPage.name("a" + String(repeating: "\u{301}", count: 5000), 20).unicodeScalars.count, 20)
    }
}
