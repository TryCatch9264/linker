import XCTest
@testable import Linker

/// "Is Linker slowing me down?": every answer has its words, and only what
/// was measured is shown.
final class LinkerCheckTests: XCTestCase {
    private func decode(_ json: String) throws -> LinkerCheck {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        return try d.decode(LinkerCheck.self, from: Data(json.utf8))
    }

    func testWords() throws {
        for v in ["ok", "linker", "line", "network", "offline", "off", "later"] {
            let w = try decode(#"{"verdict":"\#(v)"}"#).words
            XCTAssertNotEqual(Words.ui(w.says), w.says, v)
            if let next = w.next { XCTAssertNotEqual(Words.ui(next), next, v) }
        }
    }

    func testRows() throws {
        let c = try decode(#"""
        {"verdict":"line","node":"HK 01","direct":{"samples":10,"lost":0,"avg_ms":14,"jitter_ms":2},
         "line":{"samples":6,"lost":6},"added_ms":3,"dns_ms":24,"memory":{"used":31,"limit":50}}
        """#)
        let rows = c.rows { "\($0) MB" }
        XCTAssertEqual(rows.map(\.title), ["phone.check.added", "phone.check.dns", "net.local", "net.line", "phone.check.memory"])
        XCTAssertEqual(rows.map(\.value), ["3 ms", "24 ms", "14 ms", Words.ui("net.noReply"), Words.ui("phone.check.of", ["used": "31 MB", "limit": "50 MB"])])
        XCTAssertEqual(rows[3].name, "HK 01")
        XCTAssertNil(rows[3].detail)
    }

    func testOffShowsOnlyTheNetwork() throws {
        let c = try decode(#"{"verdict":"off","direct":{"samples":10,"lost":1,"avg_ms":14}}"#)
        XCTAssertEqual(c.rows { _ in "" }.map(\.title), ["net.local"])
    }
}
