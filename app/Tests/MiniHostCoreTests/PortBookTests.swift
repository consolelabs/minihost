import Foundation
@testable import MiniHostCore
import XCTest

/// One port, from the first time it is seen until it is forgotten. The table is the state machine, and each line of it is walked.
///
///   from      what happens                                          to
///   unknown   the first look of all                                 known
///   unknown   seen, only this Mac or the VPN can use it             known
///   unknown   seen, the home or the internet can use it             new
///   known, new, fine   seen again                                   the same
///   new       It Is Fine                                            fine
///   fine      Put It Back                                           new
///   known, new, fine   not seen                                     gone
///   gone      seen again                                            what it was: known, new or fine
///   gone      another program or another reach takes its port       unknown, so an answer ends
///   gone      the program is back on another number from 49152 up   what it was, that number is no part of the port
///   gone      90 days                                               unknown
///   any       the read failed or is old, or was cut and lacks it    the same
///   any       another label of launchd on it                        unknown, but no label says nothing
final class PortBookTests: UTCTestCase {
    private let start = JobRunFormatting.parseDate("2026-12-23T07:50:00Z")!, redis = PortID(program: "redis-server", port: 6379, reach: "home")
    private let brewed = PortID(program: "redis-server", port: 6379, reach: "home", label: "homebrew.mxcl.redis")
    private var dir = ""

    override func setUp() { super.setUp(); dir = NSTemporaryDirectory() + "minihost-ports-\(UUID().uuidString)" }
    override func tearDown() { try? FileManager.default.removeItem(atPath: dir); super.tearDown() }

    private func thing(_ id: PortID, _ label: String = "", number: Int? = nil, place: String = "") -> String {
        let label = label.isEmpty ? id.label ?? "" : label
        let number = number ?? id.port ?? PortID.given
        let fact = { (name: String, value: String) in #"{"name":"\#(name)","value":\#(value),"sure":"read","source":"lsof","at":"2026-12-23T07:50:00Z","max_age_ns":0}"# }
        let facts = [fact("port", "\(number)"), fact("reach", "\"\(id.reach)\"")] + (label.isEmpty ? [] : [fact("started_by", "\"\(label)\"")]) + (place.isEmpty ? [] : [fact("place", "\"\(place)\"")])
        return #"{"id":"port:\#(number):\#(id.program):\#(id.reach)","kind":"port","name":"\#(id.program)","facts":[\#(facts.joined(separator: ","))]}"#
    }

    private func home(_ things: [String], _ time: Date, gaps: String = "", ok: Bool = true) throws -> ThingsHome {
        var home = ThingsHome()
        let text = #"{"schema_version":1,"at":"\#(WaysIn.iso(time))","readers":[{"reader":"ports","ok":\#(ok)}],"things":[\#(things.joined(separator: ","))],"gaps":[\#(gaps)]}"#
        home.take(.success(CLIResponse(value: try JSONDecoder().decode(ThingsReport.self, from: Data(text.utf8)), exitCode: 0)), of: .ports, now: time)
        return home
    }

    /// A book after a first look at an empty Mac, and then one look for each list, a day apart.
    private func book(_ looks: [PortID]..., first: [PortID] = []) throws -> PortBook {
        var book = PortBook()
        for (day, ports) in ([first] + looks).enumerated() { try look(&book, ports, day: Double(day)) }
        return book
    }

    private func look(_ book: inout PortBook, _ ports: [PortID], day: Double) throws {
        book.look(try home(ports.map { thing($0) }, start + day * 86400), now: start + day * 86400)
    }

    private func with(_ id: PortID, program: String? = nil, reach: String? = nil) -> PortID { PortID(program: program ?? id.program, port: id.port, reach: reach ?? id.reach) }

    func testSeenAndNotSeen() throws {
        XCTAssertEqual(PortBook().state(of: redis), .unknown)
        for (reach, state) in [("this_mac", PortState.known), ("tailnet", .known), ("", .known), ("home", .new), ("internet", .new)] {
            XCTAssertEqual(try book([with(redis, reach: reach)]).state(of: with(redis, reach: reach)), state, reach)
        }
        for (why, book, state) in try [
            ("the first look marks nothing", book(first: [redis]), PortState.known), ("known, seen again", book([redis], first: [redis]), .known),
            ("known, not seen", book([], first: [redis]), .gone), ("known, after a restart", book([], [redis], first: [redis]), .known),
            ("new, not seen", book([redis], []), .gone), ("nobody said that it is fine", book([redis], [], [redis]), .new),
        ] { XCTAssertEqual(book.state(of: redis), state, why) }
    }

    func testItIsFineAndPutItBack() throws {
        var book = try book([redis])
        book.say(isFine: true, redis)
        XCTAssertEqual(book.state(of: redis), .fine)
        for (day, ports, state) in [(2.0, [redis], PortState.fine), (3, [], .gone), (4, [redis], .fine)] {
            try look(&book, ports, day: day)
            XCTAssertEqual(book.state(of: redis), state, "day \(day)")
        }
        book.say(isFine: false, redis)
        XCTAssertEqual(book.state(of: redis), .new)
        var old = try self.book(first: [redis])
        for isFine in [true, false] { old.say(isFine: isFine, redis) }
        XCTAssertEqual(old.state(of: redis), .known, "there is no question about it")
    }

    func testAnotherProgramOrReachIsNewAndEndsTheAnswer() throws {
        for other in [with(redis, program: "node"), with(redis, reach: "internet"), with(redis, reach: "this_mac")] {
            var book = try book([redis])
            book.say(isFine: true, redis)
            try look(&book, [other], day: 2)
            XCTAssertEqual(book.state(of: other), other.reach == "this_mac" ? .known : .new)
            XCTAssertEqual(book.state(of: redis), .unknown, "the answer ended")
            try look(&book, [redis], day: 3)
            XCTAssertEqual(book.state(of: redis), .new)
        }
        XCTAssertEqual(try book([redis], first: [with(redis, reach: "this_mac")]).state(of: redis), .new, "from only this Mac to the home")
        // Two programs on one port: the other one that stays does not end the word of the one that restarts.
        let node = with(redis, program: "node")
        XCTAssertEqual(try book([node], [node, redis], first: [redis, node]).state(of: redis), .known)
    }

    func testAReadThatFailedOrIsOldChangesNothing() throws {
        let known = try book([redis], first: []), other = thing(PortID(program: "node", port: 3000, reach: "home")), later = start + 2 * 86400
        let cut = #"{"what":"some ports of this user","why":"It did not answer in time."}"#
        var failed = try home([other], later)
        failed.take(.failure(CLIError("no")), of: .ports, now: later)
        for (why, home, now) in try [("failed", failed, later), ("no reader", home([other], later, ok: false), later), ("cut to nothing", home([], later, gaps: cut), later), ("old", home([other], later), later + 3 * 3600)] {
            var after = known, first = PortBook()
            after.look(home, now: now)
            XCTAssertEqual(after, known, why)
            first.look(home, now: now)
            XCTAssertFalse(first.hasLooked, "\(why): it is not the first look")
        }
    }

    func testANumberThatMacOSGivesIsNoPartOfThePort() throws {
        let app = PortID(program: "rapportd", port: 50001, reach: "home"), other = with(app, program: "node"), day = 86400.0
        XCTAssertEqual(app, PortID(program: "rapportd", port: 65535, reach: "home"))
        XCTAssertNotEqual(PortID(program: "rapportd", port: 49151, reach: "home"), PortID(program: "rapportd", port: 49150, reach: "home"))
        var known = try book([], first: [app]), fine = try book([app])
        fine.say(isFine: true, app)
        // Back on another number after a restart, once with two of them.
        let back = try home([thing(app, number: 61234), thing(app, number: 61235)], start + 2 * day)
        for (book, state) in [(known, PortState.known), (fine, .fine), (try book([app], []), .new)] {
            var book = book
            book.look(back, now: start + 2 * day)
            XCTAssertEqual(book.state(of: app), state)
            XCTAssertEqual(book.ports.count, 1, "one entry, one answer")
            XCTAssertEqual(PortRows.issues(back, book).count, state == .new ? 1 : 0)
            let rows = PortRows.page(back, book, asked: true, now: start + 2 * day).groups.flatMap(\.rows)
            XCTAssertEqual(rows.compactMap(\.port), [61234, 61235], "the numbers of today")
            if state == .fine { XCTAssertEqual(rows.compactMap(\.help?.title), ["How to close port 61234", "How to close port 61235"]) }
        }
        // Others are new: another program, another reach, and a fixed number.
        for next in [other, with(app, reach: "internet"), PortID(program: "rapportd", port: 8080, reach: "home")] {
            for start in [known, fine] {
                var book = start
                try look(&book, [next], day: 2)
                XCTAssertEqual(book.state(of: next), .new)
            }
        }
        try look(&known, [other], day: 2)
        try look(&known, [app, other], day: 3)
        XCTAssertEqual(known.state(of: app), .known, "nobody takes a given number away")
    }

    func testABookFromBeforeMarksNothingNew() throws {
        let file = KeptFile<PortBook>.ports(dir: dir), names = ["a", "b", "c"].map { PortID(program: $0, port: 50000, reach: "home") }
        let seen = [("a", 50001, "fine", false), ("a", 50002, "new", true), ("b", 50003, "known", false), ("b", 50004, "new", true), ("c", 50005, "known", true), ("redis-server", 6379, "fine", true)].map { (name, port, word, isThere) in
            #"{"id":{"program":"\#(name)","port":\#(port),"reach":"home"},"first":"2026-12-23T07:50:00Z","last":"2026-12-23T07:50:00Z","word":"\#(word)","isThere":\#(isThere)}"#
        }
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try #"{"schema_version":1,"content":{"hasLooked":true,"ports":[\#(seen.joined(separator: ","))]}}"#.write(toFile: file.path, atomically: true, encoding: .utf8)
        let later = start + 86400, now = try home(names.map { thing($0, number: 60000) } + [thing(redis)], later)
        let book = try file.change { $0.look(now, now: later) }.get()
        XCTAssertEqual((names + [redis]).map(book.state), [.fine, .known, .known, .fine])
        XCTAssertEqual(book.ports.count, 4)
        XCTAssertEqual(PortRows.issues(now, book), [])
        XCTAssertEqual(file.load(), .content(book), "and in the new form")
    }

    func testACutListMarksWhatItReadAndForgetsNothing() throws {
        let node = PortID(program: "node", port: 3000, reach: "home"), web = PortID(program: "web", port: 80, reach: "home"), cut = #"{"what":"some ports of this user","why":"The answer is not understood."}"#
        func see(_ book: inout PortBook, _ ports: [PortID], _ day: Double) throws { book.look(try home(ports.map { thing($0) }, start + day * 86400, gaps: cut), now: start + day * 86400) }
        var whole = try book([redis])
        whole.say(isFine: true, redis)
        try see(&whole, [node], 2)
        XCTAssertEqual([redis, node].map(whole.state), [.fine, .new])
        // A cut list with only the other half of the port, or only another program on it, ends no answer.
        for other in [with(redis, reach: "this_mac"), with(redis, program: "evil")] {
            var book = try book([redis])
            book.say(isFine: true, redis)
            try see(&book, [other], 2)
            var gone = book
            try look(&book, [redis], day: 3)
            XCTAssertEqual(book.state(of: redis), .fine, "it was there all the time")
            try look(&gone, [other], day: 3)
            XCTAssertEqual(gone.state(of: redis), .unknown, "a whole list says that it is gone")
        }
        var always = PortBook() // each read is cut: the first two tell what is there, the third marks
        try see(&always, [redis], 0)
        XCTAssertFalse(always.hasLooked, "one cut list is not all")
        try see(&always, [redis, node], 1)
        try see(&always, [redis, node, web], 2)
        XCTAssertEqual([redis, node, web].map(always.state), [.known, .known, .new])
    }

    func testTheLabelIsAPartOfThePort() throws {
        func node(_ label: String) -> PortID { PortID(program: "node", port: 3000, reach: "home", label: label) }
        let one = node("so.console.one"), two = node("so.console.two"), none = node("")
        var book = try book([one])
        book.say(isFine: true, one)
        try look(&book, [none], day: 2)
        XCTAssertEqual([one, none].map(book.state), [.fine, .fine], "launchctl did not answer")
        try look(&book, [two], day: 3)
        XCTAssertEqual([one, two].map(book.state), [.unknown, .new], "another job")
        XCTAssertEqual(node("application.com.example.notes.1.2"), node("application.com.example.notes.33.4"), "the numbers of one start")
        // A book of form 2 has no label. All that listen now are the ones it knows.
        let old = #"{"hasLooked":true,"ports":[{"id":{"program":"node","port":3000,"reach":"home"},"first":0,"last":0,"word":"fine","isThere":true},{"id":{"program":"x","reach":"home"},"first":0,"last":0,"word":"known","isThere":true}]}"#
        var before = try JSONDecoder().decode(PortBook.self, from: Data(old.utf8))
        let high = ["a", "b"].enumerated().map { (PortID(program: "x", port: nil, reach: "home", label: $1), 50000 + $0) }, now = try home([thing(one)] + high.map { thing($0, number: $1) }, start)
        before.look(now, now: start)
        XCTAssertEqual(([one] + high.map(\.0)).map(before.state), [.fine, .known, .known])
        XCTAssertEqual(PortRows.issues(now, before), [])
    }

    func testIPv4AndIPv6AreOnePort() throws {
        var book = try book([])
        let both = try home([thing(with(redis, reach: "this_mac")), thing(redis)], start + 2 * 86400)
        book.look(both, now: start + 2 * 86400)
        XCTAssertEqual(book.ports.map(\.id), [redis], "the widest reach counts")
        XCTAssertEqual(PortRows.issues(both, book).count, 1)
    }

    func testForgottenAfter90DaysAndTheLimit() throws {
        var book = try book([redis], [])
        try look(&book, [], day: 91)
        XCTAssertEqual(book.state(of: redis), .gone)
        try look(&book, [], day: 91.1)
        XCTAssertEqual(book.state(of: redis), .unknown)
        try look(&book, [redis], day: 92)
        let many = (1 ... PortBook.limit).map { PortID(program: "x", port: $0 + 10000, reach: "home") }
        try look(&book, many, day: 93)
        XCTAssertEqual(Set(book.ports.map(\.id)), Set(many), "the ones that are gone make room")
        try look(&book, many + [redis], day: 94)
        XCTAssertEqual(book.ports.count, PortBook.limit + 1, "one that is there is never dropped, or it would be new each time")
    }

    func testTheFileKeepsTheAnswerAndADamagedOneMarksNothing() throws {
        let file = KeptFile<PortBook>.ports(dir: dir), first = try home([], start), later = start + 86400, both = try home([thing(redis)], later)
        XCTAssertEqual(file.path, dir + "/ports.json")
        _ = try file.change { $0.look(first, now: self.start) }.get()
        let book = try file.change { $0.look(both, now: later); $0.say(isFine: true, self.redis) }.get()
        XCTAssertEqual(file.load(), .content(book))
        XCTAssertEqual(book.state(of: redis), .fine)
        try "{".write(toFile: file.path, atomically: true, encoding: .utf8)
        XCTAssertEqual(file.change { $0.look(both, now: later) }.error, CLIError("ports.json was damaged. It is kept as ports.json.damaged"))
        XCTAssertEqual(try file.change { $0.look(both, now: later) }.get().state(of: redis), .known)
    }

    func testAGoodBookInMemoryTakesThePlaceOfADamagedOrLostFile() throws {
        let file = KeptFile<PortBook>.ports(dir: dir), later = start + 2 * 86400, now = try home([thing(redis)], later)
        for damage in ["{", nil] {
            var memory = try book([redis])
            XCTAssertNil(file.save(memory))
            if let damage { try damage.write(toFile: file.path, atomically: true, encoding: .utf8) } else { try FileManager.default.removeItem(atPath: file.path) }
            memory.look(now, now: later)
            XCTAssertEqual(try file.change(memory: memory) { $0.look(now, now: later) }.get().state(of: redis), .new, "the question stays open")
            XCTAssertEqual(file.load(), .content(memory))
        }
        XCTAssertEqual(try String(contentsOfFile: file.path + ".damaged", encoding: .utf8), "{")
        XCTAssertEqual(PortRows.page(now, problem: "ports.json was damaged", asked: true, now: later).warning?.lead, "ports.json was damaged.")
    }

    private func page(_ label: String, isFine: Bool = false, at time: TimeInterval = 86400) throws -> NetPage {
        var book = try book([redis])
        if isFine { book.say(isFine: true, redis) }
        return PortRows.page(try home([thing(redis, label)], start + 86400), book, asked: true, now: start + time)
    }
    func testOnlyThePlaceOfItsFileProvesWhoStartsIt() throws {
        for (program, label, place, words) in [
            ("rapportd", "com.apple.rapportd", "macos", "macOS starts it"), ("evil", "com.apple.evil", "", "Its label says that macOS starts it"),
            ("Docker", "", "docker", "Docker holds it for a container"), ("docker-evil", "", "", "Its name says that Docker holds it for a container"), ("OrbStack Helper", "", "docker", "Its name says that OrbStack holds it for a container"),
        ] {
            let id = PortID(program: program, port: 4444, reach: "home", label: label), home = try home([thing(id, place: place)], start + 86400)
            let groups = PortRows.page(home, try book([id]), asked: true, now: start + 86400).groups, row = groups[0].rows[0]
            let short = ["macos": "Part of macOS", "docker": "Container, Docker"][program == "OrbStack Helper" ? "" : place] ?? words
            XCTAssertEqual(groups[1].rows[0].text, "\(short), first seen today")
            XCTAssertTrue(row.text.contains(". \(words). "), row.text)
            XCTAssertTrue(try XCTUnwrap(row.help).text.hasPrefix(words), program)
        }
    }

    private func words(_ row: NetRow) -> [String?] { [row.title, row.text, row.state?.word, row.help?.button] }

    func testTheWordsOfTheBoard() throws {
        let page = try page("homebrew.mxcl.redis")
        XCTAssertEqual(page.groups.map(\.title).prefix(2), ["Needs a look", "Open to your home"])
        XCTAssertEqual(page.groups[0].detail, "1")
        XCTAssertEqual(words(page.groups[0].rows[0]), ["Everyone at home can use Redis-server on this Mac", "Port 6379 listens to your home network. Homebrew starts it. A guess: nobody tried it yet", nil, "Show How to Close It"])
        XCTAssertEqual(page.groups[0].rows[0].action, .fine(brewed))
        XCTAssertEqual(words(page.groups[1].rows[0]), ["Redis-server", "Homebrew, first seen today", "New", nil])
        XCTAssertEqual(try self.page("", at: 86400 + 60 * 60 * 24).groups.first?.rows.first?.action, nil, "an old answer has no button")
        let fine = try self.page("homebrew.mxcl.redis", isFine: true)
        XCTAssertEqual(fine.groups[0].title, "Open to your home")
        XCTAssertEqual(words(fine.groups[0].rows[0]), ["Redis-server", "A guess: everyone at home can use it", nil, "Details..."])
        XCTAssertEqual(fine.groups[0].rows[0].help?.back, brewed)
    }

    func testHowToCloseIt() throws {
        for (label, text, copy) in [
            ("homebrew.mxcl.redis", "Homebrew starts it, as its service redis.", "brew services stop redis"),
            ("so.console.web", "A job of launchd starts it: so.console.web.", "launchctl bootout gui/$(id -u)/so.console.web"),
            ("application.com.example.notes.123.456", "An app starts it: com.example.notes.", #"osascript -e 'quit app id "com.example.notes"'"#),
            ("homebrew.mxcl.--all", "Mini Host does not know who starts it, so it has no command that closes it.", "/usr/sbin/lsof -nP -iTCP:6379 -sTCP:LISTEN"),
            ("homebrew.mxcl.", "Mini Host does not know who starts it, so it has no command that closes it.", "/usr/sbin/lsof -nP -iTCP:6379 -sTCP:LISTEN"),
            ("com.apple.rapportd", "Its label says that macOS starts it, as com.apple.rapportd. Mini Host does not know which setting closes it.", nil),
            ("", "Mini Host does not know who starts it, so it has no command that closes it.", "/usr/sbin/lsof -nP -iTCP:6379 -sTCP:LISTEN"),
            ("so.x$(reboot)", "Mini Host does not know who starts it, so it has no command that closes it.", "/usr/sbin/lsof -nP -iTCP:6379 -sTCP:LISTEN"),
        ] as [(String, String, String?)] {
            let help = try XCTUnwrap(page(label).groups[0].rows[0].help)
            XCTAssertEqual([help.text, help.copy], [text, copy], label)
        }
        XCTAssertEqual([PortStarter(program: "OrbStack Helper", label: "")].flatMap { [$0.words.short, $0.help(8123).copy] }, ["Container, OrbStack", "docker ps --filter publish=8123"])
        XCTAssertTrue(PortStarter(program: "ControlCenter", label: "com.apple.controlcenter").help(7000).steps[0].contains("AirPlay Receiver"))
    }

    func testTheDrawnStates() throws {
        for name in ["network-ports", "network-ports-fine", "network-port-new"] {
            let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures/states/\(name).json")
            let state = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any]), new = try XCTUnwrap((state["wide"] as? [String: Any])?["newPorts"])
            XCTAssertEqual(try JSONDecoder().decode([Thing].self, from: JSONSerialization.data(withJSONObject: new)).map(PortID.init), [brewed], name)
        }
    }

    func testOneNewPortCountsOne() throws {
        let home = try home([thing(redis), thing(PortID(program: "node", port: 3000, reach: "home"))], start + 86400)
        var book = try book([redis, PortID(program: "node", port: 3000, reach: "home")])
        func count() -> Int {
            let network = NetworkAttentionSummary.evaluate(topology: nil, devices: nil, status: nil, ports: PortRows.issues(home, book), now: start)
            let list = AttentionList(NodeJobs(nil, nil, now: start), network: network, needsYou: NeedsYouList(), now: start)
            XCTAssertEqual(list.count, list.count(in: .network))
            return list.count
        }
        XCTAssertEqual(count(), 2)
        book.say(isFine: true, redis)
        XCTAssertEqual(count(), 1)
        let row = try XCTUnwrap(WaysIn.page(home, map: nil, ports: book, asked: true, mac: "", now: start + 86400).groups.flatMap(\.rows).first { $0.id == "ports" })
        XCTAssertEqual(row.state, .init(word: "1 new", tone: .warn))
    }
}
