import MiniHostCore
import SwiftUI

/// One line over the Jobs list with every run of the day. Without a strip the first read has not ended.
struct TodayStripView: View {
    let strip: DayStrip?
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
                Canvas { context, size in draw(strip, in: context, width: size.width, t: t) }.frame(height: 49)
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
