import Foundation
@testable import MiniHostCore
import XCTest

/// Each gap that the Go readers can send names its group in `HomeGap.all`. This test reads the Go code, so a new gap without a line there fails here.
final class HomeUnreadTests: XCTestCase {
    private let things = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../internal/things").standardizedFileURL
    /// Each call that makes a gap, and which argument has its text. `use` is not here: the page and the menu do not read the use over time.
    private let calls: [String: [String: Int]] = [
        "copies": ["f.gap": 0], "found": ["s.gap": 0], "links": ["s.gap": 0, "s.lsof": 1], "machines": ["m.gap": 0, "told": 1],
        "inside": ["s.gap": 0, "s.get": 0, "s.find": 0, "s.file": 0, "s.folders": 0, "s.put": 2], "ports": ["g.add": 0, "g.fail": 0, "w.tell": 0], "home": [:],
    ]
    /// The texts of an argument that is no plain text. "" is a helper that passes on the text of a call that is read here too.
    private let texts: [String: [String]] = [
        "copies what": ["Updates of Homebrew", "Updates of macOS"], "copies gapTM": ["Time Machine"], "copies gapJobs": ["Other backup jobs"],
        "found what": ["if 1 thing is new here", "if 2 things are new here"], "links what": [], "links again": ["which program uses which port again and again"],
        "machines what": [], "machines f[2]": ["The state of the runner", "The disk"], "machines what + \" of \" + m.Name": [], "machines strings.TrimSpace(\"The cluster \" + c.Name)": ["The cluster lab"],
        "inside what": ["virtual machines of lume", "virtual machines of lima", "virtual machines of orbstack", "virtual machines of UTM", "programs that use the GPU", "which computers listen to garage-ups"],
        "inside what+\" in \"+clean(p[1])": ["virtual machines of lume in home"], "inside \"some \"+what": ["some programs that use the GPU"], "inside \"state of the \"+what": ["state of the virtual machines of lume"],
        "inside f[0]+\" of the GPU\"": ["load of the GPU", "memory_used of the GPU"], "inside f.name+\" of \"+t.Name": ["load of A5000", "memory_used of A5000", "memory_total of A5000"],
        "inside name+\" of \"+t.Name": ["charge of garage-ups", "minutes_left of garage-ups", "load of garage-ups"],
        "ports what": ["sites of a web server", "names of a tunnel", "the Caddyfile", "the settings of the tunnel"], "ports strings.TrimSpace(what + \" \" + name)": [],
        "ports \"a part of the \"+from": ["a part of the Caddyfile", "a part of the settings of the tunnel"],
        "home looksAt[name]": ["Ports, sites and the firewall", "What is on the home network", "Virtual machines, memory, GPU and UPS", "Backup copies and updates", "Which program talks to which"],
    ]

    func testEachGapOfTheReadersNamesItsGroup() throws {
        var seen: Set<String> = [], used: Set<String> = []
        for (folder, calls) in calls {
            for file in try FileManager.default.contentsOfDirectory(at: things.appendingPathComponent(folder), includingPropertiesForKeys: nil) where file.pathExtension == "go" && !file.lastPathComponent.hasSuffix("_test.go") {
                let code = try String(contentsOf: file, encoding: .utf8).split(separator: "\n").filter { !$0.hasPrefix("func ") && !$0.drop { $0 == "\t" }.hasPrefix("//") }.joined(separator: "\n")
                var found = calls.flatMap { name, index in arguments(of: name + "(", in: code).compactMap { $0.count > index ? $0[index] : nil } }
                found += arguments(of: "What: ", in: code).compactMap(\.first)
                for text in found {
                    let key = "\(folder) \(text)"
                    if let known = texts[key] { used.insert(key); seen.formUnion(known); continue }
                    let parts = text.components(separatedBy: "\"")
                    guard parts.count > 2, text.hasPrefix("\"") || text.hasPrefix("fmt.Sprintf(\"") else { XCTFail("\(file.lastPathComponent): name the texts of \(text)"); continue }
                    seen.insert(parts[1].replacingOccurrences(of: "%d", with: "2").replacingOccurrences(of: "%s", with: "ssh"))
                }
            }
        }
        XCTAssertEqual(Set(texts.keys).subtracting(used), [], "no reader has it any more")
        XCTAssertGreaterThan(seen.count, 70)
        for text in seen.sorted() { XCTAssertNotNil(HomeGap.of(text), "HomeGap.all has no line for: \(text)") }
        for gap in HomeGap.all { XCTAssertTrue(seen.contains { gap.fits($0) }, "no reader sends: \(gap.start)") }
    }

    /// The arguments of each call, as they stand in the code.
    private func arguments(of call: String, in code: String) -> [[String]] {
        code.components(separatedBy: call).enumerated().dropFirst().compactMap { index, rest in
            if let before = code.components(separatedBy: call)[index - 1].last, before.isLetter || before == "." { return nil }
            var out = [""], depth = 0, quote: Character?, isEscaped = false
            for sign in rest {
                if let open = quote {
                    if isEscaped { isEscaped = false } else if sign == "\\", open == "\"" { isEscaped = true } else if sign == open { quote = nil }
                } else if sign == "\"" || sign == "`" { quote = sign }
                else if "([{".contains(sign) { depth += 1 }
                else if ")]}".contains(sign) { if depth == 0 { break }; depth -= 1 }
                else if sign == ",", depth == 0 { out.append(""); continue }
                out[out.count - 1].append(sign)
            }
            return out.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
        }
    }

    func testTheLongestTextWins() {
        XCTAssertEqual(HomeGap.of("the sites of the tunnel")?.kind, .web)
        XCTAssertEqual(HomeGap.of("the settings of the tunnel")?.kind, .web)
        XCTAssertEqual(HomeGap.of("The state of the runner of build-mini")?.kind, .machines)
        XCTAssertNil(HomeGap.of("a gap of tomorrow"))
    }
}
