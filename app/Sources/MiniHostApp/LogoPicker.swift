import AppKit
import MiniHostCore
import SwiftUI
import UniformTypeIdentifiers

/// In the pane of a job: where its logo is known from, and the way to another one.
struct LogoBlock: View {
    @ObservedObject var store: HostStore
    let row: CLIJobRow
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), words = store.logos.logo(of: .job(row)).words
        VStack(alignment: .leading, spacing: 6) {
            Text("Logo").font(.system(size: 11.5, weight: .semibold)).foregroundStyle(t.ink2).accessibilityAddTraits(.isHeader)
            FactLine(name: words.name) {
                VStack(alignment: .trailing, spacing: 1) {
                    Text(words.value).foregroundStyle(t.ink1)
                    if let fact = words.fact { Text(fact).foregroundStyle(t.ink3) }
                }
                .multilineTextAlignment(.trailing).fixedSize(horizontal: false, vertical: true)
            }
            SecondaryActionButton(title: "Change Logo…", isWide: true) { store.logoSearch = "" }
        }
    }
}

/// In the place of that pane, until a logo is picked.
struct LogoPicker: View {
    @ObservedObject var store: HostStore
    let row: CLIJobRow
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme), title = HumanNaming.jobTitle(row.name), found = store.logos.found(row)
        let now = store.logos.logo(of: .job(row)), all = store.logos.pictures(matching: store.logoSearch ?? "")
        VStack(alignment: .leading, spacing: 10) {
            Button { store.logoSearch = nil } label: {
                HStack(spacing: 5) {
                    Image(systemName: "chevron.left").font(.system(size: 10, weight: .semibold)).accessibilityHidden(true)
                    Text(title).font(.system(size: 12.5, weight: .medium)).lineLimit(1)
                }
                .foregroundStyle(t.accentInk).contentShape(Rectangle())
            }
            .buttonStyle(.plain).keyboardShortcut(.cancelAction).accessibilityLabel("Back to \(title)")
            SearchField(text: Binding(get: { store.logoSearch ?? "" }, set: { store.logoSearch = $0 }), prompt: "Search logos", width: nil)
            Button { store.chooseLogo(nil, for: row.id) } label: {
                HStack(spacing: 10) {
                    SignTile(sign: found.sign, size: 22, isFlat: true) { EmptyView() }
                    VStack(alignment: .leading, spacing: 1) {
                        Text("Let Mini Host choose").font(.system(size: 12)).foregroundStyle(t.ink1)
                        Text("Now: \(found.step == .none ? "the kind of work" : found.title)").font(.system(size: 11)).foregroundStyle(t.ink3)
                    }
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 10).padding(.vertical, 8)
                .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.subtleBG)).contentShape(Rectangle())
            }
            .buttonStyle(.plain).accessibilityAddTraits(now.step == .chosen ? [] : .isSelected)
            if all.isEmpty {
                Text("No logo with this name").font(.system(size: 12)).foregroundStyle(t.ink3).frame(maxWidth: .infinity).padding(.vertical, 14)
            } else {
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 4), count: 4), spacing: 4) {
                    ForEach(all, id: \.picture) { one in cell(one.picture, one.title, isPicked: now.sign?.picture == one.picture, t) }
                }
            }
            if let note = store.logoNote { SayLine(text: note, tone: .err) }
            SecondaryActionButton(title: "Choose a picture…", isWide: true) { choosePicture() }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 13, style: .continuous).fill(t.surfaceBG))
    }

    private func cell(_ picture: String, _ title: String, isPicked: Bool, _ t: MHTheme) -> some View {
        Button { store.chooseLogo(picture, for: row.id) } label: {
            VStack(spacing: 4) {
                SignTile(sign: store.logos.sign(ofPicture: picture), size: 36) { EmptyView() }
                Text(title).font(.system(size: 10)).foregroundStyle(t.ink2).lineLimit(1)
            }
            .frame(maxWidth: .infinity).padding(.vertical, 6)
            .background { if isPicked { RoundedRectangle(cornerRadius: 9, style: .continuous).fill(t.subtleBG) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).help(title).accessibilityLabel(title).accessibilityAddTraits(isPicked ? .isSelected : [])
    }

    private func choosePicture() {
        let panel = NSOpenPanel(), id = row.id
        panel.allowedContentTypes = [.png, .jpeg, .icns]
        panel.message = "A PNG, JPEG or ICNS picture of up to 1 MB"
        panel.begin { answer in
            guard answer == .OK, let file = panel.url else { return }
            MainActor.assumeIsolated { store.addLogo(file, for: id) }
        }
    }
}
