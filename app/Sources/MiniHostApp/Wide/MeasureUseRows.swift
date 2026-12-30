import MiniHostCore
import SwiftUI

/// The switch "Measure use for Activity" in Settings. When it is off, what was stored can be deleted.
struct MeasureUseRows: View {
    @ObservedObject var things: ThingsStore
    let set: (Bool) -> Void
    @State private var note = ""
    @State private var asks = false
    @State private var isDeleting = false
    var body: some View {
        let isOn = things.home.sampling.isOn
        SettingRow(title: MeasuredUse.title, text: MeasuredUse.text) {
            Switch(label: MeasuredUse.title, isOn: isOn, isOff: isDeleting) { (isOn: Bool) in note = ""; set(isOn) }
        }
        if !isOn {
            RowLine().padding(.leading, 14)
            SettingRow(title: "Nothing is measured now", text: note.isEmpty ? "What is stored stays until you delete it." : note) {
                SecondaryActionButton(title: MeasuredUse.button, disabled: isDeleting) { asks = true }
            }
            .alert(MeasuredUse.question, isPresented: $asks) {
                Button(MeasuredUse.yes, role: .destructive) { delete() }
                Button("Cancel", role: .cancel) {}
            } message: { Text(MeasuredUse.warning) }
        }
    }

    private func delete() {
        isDeleting = true
        Task {
            note = await things.deleteMeasuredUse()?.message ?? "The measured use is deleted."
            isDeleting = false
        }
    }
}
