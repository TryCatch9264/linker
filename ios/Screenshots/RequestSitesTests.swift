import XCTest
@testable import Linker

/// Requests by site: what the page sums, from the requests as the API
/// gives them.
final class RequestSitesTests: XCTestCase {
    func testGroupsBySiteAndLine() {
        let sites = RequestSite.group(Fixtures.requests)
        XCTAssertEqual(sites.map(\.site).prefix(3), ["googlevideo.com", "youtube.com", "ytimg.com"])
        // Two hosts of one site, one direct and one through a line.
        let youtube = sites.first { $0.site == "youtube.com" }
        XCTAssertEqual(youtube?.requests, 2)
        XCTAssertEqual(youtube?.active, 1)
        XCTAssertEqual(youtube?.bytes, 82000 + 48_200_000 + 3000 + 1_500_000)
        XCTAssertEqual(youtube?.lines, [.init(name: "🇺🇸 Los Angeles 01", bytes: 48_282_000), .init(name: "DIRECT", bytes: 1_503_000)])
        // An address has no site: one row.
        XCTAssertEqual(sites.first { $0.site.isEmpty }?.requests, 1)
        // Nothing is lost.
        XCTAssertEqual(sites.reduce(0) { $0 + $1.requests }, Fixtures.requests.count)
        XCTAssertEqual(sites.reduce(0) { $0 + $1.bytes }, Fixtures.requests.reduce(0) { $0 + $1.upload + $1.download })
    }

    /// The daemon's data usage, which holds sites, stays out of the phone's
    /// backups, also after the daemon replaced the file.
    func testUsageFolderIsLeftOutOfBackups() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        for _ in 0 ..< 2 { // each start does it again
            try LinkerClient.keepOutOfBackups(usageFolder: dir)
            let folder = dir.appendingPathComponent("usage", isDirectory: true)
            try Data("{}".utf8).write(to: folder.appendingPathComponent("stats.json"), options: .atomic)
            XCTAssertEqual(try URL(fileURLWithPath: folder.path).resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup, true)
        }
    }

    func testLineSharesOnlyWhenThereIsAChoice() {
        XCTAssertEqual(lineShares([.init(name: "REJECT", bytes: 0)], names: nil), Words.ui("sites.r.reject"))
        XCTAssertEqual(lineShares([.init(name: "DIRECT", bytes: 2048), .init(name: "REJECT", bytes: 0)], names: nil), Words.ui("req.viaDirect"))
        XCTAssertEqual(lineShares([.init(name: "n1", bytes: 4096), .init(name: "DIRECT", bytes: 2048)], names: ["n1": "Tokyo 01"]),
                       "Tokyo 01 (\(formatBytes(4096))) · \(Words.ui("req.viaDirect")) (\(formatBytes(2048)))")
    }
}
