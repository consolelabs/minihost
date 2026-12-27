#if canImport(CoreText)
import CoreText
#endif
import Foundation

/// How wide a text of the map is, in the fonts of HomeWordsView. So the layout knows what fits, and guesses nothing.
enum HomeText {
    /// The dot of a state and the room behind it, and one for a rounded edge.
    static func state(_ text: String) -> Double { text.isEmpty ? 0 : width(text, isName: false) + 14 }
    static func more(_ text: String) -> Double { text.isEmpty ? 0 : width(text, isName: false) + 1 }
    static func name(_ text: String) -> Double { width(text, isName: true) + 1 }

    #if canImport(CoreText)
    private static let fonts: [CTFont] = [(12.0, false), (12.5, true)].map { size, isName in
        let plain = CTFontCopyFontDescriptor(CTFontCreateUIFontForLanguage(.system, size, nil)!)
        let its = isName ? CTFontDescriptorCreateCopyWithAttributes(plain, [kCTFontTraitsAttribute: [kCTFontWeightTrait: 0.3]] as CFDictionary) // semibold
            : CTFontDescriptorCreateCopyWithFeature(plain, kNumberSpacingType as CFNumber, kMonospacedNumbersSelector as CFNumber)
        return CTFontCreateWithFontDescriptor(its, size, nil)
    }
    private static func width(_ text: String, isName: Bool) -> Double {
        CTLineGetTypographicBounds(CTLineCreateWithAttributedString(NSAttributedString(string: text, attributes: [NSAttributedString.Key(kCTFontAttributeName as String): fonts[isName ? 1 : 0]])), nil, nil, nil)
    }
    #else
    private static func width(_ text: String, isName: Bool) -> Double { Double(text.count) * (isName ? 8 : 6) } // on Linux nothing is drawn
    #endif
}

extension HomeItem {
    /// Its state in a word or two, for a map whose machines have less room than their words need.
    public var brief: String {
        if let short { return short }
        for start in ["Seen ", "Up at "] where word.hasPrefix(start) { return word.dropFirst(start.count).replacingOccurrences(of: " ago", with: "").replacingOccurrences(of: "minute", with: "min").replacingOccurrences(of: "mins", with: "min") }
        return ["Needs a look": "Look", "Memory is full": "Look", "No answer": "Silent", "Which one is it?": "Which?", "On battery": "Battery", "On mains power": "Mains"][word] ?? (word.hasPrefix("Off, ") ? "Off" : word)
    }
}

extension ThingsTold {
    /// The names of all places but Home, by name. A place without a machine is not there.
    public var otherPlaces: [String] { Set((placed ?? [:]).values.filter { !$0.isEmpty }).sorted { $0.localizedStandardCompare($1) == .orderedAscending } }
}

extension HomePanel {
    /// The row "Place" of a machine. `own` is what it says while nobody said a place.
    public struct Place: Equatable, Sendable {
        public let value, own: String, choices: [String]
        static let home = "Home", away = "Away"
    }
}

extension HomeLook {
    /// The person says where a machine stands. The name of a place that is there counts in any case, and what the machine says by itself is no word of the person.
    public mutating func put(_ item: HomeItem, in place: String, own: String, _ told: inout ThingsTold) {
        let clean = place.shown(max: 40), name = ([HomePanel.Place.home, HomePanel.Place.away] + told.otherPlaces).first { $0.lowercased() == clean.lowercased() } ?? clean
        if name.isEmpty || name == HomePanel.Place.away && own != name { return } // away is no place that a person can give
        let before = told
        told.placed = (told.placed ?? [:]).merging([item.id: name == HomePanel.Place.home ? "" : name]) { $1 }
        if name == own { told.placed?[item.id] = nil }
        if told.placed?.isEmpty == true { told.placed = nil }
        moved = Moved(text: "\(item.name) is \(name == HomePanel.Place.home ? "at Home" : name == HomePanel.Place.away ? "away" : "in \(name)") now", order: before.places, placed: before.placed)
    }

    /// The button at the corner of the panel: from a machine back to the list of networks, and from that list back to the first question.
    public mutating func close() {
        if picked == nil, mode == .networks { mode = .connections } else { pick(nil) }
    }
}

/// The places of the home: which machines stand where. With Home alone nothing here changes the map.
struct HomePlaces: Equatable, Sendable {
    /// Home and two more have room.
    static let room = 2, tileID = "places"
    let names: [String]
    /// All that has no room, as one tile that opens the list.
    let tile: HomeItem?
    var shown: [String] { Array(names.prefix(Self.room)) }

    init(_ items: [HomeItem]) {
        names = Set(items.map(\.place).filter { !$0.isEmpty }).sorted { $0.localizedStandardCompare($1) == .orderedAscending }
        let rest = names.dropFirst(Self.room)
        var more = HomeItem(id: Self.tileID, name: HomeWords.many(rest.count, "more place", "more places"), sign: .any, light: .off, word: "", detail: rest.joined(separator: ", "), hangsOn: "")
        more.holds = items.filter { rest.contains($0.place) }.map(\.id)
        tile = rest.isEmpty ? nil : more
    }

    /// Each thing with the place that the person said. A machine of a cluster stands where its cluster stands, and only the router and the Wi-Fi points are always at home.
    static func put(_ items: [HomeItem], _ told: ThingsTold) -> [HomeItem] {
        guard let placed = told.placed, !placed.isEmpty else { return items }
        let clusters = Dictionary(items.filter(\.isCluster).flatMap { one in one.holds.map { ($0, one.id) } }) { one, _ in one }
        return items.map { item in
            guard ![.router, .point].contains(item.part), item.id != Thing.thisMac, let place = placed[clusters[item.id] ?? item.id], !place.isEmpty else { return item }
            var item = item
            (item.place, item.part, item.hangsOn) = (place, .home, "")
            return item
        }
    }

    /// Nil for what stands in no place of its own: this Mac, the router, a machine of a cluster, and what is not known to be theirs.
    static func row(_ item: HomeItem, _ items: [HomeItem], _ networks: HomeNetworks, _ told: ThingsTold) -> HomePanel.Place? {
        guard ![.router, .point].contains(item.part), item.id != Thing.thisMac, item.ask != .mine, item.word != "Not yours", !item.word.hasPrefix("Gone"), !item.id.hasPrefix("app:"), !items.contains(where: { $0.isCluster && $0.holds.contains(item.id) }) else { return nil }
        let own = networks.isAway(item) ? HomePanel.Place.away : HomePanel.Place.home, said = told.placed?[item.id]
        return HomePanel.Place(value: said.map { $0.isEmpty ? HomePanel.Place.home : $0 } ?? own, own: own, choices: [HomePanel.Place.home] + told.otherPlaces + (own == HomePanel.Place.away ? [own] : []))
    }
}

/// The light gray ground of a place, with its name.
public struct HomeBlock: Equatable, Sendable {
    public let name, detail: String, box: HomeBox, words: HomeBox
}

extension HomeLayout {
    static let placeID = "place:"

    /// The map with two or more places, and the one of the question "Private networks". What stands beside the internet comes first, then one block for each place.
    /// No machine has a shelf here: the panel has its services.
    /// `places`: the names and the lines below them, Home first. With Home alone there is no ground.
    init(_ items: [HomeItem], places names: [(name: String, detail: String)], hasTile: Bool = false, isNear: Bool) {
        let wide = isNear ? Self.near : Self.width, isFramed = names.count > 1, x = (wide / 2).rounded(), left = isFramed ? 20.0 : 6, right = wide - (isFramed && isNear ? 0 : left), gap = 10.0, sides = isFramed ? 5.0 : 0 // 20 is the edge of the title
        hasShelves = false
        let groups = names.enumerated().map { i, one in items.filter { $0.part == .home && $0.place == (i == 0 ? "" : one.name) } }
        var rows = 0, count: [Int] = [], weights: [Double] = [], pitch = 0.0
        /// The width of the words under a machine of this group.
        func room(_ i: Int) -> Double { weights[i] * pitch / Double(count[i]) - 2 }
        // More rows until each state fits, at least in its short form.
        repeat {
            rows += 1
            count = groups.map { max(1, ($0.count + rows - 1) / rows) }
            // The name of a small place needs a little more than one column, and Home has its router.
            weights = count.enumerated().map { i, one in max(Double(one), !isFramed ? 1 : i == 0 ? 2 : 1.3) }
            pitch = (right - left - gap * Double(names.count - 1) - 2 * sides * Double(names.count)) / weights.reduce(0, +)
        } while rows < 12 && (count.reduce(0, +) > (isNear ? 6 : 7) || groups.enumerated().contains { i, its in its.contains { HomeText.state($0.brief) > room(i) } })
        scale = min(rows > 2 && isNear ? 0.5 : rows > 1 || count.reduce(0, +) > 4 ? (isNear ? 0.6 : 0.72) : isNear ? 0.8 : 1, (pitch - 6) / 128)
        isShort = groups.enumerated().contains { i, its in its.contains { max(HomeText.state($0.word), HomeText.more($0.more)) > room(i) } }
        let router = items.first { $0.part == .router }, isPale = router?.isOld == true
        func add(_ to: String, _ look: HomeCable.Look, _ way: [HomeSpot], isPale: Bool) {
            if router == nil { return } // no line without the thing that it leads to
            let way = way.enumerated().filter { $0.offset == 0 || $0.element != way[$0.offset - 1] }.map(\.element)
            cables.append(HomeCable(to: to, look: look, isPale: isPale, points: way.count > 2 ? Self.soft(way, 10) : way))
        }

        let hasLongName = groups.enumerated().contains { i, its in its.contains { HomeText.name($0.name) > room(i) } }
        // Two rows have no height for two lines of a name and a third line of words.
        if rows > 1, hasLongName, items.contains(where: { !$0.more.isEmpty }) { isShort = true }

        // Beside the internet: the first one to the right, the next one to the left, two in a row. Each line runs above all words.
        let far = items.filter { $0.part == .server || $0.part == .away }, tall = far.map { size($0).h }.max() ?? 0
        var y = Self.sky + 4
        for (i, item) in far.enumerated() {
            let from = i % 2 == 0 ? x + (i == 0 ? 92 : 12) : 4, to = i % 2 == 0 ? wide - 4 : x - 12, at = (from + to) / 2, width = min(150, to - from)
            if i % 2 == 0, i > 0 { y += tall + 50 }
            let foot = y + 8 + tall
            places[item.id] = HomePlace(foot: HomeSpot(at, foot), words: HomeBox(x: at - width / 2, y: foot + 3, width: width, height: 34), side: .under)
            isShort = isShort || HomeText.state(item.word) > width
            add(item.id, .far, [HomeSpot(x, y), HomeSpot(at, y), HomeSpot(at, foot - size(item).h + 2)], isPale: isPale || item.isOld)
        }
        let turn = max(116, far.isEmpty ? 0 : y + tall + 49), top = turn + (isFramed ? 12 : 0)

        // The blocks. All rows of machines stand at one height.
        let high = HomeDeviceSize.router * scale, foot = top + (isFramed ? 10 : 4) + high, first = foot + 14, body = 78 * scale, words = 34.0 + (hasLongName ? 16 : 0) + (!isShort && items.contains { !$0.more.isEmpty } ? 16 : 0), above = rows > 2 ? 6.0 : 12, step = above + body + 3 + words + (rows > 2 ? 4 : 8)
        let used = max(1, groups.enumerated().map { i, its in (its.count + count[i] - 1) / count[i] }.max() ?? 1), bottom = first + Double(used) * step - 2
        var start = left
        for (i, its) in groups.enumerated() {
            let width = weights[i] * pitch + 2 * sides, middle = start + width / 2, edge = isFramed ? start + 3 : start, inside = weights[i] * pitch / Double(count[i])
            if isFramed {
                let isHome = i == 0
                blocks.append(HomeBlock(name: names[i].name, detail: names[i].detail, box: HomeBox(x: start, y: top, width: width, height: bottom - top),
                                        words: HomeBox(x: start + 10, y: top + 9, width: isHome && router != nil ? width / 2 - 53 * scale / 2 - 16 : width - 16, height: isHome ? 18 : 34)))
                if !isHome { add(Self.placeID + names[i].name, .far, [HomeSpot(x, turn), HomeSpot(middle, turn), HomeSpot(middle, top)], isPale: isPale) }
            }
            if i == 0, let router {
                let at = middle + 53 * scale / 2 + 8, line = foot - high / 2
                internet = HomePlace(foot: HomeSpot(x, Self.sky), words: HomeBox(x: x + 13, y: 74, width: isNear ? 74 : 78, height: 34), side: .right)
                places[router.id] = HomePlace(foot: HomeSpot(middle, foot), words: HomeBox(x: at, y: line - (router.word.isEmpty ? 8 : 17), width: min(110, start + width - at - 4), height: router.word.isEmpty ? 18 : 34), side: .right)
                add("internet", .line, [HomeSpot(x, Self.sky), HomeSpot(x, turn), HomeSpot(middle, turn), HomeSpot(middle, foot - high + 2)], isPale: isPale && router.word.isEmpty)
            }
            for (n, item) in its.enumerated() {
                let row = n / count[i], inRow = min(count[i], its.count - row * count[i]), bus = first + Double(row) * step
                let at = HomeSpot(middle + (Double(n % count[i]) - Double(inRow - 1) / 2) * inside, bus + above + body)
                places[item.id] = HomePlace(foot: at, words: HomeBox(x: at.x - inside / 2 + 1, y: at.y + 3, width: inside - 2, height: words), side: .under)
                if i > 0 { continue } // nobody read what a machine hangs on in another place
                let down = row == 0 ? [] : [HomeSpot(edge, first), HomeSpot(edge, bus)]
                add(item.id, item.sign == .book ? .air : .line, [HomeSpot(middle, foot - 2), HomeSpot(middle, first)] + down + [HomeSpot(at.x, bus), HomeSpot(at.x, at.y - size(item).h + 2)], isPale: isPale || item.isOld)
            }
            start += width + gap
        }
        if hasTile { tile = HomeBox(x: left, y: bottom + 8, width: right - left, height: 32) }
        height = bottom + (hasTile ? 48 : 8)
    }

    /// The dotted lines of a private network. All others step back. Pale ones are from the last good answer.
    mutating func light(_ ids: Set<String>, isPale: Bool) {
        for i in cables.indices { if ids.contains(cables[i].to) { (cables[i].look, cables[i].isPale) = (.net, isPale) } else { cables[i].isPale = true } }
        cables = cables.filter { $0.look != .net } + cables.filter { $0.look == .net }
    }
}

enum HomeDeviceSize { static let router = DeviceShape(.router).height }
