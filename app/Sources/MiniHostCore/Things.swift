import Foundation

/// One part of what is known about the home, each with its own read. `map` is `minihost topology`, the others are the readers of `minihost things`.
/// Not an enum: the CLI says which readers there are, and a new one needs no name here.
public struct HomePart: RawRepresentable, Hashable, Sendable {
    public let rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }

    public static let ports = Self(rawValue: "ports"), found = Self(rawValue: "found"), inside = Self(rawValue: "inside")
    public static let copies = Self(rawValue: "copies"), use = Self(rawValue: "use"), map = Self(rawValue: "map")
    /// Until the CLI said its own list. In the order their facts count when two tell the same, as `Names` in the CLI.
    public static let readers = [ports, found, inside, copies, use]
}

/// The answer of `minihost things --json`. Kinds, units and names of facts are plain words, so a new one does not break the read.
public struct ThingsReport: CLIReport, Equatable {
    public struct Took: Codable, Equatable, Sendable { public let reader: String, ok: Bool }

    public let schemaVersion: Int, at: String, readers: [Took], gaps: [ThingGap], stopped: Bool?
    public internal(set) var things: [Thing]

    enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", at, readers, things, gaps, stopped }

    /// The exit code is 4 also when other readers worked. So the answer itself says if this part of it counts.
    public func failure(of part: HomePart) -> CLIError? {
        if stopped == true { return CLIError("The read was stopped.", exitCode: 4) }
        if JobRunFormatting.parseDate(at) != nil, readers.contains(where: { $0.reader == part.rawValue && $0.ok }) { return nil }
        return CLIError(readers.count == 1 ? gaps.first?.why ?? "It gave no reason." : "This part did not answer.", exitCode: 4, kind: .badData)
    }
}

/// Something that could not be read, why, and what the person could give.
public struct ThingGap: Codable, Equatable, Sendable { public let what, why: String, right: String? }

public struct Thing: Codable, Equatable, Sendable, Identifiable {
    public static let thisMac = "machine:this"
    public let id, kind, name: String, on: String?, needs: [String]?
    public internal(set) var facts: [ThingFact]?

    /// False for a thing that is known only by its address. The next one there can be another thing. The CLI adds "-2" to an ID that is used already.
    var hasSteadyID: Bool { id.range(of: #"^machine:\d+(\.\d+){3}(-\d+)?$"#, options: .regularExpression) == nil }

    /// Nil when nobody read it. That is never 0 and never "none".
    public func fact(_ name: String) -> ThingFact? { facts?.first { $0.name == name && $0.value != .null } }
}

/// The value of a fact. A view gets it only together with the word if it is a guess.
public enum FactReading: Equatable, Sendable { case sure(JSONValue), guess(JSONValue) }

public struct ThingFact: Codable, Equatable, Sendable {
    let value: JSONValue, sure: String, maxAge: Double, look: String?
    public let name, source, at: String, unit: String?

    enum CodingKeys: String, CodingKey { case name, value, unit, sure, source, at, maxAge = "max_age_ns", look }

    /// A word for "how sure" that this app does not know counts as a guess.
    public var reading: FactReading { ["read", "said", "told"].contains(sure) ? .sure(value) : .guess(value) }

    public func isOld(now: Date) -> Bool {
        guard maxAge > 0, let at = JobRunFormatting.parseDate(at) else { return false }
        // The CLI allows two minutes. Of a time further in the future nobody knows the age.
        return now.timeIntervalSince(at) > maxAge / 1e9 || at.timeIntervalSince(now) > 120
    }

    /// The sentence that asks for a look. For a state that changes by itself it ends with the age of the fact, as `changing` in the CLI.
    public func look(now: Date) -> String? {
        ["disk_free", "memory_room", "memory_free", "on_battery"].contains(name) && isOld(now: now) ? nil : look
    }
}

/// Any value of JSON, so a fact of a new form can be read too.
public enum JSONValue: Codable, Equatable, Sendable {
    case null, bool(Bool), number(Double), text(String), list([JSONValue]), object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let box = try decoder.singleValueContainer()
        if box.decodeNil() { self = .null }
        else if let value = try? box.decode(Bool.self) { self = .bool(value) }
        else if let value = try? box.decode(Double.self) { self = .number(value) }
        else if let value = try? box.decode(String.self) { self = .text(value) }
        else if let value = try? box.decode([JSONValue].self) { self = .list(value) }
        else { self = try .object(box.decode([String: JSONValue].self)) }
    }

    public func encode(to encoder: Encoder) throws {
        var box = encoder.singleValueContainer()
        switch self {
        case .null: try box.encodeNil()
        case .bool(let value): try box.encode(value)
        case .number(let value): try box.encode(value)
        case .text(let value): try box.encode(value)
        case .list(let value): try box.encode(value)
        case .object(let value): try box.encode(value)
        }
    }
}
