#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import AppKit
import MiniHostCore
import SwiftUI

@MainActor
enum OffscreenSnapshotRenderer {
    private static let checkLog = [
        "07:34:42 checked 14 albums", "07:34:45 2 photos with no date", "07:34:46 [err] 3 files are missing", "07:34:47 stage ended rc=1",
    ]
    static let sampleLogs = ["stage:com.noa.backup/photo-check": checkLog]

    /// Every state in Fixtures/states, in light and dark.
    static func runStates(outDir: String, fixtureDir: String) -> Int32 {
        NSApplication.shared.setActivationPolicy(.prohibited)
        do {
            try FileManager.default.createDirectory(atPath: outDir, withIntermediateDirectories: true)
            for state in try StateFixture.all(in: URL(fileURLWithPath: fixtureDir)) {
                for (mode, scheme) in [("light", ColorScheme.light), ("dark", .dark)] {
                    let path = "\(outDir)/\(state.name)-\(mode).png"
                    Look.shared.draw(state.style)
                    if let wide = try state.firstOrMenu() { try render(wide.view, size: wide.size, scheme: scheme, to: path); continue }
                    if let copy = try state.copyPicture() ?? state.agentPicture() { try render(copy.environment(\.snapshotScroll, state.scroll), size: CGSize(width: 1060, height: 720), scheme: scheme, to: path); continue }
                    if state.isSettings { try render(SettingsWindow(store: state.store()), size: CGSize(width: 760, height: 560), scheme: scheme, to: path); continue }
                    let store = try state.reportsStore(in: fixtureDir) ?? state.store()
                    if store.applyFlow.isOpen {
                        try render(sheetOverlay(store: store, scheme: scheme) { ApplyConfirmSheetView(store: store) }, size: CGSize(width: 1060, height: 720), scheme: scheme, to: path)
                    } else if store.cleanUp.isOpen {
                        try render(sheetOverlay(store: store, scheme: scheme) { CleanUpSheetView(store: store) }, size: CGSize(width: 1060, height: 720), scheme: scheme, to: path)
                    } else if let run = store.pendingJobRun {
                        try render(sheetOverlay(store: store, scheme: scheme) { JobRunConfirmSheetView(presentation: run, onCancel: {}, onConfirm: {}) }, size: CGSize(width: 1060, height: 720), scheme: scheme, to: path)
                    } else if store.apps.adding != nil {
                        try render(sheetOverlay(store: store, scheme: scheme) { AddMachineSheet(store: store, apps: store.apps) }, size: CGSize(width: 1060, height: 720), scheme: scheme, to: path)
                    } else if store.rollbackFlow.isOpen {
                        try render(sheetOverlay(store: store, scheme: scheme) { RollbackConfirmSheetView(store: store) }, size: CGSize(width: 1060, height: 720), scheme: scheme, to: path)
                    } else {
                        try render(MainWindowView(store: store).environment(\.snapshotScroll, state.scroll), size: state.size, scheme: scheme, to: path)
                    }
                }
            }
            return 0
        } catch {
            fputs("OffscreenSnapshotRenderer error: \(error)\n", stderr)
            return 1
        }
    }

    private static func sheetOverlay<S: View>(store: HostStore, scheme: ColorScheme, @ViewBuilder sheet: () -> S) -> some View {
        ZStack {
            MainWindowView(store: store)
                .frame(width: 1060, height: 720)
            Color.black.opacity(scheme == .dark ? 0.45 : 0.25)
            sheet()
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(Color.primary.opacity(0.16), lineWidth: 0.75))
                .compositingGroup().shadow(color: .black.opacity(0.32), radius: 22, y: 10)
        }
        .frame(width: 1060, height: 720)
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
    }

    private static func render<V: View>(_ view: V, size: CGSize, scheme: ColorScheme, to path: String) throws {
        let wrapped = view
            .frame(width: size.width, height: size.height)
            .environment(\.colorScheme, scheme)
            .environment(\.isSnapshotMode, true)
        let renderer = ImageRenderer(content: wrapped)
        renderer.scale = 2.0
        guard let cgImage = renderer.cgImage else {
            throw NSError(domain: "MiniHostSnapshot", code: 1, userInfo: [NSLocalizedDescriptionKey: "ImageRenderer returned nil for \(path)"])
        }
        let rep = NSBitmapImageRep(cgImage: cgImage)
        guard let png = rep.representation(using: .png, properties: [:]) else {
            throw NSError(domain: "MiniHostSnapshot", code: 2, userInfo: [NSLocalizedDescriptionKey: "PNG encoding failed for \(path)"])
        }
        try png.write(to: URL(fileURLWithPath: path))
        print("rendered \(path) (\(cgImage.width)x\(cgImage.height))")
    }
}
#endif
