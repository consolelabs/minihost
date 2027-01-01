import AppKit
import MiniHostCore
import SwiftUI

/// Where the sheet Add Machine is. Each step changes nothing on another machine: only the command in Terminal does.
struct AddMachineFlow: Equatable {
    enum Step: Equatable { case choose, asking, command, checking, connected(CLIAdded.Machine?), trouble(AddMachine.Trouble, isAsk: Bool) }
    var step = Step.choose
    var way = AddMachine.Way.home
    /// The way that the person did not pick stays a suggestion.
    var isPicked = false
    var candidate: String?
    var host = "", user = NSUserName(), name = ""
    /// Empty until the machine says it. Many answer only that they have SSH.
    var kind = ""
    var script: String?

    init() {}
    init(for machine: MyMachine, home: ThingsHome) {
        (name, candidate, isPicked) = (machine.name, machine.id, true)
        if let reach = AddMachine.reach(machine.id, home: home) { (way, host) = reach } else { way = .ssh }
        if machine.sign == .vps { kind = "linux" }
    }

    var target: String { AddMachine.target(user: user.trimmingCharacters(in: .whitespaces), host: host.trimmingCharacters(in: .whitespaces)) }
    var canGoOn: Bool { !host.isEmpty && AddMachine.isPlain(target) }
    var shownName: String { name.isEmpty ? host : name }
}

struct AddMachineSheet: View {
    @ObservedObject var store: HostStore
    @ObservedObject var apps: AppsStore
    @State private var isCopied = false
    @Environment(\.colorScheme) private var scheme
    @Environment(\.isSnapshotMode) private var isSnapshot

    private var flow: AddMachineFlow { apps.adding ?? AddMachineFlow() }
    private func change(_ act: (inout AddMachineFlow) -> Void) { if var next = apps.adding { act(&next); apps.adding = next } }
    private func close() { apps.adding = nil }

    var body: some View {
        let t = MHTheme(scheme)
        VStack(alignment: .leading, spacing: 14) {
            switch flow.step {
            case .choose: choose(t)
            case .asking: waiting("Asking \(flow.shownName) what it is", "Nothing is read yet. This takes up to 10 seconds.", t)
            case .command: command(t)
            case .checking: waiting("Checking \(flow.shownName)", "Mini Host reads it once with the new key, and tries that the key can do no more.", t)
            case .connected(let machine): connected(machine, t)
            case .trouble(let trouble, let isAsk): troubled(trouble, isAsk, t)
            }
        }
        .padding(20).frame(width: 480).background(t.windowBG)
    }

    private func head(_ title: String, _ text: String, _ t: MHTheme) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.system(size: 15, weight: .semibold)).foregroundStyle(t.ink1).fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
            Text(text).font(.system(size: 12)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true)
        }
    }

    // MARK: - how to reach it

    private func choose(_ t: MHTheme) -> some View {
        let machines = store.machines
        let ways = AddMachine.Way.allCases.map { way in (way: way, found: AddMachine.candidates(way, machines, home: store.things.home)) }
        let way = flow.isPicked ? flow.way : ways.first { $0.way == .tailscale && !$0.found.isEmpty }?.way ?? ways.first { !$0.found.isEmpty }?.way ?? .ssh
        let found = ways.first { $0.way == way }?.found ?? []
        return Group {
            head("Add a machine", "Mini Host will only look. It cannot change that machine.", t)
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: "How does this Mac reach it?")
                InsetGroupCard {
                    ForEach(ways, id: \.way) { (one: (way: AddMachine.Way, found: [AddMachine.Candidate])) in
                        if one.way != .home { RowLine(leading: 62) }
                        pick(one.way == way, one.way.title, wayText(one.way, one.found.count), symbol: one.way.symbolName, t) {
                            change { ($0.way, $0.isPicked, $0.candidate, $0.host, $0.name) = (one.way, true, nil, "", "") }
                        }
                    }
                }
            }
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: "Which machine?")
                if way == .ssh || found.isEmpty {
                    InsetGroupCard {
                        field("Address", "server.example or 192.0.2.10", Binding(get: { flow.host }, set: { (text: String) in change { ($0.host, $0.way, $0.isPicked) = (text, way, true) } }), t)
                        RowLine()
                        field("Name", "How you call it", Binding(get: { flow.name }, set: { (text: String) in change { $0.name = text } }), t)
                    }
                } else {
                    InsetGroupCard {
                        ForEach(found) { (one: AddMachine.Candidate) in
                            if one.id != found.first?.id { RowLine(leading: 62) }
                            machine(one, isOn: flow.candidate == one.id, t) { change { ($0.candidate, $0.host, $0.name, $0.way, $0.isPicked) = (one.id, one.host, one.name, way, true); if one.sign == .vps { $0.kind = "linux" } } }
                        }
                    }
                }
                InsetGroupCard { field("You are there", "The name you sign in with", Binding(get: { flow.user }, set: { (text: String) in change { $0.user = text } }), t) }
            }
            foot {
                SecondaryActionButton(title: "Cancel", key: .cancelAction, action: close)
                SecondaryActionButton(title: "Continue", primary: true, disabled: !flow.canGoOn, key: .defaultAction, action: ask)
            }
        }
    }

    private func wayText(_ way: AddMachine.Way, _ count: Int) -> String {
        let found = count == 0 ? "" : ". \(count) found"
        switch way {
        case .home: return "For machines at home. Nothing to install\(found)"
        case .tailscale: return count == 0 ? "Works from anywhere, when both are on your tailnet" : "Works from anywhere\(found)"
        case .ssh: return "For a server with its own address"
        }
    }

    private func pick(_ isOn: Bool, _ title: String, _ text: String, symbol: String, _ t: MHTheme, press: @escaping () -> Void) -> some View {
        Button(action: press) {
            HStack(spacing: 12) {
                Circle().strokeBorder(isOn ? t.accentFill : t.ink4, lineWidth: isOn ? 5 : 1.5).frame(width: 16, height: 16)
                Image(systemName: symbol).font(.system(size: 13)).foregroundStyle(t.ink2).frame(width: 22)
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(1)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 12).frame(height: 46).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityAddTraits(isOn ? .isSelected : [])
    }

    private func machine(_ one: AddMachine.Candidate, isOn: Bool, _ t: MHTheme, press: @escaping () -> Void) -> some View {
        Button(action: press) {
            HStack(spacing: 12) {
                DeviceView(one.sign, fit: 36, 26).frame(width: 38, height: 30).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text(one.name).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(one.detail).font(.system(size: 11.5)).foregroundStyle(t.ink3)
                }
                .lineLimit(1)
                Spacer(minLength: 8)
                if isOn { Image(systemName: "checkmark").font(.system(size: 12, weight: .semibold)).foregroundStyle(t.accent) }
            }
            .padding(.horizontal, 12).frame(height: 46).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityAddTraits(isOn ? .isSelected : [])
    }

    private func field(_ title: String, _ prompt: String, _ text: Binding<String>, _ t: MHTheme) -> some View {
        HStack(spacing: 12) {
            Text(title).font(.system(size: 13)).foregroundStyle(t.ink1).frame(width: 96, alignment: .leading)
            if isSnapshot { Text(text.wrappedValue.isEmpty ? prompt : text.wrappedValue).font(.system(size: 13)).foregroundStyle(text.wrappedValue.isEmpty ? t.ink4 : t.ink1) } else {
                TextField(prompt, text: text).textFieldStyle(.plain).font(.system(size: 13)).autocorrectionDisabled().accessibilityLabel(title)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12).frame(height: 38)
    }

    // MARK: - the command

    private var line: String { AddMachine.command(flow.target, name: flow.name, helper: isSnapshot ? nil : store.client.binaryPath) }

    private func box(_ text: String) -> some View {
        Text(text).font(.system(size: 12, design: .monospaced)).foregroundStyle(Color.white.opacity(0.92)).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 12).padding(.vertical, 10).frame(maxWidth: .infinity, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(MHTheme.hex(0x0D1117)))
    }

    private func command(_ t: MHTheme) -> some View {
        Group {
            head("Let this Mac read \(flow.shownName)", "Run this once in Terminal on this Mac. It adds a key there that can only look.", t)
            box(line)
            if let script = flow.script {
                VStack(alignment: .leading, spacing: 7) {
                    GroupTitle(title: flow.kind.isEmpty ? "Both scripts, for a Mac and for Linux. It takes the one that fits" : "The whole script")
                    ScrollView { Text(script).font(.system(size: 10.5, design: .monospaced)).foregroundStyle(t.ink2).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading).padding(10) }
                        .frame(height: 210).background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(t.cardBG))
                }
            } else {
                VStack(alignment: .leading, spacing: 7) {
                    GroupTitle(title: "What it does")
                    InsetGroupCard {
                        ForEach(Array(AddMachine.steps.enumerated()), id: \.offset) { (at: Int, step: (symbol: String, title: String, text: String)) in
                            if at > 0 { RowLine(leading: 46) }
                            HStack(alignment: .top, spacing: 12) {
                                Image(systemName: step.symbol).font(.system(size: 13)).foregroundStyle(t.ink2).frame(width: 22, height: 18).accessibilityHidden(true)
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(step.title).font(.system(size: 12.5)).foregroundStyle(t.ink1)
                                    Text(step.text).font(.system(size: 11.5)).foregroundStyle(t.ink3).fixedSize(horizontal: false, vertical: true)
                                }
                                Spacer(minLength: 0)
                            }
                            .padding(.horizontal, 12).padding(.vertical, 8)
                        }
                    }
                }
            }
            foot(lead: SecondaryActionButton(title: flow.script == nil ? "See the Script" : "Hide the Script", action: seeScript)) {
                SecondaryActionButton(title: "Cancel", key: .cancelAction, action: close)
                SecondaryActionButton(title: isCopied ? "Copied" : "Copy Command", action: copy)
                SecondaryActionButton(title: "Check Now", primary: true, action: check)
            }
        }
    }

    // MARK: - what came of it

    private func waiting(_ title: String, _ text: String, _ t: MHTheme) -> some View {
        Group {
            Text(title).font(.system(size: 15, weight: .semibold)).foregroundStyle(t.ink1).accessibilityAddTraits(.isHeader)
            HStack(spacing: 10) {
                if isSnapshot { Image(systemName: "progress.indicator").foregroundStyle(t.ink3) } else { ProgressView().controlSize(.small) }
                Text(text).font(.system(size: 12.5)).foregroundStyle(t.ink2).fixedSize(horizontal: false, vertical: true)
            }
            .padding(.vertical, 8)
            foot { SecondaryActionButton(title: "Cancel", key: .cancelAction, action: close) }
        }
    }

    private func connected(_ machine: CLIAdded.Machine?, _ t: MHTheme) -> some View {
        let found = AddMachine.found(machine)
        return Group {
            head("\(flow.shownName) is connected", "Read only. Checked just now", t)
            InsetGroupCard {
                good("The key only looks", "It was refused when it tried to do more", t)
                if !found.isEmpty { RowLine(leading: 46); good(found.prefix(1).uppercased() + found.dropFirst(), "What it said about itself", t) }
            }
            foot { SecondaryActionButton(title: "Done", primary: true, key: .defaultAction) { done(machine) } }
        }
    }

    private func good(_ title: String, _ text: String, _ t: MHTheme) -> some View {
        HStack(spacing: 12) {
            Image(systemName: "checkmark.circle.fill").font(.system(size: 18)).foregroundStyle(t.okDot).frame(width: 22).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                Text(text).font(.system(size: 11.5)).foregroundStyle(t.ink3)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
    }

    private func troubled(_ trouble: AddMachine.Trouble, _ isAsk: Bool, _ t: MHTheme) -> some View {
        Group {
            head(trouble.title, trouble.text, t)
            if trouble.showsCommand { box(line) }
            foot(lead: flow.candidate == nil ? nil : SecondaryActionButton(title: "Only Watch Up or Down", action: onlyWatch)) {
                if isAsk { SecondaryActionButton(title: "Back") { change { $0.step = .choose } } } else { SecondaryActionButton(title: "Cancel", key: .cancelAction, action: close) }
                if trouble.showsCommand { SecondaryActionButton(title: isCopied ? "Copied" : "Copy Command", action: copy) }
                SecondaryActionButton(title: isAsk ? "Try Again" : "Check Again", primary: true, action: isAsk ? ask : check)
            }
        }
    }

    private func foot(lead: SecondaryActionButton? = nil, @ViewBuilder _ buttons: () -> some View) -> some View {
        HStack(spacing: 8) { lead; Spacer(minLength: 0); buttons() }.padding(.top, 4)
    }

    // MARK: - steps

    private func ask() {
        let asked = flow
        change { $0.step = .asking }
        Task {
            // The name of the person says nothing to who only asks what it is.
            let answer = await apps.ask(asked.host.split(separator: "@").last.map(String.init) ?? asked.host)
            guard flow.step == .asking, flow.host == asked.host else { return }
            change { (flow: inout AddMachineFlow) in
                switch answer {
                case .success(let said):
                    if let kind = said.kind, !kind.isEmpty { flow.kind = kind }
                    flow.step = AddMachine.trouble(said, name: flow.shownName).map { .trouble($0, isAsk: true) } ?? .command
                case .failure(let error): flow.step = .trouble(.init(title: "Mini Host could not ask", text: error.message, showsCommand: false), isAsk: true)
                }
            }
        }
    }

    private func check() {
        let asked = flow
        change { $0.step = .checking }
        Task {
            let answer = await apps.check(asked.target)
            guard flow.step == .checking, flow.target == asked.target else { return }
            var next: AddMachineFlow.Step
            switch answer {
            case .success(let said):
                if let trouble = AddMachine.trouble(said, name: asked.shownName) { next = .trouble(trouble, isAsk: false) } else { next = .connected(await apps.machine(said.id)) }
            case .failure(let error): next = .trouble(.init(title: "Mini Host could not check", text: error.message, showsCommand: true), isAsk: false)
            }
            guard flow.step == .checking, flow.target == asked.target else { return }
            change { $0.step = next }
        }
    }

    private func copy() {
        store.copyCommand(line, says: nil)
        isCopied = true
    }

    private func seeScript() {
        if flow.script != nil { return change { $0.script = nil } }
        let kind = flow.kind
        Task {
            let kinds = kind.isEmpty ? ["mac", "linux"] : [kind]
            var texts: [String] = []
            for one in kinds { texts.append(await apps.script(one)) }
            let text = texts.joined(separator: "\n\n\n")
            change { $0.script = text }
        }
    }

    /// It is the person's, and nothing reads its inside.
    private func onlyWatch() {
        if let id = flow.candidate { store.things.tell { (told: inout ThingsTold) in _ = HomeAct.mine.tell(id, &told) } }
        close()
    }

    private func done(_ machine: CLIAdded.Machine?) {
        close()
        guard let machine, let shown = store.machines.mine.first(where: { $0.source == .added(machine.id) }) else { return }
        store.openMachine(shown.id)
    }
}
