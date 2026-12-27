import Foundation

extension HomeItem {
    /// More machines than the map has room for: then all of one kind are one tile.
    static let room = 12
    private static let many: [DeviceShape.Sign: String] = [.mini: "Macs", .book: "MacBooks", .pc: "small PCs", .ai: "AI computers", .nas: "storage boxes", .vps: "servers", .lab: "clusters", .board: "small boards"]

    /// What the map draws of all things at home: the router, the Wi-Fi points, and what the person knows as a computer or a server.
    /// `order`: how the person put them, by ID. What is not in it goes to the end, so nothing moves by itself.
    static func map(_ items: [HomeItem], order: [String]? = nil, room: Int = room) -> [HomeItem] {
        let held = Set(items.filter(\.isCluster).flatMap(\.holds)), on = items.filter { !held.contains($0.id) }.filter { $0.part != .home || $0.ask == nil && (many[$0.sign] != nil || !$0.place.isEmpty) }, router = on.first { $0.part == .router }?.id
        let home = on.filter { $0.part == .home }, rented = on.filter { $0.part == .server }
        return on.filter { $0.part == .router && $0.id == router || $0.part == .point }
            + (rented.count > 2 ? tiles(rented) : rented) + sorted(home.count > room ? tiles(home) : home, order ?? []) + away(on.filter { $0.part == .away })
    }

    /// The same with places. Each place has its own machines and its own tiles.
    static func map(_ items: [HomeItem], places: [String], order: [String]?) -> [HomeItem] {
        if places.isEmpty { return map(items, order: order) }
        let isMany = map(items, order: nil, room: .max).filter { $0.part == .home }.count > room
        return ([""] + places).flatMap { place in map(items.filter { $0.place == place }, order: order, room: isMany ? 0 : room) }
    }

    /// Two have room beside the internet, more are one tile with their number.
    private static func away(_ all: [HomeItem]) -> [HomeItem] {
        if all.count <= 2 { return all }
        let direct = all.filter { $0.word.hasSuffix("direct") }.count, its = all.filter { !$0.isOut }.count
        var tile = HomeItem(id: HomeNetworks.away, name: "\(all.count) away", sign: Set(all.map(\.sign)).count == 1 ? all[0].sign : .any, part: .away, word: its < all.count ? "\(its) of \(all.count) in it" : direct == all.count ? "All direct" : direct == 0 ? "All through a relay" : "\(direct) direct, \(all.count - direct) relay")
        tile.holds = all.map(\.id)
        return [tile]
    }

    private static func sorted(_ row: [HomeItem], _ order: [String]) -> [HomeItem] {
        let at = Dictionary(order.enumerated().map { ($0.element, $0.offset) }) { one, _ in one }
        return row.enumerated().sorted { (at[$0.element.id] ?? .max, $0.offset) < (at[$1.element.id] ?? .max, $1.offset) }.map(\.element)
    }

    /// One tile for each kind that is there more than once, at the place of its first machine. This Mac stays alone.
    private static func tiles(_ all: [HomeItem]) -> [HomeItem] {
        let kinds = Dictionary(grouping: all.filter { $0.id != Thing.thisMac }, by: \.sign)
        return all.compactMap { item in
            guard item.id != Thing.thisMac, let same = kinds[item.sign], same.count > 1 else { return item }
            guard same[0].id == item.id else { return nil }
            var tile = HomeItem(id: "kind:\(item.part):\(item.sign.rawValue)" + (item.place.isEmpty ? "" : ":\(item.place)"), name: "\(same.count) \(many[item.sign] ?? "")", sign: item.sign == .vps ? .lab : item.sign, part: item.part, word: "All up", isOld: same.allSatisfy(\.isOld))
            tile.holds = same.flatMap { [$0.id] + $0.holds }
            tile.place = item.place
            // What nobody read now is not down.
            let read = same.filter { !$0.isOld && $0.word != "Not read" }.count, unread = same.count - read
            let bad = same.filter { $0.light == .warn }.count, up = same.filter { $0.light == .up || $0.light == .busy }.count
            tile.short = "\(up) of \(same.count)"
            if bad > 0 { (tile.light, tile.word) = (.warn, "\(bad) need\(bad == 1 ? "s" : "") a look") }
            else if same.allSatisfy(\.word.isEmpty) { (tile.light, tile.word) = (.off, "") }
            else if read == 0 { (tile.light, tile.word) = (.off, "Not read") }
            else if up < same.count { (tile.light, tile.word) = (up == 0 ? .off : .up, (up == read ? "\(up) up" : "\(up) of \(read) up") + (unread > 0 ? ", \(unread) not read" : "")) }
            return tile
        }
    }
}
