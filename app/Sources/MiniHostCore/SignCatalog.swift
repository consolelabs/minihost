import Foundation

/// docs/design/signs/signs.json, the one list of the boards and of the app: which picture stands for a name. A whole name counts, never a part of a word.
public struct SignCatalog: Decodable, Sendable {
    /// What can stand for a name. The view takes the first that is there: the icon of the app, the picture, the line, the tile, and else what it draws today.
    public struct Sign: Equatable, Sendable {
        /// The name of the app in Applications, as macOS writes it.
        public var app: String?
        /// The name of a picture in the folder, without its end. The icon of an app fills its box, a logo needs the white tile.
        public var picture: String?, isIcon = false
        /// The lines of an SVG of 16 by 16, for a job of our own.
        public var line: String?
        /// The colour tile of Home, for a service without a logo.
        public var tile: HomeApp?
        /// The own picture of the person.
        public var file: URL?
    }

    struct Kind: Decodable, Sendable { let words: [String], draw: String }
    /// The picture and its names. `programs` has the names of packages and processes that the boards do not have.
    let apps, logos, programs: [String: [String]], kinds: [String: Kind]
    struct Group: Decodable, Sendable { let draw: String }
    /// The nine groups of the page "All groups", by the name of their case. The boards draw them from here too.
    let groups: [String: Group]?

    /// Without the file every name keeps the sign that it has today.
    public static let empty = SignCatalog(apps: [:], logos: [:], programs: [:], kinds: [:], groups: [:])

    /// The names of container images, and the ids of apps.
    var images, bundles: [String: [String]]?
    /// Words that also mean something else, and other products that start with one of them.
    var ordinary, lookalikes: [String]?
    /// Programs that only run another one, and programs that a job calls for a moment.
    var runtimes, tools: [String]?
    var index: Names?
    private var kept: [String: Memory]?
    /// By the id of the job or the service.
    var memory: [String: Memory] { get { kept ?? [:] } set { kept = newValue } }
    /// What the person chose.
    public var chosen: LogoChoices?

    public static func read(_ folder: URL) -> SignCatalog {
        guard var catalog = try? JSONDecoder().decode(SignCatalog.self, from: Data(contentsOf: folder.appendingPathComponent("signs.json"))) else { return empty }
        catalog.index = catalog.makeNames()
        return catalog
    }

    public static func file(of picture: String, in folder: URL) -> URL? {
        ["png", "svg"].map { folder.appendingPathComponent("\(picture).\($0)") }.first { FileManager.default.fileExists(atPath: $0.path) }
    }

    /// Of a service, a package or a port. The titles of jobs in the list do not count: a program "backup" need not be restic.
    public func sign(of name: String) -> Sign? {
        (index ?? makeNames()).whole[Self.squash(name)].map(sign(ofPicture:)) ?? HomeApp.known(name).map { Sign(tile: $0) }
    }

    /// A program that is an app has the name of that app, so its own icon can be asked for.
    public func sign(ofProgram name: String) -> Sign {
        var sign = sign(of: name) ?? Sign()
        if sign.picture == nil { sign.app = name }
        return sign
    }

    /// The proper name of a program: "hass" is Home Assistant. Nil when nobody here knows it.
    public func title(ofProgram name: String) -> String? {
        sign(of: name)?.picture.map(title(of:)) ?? HomeApp.titles[name.lowercased()]
    }

    /// The lines of an SVG of 26 by 26.
    public func draw(of group: HomeGroups.Kind) -> String? { groups?[group.rawValue]?.draw }

    /// As sign() in docs/design/screen-boards, when only the name of a job is there.
    public func sign(ofJob title: String) -> Sign? { logo(of: .title(title)).sign }
}
