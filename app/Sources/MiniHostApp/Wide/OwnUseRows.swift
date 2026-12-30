import MiniHostCore
import SwiftUI

/// What Mini Host itself uses, one line at the end of Settings, Reading & Privacy. The pointer shows how each number was measured.
struct OwnUseRows: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let own = OwnUse(work: store.ownWork, space: store.ownSpace)
        if !own.line.isEmpty {
            Text(own.line).font(.system(size: 12)).monospacedDigit().foregroundStyle(MHTheme(scheme).ink3)
                .fixedSize(horizontal: false, vertical: true).padding(.horizontal, 12)
                .help(own.rows.map { "\($0.title): \($0.value). \($0.text)" }.joined(separator: "\n"))
        }
    }
}
