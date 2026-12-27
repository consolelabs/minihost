// Prints the sRGB value of each system colour the native token set uses, light and dark, as JSON.
// Opens no window. `contrast.py --resolve` runs it once plain and once with `-increaseContrast 1`: that argument
// turns Increase Contrast on for this process only. Asking for the high contrast appearance by name does not work,
// macOS hands back the plain one while the setting is off.
import AppKit

let names: [(String, NSColor)] = [
    ("labelColor", .labelColor),
    ("secondaryLabelColor", .secondaryLabelColor),
    ("tertiaryLabelColor", .tertiaryLabelColor),
    ("windowBackgroundColor", .windowBackgroundColor),
    ("controlBackgroundColor", .controlBackgroundColor),
    ("textBackgroundColor", .textBackgroundColor),
    ("underPageBackgroundColor", .underPageBackgroundColor),
    ("separatorColor", .separatorColor),
    ("controlAccentColor", .controlAccentColor),
    ("linkColor", .linkColor),
    ("selectedContentBackgroundColor", .selectedContentBackgroundColor),
    ("alternateSelectedControlTextColor", .alternateSelectedControlTextColor),
    ("unemphasizedSelectedContentBackgroundColor", .unemphasizedSelectedContentBackgroundColor),
    ("quaternarySystemFill", .quaternarySystemFill),
    ("systemGreen", .systemGreen),
    ("systemOrange", .systemOrange),
    ("systemRed", .systemRed),
    ("systemBlue", .systemBlue),
    ("systemPurple", .systemPurple),
]
let increased = NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
var colors: [String: [String: String]] = [:]
for (look, appearance) in [("light", NSAppearance.Name.aqua), ("dark", .darkAqua)] {
    NSAppearance(named: appearance)!.performAsCurrentDrawingAppearance {
        for (name, color) in names {
            let c = color.usingColorSpace(.sRGB)!
            let byte = { (v: CGFloat) in Int((min(max(v, 0), 1) * 255).rounded()) }
            var text = String(format: "#%02X%02X%02X", byte(c.redComponent), byte(c.greenComponent), byte(c.blueComponent))
            if c.alphaComponent < 0.999 { text += String(format: " %.3f", c.alphaComponent) }
            colors[name, default: [:]][increased ? look + "Contrast" : look] = text
        }
    }
}
let data = try JSONSerialization.data(withJSONObject: colors, options: [.sortedKeys])
print(String(data: data, encoding: .utf8)!)
