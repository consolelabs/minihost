import Foundation

/// A cluster of the settings: one sign on the whole map. Picked, it or one of its machines, the map shows them all from near.
extension HomeItem {
    static let clusterID = "cluster:"
    public var isCluster: Bool { id.hasPrefix(Self.clusterID) }
    /// Many machines of one kind. It has no panel, it opens the list with them.
    public var isTile: Bool { !holds.isEmpty && !isCluster }
    /// Read, and it does not answer.
    public var isAway: Bool { light == .warn || word == "Asleep" }
    /// Below its sign on the map from near, where there is no room for a word of its own.
    public var near: String { isAway ? "\(name), away" : name }

    /// Nil for a cluster without a machine that is shown.
    static func cluster(_ thing: Thing, _ its: [HomeItem]) -> HomeItem? {
        guard !its.isEmpty else { return nil }
        let away = its.filter(\.isAway).count, up = its.filter { $0.light == .up || $0.light == .busy }.count, all = its.count
        var item = HomeItem(id: thing.id, name: thing.name, sign: .lab, word: "\(up) of \(all) up")
        if away > 0 { (item.light, item.word) = (.warn, "\(away) of \(all) \(away == 1 ? "is" : "are") away") } else if up == 0 { (item.light, item.word) = (.off, "Not read") }
        item.short = "\(up) of \(all)"
        (item.thing, item.isOld, item.hangsOn, item.kind) = (thing, its.allSatisfy(\.isOld), guess, "Cluster")
        item.holds = its.sorted { ($0.name.compare($1.name, options: .numeric), $0.id) < ($1.name.compare($0.name, options: .numeric), $1.id) }.map(\.id)
        item.first = its.map(\.first).min() ?? .distantPast
        return item
    }

    /// The board WideMapCluster draws small PCs. A runner of the Hub does not say its model, so here it is no Mac mini for sure either.
    var inCluster: HomeItem {
        var item = self
        if thing?.text("model") == nil, sign == .mini || sign == .any { item.sign = .pc }
        return item
    }
}

private func < (a: (ComparisonResult, String), b: (ComparisonResult, String)) -> Bool { a.0 == .orderedSame ? a.1 < b.1 : a.0 == .orderedAscending }

extension HomePanel {
    /// `its`: the machines of the cluster. Memory and what it works on nobody reads.
    static func cluster(_ item: HomeItem, _ its: [HomeItem], now: Date) -> HomePanel {
        let up = its.filter { $0.light == .up || $0.light == .busy }.count, away = its.filter(\.isAway), jobs = its.compactMap { $0.thing?.number("running_jobs", now: now) }
        var text = ""
        if let agree = item.thing?.number("agree").map({ Int($0) }) {
            let isAllRead = up + away.count == its.count, needs = "It needs \(agree) to agree", most = up - agree
            text = most >= 0 ? "It still works. \(needs), so \(most == 0 ? "no" : "\(most)") more may go." : isAllRead ? "\(needs), and only \(up) \(up == 1 ? "is" : "are") up." : "\(needs). Not all of them were read."
        }
        let list = its.map { one -> Row in
            let jobs = one.thing?.number("running_jobs", now: now).map { Int($0) }
            return Row(id: one.id, name: one.name, value: one.light != .up && one.light != .busy ? one.word : jobs.map { $0 == 0 ? "Free" : HomeWords.many($0, "job", "jobs") } ?? one.word, opens: one.id)
        }
        return HomePanel(item, text: text, parts: [Part("Machines", list: list, count: list.count, limit: 5), Part("On the whole map", words: "It is one sign: three machines and the number \(its.count).")],
                         lines: [Line(name: "Up", value: "\(up)")] + (jobs.isEmpty ? [] : [Line(name: "Busy now", value: "\(jobs.filter { $0 > 0 }.count)")]),
                         button: away.first.map { Button(title: "Look at \($0.name)", pick: $0.id) })
    }
}
