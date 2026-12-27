import Foundation

/// The words of a router about who made a device, and what such a word is not: the name of the device.
enum DeviceMaker {
    /// Public companies: the words that find one in its long name, then its short name. Other makers lose their city and their legal form.
    private static let known: [(String, String)] = [
        ("xiaomi", "Xiaomi"), ("imilab", "Imilab"), ("yeelink", "Yeelight"), ("yeelight", "Yeelight"), ("roborock", "Roborock"), ("lumi united", "Aqara"), ("espressif", "Espressif"), ("tuya", "Tuya"),
        ("apple", "Apple"), ("samsung", "Samsung"), ("sony", "Sony"), ("lg", "LG"), ("tp link", "TP-Link"), ("asustek", "ASUS"), ("asus", "ASUS"), ("huawei", "Huawei"), ("google", "Google"), ("nest labs", "Google"),
        ("amazon", "Amazon"), ("microsoft", "Microsoft"), ("intel", "Intel"), ("dell", "Dell"), ("lenovo", "Lenovo"), ("hewlett packard", "HP"), ("raspberry pi", "Raspberry Pi"), ("murata", "Murata"), ("azurewave", "AzureWave"),
        ("nintendo", "Nintendo"), ("daikin", "Daikin"), ("panasonic", "Panasonic"), ("philips", "Philips"), ("signify", "Philips"), ("sonos", "Sonos"), ("brother", "Brother"), ("epson", "Epson"), ("canon", "Canon"), ("synology", "Synology"),
    ]
    private static let legal: Set = ["co", "ltd", "limited", "inc", "corp", "corporation", "company", "llc", "gmbh"]
    private static let cities: Set = ["beijing", "shanghai", "shenzhen", "guangzhou", "guangdong", "hangzhou", "zhejiang", "dongguan", "qingdao", "nanjing", "suzhou", "xiamen", "zhuhai", "wuhan", "chengdu", "hefei", "ningbo"]
    private static let tech: Set = ["technology", "technologies", "tech"]
    /// What else stands in the long name of a company.
    private static let trade: Set = ["mobile", "software", "communication", "communications", "electronic", "electronics", "electro", "mechanics", "computer", "smart", "industries", "international", "lighting", "systems", "group"]

    private static func words(_ text: String) -> [String] { text.lowercased().split { !$0.isLetter && !$0.isNumber }.map(String.init) }
    private static func has(_ words: [String], _ part: String) -> Bool { " \(words.joined(separator: " ")) ".contains(" \(part) ") }

    /// "Beijing Xiaomi Mobile Software Co., Ltd" is "Xiaomi".
    static func short(_ long: String) -> String {
        let all = words(long)
        if let name = known.first(where: { has(all, $0.0) })?.1 { return name }
        var rest = long.split { " ,()".contains($0) }.map(String.init)
        func word(_ text: String?) -> String { words(text ?? "").joined() }
        while rest.count > 1, legal.contains(word(rest.last)) || tech.contains(word(rest.last)) { rest.removeLast() }
        while rest.count > 1, cities.contains(word(rest.first)) { rest.removeFirst() }
        // A city alone names nobody.
        return rest.count == 1 && cities.contains(word(rest[0])) ? long : rest.joined(separator: " ")
    }

    /// The router puts the maker in the place of a name that it does not have, often cut.
    static func isOnly(_ name: String, maker: String) -> Bool {
        var rest = words(name)
        let its = words(maker), short = words(short(maker)).joined(separator: " "), text = rest.joined(separator: " ")
        guard !rest.isEmpty else { return false }
        if !its.isEmpty, text == short || has(rest, short) && its.joined(separator: " ").hasPrefix(text) { return true }
        if rest.count > 1, legal.contains(rest[rest.count - 1]) { return true }
        guard let key = known.first(where: { has(rest, $0.0) })?.0 else { return false }
        let count = rest.count, company = legal.union(cities).union(tech).union(trade)
        rest.removeAll { key.split(separator: " ").map(String.init).contains($0) }
        return rest.enumerated().allSatisfy { at, word in company.contains(word) || at == rest.count - 1 && count > 2 && company.contains { $0.hasPrefix(word) } }
    }

    /// "vendor-light-abc1_mibt1234": the id of a model, joined by signs, with a part that nobody would type.
    static func isModel(_ name: String) -> Bool {
        let parts = name.lowercased().split { "-_.".contains($0) }.map(String.init)
        guard parts.count > 1, !name.contains(where: \.isWhitespace) else { return false }
        return parts.contains { part in
            if part.count > 4, ["mibt", "miio", "miap"].contains(String(part.prefix(4))) { return true }
            let digits = part.filter(\.isNumber).count, letters = part.filter { !$0.isNumber }
            return digits >= (letters.isEmpty ? 5 : 3) && DeviceKind(name: letters, maker: "") == .none
        }
    }
}
