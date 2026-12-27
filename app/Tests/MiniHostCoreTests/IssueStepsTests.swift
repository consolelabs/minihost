import Foundation
@testable import MiniHostCore
import XCTest

/// Failed steps of one parent, asked about and sent as one. No test here starts anything: Orca is only an event.
final class IssueStepsTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_797_900_600)
    private func at(_ minutes: Double) -> Date { start.addingTimeInterval(minutes * 60) }
    private func iso(_ minutes: Double) -> String { ISO8601DateFormatter().string(from: at(minutes)) }

    private func step(_ name: String, _ status: String = "failed", run: Double = -20, of parent: String = "com.noa.backup") -> CLIJobRow {
        let exit = status == "ok" ? 0 : name == "contacts-copy" ? 2 : 1, id = "\(parent)/\(name)"
        return CLIJobRow(
            id: "stage:\(id)", name: id, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: exit, lastExitText: "\(exit)", logPath: "/Users/noa/Library/Logs/\(name).log", canKickstart: false,
            packaging: "stage", state: status, lastRuns: [CLIJobRunRecord(start: iso(run), end: iso(run + 1), status: status, exitCode: exit, source: "mini-jobs")]
        )
    }
    private var photo: CLIJobRow { step("photo-check") }
    private var contacts: CLIJobRow { step("contacts-copy") }
    private var both: [CLIJobRow] { [photo, contacts] }

    private func asked(_ rows: [CLIJobRow], _ book: IssueBook = IssueBook()) -> IssueBook {
        var book = book
        XCTAssertTrue(book.pressCard(.request, rows[0], in: rows, now: start))
        return book
    }
    private func sent(_ rows: [CLIJobRow], _ event: IssueEvent? = .sendOK, taken: Bool = true) -> IssueBook {
        var book = asked(rows)
        XCTAssertEqual(book.sendCard(rows[0], in: rows, packet: "one.json", now: start).map(\.id), rows.map(\.id))
        if let event { for row in rows { book.sendEnded(event, row.id, isTaken: taken, now: start) } }
        return book
    }
    private func read(_ book: inout IssueBook, _ rows: [CLIJobRow], _ minute: Double) { book.read(rows, isWhole: true, every: 60, now: at(minute)) }
    private func card(_ row: CLIJobRow, _ rows: [CLIJobRow], _ book: IssueBook, at minute: Double = 0) throws -> IssueCard { try XCTUnwrap(IssueCard.of(row, in: book, among: rows, now: at(minute))) }
    private func states(_ book: IssueBook, _ rows: [CLIJobRow]) -> [IssueState] { rows.map { book.state($0.id) } }

    func testTheButtonsAreTheOnesOfTheDocs() throws {
        let tool = URL(fileURLWithPath: #filePath).pathComponents.dropLast(4).joined(separator: "/").replacingOccurrences(of: "//", with: "/")
        let rows = try String(contentsOfFile: "\(tool)/docs/design/STATE-MACHINES.md", encoding: .utf8).split(separator: "\n").filter { $0.hasPrefix("| `G") }
        let docs = rows.map { $0.split(separator: "|").map { $0.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: "`", with: "") } }
        XCTAssertEqual(docs.map { $0[1] }, IssueSteps.order.map(\.rawValue))
        for (index, row) in docs.enumerated() {
            for other in IssueSteps.order[index...] { XCTAssertEqual(IssueSteps.buttons([IssueSteps.order[index], other]).map(\.rawValue).joined(separator: ", "), row[2], row[0]) }
        }
    }

    func testStepsOfOneRunAreAskedOnce() throws {
        let rows = both + [step("mail-pull", "ok")], book = asked(rows), card = try card(photo, rows, book)
        XCTAssertEqual([card.title, card.text], ["Send both to the agent?", "Both are steps of \(HumanNaming.jobTitle("com.noa.backup")) and failed in the same run."])
        XCTAssertEqual(card.buttons.map(card.title(of:)), ["Send both", "Cancel"])
        XCTAssertEqual(card.packet?.map(\.name), ["Photo check", "Contacts copy", "Logs"])
        XCTAssertEqual(card.packet?.map { $0.value.suffix(8) }, [", exit 1", ", exit 2", "they are"])
        XCTAssertEqual([card.group?.title, card.group?.only], ["2 failed steps", "Only Photo check"])
        XCTAssertEqual(try self.card(contacts, rows, book).group?.only, "Only Contacts copy", "the picked one")
        let three = both + [step("mail-pull")], all = try self.card(photo, three, asked(three))
        XCTAssertEqual([all.title, all.title(of: .send), all.group?.title], ["Send all 3 to the agent?", "Send all 3", "3 failed steps"])
    }

    func testAnotherParentOrRunIsAnotherCard() throws {
        for other in [step("contacts-copy", of: "com.noa.notes"), step("contacts-copy", run: -80)] {
            let rows = [photo, other], book = asked(rows)
            XCTAssertEqual(states(book, rows), [.asking, .none])
            XCTAssertEqual(try card(photo, rows, book).title, "Let an agent fix this?")
            XCTAssertNil(try card(photo, rows, book).group)
        }
    }

    func testOnePacketNamesEachStep() throws {
        let packets = both.map { AgentHandoffPacket.build(forJob: $0, system: "Home backup", host: "noa-mini", allRows: both, timestamp: iso(0)) }
        XCTAssertEqual(AgentHandoffPacket.join([packets[0]]), packets[0], "one job is as before")
        let text = try XCTUnwrap(AgentHandoffPacket.join(packets)).jsonText, packet = try JSONDecoder().decode(AgentHandoffPayload.self, from: Data(text.utf8))
        let all = [packet] + (packet.alsoFailed ?? [])
        XCTAssertEqual(all.map(\.jobLabel), both.map(\.name))
        XCTAssertEqual(all.map(\.lastExit), ["1", "2"])
        XCTAssertEqual(all.map(\.lastRun), [iso(-20), iso(-20)])
        XCTAssertEqual(all.map(\.logPath), both.map(\.logPath))
        // An app that finds this packet after its notes were lost counts more than 1 MiB as no packet.
        let many = (0 ..< 200).map { AgentHandoffPacket.build(forJob: step("step-\($0)"), system: "Home backup", host: "noa-mini", allRows: [], timestamp: iso(0)) }
        XCTAssertLessThan(AgentHandoffPacket.join(many)?.jsonText.utf8.count ?? .max, IssueFile.maxSize / 4)
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("mh-steps-\(UUID().uuidString)").path
        defer { try? FileManager.default.removeItem(atPath: dir) }
        _ = AgentHandoff.writePacketAtomically(text, toDir: dir, name: "20261224T120000Z-1a2b3c4d.json")
        XCTAssertEqual(PacketFolder(dir: dir).notes().map(\.label), both.map(\.name), "lost notes come back for each step")
    }

    func testOnlyOneStepIsSentAlone() {
        var book = asked(both)
        XCTAssertEqual(book.sendCard(contacts, only: true, in: both, packet: "one.json", now: start).map(\.id), [contacts.id])
        XCTAssertEqual(states(book, both), [.none, .sending])
        XCTAssertNil(book.card)
    }

    func testEachStepHasItsOwnNewsAndOnlyTheOpenOneGoesAgain() throws {
        var book = sent(both)
        let with = try card(photo, both, book)
        XCTAssertTrue(with.title.hasPrefix("The agent has both since "))
        XCTAssertEqual([with.text, with.title(of: .openLog)], ["Each one changes when it runs again.", "Open Logs"])
        XCTAssertEqual(with.steps.map(\.text), ["Sent, 2 jobs", "Photo check", "Contacts copy"])
        let rows = [step("photo-check", "ok", run: 20), step("contacts-copy", run: 20)]
        read(&book, rows, 30)
        XCTAssertEqual(states(book, both), [.fixed, .failedAgain])
        for row in rows {
            let card = try card(row, rows, book, at: 30)
            XCTAssertEqual([card.title, card.group?.title, card.group?.worst], ["1 failed again, 1 fixed", "2 steps", contacts.id])
            XCTAssertTrue(card.text.hasSuffix("Send again takes only Contacts copy."), card.text)
            XCTAssertEqual(card.steps.map(\.text).sorted(), ["Contacts copy, failed again", "Photo check, worked", "Sent, 2 jobs"])
            var again = book
            XCTAssertTrue(again.pressCard(.request, row, in: rows, now: at(31)))
            XCTAssertEqual(again.cards.map(\.job), [contacts.id])
            XCTAssertEqual(again.firstPacket(for: contacts.id)?.packet, "one.json")
        }
    }

    func testAFixedStepLeavesAPacketThatNobodyTook() throws {
        var book = sent(both, taken: false)
        let rows = [step("photo-check", "ok", run: 20), contacts]
        read(&book, rows, 30)
        XCTAssertEqual(book.takeRewrites(), ["one.json"], "written again without it")
        XCTAssertEqual(book.takeOldFiles(), [], "the other step still needs the file")
        XCTAssertEqual(try card(photo, rows, book, at: 30).title, "1 with the agent, 1 fixed")
        book.packetsTaken(["one.json"], now: at(31))
        XCTAssertEqual(rows.map { book.entries[$0.id]?.taken }, [false, true], "it was not in what the agent took")
    }

    func testAStepThatWorksLeavesASecondTryThatWasNotSent() throws {
        var book = sent(both)
        let again = both.map { step($0.name.components(separatedBy: "/")[1], run: 20) }
        read(&book, again, 30)
        XCTAssertEqual(try card(photo, again, book, at: 30).title, "Both failed again")
        XCTAssertTrue(book.pressCard(.request, again[0], in: again, now: at(31)))
        XCTAssertEqual(try card(photo, again, book, at: 31).title, "Send both again?")
        XCTAssertEqual(book.sendCard(again[0], in: again, packet: "two.json", now: at(31)).count, 2)
        for row in again { book.sendEnded(.sendFail, row.id, isTaken: false, now: at(32)) }
        let rows = [step("photo-check", "ok", run: 40), again[1]]
        read(&book, rows, 50)
        XCTAssertEqual([book.takeRewrites(), book.takeOldFiles().map { "\($0)" }], [["two.json"], []], "the other step still needs the file")
        XCTAssertEqual(try card(photo, rows, book, at: 50).title, "1 not sent, 1 fixed")
        // Two open steps of two runs: each card asks about its own.
        var two = sent(both)
        let runs = [step("photo-check", run: 20), step("contacts-copy", run: 60)]
        read(&two, runs, 70)
        XCTAssertTrue(two.pressCard(.request, runs[1], in: runs, now: at(71)))
        XCTAssertEqual(two.cards.map(\.job), [contacts.id])
    }

    func testTheStatesOfOneSendAreTogether() throws {
        for (event, state, title) in [(IssueEvent.sendFail, IssueState.notSent, "Not sent"), (.sendTimeout, .notSure, "Not sure they were sent")] {
            var book = sent(both, event, taken: false)
            XCTAssertEqual(states(book, both), [state, state])
            XCTAssertEqual(try card(contacts, both, book).title, title)
            if state == .notSent {
                var again = book
                XCTAssertEqual(again.sendCard(photo, in: both, packet: "two.json", now: at(1)).count, 2)
                XCTAssertEqual(both.map { again.entries[$0.id]?.packet }, ["one.json", "one.json"], "a retry is the same send")
                XCTAssertEqual(try card(photo, both, again).buttons, [.sending, .cancel])
            }
            book.pressCard(.cancel, contacts, in: both, now: at(2))
            XCTAssertEqual(states(book, both), state == .notSent ? [.none, .none] : [.noNews, .noNews])
            XCTAssertEqual(book.takeOldFiles(), state == .notSent ? [.everywhere("one.json")] : [])
        }
        // The app is killed during the send, and launchd forgets both failures with the restart of the Mac.
        let saved = Array(sent(both, nil).entries.values)
        for (isGone, state) in [(true, IssueState.notSent), (false, .notSure)] {
            var book = IssueBook(saved, now: at(5)) { _ in isGone }
            XCTAssertEqual(states(book, both), [state, state])
            let rows = both.map { CLIJobRow(id: $0.id, name: $0.name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: nil, lastExitText: "never", logPath: nil, canKickstart: false, packaging: "stage", state: "scheduled", lastRuns: $0.lastRuns) }
            read(&book, rows, 6)
            XCTAssertEqual(states(book, both), [state, state])
            let card = try card(photo, rows, book, at: 6)
            XCTAssertTrue(card.canDismiss || card.buttons.contains(.dismiss))
            XCTAssertTrue(book.pressCard(.dismiss, photo, in: rows, now: at(7)))
            XCTAssertEqual(states(book, both), [.none, .none])
        }
    }

    func testAStepThatRecoversLeavesTheQuestion() throws {
        var book = asked(both)
        let rows = [step("photo-check", "ok", run: 5), contacts]
        read(&book, rows, 6)
        XCTAssertEqual(book.cards.map(\.job), [contacts.id])
        XCTAssertEqual(try card(contacts, rows, book).title, "Let an agent fix this?")
    }

    func testAStepThatFailsLaterIsAskedAboutAgain() throws {
        var book = asked(both)
        let rows = both + [step("mail-pull")]
        read(&book, rows, 1)
        let card = try card(photo, rows, book)
        XCTAssertEqual([card.title, card.buttons.map(\.rawValue).joined(separator: ", ")], ["1 more step failed", "Ask again, Cancel"])
        XCTAssertTrue(card.text.hasPrefix("Mail pull failed in the same run"))
        XCTAssertEqual(book.sendCard(photo, in: rows, packet: "one.json", now: at(1)), [], "a click that came too late sends nothing")
        XCTAssertTrue(book.pressCard(.request, photo, in: rows, now: at(2)))
        XCTAssertEqual(try self.card(photo, rows, book).title(of: .send), "Send all 3")
        XCTAssertTrue(book.pressCard(.cancel, photo, in: rows, now: at(3)))
        XCTAssertEqual(states(book, rows), [.none, .none, .none])
        // The parent ran again, and one step was read from the new run first.
        book = asked(both)
        read(&book, [step("photo-check", run: 5), contacts], 6)
        XCTAssertEqual(book.cards.map(\.job), [photo.id], "never two runs in one question")
    }

    func testAMachineToLookAtOffersNoSend() throws {
        let rows = both.map { $0.on(JobNode(id: "air", name: "Air", access: .jobs)) }
        var book = IssueBook()
        XCTAssertFalse(book.pressCard(.request, rows[0], in: rows, now: start))
        let card = try card(rows[0], rows, book)
        XCTAssertNil(card.group)
        XCTAssertTrue(card.isOff(.hand, on: rows[0].node, mayRun: true, hasLog: true, maySend: true))
    }

    func testTheLastColumnOfTheDocsIsWhatTheButtonTakes() throws {
        let tool = URL(fileURLWithPath: #filePath).pathComponents.dropLast(4).joined(separator: "/").replacingOccurrences(of: "//", with: "/")
        let rows = try String(contentsOfFile: "\(tool)/docs/design/STATE-MACHINES.md", encoding: .utf8).split(separator: "\n")
        let all: [IssueState] = [.notSent, .failedAgain, .notSure, .noNews, .withAgent, .fixed]
        func taken(_ first: IssueState, _ press: (inout IssueBook) -> [String]) -> Set<String> {
            // The first state decides, so the other step is in one that comes after it.
            Set(all.drop { $0 != first }.filter { other in
                var book = sent(both)
                let entries = zip(both, [first, other]).compactMap { row, state in book.entries[row.id].map { entry in var entry = entry; (entry.state, entry.taken) = (state, ![.notSent, .notSure].contains(state)); return entry } }
                book = IssueBook(entries, now: at(1)) { _ in false }
                return press(&book).contains(contacts.id)
            }.map(\.rawValue))
        }
        let does: [(String, Set<String>)] = [
            ("G2", taken(.notSent) { $0.sendCard(self.photo, in: self.both, packet: "two.json", now: self.at(2)).map(\.id) }),
            ("G3", taken(.failedAgain) { $0.pressCard(.request, self.photo, in: self.both, now: self.at(2)); return $0.cards.map(\.job) }),
            ("G4", taken(.notSure) { book in let old = book; book.pressCard(.cancel, self.photo, in: self.both, now: self.at(2)); return self.both.map(\.id).filter { book.entries[$0]?.state != old.entries[$0]?.state } }),
        ]
        func cell(_ id: String) throws -> String { try XCTUnwrap(rows.first { $0.hasPrefix("| `\(id)`") }).split(separator: "|")[3].trimmingCharacters(in: .whitespaces) }
        // The rows that name no state, in the words of the table.
        XCTAssertEqual(try ["G1", "G5", "G6", "G7"].map(cell), ["nothing, both are off", "as `G3`", "the parent, once", "the log of each step"])
        var book = sent(both, nil)
        XCTAssertTrue(try card(photo, both, book).isOff(.cancel, on: photo.node, mayRun: true, hasLog: true, maySend: true))
        XCTAssertEqual(book.sendCard(photo, in: both, packet: "two.json", now: at(1)), [])
        let parent = CLIJobRow(id: "user:com.noa.backup", name: "com.noa.backup", domain: "user", isStage: false, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: nil, canKickstart: true, packaging: "bare", state: "failed", lastRuns: nil)
        for row in both { XCTAssertEqual(JobRunAction.of(row, in: both + [parent]), .confirmParent(stageLabel: row.name, parentLabel: parent.name)) }
        XCTAssertEqual(try card(photo, both, sent(both)).group?.jobs, both.map(\.id), "the pane opens the log of each of these")
        XCTAssertEqual(taken(.noNews) { $0.pressCard(.request, self.photo, in: self.both, now: self.at(2)); return $0.cards.map(\.job) }, ["no_news"], "as G3, no other step failed again")
        for (id, states) in does {
            let cell = try cell(id)
            XCTAssertEqual(Set(cell.split(separator: "`").map(String.init)).intersection(all.map(\.rawValue)), states, id)
        }
    }

    func testStepsThatWereNotReadOrBelongToNothing() throws {
        let nameless = [step("a", of: ""), step("b", of: "")]
        XCTAssertEqual(asked(nameless).cards.count, 1, "no parent to name")
        let nodes = [photo, contacts.on(JobNode(id: "air", name: "Air", access: .jobs))]
        XCTAssertNotEqual(IssueSteps.run(nodes[0]), IssueSteps.run(nodes[1]), "two machines are two runs")
        var book = asked(both)
        XCTAssertEqual(book.sendCard(photo, in: [photo], packet: "one.json", now: at(1)), [], "a step was not read")
        read(&book, both.map { CLIJobRow(id: $0.id, name: $0.name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: nil, canKickstart: false, packaging: "stage", state: "failed", lastRuns: nil) }, 1)
        XCTAssertEqual(book.cards.count, 1, "without a start nothing is together")
        // A step that is gone leaves the file that the other one still needs.
        book = sent(both, .sendFail, taken: false)
        for minute in [1.0, 2] { read(&book, [contacts], minute) }
        XCTAssertEqual(states(book, both), [.none, .notSent])
        XCTAssertEqual([book.takeRewrites(), book.takeOldFiles().map { "\($0)" }], [["one.json"], []])
        book.rewriteLater("one.json")
        XCTAssertEqual(book.takeRewrites(), ["one.json"])
    }

    func testAStepOfANewerRunLeavesTheSendThatFailed() throws {
        let mixed = [step("photo-check", run: 5), contacts]
        var during = sent(both, nil)
        read(&during, mixed, 6)
        for row in mixed { during.sendEnded(.sendFail, row.id, isTaken: false, in: mixed, now: at(7)) }
        var after = sent(both, .sendFail, taken: false)
        read(&after, mixed, 6)
        for var book in [during, after] {
            XCTAssertEqual(states(book, both), [.none, .notSent])
            XCTAssertEqual(book.takeRewrites().last, "one.json", "written again without it")
            XCTAssertEqual(book.takeOldFiles(), [])
            XCTAssertEqual(book.sendCard(contacts, in: mixed, packet: "two.json", now: at(8)).map(\.id), [contacts.id])
            XCTAssertEqual(book.entries[contacts.id]?.packet, "one.json")
            XCTAssertTrue(book.pressCard(.request, mixed[0], in: mixed, now: at(9)))
            XCTAssertEqual(try card(photo, mixed, book, at: 9).title, "Let an agent fix this?")
            XCTAssertEqual(book.sendCard(mixed[0], in: mixed, packet: "three.json", now: at(9)).map(\.id), [photo.id])
            XCTAssertEqual(both.map { book.entries[$0.id]?.packet }, ["three.json", "one.json"])
        }
        // The other step lost its run time: the saved one decides.
        for (run, state) in [(5.0, IssueState.none), (-20, .notSent)] {
            var lost = sent(both, .sendFail, taken: false)
            let old = CLIJobRow(id: contacts.id, name: contacts.name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 2, lastExitText: "2", logPath: nil, canKickstart: false, packaging: "stage", state: "failed", lastRuns: nil)
            read(&lost, [step("photo-check", run: run), old], 6)
            XCTAssertEqual(states(lost, both), [state, .notSent])
        }
        // All of them in one newer run stay together.
        var same = sent(both, .sendFail, taken: false)
        let newer = [step("photo-check", run: 5), step("contacts-copy", run: 5)]
        read(&same, newer, 6)
        XCTAssertEqual(same.sendCard(newer[0], in: newer, packet: "two.json", now: at(7)).count, 2)
        // In a second try the step is as before that try: failed again, with its first packet.
        var second = sent(both)
        let again = both.map { step($0.name.components(separatedBy: "/")[1], run: 20) }
        read(&second, again, 30)
        second.pressCard(.request, again[0], in: again, now: at(31))
        _ = second.sendCard(again[0], in: again, packet: "two.json", now: at(31))
        for row in again { second.sendEnded(.sendFail, row.id, isTaken: false, in: again, now: at(32)) }
        read(&second, [step("photo-check", run: 40), again[1]], 50)
        XCTAssertEqual(states(second, both), [.failedAgain, .notSent])
        XCTAssertEqual(second.entries[photo.id]?.packet, "one.json")
    }

    func testARewriteThatWaitedIsFoundAfterARestart() {
        func note(_ row: CLIJobRow, taken: Bool = false) -> PacketFolder.Note { .init(label: row.name, file: "one.json", sentAt: start, isTaken: taken) }
        var before = sent(both, taken: false)
        read(&before, [step("photo-check", "ok", run: 20)], 30)
        for (entries, notes, found) in [
            (before.entries, both.map { note($0) }, ["one.json"]), (before.entries, [note(contacts)], []), (before.entries, both.map { note($0, taken: true) }, []),
            (sent(both, taken: false).entries, both.map { note($0) }, []), ([:], both.map { note($0) }, []),
        ] {
            var book = IssueBook(Array(entries.values), now: at(31)) { _ in false }
            _ = book.takeRewrites()
            book.findRewrites(notes)
            XCTAssertEqual(book.takeRewrites(), found)
        }
    }

    func testASecondTryNextToAFixedStep() throws {
        var book = sent(both, .sendFail, taken: false)
        XCTAssertEqual(book.sendCard(photo, only: true, in: both, packet: "two.json", now: at(1)), [], "Only is for a question")
        book = sent(both)
        let again = both.map { step($0.name.components(separatedBy: "/")[1], run: 20) }
        read(&book, again, 30)
        XCTAssertTrue(book.pressCard(.request, again[0], in: again, now: at(31)))
        XCTAssertEqual(book.sendCard(again[0], in: again, packet: "two.json", now: at(31)).count, 2)
        for row in again { book.sendEnded(.sendFail, row.id, isTaken: false, now: at(32)) }
        var rows = [step("photo-check", "ok", run: 40), again[1]]
        read(&book, rows, 50)
        XCTAssertEqual(book.entries[photo.id]?.leftSend, "two.json")
        XCTAssertEqual(book.sendCard(rows[1], in: rows, packet: "three.json", now: at(51)).map(\.id), [contacts.id])
        let card = try card(contacts, rows, book, at: 51)
        XCTAssertEqual([card.title, card.text], ["1 sending, 1 fixed", "Sending Contacts copy..."])
        XCTAssertEqual(card.buttons, [.sending, .cancel])
        book.sendEnded(.sendFail, contacts.id, isTaken: false, now: at(52))
        rows[0] = step("photo-check", run: 60)
        read(&book, rows, 70)
        XCTAssertTrue(book.pressCard(.request, rows[0], in: rows, now: at(71)))
        XCTAssertEqual(book.sendCard(rows[0], in: rows, packet: "four.json", now: at(71)).map(\.id), [photo.id])
        XCTAssertNil(book.entries[photo.id]?.leftSend, "a new send is not the old one")
    }

    func testNotesWithoutTheNewFieldAreReadAsBefore() throws {
        let encoder = JSONEncoder(), entries = sent(both).entries
        let text = String(decoding: try encoder.encode(entries[photo.id]), as: UTF8.self)
        XCTAssertFalse(text.contains("left_send"), "an old app reads the same fields as before")
        XCTAssertEqual(try JSONDecoder().decode(IssueEntry.self, from: Data(text.utf8)), entries[photo.id])
    }
}
