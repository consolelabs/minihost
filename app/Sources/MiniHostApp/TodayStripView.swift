import MiniHostCore
import SwiftUI

/// One line over the Jobs list with every run of the day. Without a strip the first read has not ended.
struct TodayStripView: View {
    let strip: DayStrip?
    /// A click on a mark opens its job.
    var open: (String) -> Void = { _ in }
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 7) {
            HStack(alignment: .firstTextBaseline, spacing: 7) {
                Text("Today").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(t.ink1)
                Text(strip?.runsText ?? "Reading runs...").foregroundStyle(t.ink3)
                Spacer(minLength: 0)
                if let strip { Text(strip.toComeText).foregroundStyle(t.ink3) }
            }
            .font(.system(size: 12)).monospacedDigit()
            if let strip {
                GeometryReader { (space: GeometryProxy) in
                    Canvas { context, size in draw(strip, in: context, width: size.width, t: t) }
                        .contentShape(Rectangle())
                        .onTapGesture { (at: CGPoint) in if let job = strip.job(at: at.x / max(1, space.size.width)) { open(job) } }
                }
                .frame(height: 49).help("Click a run to open its job")
            } else {
                RoundedRectangle(cornerRadius: 6, style: .continuous).fill(t.softBG).frame(height: 13).frame(height: 49, alignment: .center)
            }
        }
        .padding(.horizontal, 14).padding(.top, 11).padding(.bottom, 8)
        .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(t.surfaceBG))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Runs today").accessibilityValue(spoken)
    }

    private var spoken: String {
        guard let strip else { return "Reading runs" }
        return [strip.runsText, strip.failedName.isEmpty ? "" : "last failed: \(strip.failedName)", strip.toComeText].filter { !$0.isEmpty }.joined(separator: ", ")
    }

    private func draw(_ strip: DayStrip, in context: GraphicsContext, width: CGFloat, t: MHTheme) {
        func bar(_ slot: Int, _ thick: CGFloat, _ top: CGFloat, _ height: CGFloat) -> Path {
            Path(roundedRect: CGRect(x: DayStrip.place(slot) * width - thick / 2, y: top, width: thick, height: height), cornerRadius: thick / 2)
        }
        func text(_ words: String, _ color: Color, _ weight: Font.Weight = .regular) -> GraphicsContext.ResolvedText {
            context.resolve(Text(words).font(.system(size: 10, weight: weight)).foregroundStyle(color))
        }
        for (slot, mark) in strip.marks where mark != .failed {
            switch mark {
            case .ran: context.fill(bar(slot, 2.5, 17, 13), with: .color(t.okDot))
            case .unclear: context.fill(bar(slot, 2.5, 17, 13), with: .color(t.okDot.opacity(0.45)))
            case .toCome: context.fill(bar(slot, 2.5, 17, 13), with: .color(t.ink4.opacity(0.35)))
            case .notSeen: context.stroke(bar(slot, 2.5, 17.5, 12), with: .color(t.ink4), lineWidth: 0.9)
            case .failed: break
            }
        }
        for (slot, mark) in strip.marks where mark == .failed { context.fill(bar(slot, 3.5, 12, 18), with: .color(t.errDot)) }

        let now = strip.now * width, word = text("Now", t.accentInk, .semibold), wordWidth = word.measure(in: CGSize(width: 60, height: 20)).width
        let name = text(strip.failedName, t.errInk, .medium), nameSize = name.measure(in: CGSize(width: 2000, height: 20))
        let place = DayStrip.words(mark: strip.failedSlot.map { DayStrip.place($0) * Double(width) } ?? 0, now: now, word: wordWidth, name: nameSize.width, width: width)
        var line = Path()
        line.move(to: CGPoint(x: now, y: 3))
        line.addLine(to: CGPoint(x: now, y: 33))
        context.stroke(line, with: .color(t.accentFill), style: StrokeStyle(lineWidth: 1.5, lineCap: .round))
        context.draw(word, at: CGPoint(x: place.now, y: 4), anchor: .leading)
        // In a box, so a name that is too long gets three dots and never lies over the word.
        if strip.failedSlot != nil { context.draw(name, in: CGRect(x: place.name, y: 4 - nameSize.height / 2, width: place.nameWidth, height: nameSize.height)) }
        if let read = strip.readUntil {
            var bracket = Path()
            bracket.move(to: CGPoint(x: read * width, y: 31.5))
            for point in [CGPoint(x: read * width, y: 34), CGPoint(x: now, y: 34), CGPoint(x: now, y: 31.5)] { bracket.addLine(to: point) }
            context.stroke(bracket, with: .color(t.warnDot), lineWidth: 1.2)
        }
        for hour in strip.hours {
            context.draw(text(hour.text, t.ink3), at: CGPoint(x: hour.place * width, y: 43), anchor: hour.place == 0 ? .leading : hour.place == 1 ? .trailing : .center)
        }
    }
}

/// The day of one job in its row: the same marks as the chart above, without words.
struct MiniDay: View, Equatable {
    let row: CLIJobRow
    let readAt: String?
    /// To the minute, so that a row is not drawn again for each second.
    let minute: Int
    let isOld: Bool
    @Environment(\.colorScheme) private var scheme

    init(row: CLIJobRow, readAt: String?, now: Date, isOld: Bool) { (self.row, self.readAt, minute, self.isOld) = (row, readAt, Int(now.timeIntervalSince1970 / 60), isOld) }

    nonisolated static func == (a: MiniDay, b: MiniDay) -> Bool { a.row == b.row && a.readAt == b.readAt && a.minute == b.minute && a.isOld == b.isOld }

    var body: some View {
        let t = MHTheme(scheme), strip = DayStrip([row], readAt: readAt, now: Date(timeIntervalSince1970: Double(minute) * 60), isOld: isOld), isService = row.startMode == "always_on"
        Canvas { context, size in
            guard let strip else { return }
            var base = Path()
            base.move(to: CGPoint(x: 0, y: size.height / 2)); base.addLine(to: CGPoint(x: size.width, y: size.height / 2))
            context.stroke(base, with: .color(t.hairline), lineWidth: 1)
            let now = strip.now * size.width
            if isService {
                context.fill(Path(roundedRect: CGRect(x: 0, y: size.height / 2 - 1, width: now, height: 2), cornerRadius: 1), with: .color(row.running ? t.accentFill : t.errDot))
            }
            for (slot, mark) in strip.marks {
                let isBad = mark == .failed, color: Color = isBad ? t.errDot : mark == .ran ? t.okDot : mark == .unclear ? t.okDot.opacity(0.45) : t.ink4.opacity(0.5)
                context.fill(Path(roundedRect: CGRect(x: DayStrip.place(slot) * size.width - (isBad ? 1.5 : 1), y: isBad ? 2 : 4, width: isBad ? 3 : 2, height: size.height - (isBad ? 4 : 8)), cornerRadius: 1), with: .color(color))
            }
            context.fill(Path(CGRect(x: now - 0.5, y: 0, width: 1, height: size.height)), with: .color(t.accentFill))
        }
        .frame(height: 18).accessibilityHidden(true)
    }
}
