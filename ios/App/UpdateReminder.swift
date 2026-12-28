import Foundation

/// When the app says that a newer Linker is out. Linker compares the
/// versions (GET /v1/update, `newer`); TestFlight installs them.
enum UpdateReminder {
    /// UserDefaults key: the newer version Settings has shown.
    static let key = "linker.update.seen"

    /// Opens the TestFlight app, and its App Store page when the phone does
    /// not have it.
    static let testFlight = URL(string: "itms-beta://")!
    static let testFlightStore = URL(string: "https://apps.apple.com/app/testflight/id899247664")!

    /// The newer version there is, for the row in Settings.
    static func newer(_ info: UpdateInfo?) -> String? {
        guard let info, info.newer, let v = info.latest, !v.isEmpty else { return nil }
        return v
    }

    /// The Settings tab's badge: a newer version Settings has not shown yet,
    /// unless reminders are off or the person dismissed that version.
    static func unseen(_ info: UpdateInfo?, seen: String?) -> Bool {
        guard let info, info.reminders, let v = newer(info) else { return false }
        return v != seen && v != info.dismissed
    }

    /// What the last check found, as Settings > About says it; nil when
    /// there is nothing to say (not checked, or the newer version has its
    /// own row).
    static func result(_ info: UpdateInfo?) -> String? {
        guard let info else { return nil }
        switch info.errorKind {
        case "unreachable": return Words.ui("upd.unreachable")
        case "rate_limited": return Words.ui("upd.rateLimited")
        case .some: return Words.ui("upd.checkFailed")
        case nil: break
        }
        guard newer(info) == nil, !(info.latest ?? "").isEmpty else { return nil }
        return Words.ui("upd.upToDate")
    }
}
