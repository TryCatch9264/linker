import Foundation

/// POST /v1/linkercheck: is Linker what makes the network feel slow? The
/// tunnel measures it, so "direct" goes past Linker.
struct LinkerCheck: Decodable, Equatable {
    struct Probe: Decodable, Equatable {
        var samples: Int?
        var lost: Int?
        var avgMs: Int?
        var jitterMs: Int?
    }

    struct Memory: Decodable, Equatable {
        var used: Int64?
        var limit: Int64?
    }

    /// ok, linker, line, network, offline, off
    var verdict: String
    var node: String?
    var direct: Probe?
    var line: Probe?
    /// What Linker adds to a new connection.
    var addedMs: Int?
    var dnsMs: Int?
    var dnsFailed: Bool?
    var memory: Memory?

    /// The verdict in one sentence, and what to do next when there is
    /// something: keys of Words.
    var words: (says: String, next: String?) {
        switch verdict {
        case "ok", "off": return ("phone.check.\(verdict)", nil)
        case "linker", "line", "network", "offline": return ("phone.check.\(verdict)", "phone.check.\(verdict).next")
        // A verdict this app does not know.
        default: return ("phone.check.unknown", nil)
        }
    }

    /// A measured number under the verdict.
    struct Row: Equatable {
        var title: String
        /// Which line, for the line's row.
        var name: String?
        var value: String
        /// Jitter and loss.
        var detail: String?
    }

    /// What was measured; what was not has no row.
    func rows(bytes: (Int64) -> String) -> [Row] {
        var out: [Row] = []
        if let ms = addedMs { out.append(Row(title: "phone.check.added", value: "\(ms) ms")) }
        if dnsFailed == true {
            out.append(Row(title: "phone.check.dns", value: Words.ui("net.noReply")))
        } else if let ms = dnsMs {
            out.append(Row(title: "phone.check.dns", value: "\(ms) ms"))
        }
        if let p = direct { out.append(row("net.local", nil, p)) }
        if let p = line { out.append(row("net.line", node, p)) }
        if let m = memory, let used = m.used, used > 0 {
            let limit = m.limit ?? 0
            let value = limit > 0 ? Words.ui("phone.check.of", ["used": bytes(used), "limit": bytes(limit)]) : bytes(used)
            out.append(Row(title: "phone.check.memory", value: value))
        }
        return out
    }

    private func row(_ title: String, _ name: String?, _ p: Probe) -> Row {
        let n = p.samples ?? 0, lost = p.lost ?? 0
        guard n > lost else { return Row(title: title, name: name, value: Words.ui("net.noReply")) }
        let detail = Words.ui("net.detail", ["j": String(p.jitterMs ?? 0), "lost": String(lost), "n": String(n)])
        return Row(title: title, name: name, value: "\(p.avgMs ?? 0) ms", detail: detail)
    }
}
