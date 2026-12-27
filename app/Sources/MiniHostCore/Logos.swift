import Foundation

/// What the CLI saw of a job or a service: facts and no logo. An older CLI does not send it, and a broken one hides no job.
public struct LogoEvidence: Codable, Equatable, Sendable {
    /// The id and the name of the app that it belongs to.
    public var app: String?, appName: String?
    /// The names of what really runs, the best one first. Images have no registry and no tag.
    public var programs: [String] = [], images: [String] = []
    enum CodingKeys: String, CodingKey { case app, appName = "app_name", programs, images }

    public init(from decoder: Decoder) {
        guard let raw = try? decoder.container(keyedBy: CodingKeys.self) else { return }
        (app, appName) = (try? raw.decode(String.self, forKey: .app), try? raw.decode(String.self, forKey: .appName))
        (programs, images) = ((try? raw.decode([String].self, forKey: .programs)) ?? [], (try? raw.decode([String].self, forKey: .images)) ?? [])
    }
}

/// Which logo a thing gets, and why. Every page asks `logo(of:)`, so one thing has one logo everywhere.
extension SignCatalog {
    public enum Thing: Sendable {
        case job(CLIJobRow), service(HomeApp), system(String, [CLIJobRow])
        /// Only the name of a job, for a script that has no job yet.
        case title(String)
    }

    /// The first one with an answer wins.
    public enum Step: Sendable { case chosen, app, program, name, none }

    public struct Logo: Equatable, Sendable {
        /// With `none` it is the gray sign of a job, or nil: then the view draws what it has.
        public var sign: Sign?, step = Step.none
        /// The word, the app or the program that gave the answer.
        public var fact: String?
        /// The name of the product.
        public var title = ""

        public var words: (name: String, value: String, fact: String?) {
            switch step {
            case .chosen: return (title, "Chosen by you", nil)
            case .app: return ("Known from", "The app it belongs to", fact)
            case .program: return ("Known from", "The program that runs", fact)
            case .name: return ("Known from", "The word in its name", fact)
            case .none: return ("Product", "None found, a script of yours", nil)
            }
        }
    }

    /// The signed starter of Mini Host runs jobs of others. An older app had another first part in its id.
    private static func isStarter(_ app: String) -> Bool { app.hasSuffix(".minihost") }

    public func logo(of thing: Thing) -> Logo {
        switch thing {
        case .job(let row): return chosen([row.id]) ?? found(row)
        case .service(let app):
            guard !app.isAddress else { return Logo() }
            let ids = app.services.map { "service:\($0)" }
            return chosen(ids + app.jobs.flatMap { ["user:\($0)", "root:\($0)"] }) ?? owner(app.evidence, nil) ?? program(app.evidence, ids)
                ?? named([app.own], isJob: false) ?? app.jobs.lazy.compactMap { self.named(self.parts($0), isJob: true) }.first
                ?? app.jobs.lazy.compactMap { self.starter(app.evidence, $0) }.first ?? Logo(sign: HomeApp.known(app.own).map { Sign(tile: $0) })
        case .system(let title, let rows):
            if let own = named([title], isJob: false) { return own }
            let all = rows.map { logo(of: .job($0)) }.filter { $0.sign?.picture != nil || $0.sign?.file != nil }
            // At least half of all jobs have the same one. Two products with half each say nothing.
            let half = all.filter { one in 2 * all.filter { $0.sign == one.sign }.count >= rows.count }
            guard let one = half.first, half.allSatisfy({ $0.sign == one.sign }) else { return Logo() }
            return one
        case .title(let title): return named([title], isJob: true) ?? Logo(sign: kind(title))
        }
    }

    /// What Mini Host itself would choose.
    public func found(_ row: CLIJobRow) -> Logo {
        let line = kind(HumanNaming.jobTitle(row.name))
        return owner(row.evidence, line) ?? program(row.evidence, [row.id]) ?? named(parts(row.name), isJob: true)
            ?? HostNames.current.oldLabels[row.name].flatMap { named(parts($0), isJob: true) } ?? starter(row.evidence, row.name) ?? Logo(sign: line)
    }

    /// Every logo of the list with this in one of its names.
    public func pictures(matching search: String) -> [(picture: String, title: String)] {
        let low = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return (Array(apps) + Array(logos)).filter { low.isEmpty || ($0.value + (programs[$0.key] ?? [])).contains { $0.lowercased().contains(low) } }
            .map { ($0.key, title(of: $0.key)) }.sorted { $0.title.lowercased() < $1.title.lowercased() }
    }

    public func title(of picture: String) -> String {
        let names = apps[picture] ?? logos[picture] ?? []
        return names.first { Self.squash($0) == picture } ?? names.first ?? picture
    }

    // MARK: - the steps

    private func chosen(_ ids: [String]) -> Logo? {
        guard let chosen else { return nil }
        return ids.lazy.compactMap { id -> Logo? in
            if let file = chosen.file(for: id) { return Logo(sign: Sign(file: file), step: .chosen, title: "Your picture") }
            guard let picture = chosen.picture(for: id), apps[picture] != nil || logos[picture] != nil else { return nil }
            return Logo(sign: sign(ofPicture: picture), step: .chosen, title: title(of: picture))
        }.first
    }

    /// Step 2, by the id: two apps can have one name. macOS has the icon of any other app. `line` is for one that is not on this Mac.
    private func owner(_ evidence: LogoEvidence?, _ line: Sign?) -> Logo? {
        guard let evidence, let app = evidence.app, !Self.isStarter(app) else { return nil }
        let name = evidence.appName?.shown(max: 60) ?? "", fact = "\(name.isEmpty ? app.shown(max: 60) : name).app"
        if let picture = bundles?.first(where: { $0.value.contains(app) })?.key { return Logo(sign: sign(ofPicture: picture), step: .app, fact: fact, title: title(of: picture)) }
        return name.isEmpty ? nil : Logo(sign: Sign(app: name, line: line?.line), step: .app, fact: fact, title: name)
    }

    /// A job of Mini Host itself, when no other step has an answer.
    private func starter(_ evidence: LogoEvidence?, _ label: String) -> Logo? {
        guard let app = evidence?.app, Self.isStarter(app), label == app || label.hasPrefix(app + "."), apps["minihost"] != nil else { return nil }
        return Logo(sign: sign(ofPicture: "minihost"), step: .app, fact: "Mini Host.app", title: title(of: "minihost"))
    }

    /// Step 3, with what an earlier read saw.
    private func program(_ evidence: LogoEvidence?, _ ids: [String]) -> Logo? {
        let now = seen(evidence), before = ids.lazy.compactMap { memory[$0]?.seen }.first
        return Self.best(now, before).map { Logo(sign: sign(ofPicture: $0.picture), step: .program, fact: $0.fact.shown(max: 60), title: title(of: $0.picture)) }
    }

    /// The product of the first program of the job itself. The CLI names that one first, and the script of a shell last.
    private func seen(_ evidence: LogoEvidence?) -> Seen? {
        guard let evidence else { return nil }
        // Only when nothing else runs, a tool in the first place is the job itself.
        if let name = own(evidence).first ?? evidence.programs.first, let picture = product(name) { return Seen(picture: picture, fact: name) }
        for name in evidence.images { if let picture = images?.first(where: { $0.value.contains(name) })?.key ?? name.split(separator: "/").last.flatMap({ product(String($0)) }) { return Seen(picture: picture, fact: name) } }
        return nil
    }

    /// A signed starter has the name of what it starts at its end.
    private func bare(_ name: String) -> String { (name.range(of: ".minihost.").map { String(name[$0.upperBound...]) } ?? name).lowercased() }

    /// What only runs another program is no product.
    private func product(_ name: String) -> String? { runtimes?.contains(bare(name)) == true ? nil : names.whole[Self.squash(bare(name))] }

    /// The programs of the job itself: none that runs, helps or serves another one.
    private func own(_ evidence: LogoEvidence?) -> [String] {
        (evidence?.programs ?? []).filter { name in
            !(runtimes ?? []).contains(bare(name)) && !(tools ?? []).contains(bare(name)) && !Self.helpers.contains(product(name) ?? "")
        }
    }

    // MARK: - what earlier reads saw

    struct Seen: Codable, Equatable, Sendable { let picture, fact: String }
    /// `job` and the first of `own` are what a change of the job itself changes, and a helper does not.
    struct Memory: Codable, Equatable, Sendable { let job, own: [String], seen: Seen }

    /// These work for other products, so alone they do not replace one that was seen before.
    private static let helpers: Set<String> = ["caddy", "cloudflare"]
    private static func best(_ now: Seen?, _ before: Seen?) -> Seen? {
        guard let now, let before else { return now ?? before }
        return helpers.contains(now.picture) ? before : now
    }

    /// Helpers come and go between two reads, and a logo may not. shortcut: gone after a restart of the app, keep it in the settings when that is seen.
    public mutating func remember(_ rows: [CLIJobRow]) {
        for row in rows { remember(row.id, [row.name, row.domain, row.packaging, row.startMode ?? "", row.logPath ?? "", row.evidence?.app ?? ""], row.evidence) }
    }
    public mutating func remember(_ services: [CLIService]) {
        for one in services { remember("service:\(one.name)", [one.ownerJob, one.evidence?.app ?? ""], one.evidence) }
    }
    private mutating func remember(_ id: String, _ job: [String], _ evidence: LogoEvidence?) {
        let own = own(evidence), now = seen(evidence)
        // A script stands alone while its product does not run, so any earlier program may come first now.
        let before = memory[id].flatMap { old in old.job == job && own.first.map(old.own.contains) != false ? old : nil }
        memory[id] = Self.best(now, before?.seen).map { Memory(job: job, own: $0 == now ? own : before?.own ?? own, seen: $0) }
    }

    /// Step 4. The parts of a name, the one that says the most first.
    private func named(_ parts: [String], isJob: Bool) -> Logo? {
        let names = names, others = (lookalikes ?? []).map(Self.words)
        for (i, part) in parts.enumerated() {
            let words = Self.words(part)
            for start in words.indices {
                let fits = (names.byWord[words[start]] ?? []).filter { name in
                    guard words[start...].starts(with: name.words), !others.contains(where: { $0.starts(with: name.words) && words[start...].starts(with: $0) }) else { return false }
                    // An ordinary word such as "circle" says little in the middle. "Backup" is the whole title of one job, and "Backup photos" is another one.
                    return name.isTitle ? isJob && i == 0 && words.count == name.words.count : !name.isOrdinary || start == 0 && (i == 0 || words.count == name.words.count)
                }
                if let best = fits.max(by: { ($0.words.count, $1.text) < ($1.words.count, $0.text) }) { return Logo(sign: sign(ofPicture: best.picture), step: .name, fact: best.text, title: title(of: best.picture)) }
            }
        }
        return nil
    }

    static let origins = ["com.github.", "io.github.", "homebrew.mxcl."]

    /// The last part of a label first. Of a step only what stands after the slash, because its job has another name.
    private func parts(_ label: String) -> [String] {
        if let slash = label.lastIndex(of: "/") { return [String(label[label.index(after: slash)...])] }
        // Where the app came from is no product.
        let own = Self.origins.first { label.hasPrefix($0) }.map { String(label.dropFirst($0.count)) } ?? label
        return own.split(separator: ".").reversed().map(String.init)
    }

    /// The gray sign: the last word that says a kind of work gives the line.
    private func kind(_ title: String) -> Sign? {
        let known = Self.words(title).reversed().lazy.compactMap { word in kinds.values.first { $0.words.contains(word) } }.first
        return (known ?? kinds["settings"]).map { Sign(line: $0.draw) }
    }

    public func sign(ofPicture picture: String) -> Sign {
        Sign(app: (apps[picture] ?? logos[picture] ?? []).first { Self.squash($0) == picture }, picture: picture, isIcon: apps[picture] != nil)
    }

    // MARK: - the names

    /// The names of the list, ready to look up. It is made once, when the file is read.
    struct Names: Decodable, Sendable {
        struct Name: Decodable, Sendable { let words: [String], text, picture: String, isTitle, isOrdinary: Bool }
        /// By the first word.
        var byWord: [String: [Name]] = [:]
        /// The picture of a whole name, without spaces and marks. Titles of jobs are not in it: a program "backup" need not be restic.
        var whole: [String: String] = [:]
    }

    private var names: Names { index ?? makeNames() }

    func makeNames() -> Names {
        var out = Names()
        for (picture, own) in Array(apps) + Array(logos) {
            let others = programs[picture] ?? []
            for text in own + others.filter({ !own.contains($0) }) {
                let words = Self.words(text), isTitle = Self.squash(text) != picture && !others.contains(text)
                guard let first = words.first else { continue }
                out.byWord[first, default: []].append(.init(words: words, text: text, picture: picture, isTitle: isTitle, isOrdinary: ordinary?.contains(text.lowercased()) ?? false))
                if !isTitle { out.whole[Self.squash(text)] = picture }
            }
        }
        return out
    }

    static func words(_ text: String) -> [String] { text.lowercased().split { !$0.isASCII || !($0.isLetter || $0.isNumber) }.map(String.init) }
    static func squash(_ text: String) -> String { words(text).joined() }
}

/// The logos that a person chose, by the id of the job or the service. They are in the settings of the app, never in those of the host.
public struct LogoChoices: Codable, Equatable, Sendable {
    /// "sign:" and a picture of the list, or "file:" and a copy in `folder`.
    public private(set) var byID: [String: String]
    let folder: URL?
    static let maxBytes = 1_048_576

    public init(_ byID: [String: String] = [:], folder: URL? = nil) { (self.byID, self.folder) = (byID, folder) }

    func picture(for id: String) -> String? { value(of: id, "sign:") }

    /// Nil when it is gone. Only a plain name counts, so the settings cannot point out of the folder.
    func file(for id: String) -> URL? {
        guard let name = value(of: id, "file:"), !name.isEmpty, !name.hasPrefix("."), !name.contains("/"), let file = folder?.appendingPathComponent(name) else { return nil }
        return FileManager.default.fileExists(atPath: file.path) ? file : nil
    }

    private func value(of id: String, _ kind: String) -> String? { byID[id].flatMap { $0.hasPrefix(kind) ? String($0.dropFirst(kind.count)) : nil } }

    /// Nil lets Mini Host choose again.
    public mutating func choose(_ picture: String?, for id: String) { set(picture.map { "sign:\($0)" }, for: id) }

    /// Copies the picture into the folder of the app. The answer is why not, or nil. `canDraw` asks macOS, because the first bytes can be right and the rest broken.
    public mutating func add(_ url: URL, for id: String, canDraw: (Data) -> Bool = { _ in true }) -> String? {
        guard let folder else { return "The picture could not be copied." }
        guard let handle = try? FileHandle(forReadingFrom: url), let data = try? handle.read(upToCount: Self.maxBytes + 1) else { return "The picture could not be read." }
        try? handle.close()
        guard data.count <= Self.maxBytes else { return "The picture is larger than 1 MB." }
        guard let end = Self.kind(of: data) else { return "Only a PNG, JPEG or ICNS picture works here." }
        guard canDraw(data) else { return "The picture could not be read." }
        let name = "\(UUID().uuidString).\(end)"
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try data.write(to: folder.appendingPathComponent(name), options: .atomic)
        } catch { return "The picture could not be copied." }
        set("file:\(name)", for: id)
        return nil
    }

    /// A copy that nobody uses any more goes away.
    private mutating func set(_ value: String?, for id: String) {
        let old = file(for: id), oldValue = byID[id]
        byID[id] = value
        if let old, !byID.values.contains(where: { $0 == oldValue }) { try? FileManager.default.removeItem(at: old) }
    }

    /// From what is in the file, not from its name.
    private static func kind(of data: Data) -> String? {
        if data.starts(with: [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]) { return "png" }
        if data.starts(with: [0xFF, 0xD8, 0xFF]) { return "jpg" }
        if data.starts(with: Data("icns".utf8)) { return "icns" }
        return nil
    }
}
