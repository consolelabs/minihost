import AppKit
import MiniHostCore
import SwiftUI

/// The card Storage of Setup. StorageCard decides every word.
struct StorageCardView: View {
    let card: StorageCard
    let logos: SignCatalog
    /// Opens the sheet of Clean Up. It checks everything again, so it also stands behind Check Again.
    var onClean: () -> Void = {}
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                Text(card.title).font(.system(size: 16, weight: .semibold)).tracking(-0.19).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
                Text(card.text).font(.system(size: 12.5)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            }
            .monospacedDigit().padding(.horizontal, 12).padding(.top, 4).padding(.bottom, 12)
            if let progress = card.progress { looking(progress, t) } else { bar(t) }
            ForEach(card.parts) { (part: StorageCard.Part) in
                RowLine(leading: 0)
                HStack(spacing: 6) {
                    if let mark = part.mark { fill(mark, t).frame(width: 9, height: 9).clipShape(RoundedRectangle(cornerRadius: 3)).accessibilityHidden(true) }
                    Text(part.title).font(.system(size: 12, weight: .semibold)).foregroundStyle(t.ink2).accessibilityAddTraits(.isHeader)
                    Spacer(minLength: 8)
                    Text(part.sum).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink3)
                }
                .padding(.horizontal, 12).padding(.top, 11).padding(.bottom, 2)
                if let step = part.step { next(step, t) }
                ForEach(part.rows) { (row: StorageCard.Row) in
                    if row.id != part.rows.first?.id { RowLine(leading: 68) }
                    line(row, t)
                }
            }
        }
    }

    private func looking(_ part: Double, _ t: MHTheme) -> some View {
        GeometryReader { (space: GeometryProxy) in
            Capsule().fill(t.subtleBG).overlay(alignment: .leading) { Capsule().fill(t.accentFill).frame(width: space.size.width * min(1, part)) }
        }
        .frame(height: 5).padding(.horizontal, 12).padding(.bottom, 12)
        .accessibilityElement().accessibilityLabel("The first look").accessibilityValue("\(Int(part * 100)) percent")
    }

    /// The whole disk. The rows below say the same in words, so VoiceOver skips it.
    private func bar(_ t: MHTheme) -> some View {
        VStack(alignment: .trailing, spacing: 3) {
            GeometryReader { (space: GeometryProxy) in
                let all = card.bar.reduce(0) { $0 + Double($1.bytes) }, wide = space.size.width - 1.5 * Double(max(0, card.bar.count - 1))
                HStack(spacing: 1.5) {
                    ForEach(Array(card.bar.enumerated()), id: \.offset) { _, piece in fill(piece.mark, t).frame(width: max(1, wide * Double(piece.bytes) / max(1, all))) }
                }
            }
            .frame(height: 14).clipShape(RoundedRectangle(cornerRadius: 5))
            Text("Free").font(.system(size: 12)).foregroundStyle(t.ink3)
        }
        .padding(.horizontal, 12).padding(.bottom, 9)
        .accessibilityHidden(true)
    }

    @ViewBuilder
    private func fill(_ mark: StorageCard.Mark, _ t: MHTheme) -> some View {
        switch mark {
        case .again: t.okDot.opacity(0.5)
        case .costly: t.levelBlue.opacity(0.65)
        case .only: t.purple.opacity(0.32)
        case .rest: t.deviceBody
        case .free: t.subtleBG
        case .unread:
            Canvas { (context: inout GraphicsContext, size: CGSize) in
                context.fill(Path(CGRect(origin: .zero, size: size)), with: .color(t.windowBG))
                var lines = Path()
                for x in stride(from: 0, to: size.width + size.height, by: 5.6) {
                    lines.move(to: CGPoint(x: x, y: 0))
                    lines.addLine(to: CGPoint(x: x - size.height, y: size.height))
                }
                context.stroke(lines, with: .color(t.devicePart), lineWidth: 1.5)
            }
            .clipped()
        }
    }

    private func line(_ row: StorageCard.Row, _ t: MHTheme) -> some View {
        HStack(alignment: .top, spacing: 10) {
            StorageSign(sign: row.sign, logos: logos).padding(.vertical, 3).frame(width: 46) // the columns of the closed rows
            VStack(alignment: .leading, spacing: 1) {
                Text(row.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                HStack(spacing: 6) {
                    Text(row.detail).lineLimit(2).fixedSize(horizontal: false, vertical: true)
                    if !row.use.isEmpty {
                        if row.isUsed { Circle().fill(t.accent).frame(width: 7, height: 7).padding(.leading, 6) } else { Text("\u{b7}") }
                        Text(row.use)
                    }
                }
                .font(.system(size: 12)).foregroundStyle(t.ink3)
            }
            Spacer(minLength: 8)
            VStack(alignment: .trailing, spacing: 1) {
                Text(row.value).font(.system(size: 13)).foregroundStyle(t.ink1)
                Text(row.small).font(.system(size: 12)).foregroundStyle(t.ink3)
            }
        }
        .monospacedDigit().lineLimit(1)
        .padding(.horizontal, 12).padding(.top, 8).padding(.bottom, 9)
        .accessibilityElement(children: .ignore).accessibilityLabel(row.spoken)
    }

    private func next(_ step: StorageCard.Step, _ t: MHTheme) -> some View {
        let words = VStack(alignment: .leading, spacing: 2) {
            Text(step.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(t.ink1)
            Text(step.text).font(.system(size: 12.5)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
        }
        return Group {
            if step.paths.isEmpty {
                HStack(spacing: 16) { words; Spacer(minLength: 0); SecondaryActionButton(title: "Check Again", action: onClean) }
            } else {
                VStack(alignment: .leading, spacing: 9) {
                    words
                    HStack(spacing: 8) {
                        SecondaryActionButton(title: "Clean Up\u{2026}", primary: true, action: onClean)
                        SecondaryActionButton(title: "Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting(step.paths.map { URL(fileURLWithPath: $0) }) }
                    }
                }
            }
        }
        .monospacedDigit().padding(.horizontal, 8).padding(.top, 10).padding(.bottom, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.windowBG))
        .padding(4)
    }
}

/// Who made it: a known app has its logo, all others a gray line sign, as in front of a job.
struct StorageSign: View {
    let sign: StorageCard.Sign
    let logos: SignCatalog
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        switch sign {
        case .job: kind(#"<circle cx="8" cy="8" r="5.6"/><path d="M5.6 8.2 7.3 9.9 10.5 6.4"/>"#)
        case .bot: kind(#"<path d="M3 5.5h10v7H3zM8 5.5V3M6 9h.1M10 9h.1"/>"#)
        case .you: kind(#"<path d="M8 8.2a2.7 2.7 0 1 0 0-5.4a2.7 2.7 0 0 0 0 5.4M3.2 13.4c.5-2.4 2.4-3.6 4.8-3.6s4.3 1.2 4.8 3.6"/>"#)
        case .rest: kind(#"<path d="M3.5 8h.1M8 8h.1M12.5 8h.1"/>"#)
        case .unread: kind(#"<path d="M8 1.8a6.2 6.2 0 1 0 0 12.4A6.2 6.2 0 0 0 8 1.8M8 4.6V8l2.4 1.6"/>"#)
        case .app(let name):
            if let logo = logos.sign(of: name), logo.picture != nil { SignTile(sign: logo, size: 28) { EmptyView() } } else { kind(#"<path d="M1.8 3h12.4v10H1.8zM1.8 5.6h12.4"/>"#) }
        }
    }

    private func kind(_ draw: String) -> some View {
        let t = MHTheme(scheme)
        return RoundedRectangle(cornerRadius: 7.5, style: .continuous).fill(t.subtleBG).frame(width: 28, height: 28)
            .overlay { if let line = Signs.line(draw) { Image(nsImage: line).renderingMode(.template).resizable().frame(width: 18, height: 18).foregroundStyle(t.ink2) } }
            .accessibilityHidden(true)
    }
}
