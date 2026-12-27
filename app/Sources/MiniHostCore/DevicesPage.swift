import Foundation

/// The answer of `minihost home-devices --json`: names and addresses of the devices of people. It lives in memory only, and `CLIResponse.text` of it is never used.
public struct CLIHomeDevices: CLIReport, Equatable {
    public struct Point: Codable, Equatable, Sendable {
        public let name: String, isMain: Bool
        enum CodingKeys: String, CodingKey { case name, isMain = "is_main" }
    }

    public struct Device: Codable, Equatable, Sendable {
        /// Its hardware address.
        public let id: String
        public let name, maker, address, band: String?, signal: Int?, point: String?, isOn: Bool, hidesMaker: Bool?
        enum CodingKeys: String, CodingKey { case id, name, maker, address, band, signal = "signal_dbm", point, isOn = "is_on", hidesMaker = "hides_maker" }
    }

    public let at, state: String, reason: String?, points: [Point], devices: [Device]
}

/// The last answer of the router and the question that runs. In memory only: nothing here is ever saved.
public struct DevicesRead: Equatable, Sendable {
    public private(set) var answer: CLIHomeDevices?, error: String?, isReading = false
    /// When this app last saw a device on, by its hardware address.
    public private(set) var lastOn: [String: Date] = [:]
    var isSettings = false
    private var at = Date.distantPast
    public init() {}

    /// Asked again when the page opens, but not twice in one minute.
    public func isLate(now: Date) -> Bool { !isReading && !(0 ..< 60).contains(now.timeIntervalSince(at)) }
    /// False when a question runs already.
    public mutating func start() -> Bool {
        defer { isReading = true }
        return !isReading
    }

    /// A failure keeps the answer before it.
    public mutating func take(_ result: Result<CLIHomeDevices, CLIError>, now: Date) {
        (isReading, error, isSettings) = (false, nil, false)
        switch result {
        case .success(let new) where new.state == "ok":
            (answer, at) = (new, now)
            for device in new.devices where device.isOn { lastOn[device.id] = JobRunFormatting.parseDate(new.at) ?? now }
        case .success(let blind):
            let reason = blind.reason ?? "the router gave no answer"
            (error, isSettings) = ("\(reason.prefix(1).uppercased())\(reason.dropFirst()).", ["login", "not set up"].contains { reason.contains($0) })
        case .failure(let failure): error = failure.message
        }
    }
}

/// What a device is, guessed from its name and its maker. Without a clear sign nobody knows it.
public enum DeviceKind: String, CaseIterable, Sendable {
    case mac, laptop, phone, tablet, tv, speaker, light, plug, fan, camera, printer, game, hub, robot, ac, none

    /// The first kind that fits wins, so "TV light" is a light and "iPad mini" is no Mac.
    private static let words: [(DeviceKind, [String])] = [
        (.phone, ["iphone", "phone", "pixel", "galaxy s"]), (.tablet, ["ipad", "tablet", "galaxy tab"]), (.laptop, ["macbook", "laptop", "notebook", "thinkpad"]),
        (.mac, ["mac mini", "macmini"]), (.printer, ["printer", "laserjet", "officejet"]), (.camera, ["camera", "doorbell", "webcam"]), (.robot, ["vacuum", "roborock", "roomba"]),
        (.ac, ["air conditioner", "aircon"]), (.game, ["console", "playstation", "xbox", "nintendo"]), (.light, ["light", "lamp", "bulb"]), (.fan, ["fan", "ventilator"]), (.plug, ["plug", "socket", "heater"]),
        (.hub, ["hub", "gateway", "bridge"]), (.speaker, ["speaker", "soundbar", "homepod", "sonos"]), (.tv, ["tv", "television", "chromecast", "roku"]),
    ]
    /// Makers of one kind of thing only.
    private static let makers: [(String, DeviceKind)] = [("sonos", .speaker), ("roborock", .robot), ("irobot", .robot), ("daikin", .ac), ("nintendo", .game), ("brother", .printer), ("epson", .printer), ("roku", .tv), ("vizio", .tv)]

    public init(name: String, maker: String) {
        let words = " " + name.lowercased().map { $0.isLetter || $0.isNumber ? String($0) : " " }.joined() + " ", maker = maker.lowercased()
        // Whole words: "tv" is not in "atvremote", and a plural counts.
        let named = Self.words.first { $0.1.contains { words.contains(" \($0) ") || words.contains(" \($0)s ") } }?.0
        self = named ?? (maker.hasPrefix("apple") && words.hasSuffix(" mini ") ? .mac : Self.makers.first { maker.hasPrefix($0.0) }?.1 ?? .none)
    }

    public var title: String {
        switch self {
        case .mac: "Mac mini"
        case .laptop: "Laptop"
        case .phone: "Phone"
        case .tablet: "Tablet"
        case .tv: "TV"
        case .speaker: "Speaker"
        case .light: "Light"
        case .plug: "Plug"
        case .fan: "Fan"
        case .camera: "Camera"
        case .printer: "Printer"
        case .game: "Game console"
        case .hub: "Smart home hub"
        case .robot: "Robot vacuum"
        case .ac: "Air conditioner"
        case .none: "Not known yet"
        }
    }

    /// After the maker, as in "Xiaomi device".
    var word: String {
        switch self {
        case .tv, .mac: title
        case .none: "device"
        default: title.lowercased()
        }
    }

    public var sign: DeviceShape.Sign {
        switch self {
        case .mac: .mini
        case .laptop: .book
        case .none: .any
        default: DeviceShape.Sign(rawValue: rawValue) ?? .any
        }
    }

    /// Of the drawing in a square of 34. The drawings of the machines fill their own space, so they get a little less.
    public var scale: Double {
        let shape = DeviceShape(sign)
        return shape.width == shape.height && shape.width == 34 ? 1 : shape.fit(29, 23)
    }
}

/// How good the Wi-Fi reaches a device: 4 bars and one word.
public struct WiFiSignal: Equatable, Sendable {
    public let bars: Int, word: String
    init(_ dbm: Int) { (bars, word) = dbm >= -50 ? (4, "Very good") : dbm >= -58 ? (3, "Good") : dbm >= -66 ? (2, "Fair") : (1, "Weak") }
}

/// What is open on the page. The answer of the router is not in it.
public struct DevicesLook: Equatable, Sendable {
    public enum Place: Hashable, Sendable { case all, main, points, at(String), cable, noName }
    public var place: Place, search: String, picked: String?
    /// The groups that show all their devices without a name.
    public var opened: Set<String> = []
    public init(place: Place = .all, search: String = "", picked: String? = nil) { (self.place, self.search, self.picked) = (place, search, picked) }
    /// The same press again closes the panel.
    public mutating func pick(_ id: String?) { picked = picked == id ? nil : id }
    public mutating func go(_ to: Place) { (place, picked) = (to, nil) }
}

extension HomePage {
    /// Where a press on the router or on the Wi-Fi points goes. Nil when nobody can ask the router, or when the map answers another question: then the panel opens.
    public func devices(_ item: HomeItem) -> DevicesLook? {
        guard rows.isConnected, !isOne, mode == .connections, item.part == .router || item.part == .point else { return nil }
        return DevicesLook(place: item.part == .router ? .main : .points)
    }
}

/// One device, with the word of the person before the word of the router.
public struct DeviceRow: Equatable, Sendable, Identifiable {
    public let id: String, name: String, title: String, kind: DeviceKind, detail: String, signal: WiFiSignal?, band: String, isOn: Bool
    /// Nobody gave it a name: not the person, and the router says nothing or only the maker.
    public let isNameless: Bool
    /// The person gave the name, so it can be forgotten.
    public let isTold: Bool, isOurs: Bool
    /// A name that another device had, which is not there any more: "Is this Kids tablet?"
    public let offer: DeviceOffer?
    let raw: CLIHomeDevices.Device
    /// What the router says, when it is no name: a maker or the id of a model.
    let routerName: String?

    /// "5 GHz" beside the bars, "Cable" without them.
    public var link: String { band == "cable" ? "Cable" : band.isEmpty ? "" : "\(band) GHz" }
    public var spoken: String { [title, detail, isOn ? signal.map { "signal \($0.word.lowercased())" } ?? link : "not here now"].filter { !$0.isEmpty }.joined(separator: ", ") }
}

public struct DeviceOffer: Equatable, Sendable {
    /// The hardware address that has the name now.
    public let from: String, name: String
    public var question: String { "Is this \(name)?" }
}

public struct DevicePanel: Equatable, Sendable {
    public let row: DeviceRow, word: String, light: DeviceShape.Light, lines: [HomePanel.Line]
}

/// Everything that the page "Devices at home" shows. The view only draws it.
public struct DevicesPage: Equatable, Sendable {
    public struct Chip: Equatable, Sendable, Identifiable {
        public let id: DevicesLook.Place, title: String, count: Int
    }
    public struct Group: Equatable, Sendable, Identifiable {
        public let title, detail: String, rows: [DeviceRow], isPale: Bool
        /// How many without a name are not in `rows`.
        public var more = 0
        public var id: String { title + detail }
    }
    /// Instead of the list.
    public enum Cover: Equatable, Sendable { case asking, failed(String, hint: String), nothing(String) }

    public private(set) var subtitle = "", chips: [Chip] = [], groups: [Group] = [], cover: Cover?, panel: DevicePanel?
    /// The answer is old, because the last question failed.
    public private(set) var isOld = false

    /// What the map leaves out about names, said where a name is given.
    /// So many without a name stand in one group before the person asks for the rest.
    static let mostNameless = 5
    public static let nameNote = "The name stays on this Mac. Many phones change their address now and then. Then Mini Host asks you if it is the same one."

    public init(_ read: DevicesRead, told: ThingsTold, home: ThingsHome = ThingsHome(), look: DevicesLook, now: Date) {
        guard let answer = read.answer else {
            subtitle = read.error == nil ? "Asking the router. Nothing is changed" : "The router was not read"
            cover = read.isReading ? .asking : read.error.map { .failed($0, hint: read.isSettings ? "Its login comes from the settings of Mini Host." : "Another program may be reading it. It lets one read at a time.") } ?? .asking
            return
        }
        let rows = Self.rows(answer, told)
        let on = rows.filter(\.isOn), before = rows.filter { !$0.isOn }
        let cable = on.filter { $0.band == "cable" }, wifi = on.count - cable.count
        let at = JobRunFormatting.parseDate(answer.at) ?? now
        isOld = read.error != nil
        let counts = [wifi > 0 || cable.isEmpty ? "\(wifi) on Wi-Fi now" : "", cable.isEmpty ? "" : "\(cable.count) by cable", before.isEmpty ? "" : "\(before.count) more seen before"].filter { !$0.isEmpty }.joined(separator: ", ")
        subtitle = isOld ? "The router gave no answer. All of this is from \(HomeWords.time(at, now: now))" : counts

        let main = Set(answer.points.filter(\.isMain).map { $0.name.shown() })
        var names: [String] = []
        for point in answer.points.map({ $0.name.shown() }) where !names.contains(point) { names.append(point) }
        func fits(_ row: DeviceRow, _ place: DevicesLook.Place) -> Bool {
            switch place {
            case .all: true
            case .main: row.band != "cable" && main.contains(Self.point(row))
            case .points: row.band != "cable" && names.contains(Self.point(row)) && !main.contains(Self.point(row))
            case .at(let name): row.band != "cable" && Self.point(row) == name
            case .cable: row.band == "cable"
            case .noName: row.isNameless
            }
        }
        let points = names.filter { !main.contains($0) }
        // The filter for all points together stands behind the router, as on the map.
        var places: [(DevicesLook.Place, String)] = [(.all, "All")] + names.filter(main.contains).prefix(1).map { (.main, $0) }
        if points.count > 1 { places.append((.points, "Wi-Fi points")) }
        // With one point it is that filter itself, so a press on the map finds it.
        places += points.map { (points.count == 1 ? .points : .at($0), $0) } + [(.cable, "By cable"), (.noName, "No name")]
        chips = places.map { place, title in Chip(id: place, title: title, count: on.filter { fits($0, place) }.count) }.filter { $0.count > 0 || $0.id == .all || $0.id == look.place }

        let search = look.search.trimmingCharacters(in: .whitespaces).lowercased()
        // A search looks at the maker too, and at the place.
        func isFound(_ row: DeviceRow) -> Bool { search.isEmpty || [row.title, row.kind.title, row.detail, Self.point(row), row.raw.name?.shown() ?? ""].contains { $0.lowercased().contains(search) } }
        let shown = on.filter { fits($0, look.place) && isFound($0) }
        let ours = shown.filter(\.isOurs)
        groups = names.map { name in Group(title: name, detail: main.contains(name) ? "Main router" : "Wi-Fi point", rows: ours.filter { fits($0, .at(name)) }, isPale: isOld) }
        groups.append(Group(title: "By cable", detail: "", rows: ours.filter { $0.band == "cable" }, isPale: isOld))
        // Never dropped, also when the router names a point that is not in its own list.
        let placed = Set(groups.flatMap(\.rows).map(\.id))
        groups.append(Group(title: "Somewhere at home", detail: "", rows: ours.filter { !placed.contains($0.id) }, isPale: isOld))
        groups.append(Group(title: "Not ours", detail: "", rows: shown.filter { !$0.isOurs }, isPale: isOld))
        if look.place == .all { groups.append(Group(title: "Seen before", detail: "\(before.count)", rows: before.filter(isFound), isPale: true)) }
        groups.removeAll(where: \.rows.isEmpty)
        if search.isEmpty {
            groups = groups.map { group in
                let rest = group.rows.filter(\.isNameless).dropFirst(Self.mostNameless)
                // They stand last, so the first rows are the others.
                return rest.isEmpty || look.opened.contains(group.id) ? group : Group(title: group.title, detail: group.detail, rows: Array(group.rows.dropLast(rest.count)), isPale: group.isPale, more: rest.count)
            }
        }
        if groups.isEmpty { cover = .nothing(search.isEmpty ? "No device is here now." : "Nothing has this name. Try a kind, such as \"light\".") }
        if let row = rows.first(where: { $0.id == look.picked }) { panel = Self.panel(row, home, told, read.lastOn[row.id], isOld: isOld, at: at, now: now) }
    }

    private static func point(_ row: DeviceRow) -> String { row.raw.point?.shown() ?? "" }

    private static func rows(_ answer: CLIHomeDevices, _ told: ThingsTold) -> [DeviceRow] {
        let on = Set(answer.devices.filter(\.isOn).map(\.id))
        // A name is offered only when one device lost it and one device fits.
        var offers: [String: DeviceOffer] = [:]
        let nameless = answer.devices.filter { $0.isOn && told.devices[$0.id] == nil }
        for (old, word) in told.devices.sorted(by: { $0.key < $1.key }) where !on.contains(old) {
            guard let name = word.name else { continue }
            let fits = nameless.filter { word.fits($0) }
            let others = told.devices.filter { $0.key != old && !on.contains($0.key) && $0.value.name != nil && fits.count == 1 && $0.value.fits(fits[0]) }
            if fits.count == 1, others.isEmpty { offers[fits[0].id] = DeviceOffer(from: old, name: name) }
        }
        // A device that the router forgot stays while it has a name of the person.
        let known = Set(answer.devices.map(\.id))
        let forgotten = told.devices.filter { !known.contains($0.key) && $0.value.name != nil }.map { id, word in CLIHomeDevices.Device(id: id, name: word.its, maker: word.maker, address: nil, band: nil, signal: nil, point: nil, isOn: false, hidesMaker: nil) }
        let all = (answer.devices + forgotten).map { ($0, RouterWords($0)) }
        // Over the whole home, also what is off or has a name now. So a lamp that is switched off changes no number.
        let models = Dictionary(grouping: all.filter { $0.1.isModel && $0.1.kind != .none }, by: \.1.kind).mapValues { $0.map(\.0.id).sorted() }
        return all.map { device, its in
            let word = told.devices[device.id], maker = its.maker
            var name = word?.name ?? (its.isName ? its.name : ""), order = 0
            let guess = DeviceKind(name: name, maker: maker), kind = guess == .none ? its.kind : guess
            let by = !maker.isEmpty ? "Made by \(maker)" : its.hidesMaker ? "It hides who made it" : "Nobody knows who made it"
            var detail = kind == .none ? by : maker.isEmpty ? kind.title : "\(kind.title), \(maker)", title = name
            if name.isEmpty, its.isModel, kind != .none {
                let same = models[kind] ?? []
                (name, order) = (same.count > 1 ? "\(kind.title) \((same.firstIndex(of: device.id) ?? 0) + 1)" : kind.title, 1)
                (title, detail) = (name, maker.isEmpty ? by : maker)
            } else if name.isEmpty {
                order = 2
                (title, detail) = its.name.isEmpty || maker.isEmpty ? ("No name yet", detail) : ("\(maker) \(kind.word)", "No name yet")
            }
            let row = DeviceRow(id: device.id, name: name, title: title, kind: kind, detail: detail, signal: device.isOn ? device.signal.map(WiFiSignal.init) : nil, band: device.band ?? "", isOn: device.isOn,
                                isNameless: name.isEmpty, isTold: word?.name != nil, isOurs: word?.isOurs != false, offer: offers[device.id], raw: device, routerName: its.isName || its.name.isEmpty ? nil : its.name)
            // Names first, then what has a kind, then the rest. Those with a number are in the order of their numbers.
            return (row, (order, order == 1 ? kind.title : title.lowercased(), device.id))
        }
        .sorted { $0.1 < $1.1 }.map(\.0)
    }

    /// What the router said about one device, in words for a person.
    private struct RouterWords {
        let name, maker: String, kind: DeviceKind, isModel, isName, hidesMaker: Bool

        init(_ device: CLIHomeDevices.Device) {
            let long = device.maker?.shown() ?? "", isMaker: Bool
            name = device.name?.shown() ?? ""
            isMaker = DeviceMaker.isOnly(name, maker: long)
            maker = DeviceMaker.short(long.isEmpty && isMaker ? name : long)
            isModel = !isMaker && DeviceMaker.isModel(name)
            isName = !name.isEmpty && !isMaker && !isModel
            kind = DeviceKind(name: name, maker: maker)
            // The second bit of the first byte: the device made this address up, as phones do.
            hidesMaker = device.hidesMaker == true || (UInt8(device.id.prefix(2), radix: 16) ?? 0) & 2 != 0
        }
    }

    private static func panel(_ row: DeviceRow, _ home: ThingsHome, _ told: ThingsTold, _ lastOn: Date?, isOld: Bool, at: Date, now: Date) -> DevicePanel {
        var lines: [HomePanel.Line] = []
        func add(_ name: String, _ value: String?) { if let value, !value.isEmpty { lines.append(HomePanel.Line(name: name, value: value)) } }
        if row.isOn {
            add("Connected to", row.band == "cable" ? "A cable" : point(row))
            add("Signal", row.signal.map { "\($0.word)\(row.link.isEmpty ? "" : ", \(row.link)")" })
        } else {
            add("Last here", lastOn.map { HomeWords.time($0, now: now) } ?? "Not known")
        }
        add("Address", row.raw.address?.shown())
        add("Name from the router", row.routerName)
        let things = home.things + home.lost.map(\.thing), id = "machine:\(row.id)"
        let thing = things.first { $0.id == id } ?? things.first { row.isOn && $0.text("address") != nil && $0.text("address") == row.raw.address }
        add("First seen", JobRunFormatting.parseDate(thing?.text("first_seen")).map { HomeWords.day($0, now: now) })
        let isRead = thing.map { its in its.id == Thing.thisMac || Machine.all(home, told, now: now).contains { $0.isOurs && ($0.thing.id == its.id || $0.near?.id == its.id) } } ?? false
        add("Watched by Mini Host", isRead ? "Yes" : "No, only seen")
        let word = !row.isOn ? "Seen before" : isOld ? "On at \(HomeWords.time(at, now: now))" : "On now"
        return DevicePanel(row: row, word: word, light: row.isOn && !isOld ? .up : .off, lines: lines)
    }
}

extension ThingsTold {
    /// What the person said about one device of the Wi-Fi. The words of the router stay beside the name, because they find the device again after its address changed.
    public struct Device: Codable, Equatable, Sendable {
        public var name: String?, isOurs: Bool?
        let its, maker, point: String?

        init(_ device: CLIHomeDevices.Device) { (its, maker, point) = (device.name, device.maker, device.point) }
        func fits(_ device: CLIHomeDevices.Device) -> Bool { (its != nil || maker != nil) && its == device.name && maker == device.maker && point != nil && point == device.point }
        var isEmpty: Bool { name == nil && isOurs == nil }
    }

    /// An empty name is no name: the word of the router comes back.
    public mutating func name(_ row: DeviceRow, _ name: String) {
        let name = name.shown()
        say(row) { $0.name = name.isEmpty ? nil : name }
    }

    public mutating func isOurs(_ row: DeviceRow, _ isOurs: Bool) { say(row) { $0.isOurs = isOurs ? nil : false } }

    /// The person said yes: the name goes to the new address, and the old one is forgotten.
    public mutating func take(_ offer: DeviceOffer, for row: DeviceRow) {
        name(row, offer.name)
        if let isOurs = devices[offer.from]?.isOurs { devices[row.id]?.isOurs = isOurs }
        devices[offer.from] = nil
    }

    /// For a picture: a device like this one had the name, and it is not there any more.
    public mutating func lost(_ device: CLIHomeDevices.Device, name: String) {
        var word = Device(device)
        word.name = name
        devices["lost"] = word
    }

    private mutating func say(_ row: DeviceRow, _ change: (inout Device) -> Void) {
        var word = Device(row.raw)
        (word.name, word.isOurs) = (devices[row.id]?.name, devices[row.id]?.isOurs)
        change(&word)
        devices[row.id] = word.isEmpty ? nil : word
    }
}
