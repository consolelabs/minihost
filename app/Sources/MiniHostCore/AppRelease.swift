import Foundation

/// The release of this app: what About says, and where its links go.
public enum AppRelease {
    public static let source = "https://github.com/consolelabs/minihost"
    public struct Link: Identifiable, Sendable { public let id, address: String }

    /// Every release with its notes. It opens in the browser, the app itself asks nobody for an update.
    public static let news = source + "/releases"

    /// "1.0.0 (20261227.093000)" from Info.plist. `swift run` has no Info.plist.
    public static func text(_ info: [String: Any]?) -> String {
        guard let version = info?["CFBundleShortVersionString"] as? String, let build = info?["CFBundleVersion"] as? String else { return "Development build" }
        return "\(version) (\(build))"
    }

    /// The links of About. `build.sh --public-source` puts `MHPublicSource` in: a link to a private repo leads to an error page.
    public static func links(_ info: [String: Any]?) -> [Link] {
        info?["MHPublicSource"] as? Bool == true ? [Link(id: "What is new", address: news), Link(id: "Source on GitHub", address: source)] : []
    }
}
