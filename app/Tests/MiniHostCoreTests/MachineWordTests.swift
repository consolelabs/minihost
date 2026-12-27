@testable import MiniHostCore
import XCTest

/// A person reads "machine" in the app, never "node". The names in code, in the JSON and in the commands stay.
final class MachineWordTests: XCTestCase {
    /// What may stay, with its reason. Tailscale's own word needs no line here: Network says "Tailscale peers".
    private let allowed = [
        "Run minihost node status on ", // a command to type
    ]

    func testNoSentenceOfTheAppSaysNode() throws {
        let sources = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../Sources").standardizedFileURL
        let files = try XCTUnwrap(FileManager.default.enumerator(at: sources, includingPropertiesForKeys: nil)).compactMap { $0 as? URL }.filter { $0.pathExtension == "swift" }
        var texts = 0, used = Set<String>()
        for file in files {
            for (line, text) in Self.texts(in: try String(contentsOf: file, encoding: .utf8)) {
                texts += 1
                guard Self.saysNode(text) else { continue }
                if let reason = allowed.first(where: { text.hasPrefix($0) }) { used.insert(reason); continue }
                XCTFail("\(file.lastPathComponent):\(line) says node: \(text)")
            }
        }
        XCTAssertGreaterThan(texts, 2000, "the walk found the texts")
        XCTAssertEqual(used, Set(allowed), "every exception is still needed")
    }

    func testTheWalkSeesWhatAPersonReads() {
        let texts = { (code: String) in Self.texts(in: code).map(\.text) }
        XCTAssertEqual(texts(##"let a = "All nodes", b = "\(n) nodes, \(n == 1 ? "node" : "nodes") up", c = "/x", d = #"a "raw" one"# // "a node""##), ["All nodes", "node", "nodes", " nodes,  up", "/x", #"a "raw" one"#])
        XCTAssertEqual(texts(#"["All nodes here", "second"]"#), ["All nodes here", "second"], "the first text of a list")
        XCTAssertEqual(texts(#"NodeLine(id: "nodes", lead: raw["node"], all: ["nodes": 1])"#), [], "keys, not texts")
        let long = Self.texts(in: "let a = 1\nlet b = \"\"\"\n  One \"quoted\"\n  node \\(n)\n  \"\"\"\nlet c = \"x\"")
        XCTAssertEqual(long.map(\.line), [2, 6])
        XCTAssertEqual(long.map(\.text).filter(Self.saysNode).count, 1, "a text over more lines")
        for text in ["All nodes", "node", "Node: ", "A node/machine", "Whole-node read"] { XCTAssertTrue(Self.saysNode(text), text) }
        for text in ["more:node:", "runnerpool-node", "a node_id", "x/node"] { XCTAssertFalse(Self.saysNode(text), text) }
    }

    func testTheCardIsShort() throws {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
        let report = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: folder.appendingPathComponent("fleet.json"))) as? [String: Any])
        let status = try JSONDecoder().decode(CLIStatusSnapshot.self, from: Data(contentsOf: folder.appendingPathComponent("status.json")))
        func card(_ states: [String: String]) throws -> String? {
            var report = report
            report["nodes"] = try XCTUnwrap(report["nodes"] as? [[String: Any]]).map { node in node.merging(states[node["access"] as? String ?? ""].map { ["state": $0] } ?? [:]) { $1 } }
            let fleet = try JSONDecoder().decode(CLIFleetReport.self, from: JSONSerialization.data(withJSONObject: report))
            return NodeJobs(status, fleet, now: try XCTUnwrap(JobRunFormatting.parseDate(report["checked_at"] as? String))).pickedText
        }
        XCTAssertEqual(try card([:]), "4 machines")
        XCTAssertEqual(try card(["jobs": "away"]), "4 machines, 1 away")
        XCTAssertEqual(try card(["jobs": "away", "runnerpool": "old"]), "4 machines, 1 no answer, 1 away", "it can be awake")
        XCTAssertEqual(try card(["jobs": "refused", "runnerpool": "old"]), "4 machines, 1 refused, 1 no answer")
    }

    /// A name such as "runnerpool-node" or "more:node:" has no space and no capital. In all other texts the word counts, also in "node/" and "-node".
    private static func saysNode(_ text: String) -> Bool {
        let isName = !["node", "nodes"].contains(text) && !text.contains(where: { $0.isWhitespace || $0.isUppercase })
        return !isName && text.range(of: #"(?i)\bnodes?\b"#, options: .regularExpression) != nil
    }

    /// The texts between quotes in Swift code, each with the line where it starts and without what is put into it. A text inside of `\( )` comes before the one around it.
    private static func texts(in source: String) -> [(line: Int, text: String)] {
        var out = [(line: Int, text: String)](), rest = Substring(source), line = 1
        func next() -> Character? {
            let c = rest.popFirst()
            if c == "\n" { line += 1 }
            return c
        }
        func code(untilParen: Bool) {
            var depth = 0, before = ""
            while let c = next() {
                if c == "/", rest.first == "/" { rest = rest.drop { $0 != "\n" } }
                if c == "\"" { quoted(after: before) }
                if c == "(" { depth += 1 }
                if c == ")" { if untilParen, depth == 0 { return }; depth -= 1 }
                before = String((before + String(c)).suffix(5))
            }
        }
        func quoted(after before: String) {
            let start = line, isRaw = before.hasSuffix("#"), isLong = rest.hasPrefix("\"\"")
            let end = (isLong ? "\"\"" : "") + (isRaw ? "#" : "")
            if isLong { rest = rest.dropFirst(2) }
            var text = ""
            while let c = next() {
                if c == "\"", rest.hasPrefix(end) { rest = rest.dropFirst(end.count); break }
                if c == "\n", !isLong { break }
                guard c == "\\", !isRaw, let escaped = next() else { text.append(c); continue }
                if escaped == "(" { code(untilParen: true) } else { text.append(escaped) }
            }
            let isWord = text.allSatisfy { $0.isLowercase || $0 == "_" }
            let isKey = isWord && (before.hasSuffix("id: ") || (before.hasSuffix("[") && (rest.first == "]" || rest.first == ":")))
            if !isKey { out.append((start, text)) }
        }
        code(untilParen: false)
        return out
    }
}
