import Foundation

/// The reads a section can draw from. A failed read keeps the old value, so it keeps the old time too.
public struct HostReads: Sendable {
    public var status: CLIStatusSnapshot?
    public var topology: CLITopologyReport?
    public var devices: CLIDeviceListReport?
    public var plan: CLIPlanReport?
    public var doctor: CLIDoctorReport?
    /// Why the last read of a part failed. Empty when all of them worked.
    public var errors: [HostPart: CLIError] = [:]
    public var readEvery: TimeInterval = 60
    public var isWindowOpen = true
    /// It answers also when no part of the Mac does.
    public var version: CLIVersionReport?

    public init(
        status: CLIStatusSnapshot? = nil, topology: CLITopologyReport? = nil, devices: CLIDeviceListReport? = nil,
        plan: CLIPlanReport? = nil, doctor: CLIDoctorReport? = nil,
        errors: [HostPart: CLIError] = [:]
    ) {
        self.status = status; self.topology = topology; self.devices = devices
        self.plan = plan; self.doctor = doctor; self.errors = errors
    }

    /// When the data of this section was read: the oldest of the reads it shows. Nil until its main read has loaded.
    /// The login items show their own time, because their scan runs only on a click.
    public func checkedAt(for section: AppSection) -> String? {
        if section.isWide { return nil }
        let times = Self.parts(of: section).map { readAt($0, on: section) }
        let main = section == .network ? topology?.generatedAt : status?.checkedAt
        guard JobRunFormatting.parseDate(main) != nil else { return nil }
        let dated = times.compactMap { text in JobRunFormatting.parseDate(text).map { (text, $0) } }
        return dated.min { $0.1 < $1.1 }?.0
    }
}
