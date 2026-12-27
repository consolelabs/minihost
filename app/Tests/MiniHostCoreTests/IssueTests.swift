import Foundation
@testable import MiniHostCore
import XCTest

final class IssueTests: XCTestCase {
    private struct Row { let id, from, event, guardText, action, to: String }

    /// The moves of section 10 in their order, which the simulator and the boards read too.
    private func rowsOfTheDocs() throws -> [Row] {
        let tool = URL(fileURLWithPath: #filePath).pathComponents.dropLast(4).joined(separator: "/").replacingOccurrences(of: "//", with: "/")
        let text = try String(contentsOfFile: "\(tool)/docs/design/STATE-MACHINES.md", encoding: .utf8)
        let section = try XCTUnwrap(text.components(separatedBy: "\n## 10. ").last?.components(separatedBy: "\n## ").first)
        return section.split(separator: "\n").compactMap { line in
            let cells = line.split(separator: "|").map { $0.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: "`", with: "") }
            guard cells.count == 6, cells[0].range(of: #"^W\d+[a-z]?$"#, options: .regularExpression) != nil else { return nil }
            return Row(id: cells[0], from: cells[1], event: cells[2], guardText: cells[3], action: cells[4], to: cells[5])
        }
    }

    /// The Guard column in code. Words that are not here fail the test, so a new guard needs a line.
    private func holds(_ text: String, _ facts: IssueFacts) -> Bool? {
        let half = facts.savedState == .sending || facts.savedState == .notSure
        return switch text {
        case "always", "else": true
        case "the job is on a node that is view only": !facts.maySend
        case "a second try": facts.backTo != nil
        case "a first try": facts.backTo == nil
        case "a second try that came from failed_again": facts.backTo == .failedAgain
        case "a second try that came from no_news": facts.backTo == .noNews
        case "a first try, and launchd no longer shows the failure": facts.backTo == nil && !facts.looksFailed
        case "bot watch took this packet already": facts.isTaken
        case "it is the first packet of a second try": facts.isFirstTaken
        case "the job still shows that it failed": facts.looksFailed
        case "the read was not whole, or the job was missing only once": !facts.isReadWhole
        case "the run had started before Send": !facts.isRunNew
        case "the run ended less than 15 minutes after Send": facts.isRunEarly
        case "a failure after Send is noted": facts.isFailureNoted
        case "the saved time is in the future": !facts.isClockOK
        case "the jobs were not read lately": !facts.isReadFresh
        case "no usable entry, and a packet names the job": facts.savedState == nil && facts.isPacketFound
        case "saved as sending or not_sure, and bot watch took the packet": half && facts.isTaken
        case "saved as sending, and its packet is in neither folder": facts.savedState == .sending && facts.isPacketGone
        case "saved as sending: the app died during the send": facts.savedState == .sending
        case let words where words.hasPrefix("saved as "): facts.savedState?.rawValue == String(words.dropFirst(9))
        default: nil
        }
    }

    // covers: W1 W2 W2a W2b W2c W3 W4 W4a W5 W5a W6 W7 W8 W8a W8b W8c W10 W10a W11 W11a W11b W12 W13a W13b W13c W13d W13e W13f W13g W13h W13i W13j W13k W14 W15a W15b W16 W17 W18
    // covers: W19a W19b W20 W21 W22 W23 W24 W25a W25b W26a W26b W27 W28 W29a W29b W30a W30b W31 W32a W32b W33 W34a W34b W34c W34d W35a W35b W36 W37 W38 W39a W39b W39c W40
    // covers: W41a W41b W41c W41d W42a W42b W43 W43r W44 W45 W46a W46b W47 W48a W48b W49 W49r W50 W51 W52 W53 W54a W54b W55 W56 W57 W58 W59a W59b W60a W60b
    // covers: W61a W61b W62a W62b W63a W63b W64a W64b W65a W65b
    func testEveryMoveIsTheOneOfTheDocs() throws {
        let docs = try rowsOfTheDocs(), cases = Dictionary(grouping: docs) { "\($0.from) \($0.event)" }
        XCTAssertGreaterThan(docs.count, 100)
        for row in docs { XCTAssertNotNil(holds(row.guardText, IssueFacts()), "\(row.id): nobody knows the guard \(row.guardText)") }
        var seen: Set<String> = [], wrong: Set<String> = []
        for from in IssueState.allCases {
            for event in IssueEvent.allCases {
                let rows = cases["\(from.rawValue) \(event.rawValue)"] ?? []
                // Nothing with this name is ever saved.
                let saved: [IssueState?] = event == .resume ? [nil] + IssueState.allCases.filter { $0 != .none && $0 != .asking }.map { $0 } : [nil]
                for savedState in saved { for back in [nil, .noNews, .failedAgain] as [IssueState?] { for bits in 0 ..< 4096 {
                    func bit(_ n: Int) -> Bool { bits >> n & 1 == 1 }
                    var facts = IssueFacts()
                    (facts.savedState, facts.backTo, facts.isReadWhole, facts.isPacketGone) = (savedState, back, bit(8), bit(9))
                    (facts.maySend, facts.looksFailed, facts.isPacketFound, facts.isTaken) = (bit(0), bit(1), bit(2), bit(3))
                    (facts.isFirstTaken, facts.isRunNew, facts.isReadFresh, facts.isClockOK) = (bit(4), bit(5), bit(6), bit(7))
                    (facts.isRunEarly, facts.isFailureNoted) = (bit(10), bit(11))
                    // The first row of the table whose guard holds, as the simulator reads it.
                    let want = rows.first { holds($0.guardText, facts) == true }, move = IssueMachine.move(from, event, facts)
                    if let want { seen.insert(want.id) }
                    if want?.id != move?.id || want?.action != move?.action || want?.to != move?.to.rawValue {
                        wrong.insert("\(from.rawValue) \(event.rawValue): the docs say \(want?.id ?? "impossible"), the code \(move?.id ?? "impossible")")
                    }
                } } }
            }
        }
        XCTAssertEqual(wrong.sorted(), [])
        XCTAssertEqual(Set(docs.map(\.id)).subtracting(seen).sorted(), [], "no facts lead to these rows")
    }

    // MARK: - the book

    private let start = Date(timeIntervalSince1970: 1_797_900_600)
    private func at(_ minutes: Double) -> Date { start.addingTimeInterval(minutes * 60) }
    private func iso(_ minutes: Double) -> String { ISO8601DateFormatter().string(from: at(minutes)) }

    private func step(_ run: Double, _ status: String = "failed", id: String = "stage:a", length: Double = 0) -> CLIJobRow {
        let exit: Int32 = status == "ok" ? 0 : 1
        return CLIJobRow(
            id: id, name: id, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: Int(exit), lastExitText: "\(exit)", logPath: nil, canKickstart: false,
            packaging: "stage", state: status, lastRuns: [CLIJobRunRecord(start: iso(run), end: iso(run + length), status: status, exitCode: Int(exit), source: "mini-jobs")]
        )
    }

    private func job(_ count: Int, _ state: String, boot: String = "b1", mode: String = "scheduled") -> CLIJobRow {
        var row = CLIJobRow(
            id: "user:j", name: "com.noa.j", domain: "gui/501", isStage: false, isRoot: false, running: state == "running", lastExitCode: state == "ok" ? 0 : 1, lastExitText: "1", logPath: nil,
            canKickstart: true, packaging: "direct", state: state, startMode: mode
        )
        (row.runCount, row.bootTime) = (count, boot)
        return row
    }

    /// A book with one job that the agent has since minute 0.
    private func sent(_ row: CLIJobRow) -> IssueBook {
        var book = IssueBook()
        book.press(.request, row.id, row: row, now: start)
        XCTAssertNotNil(book.send(row, packet: "one.json", now: start))
        book.sendEnded(.sendOK, row.id, isTaken: false, now: start)
        XCTAssertEqual(book.state(row.id), .withAgent)
        return book
    }

    func testAJobIsFixedOrFailsAgainOnlyByANewRun() {
        let failed = step(-10)
        var book = sent(failed)
        XCTAssertFalse(book.isOpen(failed), "the agent has it")
        book.read([failed], isWhole: true, every: 60, now: at(5))
        XCTAssertEqual(book.state("stage:a"), .withAgent, "the same run proves nothing")
        book.read([step(-1)], isWhole: true, every: 60, now: at(6))
        XCTAssertEqual(book.state("stage:a"), .withAgent, "a run from before Send that failed proves nothing")
        var again = book
        again.read([step(20)], isWhole: true, every: 60, now: at(21))
        XCTAssertEqual(again.state("stage:a"), .failedAgain)
        XCTAssertTrue(again.isOpen(step(20)))
        XCTAssertEqual(again.entries["stage:a"]?.stateAt, at(20))
        again.read([step(30, "ok")], isWhole: true, every: 60, now: at(31))
        XCTAssertEqual(again.state("stage:a"), .fixed)
        book.packetsTaken(["one.json"], now: at(10))
        book.read([step(20, "ok")], isWhole: true, every: 60, now: at(21))
        XCTAssertEqual(book.state("stage:a"), .fixed)
        XCTAssertEqual(book.entries["stage:a"]?.failedAt, at(-10))
        book.read([step(20, "ok")], isWhole: true, every: 60, now: at(20 + 24 * 60 - 1))
        XCTAssertEqual(book.state("stage:a"), .fixed)
        book.read([step(20, "ok")], isWhole: true, every: 60, now: at(20 + 24 * 60))
        XCTAssertEqual(book.state("stage:a"), .none, "a fixed job stays for one day")
        XCTAssertEqual(Set(book.takeOldFiles()), [.unsent("one.json"), .everywhere("one.json")], "a packet that was taken stays until the entry goes")
    }

    func testAWholeJobCountsItsRuns() {
        var book = sent(job(7, "failed"))
        book.read([job(7, "ok")], isWhole: true, every: 60, now: at(1))
        XCTAssertEqual(book.state("user:j"), .withAgent, "exit 0 with no new run is no proof")
        book.read([job(8, "running")], isWhole: true, every: 60, now: at(2))
        XCTAssertEqual(book.state("user:j"), .withAgent, "the run has not ended")
        for (what, row, state) in [
            ("ran and failed with the same exit", job(8, "failed"), IssueState.failedAgain), ("ran and worked", job(8, "ok"), .fixed), ("a new load counts from 0", job(1, "ok"), .fixed),
            ("the Mac restarted and it ran", job(7, "failed", boot: "b2"), .failedAgain), ("the Mac restarted and it did not run", job(0, "scheduled", boot: "b2"), .withAgent),
        ] {
            var one = book
            one.read([row], isWhole: true, every: 60, now: at(16))
            XCTAssertEqual(one.state("user:j"), state, what)
        }
        var always = sent(job(7, "failed", mode: "always_on"))
        for minute in 1 ... 5 { always.read([job(8, "running", mode: "always_on")], isWhole: true, every: 60, now: at(Double(minute))) }
        XCTAssertEqual(always.state("user:j"), .withAgent)
        always.read([job(8, "running", mode: "always_on")], isWhole: true, every: 60, now: at(6))
        XCTAssertEqual(always.state("user:j"), .fixed, "the same run is up for five minutes")
    }

    func testFourHoursWithNoRunIsNoNews() {
        let failed = step(-10)
        var book = sent(failed)
        book.read([failed], isWhole: true, every: 60, now: at(239))
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        var late = book
        late.read([step(200, "ok")], isWhole: true, every: 60, now: at(600))
        XCTAssertEqual(late.state("stage:a"), .fixed, "a new run counts before the four hours")
        book.read([failed], isWhole: true, every: 60, now: at(240))
        XCTAssertEqual(book.state("stage:a"), .noNews)
        XCTAssertTrue(book.isOpen(step(-10, "ok")), "it counts also when launchd forgot the failure")
        var moved = sent(failed)
        moved.read([failed], isWhole: true, every: 60, now: at(-60))
        moved.read([failed], isWhole: true, every: 60, now: at(100))
        XCTAssertEqual(moved.state("stage:a"), .withAgent)
        moved.read([failed], isWhole: true, every: 60, now: at(180))
        XCTAssertEqual(moved.state("stage:a"), .noNews, "the clock moved back, so the time starts again")
    }

    func testCancelOfASecondTryChangesNothing() {
        let failed = step(-10), again = step(20)
        var book = sent(failed)
        book.packetsTaken(["one.json"], now: at(1))
        book.read([again], isWhole: true, every: 60, now: at(21))
        let before = book.entries
        book.press(.request, "stage:a", row: again, now: at(22))
        XCTAssertEqual(book.state("stage:a"), .asking)
        XCTAssertTrue(book.isOpen(again))
        book.press(.cancel, "stage:a", row: again, now: at(23))
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries, before)

        book.press(.request, "stage:a", row: again, now: at(24))
        let entry = book.send(again, packet: "two.json", now: at(24))
        XCTAssertEqual([entry?.firstPacket, entry?.packet], ["one.json", "two.json"])
        XCTAssertEqual(entry?.tries, 2)
        XCTAssertEqual(entry?.firstSentAt, start)
        book.sendEnded(.sendFail, "stage:a", isTaken: false, now: at(24))
        XCTAssertEqual(book.state("stage:a"), .notSent)
        book.press(.cancel, "stage:a", row: again, now: at(25))
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.takeOldFiles(), [.unsent("two.json")], "the first packet stays")
        XCTAssertEqual(book.entries["stage:a"]?.packet, "one.json")
        XCTAssertEqual(book.entries["stage:a"]?.sentAt, start)
        XCTAssertNil(book.entries["stage:a"]?.backTo)
    }

    func testNotSentAndNotSure() {
        let failed = step(-10)
        var book = IssueBook()
        book.press(.request, "stage:a", row: failed, now: start)
        XCTAssertEqual(book.entries, [:], "an open card is not saved")
        XCTAssertEqual(IssueCard.of(failed, in: book, now: start)?.packet?.first?.value.hasSuffix(", on this Mac"), true)
        _ = book.send(failed, packet: "one.json", now: start)
        XCTAssertNil(book.send(failed, packet: "two.json", now: start), "never twice")
        var unsure = book
        book.sendEnded(.writeFail, "stage:a", isTaken: false, now: start)
        XCTAssertEqual(book.press(.cancel, "stage:a", row: step(-10, "scheduled"), now: at(1))?.action, "refused_offer_dismiss", "launchd forgot the failure")
        XCTAssertEqual(book.send(failed, packet: "two.json", now: at(2))?.packet, "one.json", "Try again keeps the file")
        XCTAssertEqual(book.entries["stage:a"]?.tries, 1)
        book.sendEnded(.sendFail, "stage:a", isTaken: false, now: at(2))
        XCTAssertNil(book.press(.dismiss, "stage:a", row: failed, now: at(3)).flatMap { $0.to == .none ? $0 : nil }, "it still fails")
        book.press(.dismiss, "stage:a", row: nil, now: at(3))
        XCTAssertEqual(book.takeOldFiles(), [.everywhere("one.json")])
        XCTAssertEqual(book.state("stage:a"), .none)

        unsure.sendEnded(.sendTimeout, "stage:a", isTaken: false, now: at(1))
        XCTAssertNil(unsure.send(failed, packet: "two.json", now: at(2)))
        unsure.press(.cancel, "stage:a", row: failed, now: at(2))
        XCTAssertEqual(unsure.state("stage:a"), .noNews)
        XCTAssertEqual(unsure.entries["stage:a"]?.unsure, true, "the card says Not sure, and not No news")
        XCTAssertEqual(unsure.takeOldFiles(), [], "the agent may have it, so the file stays")
    }

    func testAPacketThatWasTakenIsWithTheAgent() {
        let failed = step(-10)
        var book = IssueBook()
        book.press(.request, "stage:a", row: failed, now: start)
        _ = book.send(failed, packet: "one.json", now: start)
        var failedSend = book
        failedSend.sendEnded(.sendFail, "stage:a", isTaken: true, now: at(1))
        XCTAssertEqual(failedSend.state("stage:a"), .withAgent)
        book.sendEnded(.sendTimeout, "stage:a", isTaken: false, now: at(1))
        book.packetsTaken(["other.json"], now: at(2))
        XCTAssertEqual(book.state("stage:a"), .notSure)
        book.packetsTaken(["one.json"], now: at(120))
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        XCTAssertEqual(book.entries["stage:a"]?.taken, true)
        book.read([failed], isWhole: true, every: 60, now: at(240))
        XCTAssertEqual(book.state("stage:a"), .noNews, "the four hours count from Send")
    }

    func testAJobIsGoneAfterTwoWholeReads() {
        var book = sent(step(-10))
        book.read([], isWhole: false, every: 60, now: at(1))
        book.read([], isWhole: false, every: 60, now: at(2))
        book.read([], isWhole: true, every: 60, now: at(3))
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        var back = book
        back.read([step(-10)], isWhole: true, every: 60, now: at(4))
        back.read([], isWhole: true, every: 60, now: at(5))
        XCTAssertEqual(back.state("stage:a"), .withAgent, "it was back in between")
        book.read([], isWhole: true, every: 60, now: at(4))
        XCTAssertEqual(book.state("stage:a"), .none)
        XCTAssertEqual(book.takeGone(), ["stage:a"])
    }

    func testANewFailureUnderAnOpenCard() {
        let failed = step(-10)
        var book = sent(failed)
        book.read([failed], isWhole: true, every: 60, now: at(240))
        book.press(.request, "stage:a", row: failed, now: at(241))
        XCTAssertEqual(book.card?.backTo, .noNews)
        book.read([step(250)], isWhole: true, every: 60, now: at(251))
        XCTAssertEqual(book.state("stage:a"), .asking)
        XCTAssertEqual(book.card?.backTo, .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.state, .failedAgain, "a crash now would bring back the newest state")
        book.press(.cancel, "stage:a", row: step(250), now: at(252))
        XCTAssertEqual(book.state("stage:a"), .failedAgain)

        var first = IssueBook()
        first.press(.request, "stage:a", row: failed, now: start)
        first.read([step(5, "ok")], isWhole: true, every: 60, now: at(6))
        XCTAssertNil(first.card, "the job works, so there is nothing to send")
    }

    func testOnlyOneRuleSaysWhatIsOpen() {
        for state in IssueState.allCases {
            XCTAssertEqual(IssueBook.isOpen(state, failed: false), ![.none, .withAgent, .fixed].contains(state), state.rawValue)
            XCTAssertEqual(IssueBook.isOpen(state, failed: true), ![.withAgent, .fixed].contains(state), state.rawValue)
        }
    }

    // MARK: - found in the review

    func testAFixedJobThatFailsIsOpenWhateverTheCounterSays() {
        var fixed = sent(job(7, "failed"))
        fixed.read([job(8, "ok")], isWhole: true, every: 60, now: at(1))
        XCTAssertEqual(fixed.state("user:j"), .fixed)
        var unread = job(8, "failed")
        unread.runCount = nil
        for (what, row) in [("the counter is 0", job(0, "failed")), ("the same counter", job(8, "failed")), ("no counter", unread)] {
            var book = fixed
            book.read([row], isWhole: true, every: 60, now: at(2))
            XCTAssertEqual(book.state("user:j"), .failedAgain, what)
            XCTAssertTrue(book.isOpen(row), what)
        }
    }

    func testAGoodRunFromBeforeSendProvesNothing() {
        let book = sent(step(-10))
        var early = book, unclear = book, late = book
        early.read([step(-8, "ok", length: 2)], isWhole: true, every: 60, now: at(1))
        XCTAssertEqual(early.state("stage:a"), .withAgent, "it ended before Send")
        let row = CLIJobRow(
            id: "stage:a", name: "a", domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 0, lastExitText: "0", logPath: nil, canKickstart: false, packaging: "stage",
            state: "ok", lastRuns: [CLIJobRunRecord(start: iso(5), status: "ok", exitCode: 0, source: "mini-jobs")]
        )
        unclear.read([row], isWhole: true, every: 60, now: at(6))
        XCTAssertEqual(unclear.state("stage:a"), .withAgent, "nobody knows when it ended")
        late.read([step(-1, "ok", length: 3)], isWhole: true, every: 60, now: at(3))
        XCTAssertEqual(late.state("stage:a"), .fixed, "it was on its way at Send, and it worked")
        XCTAssertEqual(late.entries["stage:a"]?.stateAt, at(2))
    }

    /// The CLI gives a step the start of its whole tick. A step that waited for the others ended later than it looks.
    func testAGoodRunNearSendWaitsForTheNextOne() {
        func office(_ run: Double, _ status: String = "ok") -> [CLIJobRow] {
            ["office/a", "office/b", "office/c", "other/d"].map { name in
                var row = step(run, name == "office/a" ? status : "ok", id: "stage:\(name)", length: 2)
                if name == "other/d" { row = step(run, "ok", id: "stage:\(name)", length: 60) }
                return CLIJobRow(
                    id: row.id, name: name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: row.lastExitCode, lastExitText: row.lastExitText, logPath: nil,
                    canKickstart: false, packaging: "stage", state: row.state, lastRuns: row.lastRuns
                )
            }
        }
        let id = "stage:office/a", book = sent(office(-60, "failed")[0])
        var near = book, far = book
        near.read(office(-5), isWhole: true, every: 60, now: at(1)) // looks like 3 minutes before Send, and b and c take 4
        XCTAssertEqual(near.state(id), .withAgent)
        XCTAssertEqual(near.entries[id]?.unclearRun, at(-3))
        near.read(office(-5), isWhole: true, every: 60, now: at(240))
        XCTAssertEqual(near.state(id), .noNews)
        XCTAssertEqual(near.entries[id]?.unclearRun, at(-3), "the card can say more than No news")
        near.read(office(300), isWhole: true, every: 60, now: at(303))
        XCTAssertEqual(near.state(id), .fixed)
        XCTAssertNil(near.entries[id]?.unclearRun)
        far.read(office(-7), isWhole: true, every: 60, now: at(1)) // 5 minutes before Send
        XCTAssertEqual(far.state(id), .withAgent)
        XCTAssertNil(far.entries[id]?.unclearRun, "that one was before Send in any case")
    }

    func testAPacketThatWasTakenDuringTheSendIsNeverSentTwice() {
        let failed = step(-10)
        var book = IssueBook()
        book.press(.request, "stage:a", row: failed, now: start)
        _ = book.send(failed, packet: "one.json", now: start)
        book.packetsTaken(["one.json"], now: at(0.2))
        XCTAssertEqual(book.state("stage:a"), .sending)
        var again = IssueBook(Array(book.entries.values), now: at(1))
        XCTAssertEqual(again.state("stage:a"), .withAgent, "the app quit before Orca answered")
        XCTAssertEqual(again.entries["stage:a"]?.stateAt, start)
        XCTAssertNil(again.press(.request, "stage:a", row: failed, now: at(2)).flatMap { $0.to == .asking ? $0 : nil })
        book.sendEnded(.sendTimeout, "stage:a", isTaken: false, now: at(0.5))
        XCTAssertEqual(book.state("stage:a"), .withAgent, "the read during the send saw it in taken/")
        var saved = Array(again.entries.values)
        saved[0].state = .notSure
        XCTAssertEqual(IssueBook(saved, now: at(1)).state("stage:a"), .withAgent)
    }

    func testAJobOfAnotherNodeIsNeverSent() {
        var row = step(-10)
        row.node = JobNode(id: "air", name: "Air", access: .jobs)
        var book = IssueBook()
        XCTAssertEqual(book.press(.request, row.id, row: row, now: start)?.id, "W14")
        XCTAssertNil(book.card)
        var asked = IssueBook()
        asked.press(.request, row.id, row: step(-10), now: start)
        XCTAssertNil(asked.send(row, packet: "one.json", now: start), "the right went while the card was open")
        var again = sent(step(-10))
        again.read([step(20)], isWhole: true, every: 60, now: at(21))
        XCTAssertEqual(again.press(.request, row.id, row: row, now: at(22))?.id, "W49r")
        var quiet = sent(step(-10))
        quiet.read([step(-10)], isWhole: true, every: 60, now: at(240))
        XCTAssertEqual(quiet.press(.request, row.id, row: row, now: at(241))?.id, "W43r")
    }

    /// Sent, failed again, sent again: the second packet is `two.json`, and bot watch took none.
    private func second(_ end: IssueEvent) -> IssueBook {
        var book = sent(step(-10))
        book.read([step(20)], isWhole: true, every: 60, now: at(21))
        book.press(.request, "stage:a", row: step(20), now: at(22))
        _ = book.send(step(20), packet: "two.json", now: at(22))
        book.sendEnded(end, "stage:a", isTaken: false, now: at(22))
        return book
    }

    func testTheFirstPacketDoesNotCountAsTheSecond() {
        for (end, state) in [(IssueEvent.sendFail, IssueState.notSent), (.sendTimeout, .notSure)] {
            var book = second(end)
            book.packetsTaken(["one.json"], now: at(23))
            XCTAssertEqual(book.state("stage:a"), state)
            XCTAssertEqual([book.entries["stage:a"]?.firstTaken, book.entries["stage:a"]?.taken], [true, false])
            book.packetsTaken(["one.json", "two.json"], now: at(24))
            XCTAssertEqual(book.state("stage:a"), .withAgent)
        }
    }

    func testEveryPacketGoesWithItsEntry() {
        var book = second(.sendOK)
        XCTAssertEqual(book.firstPacket(for: "stage:a")?.packet, "one.json")
        book.packetsTaken(["one.json", "two.json"], now: at(23))
        book.read([step(40)], isWhole: true, every: 60, now: at(41))
        book.press(.request, "stage:a", row: step(40), now: at(42))
        XCTAssertEqual(book.firstPacket(for: "stage:a")?.tries, 3)
        _ = book.send(step(40), packet: "three.json", now: at(42))
        var cancelled = book
        cancelled.sendEnded(.sendFail, "stage:a", isTaken: false, now: at(42))
        cancelled.press(.cancel, "stage:a", row: step(40), now: at(43))
        XCTAssertEqual(cancelled.takeOldFiles(), [.unsent("three.json")])
        XCTAssertEqual(cancelled.entries["stage:a"]?.packet, "two.json", "the one before it counts again")
        XCTAssertEqual(cancelled.entries["stage:a"]?.sentAt, at(22))
        XCTAssertEqual(cancelled.entries["stage:a"]?.tries, 2)
        book.sendEnded(.sendOK, "stage:a", isTaken: false, now: at(42))
        book.read([], isWhole: true, every: 60, now: at(43))
        book.read([], isWhole: true, every: 60, now: at(44))
        XCTAssertEqual(Set(book.takeOldFiles()), [.everywhere("one.json"), .everywhere("two.json"), .everywhere("three.json")])
    }

    func testAPacketThatNobodyTookGoesWhenTheJobWorks() {
        var book = sent(step(-10))
        book.read([step(5, "ok")], isWhole: true, every: 60, now: at(6))
        XCTAssertEqual(book.state("stage:a"), .fixed)
        XCTAssertEqual(book.takeOldFiles(), [.everywhere("one.json")], "nobody works on an old failure")
        XCTAssertEqual(book.entries["stage:a"]?.sentAt, start, "the card still says when it was sent")
        book.read([step(30)], isWhole: true, every: 60, now: at(31))
        book.press(.request, "stage:a", row: step(30), now: at(32))
        XCTAssertNil(book.firstPacket(for: "stage:a"), "the packet that is gone is not named")
        XCTAssertEqual(book.send(step(30), packet: "two.json", now: at(32))?.firstPacket, "two.json")
    }

    func testASecondTryThatWasNotSentLeavesNoPacketBehind() {
        var book = second(.sendFail)
        book.read([step(40, "ok")], isWhole: true, every: 60, now: at(41))
        XCTAssertEqual(book.state("stage:a"), .fixed)
        XCTAssertEqual(Set(book.takeOldFiles()), [.unsent("two.json"), .everywhere("one.json")], "nobody took the first one either")
        var taken = second(.sendFail)
        taken.packetsTaken(["one.json"], now: at(30))
        taken.read([step(40, "ok")], isWhole: true, every: 60, now: at(41))
        XCTAssertEqual(Set(taken.takeOldFiles()), [.unsent("two.json"), .unsent("one.json")])
        XCTAssertEqual(taken.entries["stage:a"]?.packet, "one.json")
    }

    func testAnAlwaysOnJobIsFixedFromTheTimeItWasSeenWell() {
        func up(_ count: Int = 8) -> CLIJobRow {
            var row = job(count, "running", mode: "always_on")
            row.lastResult = CLIJobResult(seenAt: iso(-3 * 24 * 60), status: "failed", beforeRestart: false)
            return row
        }
        var book = sent(job(7, "failed", mode: "always_on"))
        for minute in 1 ... 6 { book.read([up()], isWhole: true, every: 60, now: at(Double(minute))) }
        XCTAssertEqual(book.state("user:j"), .fixed)
        XCTAssertEqual(book.entries["user:j"]?.stateAt, at(6), "the last result is the old failure of three days ago")
        book.read([up()], isWhole: true, every: 60, now: at(7))
        XCTAssertEqual(book.state("user:j"), .fixed, "it stays for a day")

        var slept = sent(job(7, "failed", mode: "always_on"))
        slept.read([up()], isWhole: true, every: 60, now: at(1))
        slept.read([up()], isWhole: true, every: 60, now: at(200))
        XCTAssertEqual(slept.state("user:j"), .withAgent, "nobody saw the time of the sleep")
        slept.read([up()], isWhole: true, every: 60, now: at(202))
        slept.read([up(9)], isWhole: true, every: 60, now: at(203))
        slept.read([up(9)], isWhole: true, every: 60, now: at(206))
        XCTAssertEqual(slept.state("user:j"), .withAgent, "another run starts the time again")
        slept.read([up(9)], isWhole: true, every: 60, now: at(208))
        XCTAssertEqual(slept.state("user:j"), .fixed)
        var rare = sent(job(7, "failed", mode: "always_on"))
        rare.read([up()], isWhole: true, every: 900, now: at(15))
        rare.read([up()], isWhole: true, every: 900, now: at(30))
        XCTAssertEqual(rare.state("user:j"), .fixed, "with a read each quarter of an hour that is no gap")
    }

    func testACounterThatWasNotReadAtSendStartsLater() {
        var blind = job(0, "failed")
        blind.runCount = nil
        var book = sent(blind)
        book.read([job(4, "failed")], isWhole: true, every: 60, now: at(1))
        XCTAssertEqual(book.state("user:j"), .withAgent, "nobody knows if run 4 is a new one")
        XCTAssertEqual(book.entries["user:j"]?.mark.runCount, 4)
        book.read([job(5, "ok")], isWhole: true, every: 60, now: at(2))
        XCTAssertEqual(book.state("user:j"), .fixed)
    }

    func testARunFromBeforeSendChangesNothingUnderASecondCard() {
        var book = sent(step(-10))
        book.read([step(-10)], isWhole: true, every: 60, now: at(240))
        book.press(.request, "stage:a", row: step(-10), now: at(241))
        let before = book.entries
        book.read([step(-1, length: 245)], isWhole: true, every: 60, now: at(245))
        XCTAssertEqual(book.card?.backTo, .noNews)
        XCTAssertEqual(book.entries, before)
        book.press(.cancel, "stage:a", row: step(-1), now: at(246))
        XCTAssertEqual(book.state("stage:a"), .noNews)

        var unsent = sent(step(-10))
        unsent.read([step(-10)], isWhole: true, every: 60, now: at(240))
        unsent.press(.request, "stage:a", row: step(-10), now: at(241))
        _ = unsent.send(step(-10), packet: "two.json", now: at(241))
        unsent.sendEnded(.sendFail, "stage:a", isTaken: false, now: at(241))
        unsent.read([step(240)], isWhole: true, every: 60, now: at(245))
        XCTAssertEqual(unsent.entries["stage:a"]?.backTo, .noNews, "the same for one that was not sent")
        unsent.read([step(250)], isWhole: true, every: 60, now: at(251))
        XCTAssertEqual(unsent.entries["stage:a"]?.backTo, .failedAgain)
    }

    func testAFixedJobNamesOnlyThePacketsThatWereTaken() {
        /// Three packets were sent, and bot watch took these.
        func fixed(_ taken: Set<String>) -> IssueBook {
            var book = second(.sendOK)
            book.read([step(40)], isWhole: true, every: 60, now: at(41))
            book.press(.request, "stage:a", row: step(40), now: at(42))
            _ = book.send(step(40), packet: "three.json", now: at(42))
            book.sendEnded(.sendOK, "stage:a", isTaken: false, now: at(42))
            book.packetsTaken(taken, now: at(43))
            book.read([step(50, "ok")], isWhole: true, every: 60, now: at(51))
            XCTAssertEqual(book.state("stage:a"), .fixed)
            return book
        }
        let cases: [(Set<String>, first: String?, packet: String?, older: [String])] = [
            ([], nil, nil, []), (["one.json"], "one.json", "one.json", []), (["two.json"], "two.json", "two.json", []), (["three.json"], "three.json", "three.json", []),
            (["one.json", "three.json"], "one.json", "three.json", []), (["one.json", "two.json", "three.json"], "one.json", "three.json", ["two.json"]),
        ]
        for (taken, first, packet, older) in cases {
            var book = fixed(taken)
            let entry = book.entries["stage:a"], what = taken.sorted().joined(separator: " ")
            XCTAssertEqual([entry?.firstPacket, entry?.packet], [first, packet], what)
            XCTAssertEqual(entry?.olderPackets.map(\.packet), older, what)
            XCTAssertEqual(Set(book.takeOldFiles()), Set(["one.json", "two.json", "three.json"].map { taken.contains($0) ? .unsent($0) : .everywhere($0) }), what)
            book.read([step(60, "ok")], isWhole: true, every: 60, now: at(61))
            XCTAssertEqual(book.takeOldFiles(), [], "\(what): only once")
            XCTAssertEqual(book.entries["stage:a"]?.packet, packet, what)
            book.read([step(70)], isWhole: true, every: 60, now: at(71))
            book.press(.request, "stage:a", row: step(70), now: at(72))
            XCTAssertEqual(book.firstPacket(for: "stage:a")?.packet, first, what)
        }
    }

    func testOneReadWithoutTheJobNeverDropsANewEntry() {
        let failed = step(-10)
        var cancelled = IssueBook()
        cancelled.press(.request, "stage:a", row: failed, now: start)
        cancelled.read([], isWhole: true, every: 60, now: at(1))
        var kept = cancelled
        cancelled.press(.cancel, "stage:a", row: failed, now: at(1))
        for book in [cancelled, kept] {
            var book = book
            if book.card == nil { book.press(.request, "stage:a", row: failed, now: at(2)) }
            _ = book.send(failed, packet: "one.json", now: at(2))
            book.sendEnded(.sendOK, "stage:a", isTaken: false, now: at(2))
            book.read([], isWhole: true, every: 60, now: at(3))
            XCTAssertEqual(book.state("stage:a"), .withAgent, "missing once")
            XCTAssertEqual(book.takeOldFiles(), [])
        }
        kept.read([], isWhole: true, every: 60, now: at(2))
        XCTAssertNil(kept.card, "missing twice")
        kept.addFromPacket("stage:a", packet: "one.json", sentAt: start, isTaken: false, row: nil, now: at(3))
        kept.read([], isWhole: true, every: 60, now: at(4))
        XCTAssertEqual(kept.state("stage:a"), .noNews, "missing once since the card closed")
    }

    func testARunAfterSendIsNewsAlsoAfterLostNotes() {
        func found(_ row: CLIJobRow) -> IssueBook {
            var book = IssueBook()
            book.addFromPacket("stage:a", packet: "one.json", sentAt: start, isTaken: true, row: row, now: at(30))
            book.read([row], isWhole: true, every: 60, now: at(30))
            return book
        }
        XCTAssertEqual(found(step(20, "ok", length: 1)).state("stage:a"), .fixed)
        XCTAssertEqual(found(step(20, length: 1)).state("stage:a"), .failedAgain)
        XCTAssertEqual(found(step(-10, length: 1)).state("stage:a"), .noNews, "the failure that was sent")
        XCTAssertEqual(found(step(-10, "ok", length: 1)).state("stage:a"), .noNews)
    }

    func testTheTimeOfTwoLoadsIsNeverAddedUp() {
        func up(_ count: Int?) -> CLIJobRow {
            var row = job(1, "running", mode: "always_on")
            row.runCount = count
            return row
        }
        // Not loaded: a counter of 0 and no known state.
        for (what, rows) in [("missing", []), ("not running", [job(0, "unknown", mode: "always_on")])] {
            var book = sent(job(7, "failed", mode: "always_on"))
            for minute in 1 ... 5 { book.read([up(1)], isWhole: true, every: 60, now: at(Double(minute))) }
            book.read(rows, isWhole: true, every: 60, now: at(6))
            book.read([up(1)], isWhole: true, every: 60, now: at(7))
            XCTAssertEqual(book.state("user:j"), .withAgent, what)
            for minute in 8 ... 12 { book.read([up(1)], isWhole: true, every: 60, now: at(Double(minute))) }
            XCTAssertEqual(book.state("user:j"), .fixed, what)
        }
        var blind = sent(job(7, "failed", mode: "always_on"))
        for minute in 1 ... 6 { blind.read([up(minute == 3 ? nil : 1)], isWhole: true, every: 60, now: at(Double(minute))) }
        XCTAssertEqual(blind.state("user:j"), .fixed, "it ran, and only the counter was not read")
    }

    func testAGoodRunFromBeforeTheLastFailureIsNotFixed() {
        var book = sent(step(-10))
        book.read([step(20)], isWhole: true, every: 60, now: at(21))
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        book.read([step(10, "ok")], isWhole: true, every: 60, now: at(22))
        XCTAssertEqual(book.state("stage:a"), .failedAgain, "it was after Send, and before the failure")
        book.read([step(30, "ok")], isWhole: true, every: 60, now: at(31))
        XCTAssertEqual(book.state("stage:a"), .fixed)
    }

    func testCancelOfATryThatWasNotSentKeepsTheTimeOfTheFailure() {
        var book = second(.sendFail)
        book.press(.cancel, "stage:a", row: step(20), now: at(90))
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(20))
    }

    func testAnAlwaysOnJobIsFixedAfterLostNotes() {
        let up = job(8, "running", mode: "always_on")
        var book = IssueBook()
        book.addFromPacket("user:j", packet: "one.json", sentAt: start, isTaken: true, row: up, now: at(30))
        for minute in 30 ... 34 { book.read([up], isWhole: true, every: 60, now: at(Double(minute))) }
        XCTAssertEqual(book.state("user:j"), .noNews)
        book.read([up], isWhole: true, every: 60, now: at(35))
        XCTAssertEqual(book.state("user:j"), .fixed)
        var failing = IssueBook()
        let row = job(8, "failed", mode: "always_on")
        failing.addFromPacket("user:j", packet: "one.json", sentAt: start, isTaken: true, row: row, now: at(30))
        failing.read([row], isWhole: true, every: 60, now: at(31))
        XCTAssertEqual(failing.state("user:j"), .noNews, "the same failure is no news")
    }

    func testAnAlwaysOnJobWithoutACounterAtSendIsFixedWhenItStaysUp() {
        var blind = job(7, "failed", mode: "always_on")
        blind.runCount = nil
        var lost = IssueBook()
        lost.addFromPacket("user:j", packet: "one.json", sentAt: start, isTaken: true, row: nil, now: start)
        for var book in [sent(blind), lost] {
            let before = book.state("user:j")
            for minute in 1 ... 5 { book.read([job(8, "running", mode: "always_on")], isWhole: true, every: 60, now: at(Double(minute))) }
            XCTAssertEqual(book.state("user:j"), before)
            book.read([job(8, "running", mode: "always_on")], isWhole: true, every: 60, now: at(6))
            XCTAssertEqual(book.state("user:j"), .fixed)
        }
    }

    func testTheTimeUpEndsWithTheMac() {
        var book = sent(job(7, "failed", mode: "always_on"))
        for minute in 1 ... 5 { book.read([job(1, "running", boot: "b2", mode: "always_on")], isWhole: true, every: 60, now: at(Double(minute))) }
        book.read([job(1, "running", boot: "b3", mode: "always_on")], isWhole: true, every: 60, now: at(7))
        XCTAssertEqual(book.state("user:j"), .withAgent, "the same counter after another restart")
    }

    func testCancelShowsTheLastFailureOfAWholeJob() {
        var book = sent(job(7, "failed"))
        XCTAssertNil(IssueBook.endOfRun(job(7, "failed")))
        book.read([job(8, "failed")], isWhole: true, every: 60, now: at(20))
        XCTAssertEqual(book.entries["user:j"]?.failedAt, start, "the card shows both failures")
        book.press(.request, "user:j", row: job(8, "failed"), now: at(30))
        _ = book.send(job(8, "failed"), packet: "two.json", now: at(31))
        book.sendEnded(.sendFail, "user:j", isTaken: false, now: at(31))
        book.press(.cancel, "user:j", row: job(8, "failed"), now: at(90))
        XCTAssertEqual(book.state("user:j"), .failedAgain)
        XCTAssertEqual(book.entries["user:j"]?.stateAt, at(20))
    }

    func testPacketsOfOneJobComeInAnyOrder() {
        let packets: [(String, Double, Bool)] = [("one.json", 0, true), ("two.json", 0, false), ("three.json", 5, true), ("four.json", 9, false)]
        for order in [[0, 1, 2, 3], [3, 2, 0, 1], [2, 0, 3, 1]] {
            var book = IssueBook()
            for (name, minute, isTaken) in order.map({ packets[$0] }) { book.addFromPacket("stage:a", packet: name, sentAt: at(minute), isTaken: isTaken, row: step(-10), now: at(30)) }
            let entry = book.entries["stage:a"], what = "\(order)"
            XCTAssertEqual([entry?.firstPacket, entry?.packet], ["one.json", "four.json"], what)
            XCTAssertEqual(entry?.olderPackets.map(\.packet), ["two.json", "three.json"], what)
            XCTAssertEqual(entry?.olderPackets.map(\.taken), [false, true], what)
            XCTAssertEqual([entry?.firstTaken, entry?.taken], [true, false], what)
            XCTAssertEqual([entry?.firstSentAt, entry?.sentAt], [start, at(9)], what)
            XCTAssertEqual(entry?.tries, 4, what)
        }
    }

    func testTryAgainLeavesTheOpenCardOfAnotherJob() {
        var book = IssueBook()
        let a = step(-10), b = step(-10, id: "stage:b")
        book.press(.request, "stage:b", row: b, now: start)
        _ = book.send(b, packet: "b.json", now: start)
        book.sendEnded(.sendFail, "stage:b", isTaken: false, now: start)
        book.press(.request, "stage:a", row: a, now: at(1))
        XCTAssertNotNil(book.send(b, packet: "x.json", now: at(2)))
        XCTAssertEqual(book.state("stage:a"), .asking)
        XCTAssertNotNil(book.send(a, packet: "a.json", now: at(3)))
        XCTAssertNil(book.card)
    }

    func testAnOldFailedRunOfAStepDoesNotOpenAFixedEntry() {
        var book = sent(step(-10))
        book.read([step(20, "ok")], isWhole: true, every: 60, now: at(21))
        book.read([step(10)], isWhole: true, every: 60, now: at(22))
        XCTAssertEqual(book.state("stage:a"), .fixed)
        var unread = step(30)
        unread = CLIJobRow(
            id: unread.id, name: unread.name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 1, lastExitText: "1", logPath: nil, canKickstart: false, packaging: "stage", state: "failed"
        )
        var blind = book
        blind.read([unread], isWhole: true, every: 60, now: at(31))
        XCTAssertEqual(blind.state("stage:a"), .failedAgain, "without its runs only the state counts")
        book.read([step(30)], isWhole: true, every: 60, now: at(31))
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
    }

    func testARefusedCancelKeepsTheCountOfMissingReads() {
        var book = IssueBook()
        book.press(.request, "stage:a", row: step(-10), now: start)
        book.read([], isWhole: true, every: 60, now: at(1))
        XCTAssertEqual(book.press(.cancel, "stage:a", row: nil, now: at(1))?.id, "W2c")
        book.read([], isWhole: true, every: 60, now: at(2))
        XCTAssertNil(book.card)
        XCTAssertEqual(book.takeGone(), ["stage:a"])
    }

    func testAPacketInBothFoldersWasTaken() {
        var book = IssueBook()
        for isTaken in [false, true] { book.addFromPacket("stage:a", packet: "one.json", sentAt: start, isTaken: isTaken, row: step(-10), now: at(1)) }
        XCTAssertEqual(book.entries["stage:a"]?.taken, true)
        XCTAssertEqual(book.entries["stage:a"]?.tries, 1)
    }

    func testARestartAfterATakenSecondPacketForgetsWhereCancelLeads() {
        var book = second(.sendTimeout)
        XCTAssertEqual(book.entries["stage:a"]?.backTo, .failedAgain)
        var saved = Array(book.entries.values)
        saved[0].taken = true
        book = IssueBook(saved, now: at(30))
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        XCTAssertNil(book.entries["stage:a"]?.backTo)
    }

    // MARK: - the first 15 minutes after Send

    private let oneSecond = 1.0 / 60

    private func read(_ book: inout IssueBook, _ rows: CLIJobRow..., now minute: Double) { book.read(rows, isWhole: true, every: 60, now: at(minute)) }

    /// 23 December: a job of every 2 minutes failed 35 seconds after Send, and the agent repaired it 30 seconds later.
    func testAnEarlyFailureAndThenAGoodRunIsNeverRed() {
        var book = sent(step(-10)), seen: [IssueState] = []
        book.packetsTaken(["one.json"], now: at(0.2))
        for (row, minute) in [(step(35 * oneSecond), 0.7), (step(35 * oneSecond), 1), (step(2.5, "ok"), 3), (step(2.5, "ok"), 16)] {
            read(&book, row, now: minute)
            seen.append(book.state("stage:a"))
        }
        XCTAssertEqual(seen, [.withAgent, .withAgent, .fixed, .fixed])
        XCTAssertNil(book.entries["stage:a"]?.failedAfterSend)
        XCTAssertEqual(book.entries["stage:a"]?.failedAt, at(-10))
    }

    func testANotedFailureIsSaidAfter15MinutesWithoutANewRun() {
        var book = sent(step(-10))
        read(&book, step(5), now: 6)
        XCTAssertEqual(book.entries["stage:a"]?.failedAfterSend, at(5))
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, start)
        read(&book, step(5), now: 15 - oneSecond)
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        read(&book, step(5), now: 15)
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(5))
        XCTAssertNil(book.entries["stage:a"]?.failedAfterSend)
        XCTAssertTrue(book.isOpen(step(5)))
    }

    func testTheEndOfTheRunSaysIfItWasEarly() {
        let book = sent(step(-10))
        var early = book, late = book, unread = sent(job(7, "failed")), seenLate = unread
        read(&early, step(1, length: 14 - oneSecond), now: 15 - oneSecond)
        XCTAssertEqual(early.state("stage:a"), .withAgent)
        XCTAssertEqual(early.entries["stage:a"]?.failedAfterSend, at(15 - oneSecond))
        read(&late, step(1, length: 14), now: 15)
        XCTAssertEqual(late.state("stage:a"), .failedAgain)
        XCTAssertEqual(late.entries["stage:a"]?.stateAt, at(15))
        // A whole job without a time counts from the read that saw it.
        read(&unread, job(8, "failed"), now: 14)
        XCTAssertEqual(unread.entries["user:j"]?.failedAfterSend, at(14))
        XCTAssertEqual(unread.state("user:j"), .withAgent)
        read(&seenLate, job(8, "failed"), now: 15)
        XCTAssertEqual(seenLate.state("user:j"), .failedAgain)
    }

    func testTheNewestEarlyFailureCounts() {
        var book = sent(step(-10)), row = step(4)
        read(&book, step(2), now: 3)
        row = CLIJobRow(
            id: row.id, name: row.name, domain: "stage", isStage: true, isRoot: false, running: false, lastExitCode: 7, lastExitText: "7", logPath: nil, canKickstart: false, packaging: "stage",
            state: "failed", lastRuns: row.lastRuns
        )
        read(&book, row, now: 5)
        let entry = book.entries["stage:a"]
        XCTAssertEqual(entry?.failedAfterSend, at(4))
        XCTAssertEqual(entry?.failedAt, at(-10), "the one that was sent")
        XCTAssertEqual(entry?.exit, 7)
        XCTAssertEqual(entry?.mark.runStart, iso(4))
        read(&book, row, now: 20)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(4))
        XCTAssertEqual(book.failure(of: "stage:a"), IssueBook.Failure(at: at(4), exit: 7, run: iso(4)), "the next packet is about this one")
    }

    func testANotedFailureEndsTheWaitForAClearRun() {
        var saved = Array(sent(step(-10)).entries.values)
        saved[0].unclearRun = at(-1)
        var book = IssueBook(saved, now: at(1))
        read(&book, step(5), now: 6)
        XCTAssertNil(book.entries["stage:a"]?.unclearRun)
    }

    func testANotedFailureOutlivesTheAppAndTheMac() throws {
        let file = IssueFile(dir: folder()), lock = try XCTUnwrap(try file.hold().get())
        var book = sent(job(7, "failed"))
        read(&book, job(8, "failed"), now: 5)
        XCTAssertNoThrow(try file.save(Array(book.entries.values), holding: lock).get())
        XCTAssertTrue(try String(contentsOfFile: file.path, encoding: .utf8).contains(#""failed_after_send" : "\#(iso(5))""#))
        guard case .entries(let saved) = file.load(holding: lock) else { return XCTFail("the file was not read") }
        var next = IssueBook(saved, now: at(8))
        XCTAssertEqual(next.entries, book.entries)
        // launchd has no run of this job since the Mac started, and says exit 0.
        let restarted = job(0, "ok", boot: "b2")
        read(&next, restarted, now: 10)
        XCTAssertEqual(next.state("user:j"), .withAgent)
        read(&next, restarted, now: 16)
        XCTAssertEqual(next.state("user:j"), .failedAgain)
        XCTAssertEqual(next.entries["user:j"]?.stateAt, at(5))
    }

    func testNotesOfAnOlderAppStillLoad() throws {
        let file = IssueFile(dir: folder()), lock = try XCTUnwrap(try file.hold().get())
        let old = """
        {"schema_version": 1, "entries": [{"job": "mini/stage:a", "state": "with_agent", "state_at": "\(iso(0))", "failed_at": "\(iso(-10))", "exit": 1, "sent_at": "\(iso(0))", "first_packet": "one.json",
          "packet": "one.json", "first_sent_at": "\(iso(0))", "try": 1, "older_packets": [], "first_taken": true, "taken": true, "unsure": false, "mark": {"run_start": "\(iso(-10))"}}]}
        """
        try old.write(toFile: file.path, atomically: true, encoding: .utf8)
        guard case .entries(let saved) = file.load(holding: lock) else { return XCTFail("the file was not read") }
        var book = IssueBook(saved, now: at(1))
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        XCTAssertNil(book.entries["stage:a"]?.failedAfterSend)
        read(&book, step(-10), now: 20)
        XCTAssertEqual(book.state("stage:a"), .withAgent, "nothing is noted, so the four hours count")
        read(&book, step(-10), now: 240)
        XCTAssertEqual(book.state("stage:a"), .noNews)
    }

    func testASecondSendHasItsOwn15Minutes() {
        var book = sent(step(-10))
        read(&book, step(5), now: 6)
        read(&book, step(5), now: 16)
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        book.press(.request, "stage:a", row: step(5), now: at(20))
        XCTAssertNil(book.send(step(5), packet: "two.json", now: at(20))?.failedAfterSend)
        book.sendEnded(.sendOK, "stage:a", isTaken: false, now: at(20))
        read(&book, step(5), now: 34)
        XCTAssertEqual(book.state("stage:a"), .withAgent, "the failure of the first try is not noted here")
        read(&book, step(34), now: 34.5)
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        XCTAssertEqual(book.entries["stage:a"]?.failedAt, at(5))
        read(&book, step(34), now: 35)
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(34))
    }

    func testAClockThatGoesBackStartsThe15MinutesAgain() {
        var book = sent(step(-10))
        read(&book, step(5), now: 6)
        read(&book, step(5), now: -60)
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(-60))
        XCTAssertEqual(book.entries["stage:a"]?.failedAfterSend, at(-60), "never in the future")
        read(&book, step(5), now: -45 - oneSecond)
        XCTAssertEqual(book.state("stage:a"), .withAgent)
        read(&book, step(5), now: -45)
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(-60))
    }

    func testAGoodRunCountsBeforeTheEndOfThe15Minutes() {
        var book = sent(step(-10))
        read(&book, step(5), now: 6)
        read(&book, step(14, "ok"), now: 16)
        XCTAssertEqual(book.state("stage:a"), .fixed)
        XCTAssertNil(book.entries["stage:a"]?.failedAfterSend)
    }

    /// It was on its way at Send, so it says nothing about the agent, however long it took.
    func testARunFromBeforeSendIsNeverNoted() {
        var saved = Array(sent(step(-10)).entries.values)
        saved[0].unclearRun = at(-3)
        var book = IssueBook(saved, now: at(1))
        let before = book.entries
        for (row, minute) in [(step(-2, length: 5), 3), (step(-2, length: 5), 16), (step(-1, length: 41), 40), (step(-1, length: 41), 60)] as [(CLIJobRow, Double)] {
            read(&book, row, now: minute)
            XCTAssertEqual(book.state("stage:a"), .withAgent, "minute \(minute)")
            XCTAssertNil(book.entries["stage:a"]?.failedAfterSend, "minute \(minute)")
            XCTAssertEqual(book.entries["stage:a"]?.unclearRun, at(-3), "minute \(minute)")
        }
        XCTAssertEqual(book.entries, before)
    }

    func testARunFromBeforeSendDoesNotMoveANotedFailure() {
        var book = sent(step(-10))
        read(&book, step(5), now: 6)
        let noted = book.entries
        read(&book, step(-1, length: 9), now: 9)
        XCTAssertEqual(book.entries, noted)
        read(&book, step(-1, length: 9), now: 15)
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(5))
    }

    func testAnEarlyFailureThatIsReadLateIsSaidAtOnce() {
        var book = sent(step(-10))
        read(&book, step(1, length: 4), now: 60) // the Mac was asleep
        XCTAssertEqual(book.state("stage:a"), .failedAgain)
        XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(5))
        XCTAssertEqual(book.entries["stage:a"]?.failedAt, at(-10))
        XCTAssertNil(book.entries["stage:a"]?.failedAfterSend)
    }

    func testThe15MinutesCountFromSendAlsoWhenThePacketIsTakenLate() {
        for (end, state) in [(IssueEvent.sendFail, IssueState.notSent), (.sendTimeout, .notSure)] {
            var book = IssueBook()
            book.press(.request, "stage:a", row: step(-10), now: start)
            _ = book.send(step(-10), packet: "one.json", now: start)
            book.sendEnded(end, "stage:a", isTaken: false, now: at(0.5))
            XCTAssertEqual(book.state("stage:a"), state)
            book.packetsTaken(["one.json"], now: at(10))
            XCTAssertEqual(book.state("stage:a"), .withAgent)
            var late = book
            read(&book, step(12), now: 13)
            XCTAssertEqual(book.state("stage:a"), .withAgent, state.rawValue)
            XCTAssertEqual(book.entries["stage:a"]?.failedAfterSend, at(12), state.rawValue)
            read(&book, step(12), now: 15 - oneSecond)
            XCTAssertEqual(book.state("stage:a"), .withAgent, state.rawValue)
            read(&book, step(12), now: 15)
            XCTAssertEqual(book.state("stage:a"), .failedAgain, state.rawValue)
            XCTAssertEqual(book.entries["stage:a"]?.stateAt, at(12), state.rawValue)
            read(&late, step(16), now: 16.5)
            XCTAssertEqual(late.state("stage:a"), .failedAgain, "\(state.rawValue): 16 minutes after Send, 6 after bot watch took it")
        }
    }

    // MARK: - the file

    private func folder() -> String {
        let path = FileManager.default.temporaryDirectory.appendingPathComponent("mh-issues-\(UUID().uuidString)").path
        addTeardownBlock { try? FileManager.default.removeItem(atPath: path) }
        return path
    }

    func testTheNotesOutliveTheApp() throws {
        let file = IssueFile(dir: folder()), lock = try XCTUnwrap(try file.hold().get())
        XCTAssertEqual(file.load(holding: lock), .entries([]))
        var book = sent(step(-10))
        XCTAssertNoThrow(try file.save(Array(book.entries.values), holding: lock).get())
        guard case .entries(let saved) = file.load(holding: lock) else { return XCTFail("the file was not read") }
        XCTAssertEqual(IssueBook(saved, now: at(1)).entries, book.entries)
        XCTAssertTrue(try String(contentsOfFile: file.path, encoding: .utf8).contains(#""job" : "mini/stage:a""#), "the node is part of the name")
        func mode(_ path: String) throws -> Int? { (try FileManager.default.attributesOfItem(atPath: path)[.posixPermissions] as? NSNumber)?.intValue }
        XCTAssertEqual([try mode(file.path), try mode(file.dir)], [0o600, 0o700])
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: file.dir).sorted(), ["issues.json", "issues.lock"], "no temp file stays")

        book.press(.request, "stage:b", row: step(-5, id: "stage:b"), now: start)
        _ = book.send(step(-5, id: "stage:b"), packet: "b.json", now: start)
        XCTAssertEqual(IssueBook(Array(book.entries.values), now: at(1)).state("stage:b"), .notSure, "the app died during the send")
    }

    /// Bot watch leaves each packet in `taken/`. Only what no entry names goes, and never a file that waits or is no packet.
    func testOldTakenPacketsGo() throws {
        let dir = folder(), packets = PacketFolder(dir: dir), files = FileManager.default
        try files.createDirectory(atPath: "\(dir)/taken", withIntermediateDirectories: true)
        let old = "20260101T000000Z-1a2b3c4d.json", used = "20260102T000000Z-1a2b3c4d.json", new = "20261220T000000Z-1a2b3c4d.json"
        for name in [old, used, new, "note.json", "20260101T000000Z.txt"] { try "x".write(toFile: "\(dir)/taken/\(name)", atomically: true, encoding: .utf8) }
        try "x".write(toFile: "\(dir)/\(old)", atomically: true, encoding: .utf8)
        packets.tidyTaken(except: [used], now: start)
        XCTAssertEqual(Set(try files.contentsOfDirectory(atPath: "\(dir)/taken")), [used, new, "note.json", "20260101T000000Z.txt"])
        XCTAssertTrue(files.fileExists(atPath: "\(dir)/\(old)"))
        for index in 0 ..< PacketFolder.most { try "x".write(toFile: String(format: "\(dir)/taken/20261221T%02d%02d00Z-1a2b3c4d.json", index / 60, index % 60), atomically: true, encoding: .utf8) }
        packets.tidyTaken(except: [used], now: start)
        XCTAssertFalse(files.fileExists(atPath: "\(dir)/taken/\(new)"), "the newest \(PacketFolder.most) stay")
        XCTAssertEqual(packets.taken().count, PacketFolder.most + 2)
    }

    func testTheNotesHaveALimitAndTheSameOnesAreNotWritten() throws {
        let file = IssueFile(dir: folder()), lock = try XCTUnwrap(try file.hold().get()), entries = Array(sent(job(7, "failed")).entries.values)
        let number = { try FileManager.default.attributesOfItem(atPath: file.path)[.systemFileNumber] as? Int }
        XCTAssertNoThrow(try file.save(entries, holding: lock).get())
        let first = try number()
        XCTAssertNoThrow(try file.save(entries, holding: lock).get())
        XCTAssertEqual(try number(), first)
        let many = (0 ..< 4000).map { index in var entry = entries[0]; entry.job = "user:job-\(index)"; return entry }
        guard case .failure(.failed("the notes about sent jobs are too large")) = file.save(many, holding: lock) else { return XCTFail("a file that no start can read was written") }
        XCTAssertEqual(try number(), first)
    }

    func testDamagedNotesComeBackFromThePackets() throws {
        let dir = folder(), file = IssueFile(dir: dir), packets = PacketFolder(dir: "\(dir)/handoff")
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        let lock = try XCTUnwrap(try file.hold().get())
        let failed = step(-10), text = AgentHandoffPacket.build(forJob: failed, system: "s", host: "h", allRows: [failed]).jsonText
        try text.write(toFile: "\(dir)/handoff/taken/20261222T005000Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        try "no packet".write(toFile: "\(dir)/handoff/20261222T005100Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        for bad in ["not json", #"{"schema_version":2,"entries":[]}"#, #"{"schema_version":1,"entries":[{"job":"a"}]}"#] {
            try bad.write(toFile: file.path, atomically: true, encoding: .utf8)
            XCTAssertEqual(file.load(holding: lock), .lost, bad)
            XCTAssertEqual(try String(contentsOfFile: "\(file.path).damaged", encoding: .utf8), bad)
            XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        }
        let notes = packets.notes()
        XCTAssertEqual(notes.map(\.label), ["stage:a"])
        var book = IssueBook()
        for note in notes { book.addFromPacket(failed.id, packet: note.file, sentAt: note.sentAt, isTaken: note.isTaken, row: failed, now: start) }
        XCTAssertEqual(book.state("stage:a"), .noNews)
        XCTAssertTrue(book.isOpen(failed))
        XCTAssertEqual(book.entries["stage:a"]?.taken, true)
    }

    func testAPipeOrAHugeFileInTheFolderOfThePacketsStopsNothing() throws {
        let dir = folder(), packets = PacketFolder(dir: dir), text = AgentHandoffPacket.build(forJob: step(-10), system: "s", host: "h", allRows: []).jsonText
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try text.write(toFile: "\(dir)/20261222T005000Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        try (text + String(repeating: " ", count: 1 << 20)).write(toFile: "\(dir)/20261222T005100Z-1a2b3c4d.json", atomically: true, encoding: .utf8)
        XCTAssertEqual(mkfifo("\(dir)/20261222T005200Z-1a2b3c4d.json", 0o600), 0)
        XCTAssertEqual(packets.notes().map(\.file), ["20261222T005000Z-1a2b3c4d.json"])
    }

    func testAFileThatCannotBeReadIsLostAndNotEmpty() throws {
        let dir = folder(), file = IssueFile(dir: dir), files = FileManager.default
        let lock = try XCTUnwrap(try file.hold().get())
        try files.createSymbolicLink(atPath: file.path, withDestinationPath: "\(dir)/nowhere")
        XCTAssertEqual(file.load(holding: lock), .lost, "a dangling link")
        XCTAssertEqual(file.load(holding: lock), .lost, "it was moved away, and nothing good was saved since")
        try files.createDirectory(atPath: file.path, withIntermediateDirectories: false)
        XCTAssertEqual(file.load(holding: lock), .lost, "a folder with this name")
        XCTAssertEqual(mkfifo(file.path, 0o600), 0)
        XCTAssertEqual(file.load(holding: lock), .lost, "a pipe does not stop the app")
        let good = #"{"schema_version":1,"entries":[]}"#
        try (good + String(repeating: " ", count: 1 << 20)).write(toFile: file.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(file.load(holding: lock), .lost, "too large")
        try good.write(toFile: file.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(file.load(holding: lock), .entries([]))
        try files.setAttributes([.posixPermissions: 0], ofItemAtPath: dir)
        defer { try? files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: dir) }
        if getuid() != 0 { XCTAssertEqual(file.load(holding: lock), .lost, "a closed folder says nothing about the entries") }
    }

    func testDamagedNotesStayLostUntilAGoodSave() throws {
        let dir = folder(), file = IssueFile(dir: dir)
        var lock = try file.hold().get()
        try "damaged".write(toFile: file.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(file.load(holding: lock), .lost)
        lock = nil // the app ends before its first save
        lock = try file.hold().get()
        XCTAssertEqual(file.load(holding: lock), .lost, "the next start still knows it")
        XCTAssertNoThrow(try file.save([], holding: XCTUnwrap(lock)).get())
        XCTAssertEqual(file.load(holding: lock), .entries([]))
        XCTAssertEqual(try String(contentsOfFile: "\(file.path).damaged", encoding: .utf8), "damaged", "it is kept")
    }

    func testACopyWithoutTheLockMovesNothing() throws {
        let file = IssueFile(dir: folder()), lock = try XCTUnwrap(try file.hold().get()), newer = #"{"schema_version":2,"entries":[]}"#
        try newer.write(toFile: file.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(file.load(holding: nil), .lost)
        XCTAssertEqual(try String(contentsOfFile: file.path, encoding: .utf8), newer, "it belongs to the copy with the lock")
        XCTAssertEqual(file.load(holding: lock), .lost)
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
    }

    func testALockFileThatWasReplacedStopsTheSaves() throws {
        let dir = folder(), file = IssueFile(dir: dir), first = try XCTUnwrap(try file.hold().get())
        XCTAssertNoThrow(try file.save([], holding: first).get())
        try FileManager.default.removeItem(atPath: "\(dir)/issues.lock")
        guard case .failure(.lockLost) = file.save([], holding: first) else { return XCTFail("saved without the lock file") }
        let second = try XCTUnwrap(try file.hold().get(), "another copy can lock the new one")
        guard case .failure(.lockLost) = file.save([], holding: first) else { return XCTFail("two copies saved") }
        try "damaged".write(toFile: file.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(file.load(holding: first), .lost)
        XCTAssertTrue(FileManager.default.fileExists(atPath: file.path))
        XCTAssertNoThrow(try file.save([], holding: second).get())
    }

    func testOnlyOneCopyOfTheAppKeepsTheNotes() throws {
        let dir = folder(), file = IssueFile(dir: dir)
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o755])
        var first = try file.hold().get()
        XCTAssertNotNil(first)
        XCTAssertEqual((try FileManager.default.attributesOfItem(atPath: dir)[.posixPermissions] as? NSNumber)?.intValue, 0o700, "also when an older app made the folder")
        XCTAssertNil(try file.hold().get(), "another copy has it")
        first = nil
        XCTAssertNotNil(try file.hold().get(), "it is free when that copy ends")
        try "x".write(toFile: "\(dir)/file", atomically: true, encoding: .utf8)
        XCTAssertThrowsError(try IssueFile(dir: "\(dir)/file").hold().get())
    }

    func testAFolderThatCannotBeClosedOffLeavesNoFileOpen() throws {
        #if os(macOS)
        let dir = folder(), file = IssueFile(dir: dir), lock = try file.hold().get()
        XCTAssertNotNil(lock)
        XCTAssertEqual(chflags(dir, UInt32(UF_IMMUTABLE)), 0)
        defer { chflags(dir, 0) }
        func open() throws -> Int { try FileManager.default.contentsOfDirectory(atPath: "/dev/fd").count }
        let before = try open()
        for _ in 0 ..< 50 { XCTAssertThrowsError(try file.hold().get()) }
        XCTAssertLessThan(try open(), before + 25)
        #else
        throw XCTSkip("Only macOS has chflags, which keeps a folder from being closed off for its owner.")
        #endif
    }

    func testOnlyPlainNamesAreDeleted() throws {
        let dir = folder(), packets = PacketFolder(dir: "\(dir)/handoff")
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/taken", withIntermediateDirectories: true)
        for name in ["keep.json", "handoff/a.json", "handoff/taken/b.json"] { try "x".write(toFile: "\(dir)/\(name)", atomically: true, encoding: .utf8) }
        packets.delete(.unsent("../keep.json"))
        packets.delete(.unsent("taken"))
        XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/keep.json"))
        packets.delete(.unsent("a.json"))
        packets.delete(.unsent("b.json"))
        XCTAssertEqual(packets.taken(), ["b.json"], "what bot watch took stays until the entry goes")
        packets.delete(.everywhere("b.json"))
        XCTAssertEqual(packets.taken(), [])
        XCTAssertFalse(FileManager.default.fileExists(atPath: "\(dir)/handoff/a.json"))
        try FileManager.default.createDirectory(atPath: "\(dir)/handoff/folder.json", withIntermediateDirectories: false)
        packets.delete(.everywhere("folder.json"))
        XCTAssertTrue(FileManager.default.fileExists(atPath: "\(dir)/handoff/folder.json"))
    }

    func testWithoutAnAutomationTheOtherButtonsKeepTheirLook() {
        func card(_ buttons: [IssueButton], isMainFirst: Bool = true) -> IssueCard {
            let left = IssueCard(title: "", text: "", buttons: buttons, isMainFirst: isMainFirst).withoutSending()
            return IssueCard(title: "", text: "", buttons: left.buttons, isMainFirst: left.isMainFirst)
        }
        XCTAssertEqual(card([.hand, .runAgain]), IssueCard(title: "", text: "", buttons: [.runAgain], isMainFirst: false), "Run again was never the blue one")
        XCTAssertEqual(card([.openOrca, .runAgain, .sendAgain]), IssueCard(title: "", text: "", buttons: [.openOrca, .runAgain]))
        XCTAssertEqual(card([.tryAgain, .cancel]).buttons, [.cancel])
        XCTAssertEqual(card([.send, .cancel]).buttons, [.cancel])
    }
}
