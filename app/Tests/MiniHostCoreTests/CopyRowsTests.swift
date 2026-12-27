import Foundation
@testable import MiniHostCore
import XCTest

/// The tab Backups on the home of Noa. "None" is said only of what was looked at, and no time stands by what was not read then.
final class CopyRowsTests: UTCTestCase {
    private let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/noa")
    private let morning = "2026-12-23T07:50:00Z", evening = "2026-12-23T21:40:00Z", air = "machine:air"

    private func date(_ text: String) throws -> Date { try XCTUnwrap(JobRunFormatting.parseDate(text)) }
    private func decode(_ text: String) throws -> ThingsReport { try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)) }
    private func file(_ name: String) throws -> ThingsReport { try decode(String(contentsOf: folder.appendingPathComponent(name), encoding: .utf8)) }
    private func answer(_ reader: String, _ things: [String] = [], gaps: [(String, String)] = [], at: String? = nil) throws -> ThingsReport {
        try decode(#"{"schema_version":1,"at":"\#(at ?? morning)","readers":[{"reader":"\#(reader)","ok":true}],"things":[\#(things.joined(separator: ","))],"gaps":[\#(gaps.map { #"{"what":"\#($0.0)","why":"\#($0.1)"}"# }.joined(separator: ","))]}"#)
    }

    private func fact(_ name: String, _ value: String, at: String? = nil, days: Int = 1, look: String = "") -> String {
        #"{"name":"\#(name)","value":\#(value),"sure":"read","source":"x","at":"\#(at ?? morning)","max_age_ns":\#(days * 86_400_000_000_000),"look":"\#(look)"}"#.replacingOccurrences(of: #","look":"""#, with: "")
    }

    private func copy(_ place: String, _ facts: String..., of machine: String = Thing.thisMac) -> String {
        #"{"id":"copy:\#(machine):\#(place)","kind":"copy","name":"restic NAS","facts":[\#((facts + [fact("machine", "\"\(machine)\""), fact("place", "\"\(place)\"")]).joined(separator: ","))]}"#
    }

    /// The home of the morning with another answer of `copies` or `machines`. Nil in `errors` is a read that has not ended.
    private func home(_ changes: [HomePart: ThingsReport?] = [:]) throws -> ThingsHome {
        var home = ThingsHome()
        home.readers.append(.machines)
        let all: [HomePart: ThingsReport?] = try [.found: file("found.json"), .inside: file("inside.ups.json"), .copies: file("copies.json"), .machines: file("machines.json")].merging(changes) { $1 }
        for (part, answer) in all { if let answer { home.take(.success(CLIResponse(value: answer, exitCode: 0)), of: part, now: try date(answer.at)) } }
        return home
    }

    private func rows(_ home: ThingsHome, now: String? = nil) throws -> CopyRows { MachinesPage(home: home, told: ThingsTold(hasLookedAround: true, things: [:]), jobs: 48, now: try date(now ?? morning)).copies }
    private func rows(copies: ThingsReport) throws -> CopyRows { try rows(home([.copies: copies])) }
    /// Empty when the machine has no row.
    private func cells(_ rows: CopyRows, _ id: String = Thing.thisMac) -> [String] { (rows.rows.first { $0.id == id }?.cells ?? []).map { ([$0.word] + $0.notes).joined(separator: ", ") } }
    private func local(_ at: String, _ format: String) throws -> String {
        let out = DateFormatter()
        (out.locale, out.dateFormat) = (Locale(identifier: "en_US_POSIX"), format)
        return try out.string(from: date(at))
    }

    func testTheMorningOfNoa() throws {
        let rows = try rows(home())
        XCTAssertEqual(rows.words, "4 machines keep data, 1 not known. Checked \(try local(morning, "HH:mm"))")
        XCTAssertEqual(rows.rows.map(\.machine.name), ["Studio mini"], "only what was read has a row")
        XCTAssertEqual(cells(rows), ["2 hours, place is a guess", "1 day, tested", "1 day"], "05:50:12 is told as 05:50, so it is 2 hours old at 07:50")
        XCTAssertEqual(rows.rows[0].cells.map(\.tone), [.ok, .ok, .ok])
        XCTAssertEqual(rows.card?.title, "The newest good copy of Studio mini is from \(try local("2026-12-23T05:50:12Z", "d MMMM, HH:mm"))")
        XCTAssertEqual(rows.card?.words, "It is 2 hours old. It lies on the machine itself, a guess. The copy at home was tested on \(try local("2026-12-15T00:00:00Z", "d MMMM")).")
        XCTAssertEqual(rows.notes, [
            .init(lead: "Noa's MacBook Air", text: "Last backup \(try local("2026-12-21T22:00:00Z", "d MMMM, HH:mm")), as of \(try local("2026-12-23T07:49:00Z", "HH:mm")). Its place was not read."),
            .init(lead: "A Linux computer, Build and Attic NAS", text: "Mini Host sees only the copies that this Mac makes."),
        ])
    }

    func testTheEveningHasAnOldCopy() throws {
        var home = ThingsHome()
        for (part, name) in [HomePart.found: "found.hub.json", .inside: "inside.evening.json", .copies: "copies.evening.json"] { home.take(.success(CLIResponse(value: try file(name), exitCode: 0)), of: part, now: try date(evening)) }
        let rows = try rows(home, now: evening)
        XCTAssertEqual(cells(rows), ["None", "9 days", "None"])
        XCTAssertEqual(rows.rows[0].cells.map(\.tone), [.muted, .warn, .muted])
        XCTAssertEqual(rows.card, .init(title: "The newest good copy of Studio mini is from \(try local("2026-12-14T02:00:31Z", "d MMMM, HH:mm"))", words: "It is 9 days old. It lies at home. No test of it is known.", button: "Get Files Back...", steps: try XCTUnwrap(rows.card).steps))
        XCTAssertEqual(rows.notes.first, .init(lead: "Studio mini, at home, restic NAS", text: "The last good copy is 9 days old. Check that its disk is there, then run the backup once."))
        XCTAssertNil(rows.rows.first { [.ups, .hub].contains($0.machine.sign) })
    }

    /// A Mac with another backup, and never one of Time Machine, says so once and in gray. The card says it when there is no copy at all.
    func testAMacWithoutTimeMachineIsToldOnce() throws {
        let words = "Time Machine is not set up, so it has made no backup of this Mac."
        func told(_ things: [String], gaps: [(String, String)] = []) throws -> Int { try rows(copies: answer("copies", things, gaps: gaps)).notes.filter { $0.text == words }.count }
        let restic = copy("home", fact("last_good", "\"2026-12-22T07:31:05Z\""))
        XCTAssertEqual(try told([restic]), 1)
        XCTAssertEqual(try told([]), 0, "the card says it")
        XCTAssertEqual(try told([restic], gaps: [("Time Machine", "slow")]), 0, "nobody knows")
        XCTAssertFalse(try rows(home()).notes.contains { $0.text == words }, "the home of Noa has one")
    }

    func testNoneNeedsALookThatWorked() throws {
        let none = try rows(copies: answer("copies"))
        XCTAssertEqual(cells(none), ["None", "None", "None"])
        XCTAssertEqual(none.card?.title, "No copy of Studio mini was found")
        // Time Machine did not say its places: they are here or at home, never far away.
        let slow = try rows(copies: answer("copies", gaps: [("Time Machine", "It did not answer in time")]))
        XCTAssertEqual(cells(slow), ["Not read", "Not read", "None"])
        XCTAssertNil(slow.card)
        XCTAssertEqual(slow.notes.first, .init(lead: "Time Machine", text: "It did not answer in time."))
        XCTAssertEqual(try cells(rows(copies: answer("copies", gaps: [("Backup photos", "Its place is not itself, home or far")]))), [])
        // A copy that is there and without a time is not "None", and neither is a place with another name.
        let log = try rows(copies: answer("copies", [copy("home")], gaps: [("Log of the backup restic NAS", "The file is not there")]))
        XCTAssertEqual(cells(log), ["None", "Not read", "None"])
        XCTAssertNil(log.card)
        XCTAssertEqual(log.notes.first?.text, "The file is not there.")
        let moon = try rows(copies: answer("copies", [copy("moon", fact("last_good", "\"2026-12-23T05:50:12Z\"")), copy("sea")]))
        XCTAssertEqual(cells(moon), [])
        let last = try local("2026-12-23T05:50:12Z", "d MMMM, HH:mm")
        XCTAssertEqual(moon.notes.prefix(2), [.init(lead: "Studio mini, restic NAS", text: "The last good copy is from \(last). Its place is not known."), .init(lead: "Studio mini, restic NAS", text: "The time of its last good copy was not read. Its place is not known.")], "without a row the reason still stands")
    }

    func testAFailedOrOldReadShowsNoCopyAsNew() throws {
        var home = try home([.copies: answer("copies", [copy("home", fact("last_good", "\"2026-12-22T07:31:05Z\""))], gaps: [("Time Machine", "slow")])])
        home.take(.failure(CLIError("x", kind: .timedOut)), of: .copies, now: try date(morning))
        let failed = try rows(home), since = "Not read since \(try local(morning, "HH:mm"))"
        // On itself was not read at 07:50 either, so it has no time.
        XCTAssertEqual(cells(failed), ["Not read", since, since])
        XCTAssertNil(failed.card)
        XCTAssertEqual(failed.words, "4 machines keep data, 1 not known.", "the backups were not checked")
        XCTAssertFalse(failed.notes.contains { $0.lead.contains("Studio mini") || $0.lead == "Time Machine" })

        let old = try rows(self.home(), now: "2026-12-23T12:50:00Z")
        XCTAssertEqual(cells(old), [since, since, since])
        XCTAssertNil(old.card)
        XCTAssertTrue(old.words.hasSuffix(", 5 hours old"), old.words)

        // It never answered: no time at all, and the reason is said while the others still look.
        var never = try self.home([.copies: Optional<ThingsReport>.none, .inside: Optional<ThingsReport>.none])
        never.take(.failure(CLIError("x", kind: .timedOut)), of: .copies, now: try date(morning))
        never.want([.inside])
        let first = try rows(never)
        XCTAssertEqual(first.rows, [])
        XCTAssertNil(first.card)
        XCTAssertTrue(first.notes.contains(.init(lead: "The backups were not read.", text: "The latest check timed out.")), "\(first.notes)")
    }

    func testACopyThatIsNotCompleteIsNotTheGoodOne() throws {
        let part = fact("complete", "false", look: "The last copy left something out."), new = fact("last_good", "\"2026-12-23T06:00:00Z\""), old = fact("last_good", "\"2026-12-20T06:00:00Z\"")
        let both = try rows(copies: answer("copies", [copy("home", new, part), copy("far", old)]))
        XCTAssertEqual(cells(both), ["None", "1 hour, not complete", "3 days"])
        XCTAssertEqual(both.rows[0].cells[1].tone, .warn)
        XCTAssertEqual(both.card?.title, "The newest good copy of Studio mini is from \(try local("2026-12-20T06:00:00Z", "d MMMM, HH:mm"))")
        let alone = try rows(copies: answer("copies", [copy("home", new, part)]))
        XCTAssertEqual(alone.card?.title.hasSuffix(", and it is not complete"), true)
        // The second tool of the same place stands under its own names, and its good copy counts.
        let second = try rows(copies: answer("copies", [copy("home", new, part, fact("photo_job_last_good", "\"2026-12-21T06:00:00Z\""))]))
        XCTAssertEqual(second.card?.title, "The newest good copy of Studio mini is from \(try local("2026-12-21T06:00:00Z", "d MMMM, HH:mm"))")
        // Not all was read, so "newest" is said with care.
        XCTAssertEqual(try rows(copies: answer("copies", [copy("home", new)], gaps: [("Time of the last Time Machine backup", "slow")])).card?.words, "It is 1 hour old. It lies at home. No test of it is known. Not all was read, so there can be a newer one.")
        let broken = try rows(copies: answer("copies", [copy("home", new, fact("last_failed", "\"2026-12-23T07:00:00Z\"")), copy("far", fact("last_failed", "\"2026-12-23T07:00:00Z\""))]))
        XCTAssertEqual(cells(broken), ["None", "1 hour, last try failed", "Failed"])
    }

    func testATestCountsForNinetyDays() throws {
        func test(_ passed: Bool, _ at: String) throws -> (cell: CopyRows.Cell, words: String) {
            let rows = try rows(copies: answer("copies", [copy("home", fact("last_good", "\"2026-12-23T06:00:00Z\""), fact("tested", "\(passed)", at: at, days: 90))]))
            return (rows.rows[0].cells[1], try XCTUnwrap(rows.card).words)
        }
        XCTAssertEqual(try test(true, "2026-12-15T00:00:00Z").cell.notes, ["tested"])
        XCTAssertEqual(try test(true, "2026-09-25T00:00:00Z").cell.notes, ["tested"])
        XCTAssertEqual(try test(true, "2026-09-23T00:00:00Z").cell.notes, ["test too old"])
        XCTAssertTrue(try test(true, "2026-09-23T00:00:00Z").words.hasSuffix("too long ago to count."))
        XCTAssertEqual(try test(false, "2026-12-15T00:00:00Z").cell.tone, .warn)
        XCTAssertEqual(try test(false, "2026-12-15T00:00:00Z").cell.notes, ["test failed"])
        XCTAssertEqual(try test(true, "2026-12-29T00:00:00Z").cell.notes, [], "a test of the future says nothing")
    }

    func testAClockThatWentBackGivesNoAge() throws {
        // The answer is from later than now.
        let back = try rows(home(), now: "2026-12-23T04:00:00Z")
        XCTAssertEqual(back.rows, [])
        XCTAssertNil(back.card)
        XCTAssertFalse(back.words.contains("Checked"), back.words)
        XCTAssertTrue(back.notes.contains(.init(lead: "The backups", text: "Its time is ahead of the clock of this Mac.")))
        XCTAssertTrue(back.notes.contains(.init(lead: "Noa's MacBook Air", text: "What it said has a time ahead of the clock of this Mac.")), "\(back.notes)")
        // Only one copy is.
        let one = try home([.copies: answer("copies", [copy("home", fact("last_good", "\"2026-12-24T06:00:00Z\""))])])
        XCTAssertEqual(try cells(rows(one)), ["None", "Not read", "None"])
        XCTAssertNil(try rows(one).card)
        let page = MachinesPage(home: one, told: ThingsTold(hasLookedAround: true, things: [:]), jobs: nil, now: try date(morning))
        XCTAssertEqual(page.panel(Thing.thisMac)?.groups.last?.lines.map(\.value), ["Not read"], "the side panel says the same")
    }

    func testTheLaptopWithoutADiskNeverSaysThatItHadNoBackup() throws {
        func note(_ facts: [String], _ gaps: [(String, String)], now: String? = nil) throws -> (String?, CopyRows) {
            let laptop = #"{"id":"machine:air","kind":"machine","name":"Air","facts":[\#(([fact("load", "1.9", at: "2026-12-23T07:49:00Z")] + facts).joined(separator: ","))]}"#
            let page = try rows(home([.machines: answer("machines", [laptop], gaps: gaps)]), now: now)
            return (page.notes.first { $0.lead == "Air" }?.text, page)
        }
        let disk = ("The last backup of Air", "Time Machine has no disk to save to"), said = try local("2026-12-23T07:49:00Z", "HH:mm")
        let (text, page) = try note([], [disk])
        XCTAssertEqual(text, "Time Machine has no disk to save to, as of \(said).")
        XCTAssertEqual(cells(page, air), [])
        XCTAssertFalse("\(page)".lowercased().contains("never"))
        // What it said two days ago is not news, with a time or with a reason.
        let later = "2026-12-25T07:50:00Z", old = "Its last backup: Not read since \(try local("2026-12-23T07:49:00Z", "d MMM"))."
        XCTAssertEqual(try note([], [disk], now: later).0, old)
        XCTAssertEqual(try note([fact("last_backup", "\"2026-12-21T22:00:00Z\"", at: "2026-12-23T07:49:00Z")], [], now: later).0, old)
        XCTAssertEqual(try note([fact("last_backup", "\"2026-12-24T22:00:00Z\"", at: "2026-12-23T07:49:00Z")], []).0, "The time of its last backup is ahead of the clock of this Mac.")
        XCTAssertEqual(try note([], [("The state of Air", "There is no saved answer that can be used")]).0, "There is no saved answer that can be used.")
    }

    /// The answer of the real CLI when it found no copy: no machine in it. The other readers have no answer.
    func testNoMachineIsNotACountOfZero() throws {
        var home = try home([.copies: answer("copies"), .found: Optional<ThingsReport>.none, .inside: Optional<ThingsReport>.none, .machines: Optional<ThingsReport>.none])
        for part in [HomePart.found, .inside, .machines] { home.take(.failure(CLIError("x", kind: .timedOut)), of: part, now: try date(morning)) }
        let rows = try rows(home)
        XCTAssertEqual(rows.rows, [])
        XCTAssertEqual(rows.words, "No machine was read.")
        XCTAssertEqual(MachinesPage(home: home, told: ThingsTold(hasLookedAround: true, things: [:]), jobs: 48, now: try date(morning)).words, "No machine was read.", "the tab All says the same")
        XCTAssertNil(rows.card)
        // Watchkeeper told of one rented server, and nobody of a machine at home.
        home.take(.success(CLIResponse(value: try answer("machines", [#"{"id":"machine:vps","kind":"machine","name":"Osaka","facts":[\#(fact("alive", "true"))]}"#]), exitCode: 0)), of: .machines, now: try date(morning))
        XCTAssertEqual(try self.rows(home).words, "No machine at home was read.")
    }

    func testTheCardNamesTheCopyThatWasTested() throws {
        let new = fact("last_good", "\"2026-12-23T06:00:00Z\""), old = fact("last_good", "\"2026-12-20T06:00:00Z\"")
        func test(_ at: String, _ passed: Bool = true) -> String { fact("tested", "\(passed)", at: at, days: 90) }
        func words(_ copies: String...) throws -> String { try XCTUnwrap(rows(copies: answer("copies", copies)).card).words.replacingOccurrences(of: "It is 1 hour old. ", with: "") }
        let first = "2026-12-10T12:00:00Z", day = try local(first, "d MMMM")
        XCTAssertEqual(try words(copy("itself", new), copy("far", old, test(first))), "It lies on the machine itself. The copy far away was tested on \(day).")
        XCTAssertEqual(try words(copy("itself", new, test("2026-12-12T12:00:00Z")), copy("far", old, test(first))), "It lies on the machine itself. Its last test passed on \(try local("2026-12-12T12:00:00Z", "d MMMM")).", "its own test comes first")
        for bad in [test(first, false), test("2026-09-01T12:00:00Z")] { XCTAssertEqual(try words(copy("itself", new), copy("far", old, bad)), "It lies on the machine itself. No test of it is known.", "a test that failed or is too old is no good news") }
        let two = fact("photo_job_last_good", "\"2026-12-19T06:00:00Z\"")
        XCTAssertEqual(try words(copy("itself", new), copy("far", old, two, test(first))), "It lies on the machine itself. A copy far away was tested on \(day).", "there are two of them")
        XCTAssertEqual(try words(copy("itself", new), copy("far", old, fact("complete", "false"), test(first))), "It lies on the machine itself. The copy far away was tested on \(day), but it is not complete.")
    }

    func testAnOldYearIsSaid() throws {
        let rows = try rows(copies: answer("copies", [copy("home", fact("last_good", "\"2024-12-20T02:00:00Z\""))]))
        XCTAssertEqual(rows.card?.title, "The newest good copy of Studio mini is from \(try local("2024-12-20T02:00:00Z", "d MMMM yyyy, HH:mm"))")
        let laptop = #"{"id":"machine:air","kind":"machine","name":"Air","facts":[\#(fact("last_backup", "\"2024-12-21T22:00:00Z\""))]}"#
        let note = try self.rows(home([.machines: answer("machines", [laptop])])).notes.first { $0.lead == "Air" }
        XCTAssertEqual(note?.text.hasPrefix("Last backup \(try local("2024-12-21T22:00:00Z", "d MMMM yyyy, HH:mm")), as of"), true, "\(String(describing: note))")
    }

    func testACopyWithoutARowIsStillSaid() throws {
        let good = fact("last_good", "\"2026-12-14T02:00:00Z\"")
        let other = try rows(copies: answer("copies", [copy("far", good, of: "machine:gone")]))
        XCTAssertEqual(cells(other), ["None", "None", "None"])
        XCTAssertEqual(other.notes.first, .init(lead: "restic NAS, far away", text: "The last good copy is from \(try local("2026-12-14T02:00:00Z", "d MMMM, HH:mm")). Its machine is not in the table."))
        // Without a machine it belongs to nobody, and it may be of this Mac.
        let nobody = try rows(copies: answer("copies", [#"{"id":"copy:x","kind":"copy","name":"restic NAS","facts":[\#(good),\#(fact("place", "\"home\""))]}"#]))
        XCTAssertEqual(nobody.rows, [])
        XCTAssertEqual(nobody.notes.first?.text.hasSuffix(". Its machine is not known."), true)
        XCTAssertNil(nobody.card)
        XCTAssertEqual(nobody.notes.first?.lead, "restic NAS, at home")
    }

    func testOnlyWhatIsTrueOfTheCopyIsSaid() throws {
        let good = fact("last_good", "\"2026-12-23T06:00:00Z\"")
        let test = try rows(copies: answer("copies", [copy("home", good)], gaps: [("Test of the backup restic NAS", "The file is not there")]))
        XCTAssertEqual(test.card?.words, "It is 1 hour old. It lies at home. No test of it is known.", "a missing test says nothing about a newer copy")
        XCTAssertEqual(test.notes.first?.lead, "Test of the backup restic NAS")
        let repaired = try rows(copies: answer("copies", [copy("home", good, fact("last_failed", "\"2026-12-22T07:00:00Z\""))]))
        XCTAssertEqual(cells(repaired)[1], "1 hour")
        XCTAssertFalse(repaired.notes.contains { $0.text.contains("failed") })
        let guess = try rows(copies: answer("copies", [copy("home", good.replacingOccurrences(of: #""sure":"read""#, with: #""sure":"guess""#))]))
        XCTAssertEqual(cells(guess)[1], "1 hour, time is a guess")
        XCTAssertEqual(guess.card?.words, "It is 1 hour old. It lies at home. Its time is a guess. No test of it is known.")
        // The newest copy can be one that is not complete, so the steps never say "latest".
        XCTAssertFalse(try XCTUnwrap(guess.card).steps.joined().contains("latest"))
    }

    func testTextOfOthersIsCleanAndHasALimit() throws {
        let bad = "\\u202Eevil\\u0007" + String(repeating: "x", count: 5000)
        let named = copy("home", fact("last_good", "\"2026-12-23T06:00:00Z\"", look: bad)).replacingOccurrences(of: "restic NAS", with: bad)
        let rows = try rows(copies: answer("copies", [named], gaps: (0..<5000).map { ("Backup \($0) \(bad)", bad) }))
        XCTAssertEqual(rows.notes.count, 41)
        XCTAssertEqual(rows.notes.last, .init(lead: "And 4964 more", text: "Only the first 40 are shown."))
        let card = try XCTUnwrap(rows.card)
        for text in rows.notes.flatMap({ [$0.lead, $0.text] }) + [card.title, card.words] + card.steps + rows.rows.map(\.spoken) {
            XCTAssertLessThan(text.count, 310)
            XCTAssertFalse(text.unicodeScalars.contains { [.control, .format].contains($0.properties.generalCategory) }, text)
        }
    }

    func testARowSaysTheStateOfAMachineThatIsNotUp() throws {
        let fine = try rows(home()), old = try rows(home(), now: "2026-12-26T07:50:00Z")
        let row = try XCTUnwrap(fine.rows.first { $0.id == Thing.thisMac })
        XCTAssertNil(row.state, "a machine that is up says nothing")
        for tone in [MachineRow.Tone.warn, .err, .muted] {
            let machine = MachineRow(id: "machine:x", name: "Attic", detail: "", word: "Asleep", tone: tone, sign: .nas, isRented: false, isPale: false), row = CopyRows.Row(machine: machine, cells: row.cells)
            XCTAssertEqual(row.state, "Asleep")
            XCTAssertTrue(row.spoken.hasPrefix("Attic, Asleep. On itself: "), row.spoken)
        }
        for row in old.rows where row.machine.tone != .ok { XCTAssertEqual(row.state, row.machine.word) }
    }

    func testACopyOfAnotherMachineThatThisMacMakes() throws {
        let rows = try rows(copies: answer("copies", [copy("home", fact("last_good", "\"2026-12-23T05:00:00Z\""), of: air)]))
        XCTAssertEqual(cells(rows, air), ["Not read", "2 hours", "Not read"])
        XCTAssertEqual(rows.card?.button, "Set Up a Backup...")
        XCTAssertEqual(rows.rows.map(\.id), [Thing.thisMac, air])
    }
}
