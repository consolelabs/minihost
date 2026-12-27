import Foundation

public enum HostPollLoop {
    @MainActor
    public static func start<Target: AnyObject>(
        owner: Target,
        intervalNanoseconds: UInt64 = 60_000_000_000,
        sleep: @escaping @Sendable (UInt64) async -> Void = { ns in
            try? await Task.sleep(nanoseconds: ns)
        },
        onTick: @escaping @MainActor (Target, Int) -> Void
    ) -> Task<Void, Never> {
        Task { @MainActor [weak owner] in
            var tick = 0
            while !Task.isCancelled {
                await sleep(intervalNanoseconds)
                guard !Task.isCancelled, let owner else { break }
                tick += 1
                onTick(owner, tick)
            }
        }
    }
}
