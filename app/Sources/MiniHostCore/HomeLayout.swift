import Foundation

/// A point on the map. The map begins at the left edge of the page and at the top of the window, as on the boards.
public struct HomeSpot: Equatable, Sendable {
    public let x, y: Double
    public init(_ x: Double, _ y: Double) { (self.x, self.y) = (x, y) }
}

public struct HomeBox: Equatable, Sendable {
    public let x, y, width, height: Double
    func has(_ p: HomeSpot) -> Bool { p.x > x && p.x < x + width && p.y > y && p.y < y + height }
    /// A line through these points goes over it.
    func touches(_ line: [HomeSpot]) -> Bool {
        zip(line, line.dropFirst()).contains { (a: HomeSpot, b: HomeSpot) -> Bool in
            let steps = Int(hypot(b.x - a.x, b.y - a.y) / 4) + 1
            return (0 ... steps).contains { (step: Int) -> Bool in
                let t = Double(step) / Double(steps)
                return has(HomeSpot(a.x + (b.x - a.x) * t, a.y + (b.y - a.y) * t))
            }
        }
    }
}

public struct HomeCable: Equatable, Sendable {
    /// `line`: a cable. `air`: Wi-Fi. `far`: over the internet. `net`: a private network. `hot`: a way in from the internet, which is always a guess.
    public enum Look: Sendable { case line, air, far, net, hot }
    public let to: String
    public internal(set) var look: Look
    /// It is from before: the router or the machine gives no answer.
    public internal(set) var isPale: Bool
    /// The line goes straight from one to the next.
    public fileprivate(set) var points: [HomeSpot]
    /// Stands on a lit cable.
    public fileprivate(set) var dot: HomeSpot?
}

/// Where a thing stands. Its words are cut at the width of their box, so no word can reach a cable.
public struct HomePlace: Equatable, Sendable {
    public enum Side: Sendable { case under, right, left }
    public let foot: HomeSpot, words: HomeBox, side: Side
    /// Of the name. A shelf stands close below the words, so there is room for only one.
    public var lines: Int { words.height > 34 ? 2 : 1 }
}

/// The places and the cables of the map, with the numbers of `spots` in docs/design/wide-boards. The number of machines alone decides them.
/// Up to four stand in one row at full size, five and six in one row at 72%, seven to twelve in two rows.
public struct HomeLayout: Equatable, Sendable {
    public static let width = 839.0, sky = 66.0
    /// The side panel, and what is left for the map beside it: 12 at the edge of the window, 16 between the two.
    public static let panel = 280.0, near = width - panel - 28
    public internal(set) var scale = 1.0, icon = 30.0, gap = 8.0
    /// Where the card below the map starts.
    public internal(set) var height = 720.0
    public internal(set) var places: [String: HomePlace] = [:], cables: [HomeCable] = [], internet: HomePlace?
    /// With two or more places, see HomePlaces. The tile says how many more there are.
    public internal(set) var blocks: [HomeBlock] = [], tile: HomeBox?
    var hasShelves = true
    /// The machines have less room than their words need, so all of them say their state in the short form.
    public internal(set) var isShort = false
    /// The end of the cable that is out.
    public private(set) var plug: HomeSpot?

    /// The machines of one cluster and the router, as on the board WideMapCluster: rows of five, each on its own line from one trunk.
    init(cluster items: [HomeItem]) {
        (scale, icon, gap) = (0.85, 18, 5)
        let nodes = items.filter { $0.part == .home }, columns = 5, trunk = 508.0, turn = 172.0
        for (i, item) in nodes.enumerated() {
            let foot = HomeSpot(56 + Double(i % columns) * 96, 266 + Double(i / columns) * 106)
            places[item.id] = HomePlace(foot: foot, words: HomeBox(x: foot.x - 44, y: foot.y + 3, width: 88, height: 16), side: .under)
        }
        let rows = stride(from: 0, to: nodes.count, by: columns).map { 266 + Double($0 / columns) * 106 + 24 }, low = rows.last ?? turn
        height = max(720, low + 24)
        let router = items.first { $0.part == .router }, isPale = router?.isOld == true
        var way = [HomeSpot(trunk, turn), HomeSpot(trunk, low)]
        if let router {
            let foot = HomeSpot(270, 124)
            places[router.id] = HomePlace(foot: foot, words: HomeBox(x: foot.x + 44, y: foot.y - 20, width: 150, height: 34), side: .right)
            cables.append(HomeCable(to: "internet", look: .line, isPale: isPale, points: [HomeSpot(foot.x, Self.sky), HomeSpot(foot.x, foot.y - size(router).h + 2)]))
            way = Self.soft([HomeSpot(foot.x, foot.y - 2), HomeSpot(foot.x, turn)] + way, 20)
        }
        cables.append(HomeCable(to: "trunk", look: .line, isPale: isPale, points: way))
        for (i, y) in rows.enumerated() { cables.append(HomeCable(to: "row \(i + 1)", look: .line, isPale: false, points: [HomeSpot(trunk, y), HomeSpot(22, y)])) }
    }

    /// `items`: what HomeItem.map gives.
    public init(_ items: [HomeItem], isNear: Bool = false, isOne: Bool = false) {
        let home = items.filter { $0.part == .home }, isSmall = home.count > 4
        if isOne {
            scale = 1.6
            for item in home.prefix(1) { put(item, 420, 380, 400) }
            return
        }
        (scale, icon, gap) = isNear ? (isSmall ? (0.6, 13, 3) : (0.8, 20, 5)) : isSmall ? (0.72, 18, 5) : (1, 30, 8)
        // The first row has an even number when there is a second one, so the cable of that one goes through the middle.
        let first = home.count <= 6 ? home.count : home.count <= 8 ? 4 : 6, wide = isNear ? Self.near : Self.width, columns = Double(max(first, 1))
        let pitch = isNear ? min(146, 526 / columns) : min(200, 816 / columns), x = isNear ? 331.0 : 420, mid = min(x, wide - columns * pitch / 2)
        var buses: [Double] = [], y = 214.0
        for row in [home.prefix(first), home.dropFirst(first)] where !row.isEmpty || buses.isEmpty {
            buses.append(y)
            let foot = y + 18 + 78 * scale
            for (column, item) in row.enumerated() { put(item, mid + (Double(column) - Double(row.count - 1) / 2) * pitch, foot, pitch - 10) }
            y = foot + (scale < 1 ? 46 : 53) + icon + (isNear ? 46 : 16) // the shelf, and beside a panel the lines below it
        }
        height = y + 2

        // Without a router all stands where it stands with one, but no line says what hangs on what.
        let router = items.first { $0.part == .router }
        let (rw, rh) = size(router ?? HomeItem(id: "", name: "", sign: .router)), foot = HomeSpot(x, 165), line = foot.y - rh / 2
        let isLost = router?.isOld == true, isOld = isLost && router?.word.isEmpty == true // only the router, or the page as a whole
        func run(_ to: String, _ look: HomeCable.Look, _ way: [HomeSpot], isPale: Bool) {
            if router == nil { return }
            let way = way.enumerated().filter { $0.offset == 0 || $0.element != way[$0.offset - 1] }.map(\.element)
            cables.append(HomeCable(to: to, look: look, isPale: isPale, points: Self.soft(way, 14)))
        }
        if let router {
            internet = Self.internet(x)
            places[router.id] = HomePlace(foot: foot, words: HomeBox(x: x - rw / 2 - (isNear ? 82 : 112), y: line - (router.word.isEmpty ? 8 : 16), width: isNear ? 74 : 104, height: 34), side: .left)
            run("internet", .line, [HomeSpot(x, Self.sky), HomeSpot(x, foot.y - rh + 2)], isPale: isOld)
        }
        for item in items where item.part == .point {
            let (w, h) = size(item), at = isNear ? 476.0 : 690
            put(item, at, line + h / 2, isNear ? 110 : 130)
            run(item.id, .air, [HomeSpot(x + rw / 2 - 2, line), HomeSpot(at - w / 2 + 2, line)], isPale: isLost || item.isOld)
        }
        for (i, item) in items.filter({ $0.part == .server }).enumerated() {
            let h = size(item).h, at = isNear ? 72 + Double(i) * 104 : 80 + Double(i) * 135
            put(item, at, line + h / 2, isNear ? 96 : 130) // 20 is the left edge of the title
            run(item.id, .far, [HomeSpot(x - 3, 90), HomeSpot(at, 90), HomeSpot(at, line - h / 2 + 2)], isPale: isLost || item.isOld)
        }
        for (i, item) in home.enumerated() {
            guard let its = places[item.id]?.foot else { continue }
            let bus = i < first ? [HomeSpot(its.x, buses[0])] : [HomeSpot(mid, buses[0]), HomeSpot(mid, buses[1]), HomeSpot(its.x, buses[1])]
            run(item.id, item.sign == .book ? .air : .line, [HomeSpot(x, foot.y - 2), HomeSpot(x, buses[0])] + bus + [HomeSpot(its.x, its.y - size(item).h + 2)], isPale: isLost || item.isOld)
        }
    }

    /// How much smaller the map is drawn, so that all of it stands in a page of this width, and beside an open panel.
    public static func fit(_ width: Double, hasPanel: Bool) -> Double { max(0.5, min(1, hasPanel ? (width - panel - 28) / near : width / Self.width)) }

    /// The words of the internet stand above the line that comes from it.
    static func internet(_ x: Double) -> HomePlace { HomePlace(foot: HomeSpot(x, sky), words: HomeBox(x: x - 60, y: sky - 38, width: 120, height: 34), side: .under) }
    /// What the page leaves out above the map: with the internet only the room for the title.
    public var head: Double { (internet?.words.y).map { $0 - 14 } ?? Self.sky - 1 }

    private mutating func put(_ item: HomeItem, _ x: Double, _ y: Double, _ width: Double) {
        let hasRoom = item.part == .home && item.apps.isEmpty
        places[item.id] = HomePlace(foot: HomeSpot(x, y), words: HomeBox(x: x - width / 2, y: y + (scale < 1 ? 3 : 5), width: width, height: hasRoom ? 50 : 34), side: .under)
    }

    func size(_ item: HomeItem) -> (w: Double, h: Double) { (item.shape.width * scale, item.shape.height * scale) }

    /// How wide "+5" is, behind the first four apps.
    public var more: Double { scale < 1 ? icon : 18 }

    /// The gray card with the first four apps, and with how many more there are. In the panel are all.
    public func shelf(_ item: HomeItem) -> HomeBox? {
        guard hasShelves, let foot = places[item.id]?.foot, !item.apps.isEmpty else { return nil }
        let count = Double(min(item.apps.count, 4)), width = count * icon + (count + 1) * gap + (item.apps.count > 4 ? more + gap : 0)
        return HomeBox(x: foot.x - width / 2, y: foot.y + (scale < 1 ? 38 : 41), width: width, height: icon + (scale < 1 ? 8 : 12))
    }

    /// The gray field of the picked machine: under its drawing, its words and its shelf.
    public func field(_ item: HomeItem) -> HomeBox? {
        guard item.part == .home, let place = places[item.id] else { return nil }
        let shelf = shelf(item), top = place.foot.y - size(item).h - 8, side = shelf.map { max(0, place.words.x - $0.x) } ?? 0
        return HomeBox(x: place.words.x - side - 4, y: top, width: place.words.width + 2 * side + 8, height: max(place.words.y + place.words.height, shelf.map { $0.y + $0.height } ?? 0) + 6 - top)
    }

    /// Lights the cables of a way in, and takes the cable of a machine out: it ends a little above the sign.
    mutating func mark(_ marks: HomeMarks, _ items: [HomeItem]) {
        for i in cables.indices where marks.hot.contains(cables[i].to) || items.contains(where: { $0.id == cables[i].to && !marks.hot.isDisjoint(with: $0.holds) }) {
            (cables[i].look, cables[i].dot) = (.hot, Self.along(cables[i].points, 0.46))
        }
        cables = cables.filter { $0.look != .hot } + cables.filter { $0.look == .hot } // drawn over the others
        guard let i = cables.firstIndex(where: { $0.to == marks.pulled && $0.look != .far }), items.contains(where: { $0.id == marks.pulled && $0.part == .home }), let last = cables[i].points.last else { return }
        let end = last.y - 12, kept = cables[i].points.prefix { $0.y < end }
        guard let from = kept.last, kept.count < cables[i].points.count else { return }
        let next = cables[i].points[kept.count], part = (end - from.y) / (next.y - from.y)
        plug = HomeSpot(from.x + (next.x - from.x) * part, end)
        cables[i].points = kept + [plug!]
    }

    // MARK: - lines

    /// The spot at this part of the way.
    private static func along(_ points: [HomeSpot], _ part: Double) -> HomeSpot {
        let steps = zip(points, points.dropFirst()).map { hypot($1.x - $0.x, $1.y - $0.y) }
        var left = steps.reduce(0, +) * part
        for (i, step) in steps.enumerated() {
            if left <= step, step > 0 { return HomeSpot(points[i].x + (points[i + 1].x - points[i].x) * left / step, points[i].y + (points[i + 1].y - points[i].y) * left / step) }
            left -= step
        }
        return points[points.count - 1]
    }

    /// Straight parts with round corners, `soft` of the boards.
    static func soft(_ way: [HomeSpot], _ radius: Double) -> [HomeSpot] {
        var out = [way[0]]
        for i in 1 ..< way.count - 1 {
            let (a, b, c) = (way[i - 1], way[i], way[i + 1])
            func toward(_ p: HomeSpot) -> HomeSpot {
                let far = ((p.x - b.x) * (p.x - b.x) + (p.y - b.y) * (p.y - b.y)).squareRoot()
                let part = far == 0 ? 0 : min(radius, far / 2) / far
                return HomeSpot(b.x + (p.x - b.x) * part, b.y + (p.y - b.y) * part)
            }
            let (from, to) = (toward(a), toward(c))
            out += (0 ... 8).map { step in
                let t = Double(step) / 8, u = 1 - t
                return HomeSpot(u * u * from.x + 2 * u * t * b.x + t * t * to.x, u * u * from.y + 2 * u * t * b.y + t * t * to.y)
            }
        }
        return out + [way[way.count - 1]]
    }
}
