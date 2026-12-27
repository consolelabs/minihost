#if !SHIPPED // made-up homes and their pictures, not in the app that people install, see build.sh
import MiniHostCore
import SwiftUI

/// The page For AI agents in Fixtures/states, section `agent`. No command runs and no file is read.
///   settings   agent.json, or a text that is no JSON. Without it there is no file yet
///   connection   what `agent connect` said. `asked`   the last line of the log. `error`   why something did not work
///   isConnecting, isCopying, copied   what was pressed. `showsCommand`   the sheet with the command
extension StateFixture {
    @MainActor
    func agentPicture() throws -> AnyView? {
        guard raw["section"] as? String == "agent" else { return nil }
        let agent = AgentStore(client: MinihostCLIClient(binaryPath: "/usr/bin/false", configPath: nil, home: "/var/empty")), showsCommand = raw["showsCommand"] != nil
        agent.draw(try AgentPage.Read(drawn: raw), showsCommand: false)
        let store = try store()
        store.selectedSection = .home
        let window = WideWindow(store: store, things: store.things, agent: agent)
        guard showsCommand else { return AnyView(window) }
        // A sheet of macOS cannot be drawn off screen.
        return AnyView(ZStack {
            window
            Color.black.opacity(0.25)
            AgentCommandSheet(agent: agent).clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous)).shadow(color: .black.opacity(0.32), radius: 22, y: 10)
        })
    }
}
#endif
