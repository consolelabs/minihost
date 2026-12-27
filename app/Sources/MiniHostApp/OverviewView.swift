import MiniHostCore
import SwiftUI

struct OverviewView: View {
    @ObservedObject var store: HostStore
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let t = MHTheme(scheme)
        let nodes = store.nodeJobs, menu = store.overviewMenu(nodes)
        let st = nodes.showsMini ? store.status : nil
        let failingJobs = nodes.rows.filter(\.isProblem)
        let needsYou = store.needsYou(nodes), health = nodes.hasOthers ? nodes.health : menu.health
        let highDisk = needsYou.steps.compactMap(\.disk).first
        let badDiskStatus = st?.disks.first { !$0.ok }
        let failed = FailedJobList(nodes.groups, namesNodes: nodes.hasOthers, book: store.issues, stories: store.stories, now: store.now)
        let network = nodes.showsMini ? store.networkSummary.issues : []
        let first = OverviewVerdict.of(menu, nodes: nodes, needsYou: needsYou, network: network, badDisk: badDiskStatus), lead = first.lead, isHanded = first.look == .handed
        let items = buildActionItems(failed: failed, needsYou: needsYou, network: network, onMini: nodes.hasOthers ? "Mini. " : "")
        let own = !store.onlyLooks || nodes.other != nil ? nil : st.map { OnlyLooks.verdict($0, isWrong: badDiskStatus != nil || !network.isEmpty || needsYou.count > 0, now: store.now) }
        let verdict = t.colors(first.look == .attention ? .warn : first.look == .healthy ? .ok : .muted)

        SnapshotScroll {
            VStack(alignment: .leading, spacing: 16) {
                PageLineView(store: store)
                // A node has its own row here, so only what is wrong with the whole answer stands above.
                ForEach(nodes.answerLines) { NodeLineView(store: store, line: $0) }
                InsetGroupCard {
                    HStack(spacing: 12) {
                        ZStack {
                            RoundedRectangle(cornerRadius: 9, style: .continuous)
                                .fill(verdict.soft)
                            Image(systemName: isHanded ? "paperplane" : first.look == .attention ? "exclamationmark.triangle" : first.look == .gap ? "questionmark.circle" : "checkmark.circle")
                                .font(.system(size: 16, weight: .semibold))
                                .foregroundStyle(verdict.ink)
                        }
                        .frame(width: 34, height: 34)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(own?.title ?? first.title)
                                .font(.system(size: 14.5, weight: .semibold))
                                .foregroundStyle(t.ink1)
                            Text(own?.text ?? nodes.other.map { nodes.overviewText($0, now: store.now) } ?? (nodes.hasColumn && st != nil ? "On the Mini: " : "") + verdictDetail(st: st, failingCount: menu.health.failed, withAgent: menu.health.withAgent, highDisk: highDisk))
                                .font(.system(size: 12))
                                .foregroundStyle(t.ink2)
                                .lineLimit(2)
                        }
                        Spacer(minLength: 10)
                        if failed.moreTitle != nil {
                            SecondaryActionButton(title: "Open Jobs", primary: true) { store.showFailedJobs() }
                        } else if let first = failingJobs.first {
                            SecondaryActionButton(title: "Inspect Failure", primary: true) {
                                store.jumpToJob(first.id)
                            }
                        } else if let lead {
                            SecondaryActionButton(title: lead.button, primary: true) { open(lead.section) }
                        } else if isHanded {
                            SecondaryActionButton(title: "Open Jobs", primary: true) { store.selectedSection = .jobs }
                        } else if !needsYou.scripts.isEmpty {
                            SecondaryActionButton(title: "Review Script", primary: true) {
                                store.selectedSection = .needsYou
                            }
                        } else if !needsYou.refused.isEmpty {
                            SecondaryActionButton(title: "Review") { store.selectedSection = .needsYou }
                        } else if let other = nodes.other {
                            if other.access != .liveness { SecondaryActionButton(title: "Open Jobs") { store.selectedSection = .jobs } }
                        } else if !store.onlyLooks {
                            SecondaryActionButton(title: "View Setup", primary: false) {
                                store.selectedSection = .setup
                            }
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 14)
                }

                if !items.isEmpty {
                    VStack(alignment: .leading, spacing: 7) {
                        GroupTitle(title: "Needs your action")
                        InsetGroupCard {
                            let hasSigns = items.contains { $0.sign != nil }
                            ForEach(Array(items.enumerated()), id: \.offset) { idx, item in
                                if idx > 0 { RowLine(leading: hasSigns ? 44 : 12) }
                                actionRow(item, hasSigns: hasSigns, t: t)
                            }
                        }
                    }
                }

                issueGroup("With the agent", failed.handed, t)
                issueGroup("Fixed, for one day", failed.fixed, t)

                if nodes.hasColumn { NodeRowsCard(store: store, nodes: nodes) }

                // It is no part of the number, so it stands apart from the list.
                if let plan = planItem(nodes.showsMini ? store.plan?.steps ?? [] : [], onMini: nodes.hasOthers ? "Mini, " : "") {
                    VStack(alignment: .leading, spacing: 7) {
                        GroupTitle(title: "Setup")
                        InsetGroupCard { actionRow(plan, hasSigns: false, t: t) }
                    }
                }

                if nodes.other?.access != .liveness { VStack(alignment: .leading, spacing: 7) {
                    GroupTitle(title: nodes.hasColumn ? "Health, all machines" : "Health")
                    InsetGroupCard { if own != nil { ownHealth(t) } else {
                        healthRow(
                            title: "Systems and jobs",
                            detail: systemsLine(nodes, health),
                            pillText: nodes.okText,
                            tone: nodes.isNotSetUp ? .muted : !health.isHealthy && !health.isFromBefore ? .warn : health.isAllOK ? .ok : .muted,
                            t: t, first: true, sign: .jobs
                        )
                        if nodes.showsMini { healthRow(
                            title: "Host checks and app signatures",
                            detail: nodes.hasColumn && st?.checks.isRead == true && st?.checks.failures.isEmpty == true ? "Mini only" : checkSummaryLine(st),
                            pillText: st?.checksText ?? "Not read",
                            tone: st?.checks.isRead != true ? .muted : (st?.checks.failures.isEmpty ?? true) ? .ok : .warn,
                            t: t, first: false, sign: .checks
                        ) }
                        // With all nodes the row of the Mini has its load.
                        if nodes.showsMini, !nodes.hasColumn {
                        healthRow(
                            title: "Load and memory",
                            detail: metricsLine(st?.metrics),
                            chipText: "\(st?.coreCount ?? 14) cores",
                            t: t
                        )
                        let names = TailnetRow(st)
                        healthRow(
                            title: names.title,
                            detail: names.detail,
                            pillText: names.word,
                            tone: names.isUp ? .ok : names.needsLook ? .warn : .muted,
                            t: t, first: false, sign: .network, logo: store.logos.logo(of: .title("Tailscale")).sign
                        )
                        }
                    } }
                } }
            }
            .pageEdges()
        }
    }

    /// The signs of Health, in the colours that the groups of Home have.
    private enum HealthSign {
        case jobs, checks, disk, network, load
        var symbol: String {
            switch self {
            case .jobs: return AppSection.jobs.symbolName
            case .checks: return "checkmark.shield.fill"
            case .disk: return "internaldrive.fill"
            case .network: return AppSection.network.symbolName
            case .load: return "gauge.with.dots.needle.50percent"
            }
        }
        var hue: AppSection {
            switch self {
            case .jobs: return .jobs
            case .checks, .disk: return .overview
            case .network: return .network
            case .load: return .setup
            }
        }
        static func of(_ row: OnlyLooks.Row) -> HealthSign { row.title == "Jobs" ? .jobs : row.title == "Disk" ? .disk : .network }
    }

    /// Jobs, disk and network of a Mac without settings, as on board FirstOverview.
    @ViewBuilder
    private func ownHealth(_ t: MHTheme) -> some View {
        let rows = OnlyLooks.health(store.reads)
        ForEach(rows) { row in
            healthRow(title: row.title, detail: row.detail, pillText: row.word, tone: row.tone == .ok ? .ok : row.tone == .warn ? .warn : .muted, t: t, first: row.id == rows.first?.id, sign: .of(row))
        }
        healthRow(title: "Load and memory", detail: metricsLine(store.status?.metrics), chipText: "\(store.status?.coreCount ?? 0) cores", t: t)
    }

    /// Of what is on Setup, only a disk stands in a list here. The plan has its own row.
    private func open(_ section: AppSection) { if section == .setup { store.openSetup(.storage) } else { store.selectedSection = section } }

    private struct ActionItem {
        let title: String
        let subtitle: String
        let pill: String?
        let tone: PillTone
        let button: String
        var sign: SignCatalog.Sign?
        let action: () -> Void
    }

    @ViewBuilder
    private func issueGroup(_ title: String, _ lines: [IssueLine], _ t: MHTheme) -> some View {
        if !lines.isEmpty {
            VStack(alignment: .leading, spacing: 7) {
                GroupTitle(title: title)
                InsetGroupCard {
                    ForEach(Array(lines.enumerated()), id: \.element.id) { idx, line in
                        if idx > 0 { RowLine(leading: 44) }
                        actionRow(issueItem(line), hasSigns: true, t: t)
                    }
                }
            }
        }
    }

    private func issueItem(_ line: IssueLine) -> ActionItem {
        ActionItem(title: line.title, subtitle: line.subtitle, pill: line.word, tone: line.state.tone, button: "Inspect", sign: sign(ofJob: line.id, line.name)) { store.jumpToJob(line.id) }
    }

    /// As on the page Jobs.
    private func sign(ofJob id: String, _ name: String) -> SignCatalog.Sign? {
        guard let row = store.nodeJobs.rows.first(where: { $0.id == id }) else { return store.logos.logo(of: .title(name)).sign }
        return store.logos.logo(of: .job(row)).sign
    }

    private func buildActionItems(
        failed: FailedJobList,
        needsYou: NeedsYouList,
        network: [NetworkIssue],
        onMini: String
    ) -> [ActionItem] {
        var out: [ActionItem] = []
        for f in failed.shown {
            out.append(issueItem(f))
        }
        if let title = failed.moreTitle {
            out.append(ActionItem(title: title, subtitle: failed.moreDetail ?? "", pill: nil, tone: .err, button: "Show in Jobs") { store.showFailedJobs() })
        }
        for issue in network {
            out.append(ActionItem(title: issue.title, subtitle: onMini + issue.text, pill: nil, tone: .warn, button: "Show") { show(issue.id, .network) })
        }
        for item in needsYou.items {
            let (title, subtitle, pill, button, section): (String, String, String, String, AppSection)
            if case .refused = item.kind {
                (title, subtitle, pill, button, section) = (item.title, item.subtitle, "Refused", "Review", .needsYou)
            } else if case .script = item.kind {
                (title, subtitle, pill, button, section) = (item.title, onMini + item.subtitle, "Password", "Review", .needsYou)
            } else if let disk = item.disk {
                (title, subtitle, pill, button, section) = (item.title, onMini + item.subtitle, disk.levelText, store.onlyLooks ? "Show" : "Storage", .setup)
            } else if item.kind == .prepared {
                (title, subtitle, pill, button, section) = (item.title, onMini + item.subtitle, "Needs you", "Review", .needsYou)
            } else {
                (title, subtitle, pill, button, section) = (item.title, onMini + item.subtitle, "Manual", "Review", .needsYou)
            }
            out.append(ActionItem(title: title, subtitle: subtitle, pill: pill, tone: .warn, button: button, sign: item.signName.flatMap { store.logos.logo(of: .title($0)).sign }) { section == .needsYou ? show(item.id, section) : open(section) })
        }
        return out
    }

    /// Opens the page with the row chosen.
    private func show(_ id: String, _ section: AppSection) { (store.selectedSection, store.chosenRow) = (section, id) }

    private func planItem(_ steps: [CLIPlanStep], onMini: String) -> ActionItem? {
        let runnable = steps.filter { $0.privilege != "human_gate" }
        return runnable.first.map { first in
            ActionItem(
                title: "\(runnable.count) plan step\(runnable.count == 1 ? "" : "s") pending",
                subtitle: onMini + first.summary,
                pill: "Plan", tone: .info, button: "Review",
                action: { store.openSetup(.plan) }
            )
        }
    }

    /// `hasSigns`: a row of the group has a sign, so the text of each row starts at one edge.
    private func actionRow(_ item: ActionItem, hasSigns: Bool, t: MHTheme) -> some View {
        HStack(spacing: 12) {
            HStack(spacing: 10) {
                if hasSigns { SignTile(sign: item.sign, size: 22, isFlat: true) { Color.clear.frame(width: 22, height: 22) } }
                VStack(alignment: .leading, spacing: 2) {
                    Text(item.title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(item.subtitle).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(1)
                }
            }
            Spacer(minLength: 10)
            if let pill = item.pill { StatusPill(text: pill, tone: item.tone) }
            SecondaryActionButton(title: item.button, minWidth: 68, action: item.action)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
    }

    private func healthRow(title: String, detail: String, pillText: String, tone: PillTone, t: MHTheme, first: Bool, sign: HealthSign, logo: SignCatalog.Sign? = nil) -> some View {
        VStack(spacing: 0) {
            if !first { RowLine(leading: 44) }
            HStack(spacing: 10) {
                SignTile(sign: logo, size: 22, isFlat: true) { SquircleIcon(symbol: sign.symbol, colors: t.sectionGradient(sign.hue)) }
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(detail).font(.system(size: 11.5)).foregroundStyle(t.ink3).lineLimit(1)
                }
                Spacer(minLength: 10)
                StatusPill(text: pillText, tone: tone)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
        }
    }

    private func healthRow(title: String, detail: String, chipText: String, t: MHTheme) -> some View {
        VStack(spacing: 0) {
            RowLine(leading: 44)
            HStack(spacing: 10) {
                SquircleIcon(symbol: HealthSign.load.symbol, colors: t.sectionGradient(HealthSign.load.hue))
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.system(size: 13)).foregroundStyle(t.ink1)
                    Text(detail).font(.system(size: 11.5).monospacedDigit()).foregroundStyle(t.ink3).lineLimit(1)
                }
                Spacer(minLength: 10)
                CountChip(text: chipText)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
        }
    }

    private func verdictDetail(st: CLIStatusSnapshot?, failingCount: Int, withAgent: Int, highDisk: CLITopologyDisk?) -> String {
        guard let st else { return store.tracks[.status]?.error == nil ? "Reading the Mini..." : "The Mini was not read." }
        var parts: [String] = []
        let pass = st.checks.passes.count
        let fail = st.checks.failures.count
        parts.append(!st.hasChecks ? "The host checks are not set up." : !st.checks.isRead ? "The host checks were not read." : fail == 0 ? "All \(pass) host checks pass." : "\(fail) check\(fail == 1 ? "" : "s") failed (\(pass) pass).")
        // The title counts more than one already.
        if failingCount == 1 { parts.append("1 job exited non-zero.") }
        if withAgent > 0 { parts.append("\(JobHealth.jobs(withAgent)) \(withAgent == 1 ? "is" : "are") with the agent.") }
        if let d = highDisk { parts.append(d.levelSentence) }
        return parts.joined(separator: " ")
    }

    private func systemsLine(_ nodes: NodeJobs, _ health: JobHealth) -> String {
        if nodes.isNotSetUp { return "No system is named for this Mac" }
        return "\(nodes.groups.filter { JobHealth($0).isHealthy && JobHealth($0).old == 0 }.count) of \(nodes.groups.count) systems healthy\(health.old > 0 ? ", \(nodes.groups.filter { JobHealth($0).old > 0 }.count) with old rows" : "")\(health.withAgent > 0 ? ", \(health.withAgent) with the agent" : "")"
    }

    private func checkSummaryLine(_ status: CLIStatusSnapshot?) -> String {
        guard let status else { return "Waiting for checks" }
        if !status.hasChecks { return "Services, endpoints, and app signatures" }
        let checks = status.checks
        if !checks.isRead { return "The host checks did not answer" }
        if let first = checks.failures.first {
            return "First failure: \(first)"
        }
        return "Services, endpoints, and app signatures passing"
    }

    private func metricsLine(_ m: CLISystemMetrics?) -> String {
        guard let m else { return "--" }
        return String(format: "Load %.2f / %.2f / %.2f, swap %.1f of %.1f GB",
                      m.load1, m.load5, m.load15, m.swapUsedMB / 1024.0, m.swapTotalMB / 1024.0)
    }
}
