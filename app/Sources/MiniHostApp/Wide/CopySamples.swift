#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import MiniHostCore
import SwiftUI

/// The two pages about a second Mac in Fixtures/states, section `copy`. No command runs and no file is opened.
///   page   make or look. The scene `first` has no sidebar, as on a new Mac
///   made, look, compare   keys that replace the ones in the answers of Fixtures/copy
///   toggled   the part that was pressed after the answer. `isSaving`   the file is on its way
///   refused   what the CLI said in place of an answer, or after the one of `made`
///   hasNoVirtualMac   no lume on this Mac
extension StateFixture {
    @MainActor
    func copyPicture() throws -> AnyView? {
        guard raw["section"] as? String == "copy" else { return nil }
        let isMade = raw["page"] as? String == "make", refused = (raw["refused"] as? String).map { CLIError($0, exitCode: 2) }
        var made = CopyMakePage.Read(), looked = CopyLookPage.Read(file: "/Users/noa/Downloads/Studio-mini.minihost")
        if isMade {
            if let answer: CLICopyMade = try report("made", base: "copy/made.json") { made.take(.success(answer), asked: CopyPart.first) }
            if let refused { made.take(.failure(refused), asked: CopyPart.first) }
            if let part = (raw["toggled"] as? String).flatMap(CopyPart.init) { made.toggle(part) }
            made.isSaving = raw["isSaving"] as? Bool ?? false
        } else if let refused {
            looked.take(.failure(refused))
        } else if let look: CLICopyLook = try report("look", base: "copy/look.json"), let compared: CLICopyCompare = try report("compare", base: "copy/compare.json") {
            looked.take(.success(look))
            looked.take(compared: .success(compared))
        }
        let hasVirtualMac = raw["hasNoVirtualMac"] == nil
        // The picture is the same on each Mac: both apps are there, and lume when the state says so.
        let copy = CopyStore(client: MinihostCLIClient(binaryPath: "/usr/bin/false", configPath: nil, home: "/var/empty"), isThere: { (path: String) in hasVirtualMac || !path.hasSuffix("/lume") })
        copy.draw(isMade ? .make : .look, made, looked)
        if raw["things"] as? String == "first" { return AnyView(CopyPage(copy: copy, place: isMade ? .make : .look).background(PageGround())) }
        let store = try store()
        store.selectedSection = .home
        return AnyView(WideWindow(store: store, things: store.things, copy: copy))
    }
}
#endif
