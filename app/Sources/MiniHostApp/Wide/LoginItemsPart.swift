import MiniHostCore
import SwiftUI

/// What starts at login, and the jobs that nobody manages. A part of the health checks on Maintenance.
struct LoginItemsPart: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let liFindings = (store.loginItemsDoctor?.findings ?? (store.reads.isOld(.doctor, now: store.now) ? nil : store.doctor?.findings) ?? [])
            .filter { $0.name == "login-items" || $0.name.hasPrefix("unmanaged:") || $0.name == "allowlist" }

        VStack(alignment: .leading, spacing: 7) {
            HStack {
                GroupTitle(title: "Login items and unmanaged jobs")
                Spacer()
                if let scan = store.loginItemsDoctor {
                    Text("Last scan \(HumanNaming.dayOrTime(scan.checkedAt, now: store.now))")
                        .font(.system(size: 11.5).monospacedDigit()).foregroundStyle(t.ink3)
                }
                SecondaryActionButton(
                    title: store.isScanningLoginItems ? "Scanning..." : "Scan Login Items",
                    symbol: "magnifyingglass",
                    disabled: store.isScanningLoginItems
                ) {
                    store.scanLoginItems()
                }
            }
            InsetGroupCard {
                if liFindings.isEmpty {
                    Text(store.loginItemsDoctor == nil ? "Not scanned yet. Scan Login Items reads them on this Mac." : "The last scan found nothing to show.")
                        .font(.system(size: 12)).foregroundStyle(t.ink2).padding(14).frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    ForEach(Array(liFindings.enumerated()), id: \.element.id) { idx, f in
                        if idx > 0 { RowLine() }
                        HStack(spacing: 12) {
                            VStack(alignment: .leading, spacing: 1) {
                                Text(f.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                                Text(f.message).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                            }
                            Spacer()
                            let tone: PillTone = f.status == "pass" ? .ok : (f.status == "fail" ? .err : .warn)
                            StatusPill(text: f.status.capitalized, tone: tone)
                        }
                        .padding(.horizontal, 12).padding(.vertical, 7)
                    }
                }
            }
        }
    }
}
