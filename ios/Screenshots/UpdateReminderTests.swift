import XCTest
@testable import Linker

/// The newer version in Settings and its badge on the Settings tab.
@MainActor
final class UpdateReminderTests: XCTestCase {
    private let suite = "UpdateReminderTests"
    private var defaults: UserDefaults!

    override func setUp() async throws {
        defaults = UserDefaults(suiteName: suite)
        defaults.removePersistentDomain(forName: suite)
    }

    override func tearDown() async throws {
        defaults.removePersistentDomain(forName: suite)
    }

    private func info(_ latest: String? = "v0.9.0", newer: Bool = true, error: String? = nil, reminders: Bool = true, dismissed: String? = nil) -> UpdateInfo {
        UpdateInfo(current: "v0.8.0", latest: latest, newer: newer, errorKind: error, reminders: reminders, dismissed: dismissed)
    }

    /// The app started and Linker reported this, on Lines.
    private func start(_ info: UpdateInfo?, subscriptions: [SubscriptionInfo] = [], tab: AppTab = .lines) -> AppModel {
        let m = AppModel()
        m.useFixture(status: nil, subscriptions: subscriptions, tab: tab, update: info, defaults: defaults)
        return m
    }

    func testTheRowShowsOnlyANewerVersion() {
        XCTAssertNil(UpdateReminder.newer(nil))
        XCTAssertNil(UpdateReminder.newer(info(nil, newer: false)))
        XCTAssertNil(UpdateReminder.newer(info("v0.8.0", newer: false)))
        XCTAssertEqual(UpdateReminder.newer(info()), "v0.9.0")
        // Found by a check the person asked for, with reminders off.
        XCTAssertEqual(UpdateReminder.newer(info(reminders: false)), "v0.9.0")
    }

    func testTheBadgeRespectsTheSettingAndADismissedVersion() {
        XCTAssertEqual(start(nil).settingsBadge, 0)
        XCTAssertEqual(start(info("v0.8.0", newer: false)).settingsBadge, 0)
        XCTAssertEqual(start(info()).settingsBadge, 1)
        XCTAssertEqual(start(info(reminders: false)).settingsBadge, 0)
        XCTAssertEqual(start(info(dismissed: "v0.9.0")).settingsBadge, 0)
        XCTAssertEqual(start(info(dismissed: "v0.8.5")).settingsBadge, 1)
        // With a subscription that needs a look.
        let usage = SubscriptionUsage(used: 0, total: 0, remaining: 0, expire: nil, daysLeft: nil, alert: "expired")
        let sub = SubscriptionInfo(name: "a", url: "https://example.com", nodes: 1, usage: usage)
        XCTAssertEqual(start(info(), subscriptions: [sub]).settingsBadge, 2)
    }

    func testOpeningSettingsClearsTheBadgeUntilTheNextVersion() {
        let m = start(info())
        m.tab = .settings
        XCTAssertEqual(m.settingsBadge, 0)
        m.tab = .home
        XCTAssertEqual(m.settingsBadge, 0)
        XCTAssertEqual(start(info()).settingsBadge, 0, "after a relaunch")
        XCTAssertEqual(start(info("v0.9.1")).settingsBadge, 1, "a newer one still")
        XCTAssertEqual(start(info("v0.9.1"), tab: .settings).settingsBadge, 0, "Settings is open")
    }

    func testWhatTheLastCheckFound() {
        XCTAssertNil(UpdateReminder.result(nil))
        XCTAssertNil(UpdateReminder.result(info(nil, newer: false)), "not checked")
        XCTAssertNil(UpdateReminder.result(info()), "it has its own row")
        XCTAssertEqual(UpdateReminder.result(info("v0.8.0", newer: false)), Words.ui("upd.upToDate"))
        XCTAssertEqual(UpdateReminder.result(info(nil, newer: false, error: "unreachable")), Words.ui("upd.unreachable"))
        XCTAssertEqual(UpdateReminder.result(info(nil, newer: false, error: "rate_limited")), Words.ui("upd.rateLimited"))
        XCTAssertEqual(UpdateReminder.result(info("v0.8.0", newer: false, error: "failed")), Words.ui("upd.checkFailed"))
    }

    /// As the daemon writes it (internal/api UpdateInfo).
    func testDecodes() throws {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        let json = #"{"current":"v0.8.0","latest":"v0.9.0","newer":true,"published":"0001-01-01T00:00:00Z","checked_at":"2026-12-28T00:00:00Z","error_kind":"failed","reminders":true}"#
        let i = try d.decode(UpdateInfo.self, from: Data(json.utf8))
        XCTAssertEqual(i.latest, "v0.9.0")
        XCTAssertEqual(i.errorKind, "failed")
        XCTAssertTrue(i.newer)
        XCTAssertNil(i.dismissed)
    }
}
