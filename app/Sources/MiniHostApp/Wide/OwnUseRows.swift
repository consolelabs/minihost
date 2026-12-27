import MiniHostCore
import SwiftUI

/// "Mini Host itself", first on Settings. It is not there while nothing was read.
struct OwnUseRows: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), own = OwnUse(work: store.ownWork, space: store.ownSpace)
        if !own.rows.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                GroupTitle(title: OwnUse.title)
                InsetGroupCard {
                    ForEach(Array(own.rows.enumerated()), id: \.offset) { (at: Int, row: OwnUse.Row) in
                        if at > 0 { RowLine().padding(.leading, 14) }
                        SettingRow(title: row.title, text: row.text) {
                            Text(row.value).font(.system(size: 12)).monospacedDigit().foregroundStyle(t.ink1).fixedSize()
                        }
                        .accessibilityElement(children: .combine)
                    }
                }
            }
        }
    }
}
