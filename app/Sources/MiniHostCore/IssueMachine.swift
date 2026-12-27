import Foundation

/// What became of one failed job. The names are the ones in `issues.json` and in section 10 of STATE-MACHINES.md.
public enum IssueState: String, Codable, CaseIterable, Sendable {
    case none, asking, sending
    case notSent = "not_sent", notSure = "not_sure", withAgent = "with_agent", noNews = "no_news", failedAgain = "failed_again"
    case fixed
}

public enum IssueEvent: String, CaseIterable, Sendable {
    case resume, request, cancel, confirm
    case writeFail = "write_fail", sendFail = "send_fail", sendOK = "send_ok", sendTimeout = "send_timeout"
    case packetTaken = "packet_taken", runOK = "run_ok", runFailed = "run_failed", okWithoutRun = "ok_without_run"
    case timeUp = "time_up", jobGone = "job_gone", dismiss
}

/// What the app knows when something happens to an entry.
public struct IssueFacts: Equatable, Sendable {
    /// The job is on a node that Mini Host may change.
    public var maySend = true
    public var savedState: IssueState?
    /// Where Cancel leads on a second try. Nil on a first one.
    public var backTo: IssueState?
    /// launchd still shows the failure.
    public var looksFailed = true
    /// No usable entry, and a packet names the job.
    public var isPacketFound = false
    public var isTaken = false
    /// It is in neither folder, so it was never written.
    public var isPacketGone = false
    /// The packet that bot watch took is the first one of a second try.
    public var isFirstTaken = false
    /// The run started after Send.
    public var isRunNew = true
    /// The run ended less than 15 minutes after Send.
    public var isRunEarly = false
    /// A run failed in the first 15 minutes after Send.
    public var isFailureNoted = false
    public var isReadFresh = true
    /// The saved time is not in the future.
    public var isClockOK = true
    /// The read had every job, and the job is missing for the second time.
    public var isReadWhole = true
    public init() {}
}

public struct IssueMove: Equatable, Sendable {
    /// The row of the table.
    public let id: String
    /// What the app does, for example `release_file_forget_packet`.
    public let action: String
    public let to: IssueState
}

/// The table of section 10, one line for each move. It holds no time and no file: `IssueBook` does.
public enum IssueMachine {
    /// Nil for an event that cannot happen in this state.
    public static func move(_ from: IssueState, _ event: IssueEvent, _ facts: IssueFacts = IssueFacts()) -> IssueMove? {
        func go(_ id: String, _ action: String, _ to: IssueState) -> IssueMove { IssueMove(id: id, action: action, to: to) }
        func gone(_ id: String, _ action: String) -> IssueMove {
            facts.isReadWhole ? go("\(id)b", action, .none) : go("\(id)a", "keep_entry_read_not_whole", from)
        }
        func dismissed(_ id: String, _ action: String) -> IssueMove {
            facts.looksFailed ? go("\(id)a", "refused_job_still_fails", from) : go("\(id)b", action, .none)
        }
        func failed(_ id: String) -> IssueMove {
            facts.isRunNew ? go("\(id)b", "say_failed_again", .failedAgain) : go("\(id)a", "old_run_proves_nothing", from)
        }
        let isSecond = facts.backTo != nil

        switch (from, event) {
        case (.none, .resume):
            if facts.isTaken, facts.savedState == .sending || facts.savedState == .notSure { return go("W13j", "say_agent_has_it", .withAgent) }
            if facts.isPacketGone, facts.savedState == .sending { return go("W13k", "say_not_sent", .notSent) }
            switch facts.savedState {
            case .withAgent: return go("W13a", "load_entry", .withAgent)
            case .noNews: return go("W13b", "load_entry", .noNews)
            case .failedAgain: return go("W13c", "load_entry", .failedAgain)
            case .fixed: return go("W13d", "load_entry", .fixed)
            case .notSent: return go("W13e", "load_entry", .notSent)
            case .notSure: return go("W13f", "load_entry", .notSure)
            case .sending: return go("W13g", "say_not_sure_it_was_sent", .notSure)
            case .asking, .some(.none), nil: return facts.isPacketFound ? go("W13i", "make_entry_from_packet", .noNews) : go("W13h", "start_without_entry", .none)
            }
        case (.none, .request): return facts.maySend ? go("W1", "build_packet", .asking) : go("W14", "refused_view_only", .none)

        case (.asking, .cancel):
            if facts.backTo == .failedAgain { return go("W2a", "drop_second_packet", .failedAgain) }
            if isSecond { return go("W2b", "drop_second_packet", .noNews) }
            return facts.looksFailed ? go("W2", "forget_packet", .none) : go("W2c", "refused_offer_dismiss", .asking)
        case (.asking, .confirm): return go("W3", "save_entry_write_file_start_automation", .sending)
        case (.asking, .runOK): return isSecond ? go("W15a", "say_fixed", .fixed) : go("W15b", "close_card_job_works", .none)
        case (.asking, .runFailed): return go("W16", "build_packet_from_new_run", .asking)
        case (.asking, .okWithoutRun): return go("W17", "keep_entry_no_run_seen", .asking)
        case (.asking, .packetTaken): return go("W18", "note_first_packet_taken", .asking)
        case (.asking, .jobGone): return gone("W19", "close_card_say_job_gone")
        case (.asking, .dismiss): return dismissed("W61", "drop_entry_person_saw_it")

        case (.sending, .writeFail): return facts.isTaken ? go("W4a", "say_agent_has_it", .withAgent) : go("W4", "keep_packet_no_file", .notSent)
        case (.sending, .sendFail): return facts.isTaken ? go("W5a", "say_agent_has_it", .withAgent) : go("W5", "keep_packet_and_file", .notSent)
        case (.sending, .sendOK): return go("W6", "start_the_four_hours", .withAgent)
        case (.sending, .sendTimeout): return facts.isTaken ? go("W10a", "say_agent_has_it", .withAgent) : go("W10", "keep_packet_and_file", .notSure)
        case (.sending, .packetTaken): return go("W20", "wait_for_the_answer", .sending)
        case (.sending, .runOK): return go("W21", "wait_for_the_answer", .sending)
        case (.sending, .runFailed): return go("W22", "wait_for_the_answer", .sending)
        case (.sending, .okWithoutRun): return go("W23", "wait_for_the_answer", .sending)
        case (.sending, .jobGone): return go("W24", "wait_for_the_answer", .sending)

        case (.notSent, .confirm): return go("W7", "start_automation_with_same_file", .sending)
        case (.notSent, .cancel):
            if facts.backTo == .failedAgain { return go("W8a", "release_file_of_second_packet", .failedAgain) }
            if isSecond { return go("W8b", "release_file_of_second_packet", .noNews) }
            return facts.looksFailed ? go("W8", "release_file_forget_packet", .none) : go("W8c", "refused_offer_dismiss", .notSent)
        case (.notSent, .packetTaken): return facts.isFirstTaken ? go("W25a", "note_first_packet_taken", .notSent) : go("W25b", "say_agent_has_it", .withAgent)
        case (.notSent, .runOK): return isSecond ? go("W26a", "release_file_say_fixed", .fixed) : go("W26b", "release_file_job_works", .none)
        case (.notSent, .runFailed): return go("W27", "write_file_again_from_new_run", .notSent)
        case (.notSent, .okWithoutRun): return go("W28", "keep_entry_no_run_seen", .notSent)
        case (.notSent, .jobGone): return gone("W29", "release_file_say_job_gone")
        case (.notSent, .dismiss): return dismissed("W62", "release_file_person_saw_it")

        case (.notSure, .cancel):
            if facts.backTo == .failedAgain { return go("W11a", "keep_entry_and_file", .failedAgain) }
            return go(isSecond ? "W11b" : "W11", "keep_entry_and_file", .noNews)
        case (.notSure, .confirm): return go("W12", "refused_may_be_sent_already", .notSure)
        case (.notSure, .packetTaken): return facts.isFirstTaken ? go("W30a", "note_first_packet_taken", .notSure) : go("W30b", "say_agent_has_it", .withAgent)
        case (.notSure, .runOK): return go("W31", "say_fixed", .fixed)
        case (.notSure, .runFailed): return failed("W32")
        case (.notSure, .okWithoutRun): return go("W33", "keep_entry_no_run_seen", .notSure)
        case (.notSure, .timeUp):
            if !facts.isClockOK { return go("W34a", "start_the_time_again", .notSure) }
            if !facts.isReadFresh { return go("W34b", "wait_for_a_new_read", .notSure) }
            return facts.backTo == .failedAgain ? go("W34d", "count_as_open_again", .failedAgain) : go("W34c", "count_as_open_again", .noNews)
        case (.notSure, .jobGone): return gone("W35", "drop_entry_say_job_gone")
        case (.notSure, .dismiss): return dismissed("W63", "drop_entry_person_saw_it")

        case (.withAgent, .request): return go("W36", "refused_agent_has_it", .withAgent)
        case (.withAgent, .packetTaken): return go("W37", "say_agent_has_it", .withAgent)
        case (.withAgent, .runOK): return go("W38", "say_fixed", .fixed)
        case (.withAgent, .runFailed): return facts.isRunNew && facts.isRunEarly ? go("W39c", "note_the_early_failure", .withAgent) : failed("W39")
        case (.withAgent, .okWithoutRun): return go("W40", "keep_entry_no_run_seen", .withAgent)
        case (.withAgent, .timeUp):
            if !facts.isClockOK { return go("W41a", "start_the_time_again", .withAgent) }
            if !facts.isReadFresh { return go("W41b", "wait_for_a_new_read", .withAgent) }
            return facts.isFailureNoted ? go("W41d", "say_failed_again", .failedAgain) : go("W41c", "count_as_open_again", .noNews)
        case (.withAgent, .jobGone): return gone("W42", "drop_entry_say_job_gone")

        case (.noNews, .request): return facts.maySend ? go("W43", "build_packet_naming_the_first", .asking) : go("W43r", "refused_view_only", .noNews)
        case (.noNews, .packetTaken): return go("W44", "say_agent_took_it_late", .noNews)
        case (.noNews, .runOK): return go("W45", "say_fixed", .fixed)
        case (.noNews, .runFailed): return failed("W46")
        case (.noNews, .okWithoutRun): return go("W47", "keep_entry_no_run_seen", .noNews)
        case (.noNews, .jobGone): return gone("W48", "drop_entry_say_job_gone")
        case (.noNews, .dismiss): return dismissed("W64", "drop_entry_person_saw_it")

        case (.failedAgain, .request): return facts.maySend ? go("W49", "build_packet_naming_the_first", .asking) : go("W49r", "refused_view_only", .failedAgain)
        case (.failedAgain, .packetTaken): return go("W50", "say_agent_took_it_late", .failedAgain)
        case (.failedAgain, .runOK): return go("W51", "say_fixed", .fixed)
        case (.failedAgain, .runFailed): return go("W52", "show_the_newest_failure", .failedAgain)
        case (.failedAgain, .okWithoutRun): return go("W53", "keep_entry_no_run_seen", .failedAgain)
        case (.failedAgain, .jobGone): return gone("W54", "drop_entry_say_job_gone")
        case (.failedAgain, .dismiss): return dismissed("W65", "drop_entry_person_saw_it")

        case (.fixed, .packetTaken): return go("W55", "say_agent_took_it_late", .fixed)
        case (.fixed, .runOK): return go("W56", "keep_the_first_good_run", .fixed)
        case (.fixed, .runFailed): return go("W57", "say_failed_again", .failedAgain)
        case (.fixed, .okWithoutRun): return go("W58", "keep_entry_no_run_seen", .fixed)
        case (.fixed, .timeUp): return facts.isClockOK ? go("W59b", "drop_entry", .none) : go("W59a", "start_the_time_again", .fixed)
        case (.fixed, .jobGone): return gone("W60", "drop_entry_say_job_gone")
        default: return nil
        }
    }
}
