import AppKit
import os

/// How long the steps of a click take. It stays in the log of this Mac, and names only the step and the milliseconds: never an app, a job or a device.
/// Read it with: /usr/bin/log show --last 10m --style compact --predicate 'subsystem == "MiniHost" AND category == "timing"'
@MainActor
final class Timing {
    static let shared = Timing()

    /// A test reads the lines here.
    var write: (String) -> Void = { [log = Logger(subsystem: "MiniHost", category: "timing")] line in log.notice("\(line, privacy: .public)") }
    var clock: () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }
    /// When the person pressed. macOS counts it from the same moment as the clock.
    var pressed: () -> TimeInterval? = {
        guard let event = NSApp?.currentEvent, [.leftMouseDown, .leftMouseUp, .keyDown].contains(event.type) else { return nil }
        return event.timestamp
    }

    private var click: TimeInterval?
    private var isDrawn = false, hasRows = false

    /// The page was picked. What came before, such as a window that was busy, is the first number.
    func opens(_ page: String) {
        let now = clock(), start = min(pressed() ?? now, now)
        (click, isDrawn, hasRows) = (start, false, false)
        say("\(page): click heard", now - start)
    }

    /// Another page was picked before this one was there.
    func leaves() { click = nil }

    /// The first picture of the page, and the first one with rows.
    func draws(_ page: String, rows: Bool) {
        guard let click else { return }
        if !isDrawn { say("\(page): drawn \(rows ? "with" : "without") rows", clock() - click) }
        if rows, !hasRows, isDrawn { say("\(page): rows came", clock() - click) }
        (isDrawn, hasRows) = (true, hasRows || rows)
    }

    /// A step on the main thread. Steps below one millisecond are left out.
    func step<Value>(_ name: StaticString, _ work: () -> Value) -> Value {
        let start = clock(), value = work(), took = clock() - start
        if took >= 0.001 { say("step \(name)", took) }
        return value
    }

    private func say(_ words: String, _ seconds: TimeInterval) { write("\(words) \(Int((seconds * 1000).rounded())) ms") }
}
