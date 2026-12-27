import Foundation

/// Work that waits for another program, such as a call of the CLI. It has a thread of its own from Dispatch: the pool of Swift tasks has one thread
/// for each core, so a few slow calls on a small Mac would stop every other task of the app.
struct Blocking<Value: Sendable>: Sendable {
    let priority: DispatchQoS.QoSClass
    let operation: @Sendable () -> Value

    var value: Value {
        get async {
            await withCheckedContinuation { done in
                DispatchQueue.global(qos: priority).async { done.resume(returning: operation()) }
            }
        }
    }
}
