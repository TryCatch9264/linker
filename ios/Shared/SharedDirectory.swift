import Foundation

/// Identifiers and the directory the app and its Packet Tunnel share.
enum Shared {
    static let appGroup = "group.dev.linker.ios"
    static let tunnelBundleID = "dev.linker.ios.tunnel"

    /// In the Simulator the core runs in the app with a local proxy on this
    /// port instead of the VPN. The Simulator shares the Mac's network, so
    /// it stays clear of the desktop Linker's 7890.
    static let simulatorProxyPort = 17890

    /// The App Group container: profile, subscriptions, the tunnel config
    /// (tunnel.json) and the control socket (l.sock) live here.
    ///
    /// Without the App Group (an unsigned simulator build) the app uses its
    /// own Application Support folder; the tunnel is not available then.
    static var directory: URL {
        if let url = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup) {
            return url
        }
        let fallback = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("Linker", isDirectory: true)
        try? FileManager.default.createDirectory(at: fallback, withIntermediateDirectories: true)
        return fallback
    }

    /// Makes dir/usage and leaves it out of iCloud and computer backups: the
    /// daemon keeps stats.json there (usageFolder in internal/daemon), which
    /// holds the sites that used data. The mark is on the folder because the
    /// daemon replaces the file each time it saves, which would lose a mark
    /// on the file.
    static func keepOutOfBackups(usageFolder dir: URL) throws {
        var folder = dir.appendingPathComponent("usage", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try folder.setResourceValues(values)
    }

    /// keepOutOfBackups for the shared directory, by whichever process opens
    /// it first: the app or the Packet Tunnel. A failure must not keep
    /// Linker from starting.
    static func keepUsageOutOfBackups() {
        do { try keepOutOfBackups(usageFolder: directory) } catch {
            NSLog("Linker: the data usage folder is not left out of backups: %@", error.localizedDescription)
        }
    }
}
