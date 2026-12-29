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
        for v in ["ok", "linker", "line", "network", "unknown"] {
            XCTAssertEqual(try decode(#"{"verdict":"\#(v)"}"#).words.says, Words.ui("phone.check.v.\(v)"))
        }
        // A detail with words of its own, one without, and a new verdict.
        XCTAssertEqual(try decode(#"{"verdict":"network","reason_code":"network.offline"}"#).words.says, Words.ui("phone.check.v.network.offline"))
        XCTAssertEqual(try decode(#"{"verdict":"line","reason_code":"line.loss"}"#).words.next, Words.ui("phone.check.next.line"))
        XCTAssertEqual(try decode(#"{"verdict":"later"}"#).words.says, Words.ui("phone.check.v.unknown"))
    }

    func testRows() throws {
        let c = try decode(#"""
        {"verdict":"line","targets":[
          {"host":"a","outbound":"DIRECT","bypass":{"connect_ms":14,"total_ms":40},"through":{"total_ms":43},"added_ms":3},
          {"host":"b","outbound":"HK 01","bypass":{"error":"timeout"},"through":{"total_ms":400},"added_ms":300}],
         "dns":{"linker":{"ms":24,"fake_ip":false},"system":{"ms":9}},
         "line":{"group":"Proxy","name":"HK 01","probes":10,"ok":8,"loss":0.2,"median_ms":78},
         "memory":{"go_total":31,"limit_bytes":45,"near_limit":false}}
        """#)
        let rows = c.rows { "\($0) MB" }
        XCTAssertEqual(rows.map(\.title), ["phone.check.added", "phone.check.dns", "net.local", "net.line", "phone.check.memory"])
        XCTAssertEqual(rows.map(\.value), ["3 ms", "24 ms", "14 ms", "78 ms", Words.ui("phone.check.of", ["used": "31 MB", "limit": "45 MB"])])
        XCTAssertEqual(rows[3].name, "HK 01")
        XCTAssertEqual(rows[3].detail, Words.ui("phone.check.lost", ["lost": "2", "n": "10"]))
    }

    func testNoReply() throws {
        let c = try decode(#"{"verdict":"network","targets":[{"outbound":"HK 01","bypass":{"error":"timeout"},"added_ms":5}],"line":{"probes":10,"ok":0}}"#)
        let rows = c.rows { _ in "" }
        XCTAssertEqual(rows.map(\.title), ["net.local", "net.line"])
        XCTAssertEqual(rows.map(\.value), [Words.ui("net.noReply"), Words.ui("net.noReply")])
    }
}
