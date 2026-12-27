import Foundation

/// The model number of a Mac says what it is, for both pages. A number that is not here is "a Mac": nobody guesses its shape.
/// From the pages "Identify your ... model" of Apple, 24 December 2026. The Macs with 17,5, 17,14 to 17,16 and 18,5 stand only in lists of others, such as EveryMac.
enum MacModel {
    private static let numbers: [(name: String, numbers: Set<String>)] = [
        ("MacBook Neo", ["17,5"]),
        ("MacBook Air", ["14,2", "14,15", "15,12", "15,13", "16,12", "16,13", "17,3", "17,4"]),
        ("MacBook Pro", ["14,5", "14,6", "14,7", "14,9", "14,10", "15,3", "15,6", "15,7", "15,8", "15,9", "15,10", "15,11", "16,1", "16,5", "16,6", "16,7", "16,8", "17,2", "17,6", "17,7", "17,8", "17,9"]),
        ("Mac mini", ["14,3", "14,12", "16,10", "16,11", "17,16", "18,5"]),
        ("iMac", ["15,4", "15,5", "16,2", "16,3"]),
        ("Mac Studio", ["13,1", "13,2", "14,13", "14,14", "15,14", "16,9", "17,14", "17,15"]),
        ("Mac Pro", ["14,8"]),
    ]
    /// The older numbers have the name in them, as "MacBookAir10,1".
    private static let families = ["MacBook": "MacBook", "MacBookAir": "MacBook Air", "MacBookPro": "MacBook Pro", "Macmini": "Mac mini", "iMac": "iMac", "iMacPro": "iMac Pro", "MacPro": "Mac Pro"]

    /// Nil when it is not the number of a Mac. All desktops have the one sign that there is for them.
    static func what(_ model: String?) -> (name: String, sign: DeviceShape.Sign)? {
        guard let model, model.range(of: #"\A(Mac|MacBook|MacBookAir|MacBookPro|Macmini|iMac|iMacPro|MacPro)\d+,\d+\z"#, options: .regularExpression) != nil else { return nil }
        let family = String(model.prefix { $0.isLetter }), number = String(model.dropFirst(family.count))
        guard let name = family == "Mac" ? numbers.first(where: { $0.numbers.contains(number) })?.name : families[family] else { return ("A Mac", .any) }
        return (name, name.hasPrefix("MacBook") ? .book : .mini)
    }
}
