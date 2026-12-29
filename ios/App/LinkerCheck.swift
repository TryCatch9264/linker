import Foundation

/// POST /v1/diagnostics/speedcheck: is Linker what makes the network feel
/// slow? The tunnel measures it, so "bypass" goes past Linker.
struct LinkerCheck: Decodable, Equatable {
    /// One site, reached past Linker and as an app reaches it.
    struct Target: Decodable, Equatable {
        struct Time: Decodable, Equatable {
            var connectMs: Int?
            var totalMs: Int?
            var error: String?
        }

        /// The line the rules chose, or DIRECT.
        var outbound: String?
        var bypass: Time?
        var through: Time?
        var addedMs: Int?
    }

    struct DNS: Decodable, Equatable {
        struct Time: Decodable, Equatable {
            var ms: Int?
            var error: String?
        }

        var linker: Time?
    }

    struct Line: Decodable, Equatable {
        var name: String?
        var probes: Int?
        var ok: Int?
        var medianMs: Int?
        var error: String?
    }

    struct Memory: Decodable, Equatable {
        var goTotal: Int64?
        var limitBytes: Int64?
    }

    /// ok, linker, line, network, unknown
    var verdict: String
    /// The verdict with a detail, such as "line.loss".
    var reasonCode: String?
    var targets: [Target]?
    var dns: DNS?
    var line: Line?
    var memory: Memory?

    /// The verdict in one sentence, and what to do next when there is
    /// something: for the whole reason code when it has words of its own,
    /// else for the verdict.
    var words: (says: String, next: String?) {
        for code in [reasonCode ?? "", verdict] {
            if let says = Words.text("phone.check.v.\(code)") {
                return (says, Words.text("phone.check.next.\(code)"))
            }
        }
        // A verdict this app does not know.
        return (Words.ui("phone.check.v.unknown"), nil)
    }

    /// What Linker itself adds: from sites sent direct. Through a line, the
    /// difference is the line's distance.
    var addedMs: Int? {
        let ms = (targets ?? []).filter { $0.outbound == "DIRECT" }.compactMap(\.addedMs).sorted()
        return ms.isEmpty ? nil : max(0, ms[ms.count / 2])
    }

    /// A measured number under the verdict.
    struct Row: Equatable {
        var title: String
        /// Which line, for the line's row.
        var name: String?
        var value: String
        var detail: String?
    }

    /// What was measured; what was not has no row.
    func rows(bytes: (Int64) -> String) -> [Row] {
        var out: [Row] = []
        if let ms = addedMs { out.append(Row(title: "phone.check.added", value: "\(ms) ms")) }
        if let d = dns?.linker { out.append(Row(title: "phone.check.dns", value: Self.value(d.ms, d.error))) }
        let past = (targets ?? []).compactMap(\.bypass)
        if !past.isEmpty {
            // The nearest site: the others are far away for everyone.
            let ms = past.filter { ($0.error ?? "").isEmpty }.compactMap(\.connectMs).min()
            out.append(Row(title: "net.local", value: Self.value(ms, nil)))
        }
        if let l = line {
            let n = l.probes ?? 0, ok = l.ok ?? 0
            let detail = n > 0 ? Words.ui("phone.check.lost", ["lost": String(n - ok), "n": String(n)]) : nil
            out.append(Row(title: "net.line", name: l.name, value: Self.value(ok > 0 ? l.medianMs : nil, nil), detail: detail))
        }
        if let m = memory, let used = m.goTotal, used > 0 {
            let limit = m.limitBytes ?? 0
            let value = limit > 0 ? Words.ui("phone.check.of", ["used": bytes(used), "limit": bytes(limit)]) : bytes(used)
            out.append(Row(title: "phone.check.memory", value: value))
        }
        return out
    }

    private static func value(_ ms: Int?, _ error: String?) -> String {
        guard let ms, (error ?? "").isEmpty else { return Words.ui("net.noReply") }
        return "\(ms) ms"
    }
}
