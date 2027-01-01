import MiniHostCore
import SwiftUI

/// Seven days of the network, as on the board WideReportFirstWeek, or a month as on WideReportMonth. A day without a sample is a dashed frame.
struct ReportChart: View {
    let chart: UseReport.Chart
    let isOld: Bool
    @Environment(\.colorScheme) private var scheme
    private static let height: CGFloat = 96, side = CGFloat(UseReport.Chart.axis)

    var body: some View {
        let t = MHTheme(scheme), isMonth = chart.days.count > UseReport.Chart.week
        ZStack(alignment: .top) {
            ForEach(Array(chart.marks.enumerated()), id: \.offset) { (index: Int, mark: String) in
                HStack(spacing: 6) {
                    Text(mark).font(.system(size: 11.5)).monospacedDigit().foregroundStyle(t.ink3).frame(width: Self.side - 6, alignment: .trailing)
                    Rectangle().fill(t.hairline).frame(height: 0.5)
                }
                .frame(height: 16).offset(y: CGFloat(index) * Self.height / 2 - 8)
            }
            HStack(spacing: 0) {
                ForEach(Array(chart.days.enumerated()), id: \.offset) { (_: Int, day: UseReport.Chart.Day) in
                    VStack(spacing: 6) {
                        bars(day, isMonth, t).frame(height: Self.height, alignment: .bottom)
                        // The date of a month is wider than its bars, and takes no place from the next one.
                        Text(day.name).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize().frame(width: isMonth ? 19 : nil, height: 14)
                    }
                    .frame(maxWidth: .infinity).contentShape(Rectangle()).help(day.words)
                }
            }
            .padding(.leading, CGFloat(chart.start)).opacity(isOld ? 0.45 : 1)
        }
        .padding(EdgeInsets(top: 34, leading: 0, bottom: 10, trailing: 18))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(chart.words)
    }

    @ViewBuilder
    private func bars(_ day: UseReport.Chart.Day, _ isMonth: Bool, _ t: MHTheme) -> some View {
        if day.into == nil, day.out == nil {
            RoundedRectangle(cornerRadius: isMonth ? 2 : 4).strokeBorder(t.devicePart, style: StrokeStyle(lineWidth: isMonth ? 1 : 1.5, dash: [3, isMonth ? 3 : 5])).frame(width: isMonth ? 19 : 57)
        } else {
            HStack(alignment: .bottom, spacing: isMonth ? 1 : 4) {
                bar(day.into, isMonth, t.accent)
                bar(day.out, isMonth, day.isOdd ? t.warnDot : t.accent.opacity(0.5))
            }
        }
    }

    /// Something that was used is never drawn as nothing.
    private func bar(_ part: Double?, _ isMonth: Bool, _ color: Color) -> some View {
        RoundedRectangle(cornerRadius: isMonth ? 2 : 3).fill(color).frame(width: isMonth ? 9 : 26, height: part.map { $0 > 0 ? max(2, Self.height * $0) : 0 } ?? 0)
    }
}

struct ReportChartLegend: View {
    let hasOdd: Bool
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        let t = MHTheme(scheme)
        HStack(spacing: 16) {
            ForEach([("In", t.accent), ("Out", t.accent.opacity(0.5))] + (hasOdd ? [("Out, unusual", t.warnDot)] : []), id: \.0) { (name: String, color: Color) in
                HStack(spacing: 6) {
                    RoundedRectangle(cornerRadius: 3).fill(color).frame(width: 8, height: 8)
                    Text(name).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                }
            }
        }
        .accessibilityHidden(true)
    }
}
