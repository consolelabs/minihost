/// The parts of a home, by what a person would call them. A gap of a reader names the part that misses something.
public enum HomeGroups {
    public enum Kind: String, CaseIterable, Sendable {
        case jobs, disks, network, machines, apps, web, ai, passwords, tools

        public var title: String {
            switch self {
            case .jobs: "Jobs"
            case .disks: "Disks and backups"
            case .network: "Network"
            case .machines: "Machines"
            case .apps: "Apps and services"
            case .web: "Web addresses"
            case .ai: "AI"
            case .passwords: "Passwords"
            case .tools: "Tools and updates"
            }
        }
    }
}
