/// One thing at home, from its first answer to its last: `sm-thing` in docs/design/STATE-MACHINES.md. The words are those of the simulator.
public enum ThingState: String, CaseIterable, Sendable {
    case notSeen = "not_seen", seen, known, read, linked, old, gone, notOurs = "not_ours"
}

public enum ThingEvent: String, CaseIterable, Sendable {
    case answers, saysWhat = "says_what", told, numbers, cable, cableGone = "cable_gone", silent, tooLong = "too_long", remove, notMine = "not_mine", mine
}

/// What a drawing does with the event.
public enum ThingAction: String, Sendable {
    case drawPale = "draw_a_pale_shape_and_its_address", drawPaleAndAsk = "draw_a_pale_shape_and_ask_what_it_is", takePaleAway = "take_the_pale_shape_away"
    case drawShape = "draw_its_own_shape", drawTold = "draw_what_the_person_said_and_remember_it", keepShape = "keep_its_shape_and_read_again"
    case lightOn = "turn_the_light_on", showLevel = "show_the_light_the_word_and_the_level", showNumbers = "show_the_new_numbers"
    case drawCable = "draw_the_cable_only", takeCableAway = "take_the_cable_away"
    case makePaler = "make_it_paler_and_say_how_old", sayAge = "say_how_old", takeOffMap = "take_it_off_the_map_and_keep_it_in_the_list", forget = "forget_it"
    case stopReading = "stop_reading_and_only_count_it", count = "only_count_it"
}

public struct ThingMachine: Equatable, Sendable {
    public private(set) var state: ThingState
    /// Its numbers were read since it last came back. A cable alone never allows a level.
    public private(set) var hasNumbers: Bool

    public init(_ state: ThingState = .notSeen, hasNumbers: Bool = false) { (self.state, self.hasNumbers) = (state, hasNumbers) }

    /// Nil when the event cannot come in this state. Then nothing changes.
    public mutating func on(_ event: ThingEvent) -> ThingAction? {
        guard let (next, action) = step(event) else { return nil }
        if event == .numbers { hasNumbers = true }
        if event == .notMine || event == .remove || event == .answers && [.old, .gone].contains(state) { hasNumbers = false }
        state = next
        return action
    }

    private func step(_ event: ThingEvent) -> (ThingState, ThingAction)? {
        switch (state, event) {
        case (.notSeen, .answers): (.seen, .drawPale)
        case (.seen, .saysWhat): (.known, .drawShape)
        case (.seen, .told): (.known, .drawTold)
        case (.seen, .silent): (.notSeen, .takePaleAway)
        case (.known, .answers), (.linked, .answers): (state, .lightOn)
        case (.known, .numbers): (.read, .showLevel)
        case (.known, .cable), (.read, .cable): (.linked, .drawCable)
        case (.read, .numbers): (.read, .showNumbers)
        case (.linked, .numbers): (.linked, .showLevel)
        case (.linked, .cableGone): (hasNumbers ? .read : .known, .takeCableAway)
        case (.known, .silent), (.read, .silent), (.linked, .silent): (.old, .makePaler)
        case (.old, .silent): (.old, .sayAge)
        case (.old, .answers), (.gone, .answers): (.known, .keepShape)
        case (.old, .tooLong): (.gone, .takeOffMap)
        case (.gone, .remove): (.notSeen, .forget)
        case (.notOurs, .answers): (.notOurs, .count)
        case (.notOurs, .mine): (.seen, .drawPaleAndAsk)
        case (.notSeen, .notMine), (.notOurs, .notMine): nil
        case (_, .notMine): (.notOurs, .stopReading)
        default: nil
        }
    }
}
