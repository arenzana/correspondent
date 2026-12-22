import CryptoKit
import Foundation
import Testing
import UserNotifications
@testable import CorrespondentKit

/// The relay's opening vectors, as wilco-push swift/VerifyVectors.swift reads them.
private struct VectorFile: Decodable {
    let info: String
    let vectors: [Vector]
}

private struct Vector: Decodable {
    let name: String
    let valid: Bool
    let sk: String
    let pk: String
    let kid: String
    let envelope: PushRelay.Envelope
    let plaintext: String?
}

private func vectors() throws -> VectorFile {
    let url = try #require(Bundle.module.url(forResource: "v1", withExtension: "json"))
    return try JSONDecoder().decode(VectorFile.self, from: Data(contentsOf: url))
}

/// Keys in memory instead of the Keychain.
private final class MemoryStorage: PushKeyStorage, @unchecked Sendable {
    private let lock = NSLock()
    private var items: [String: Data] = [:]
    func read(_ account: String) -> Data? { lock.withLock { items[account] } }
    func write(_ data: Data, account: String) { lock.withLock { items[account] = data } }
    func delete(_ account: String) { _ = lock.withLock { items.removeValue(forKey: account) } }
    var accounts: Set<String> { lock.withLock { Set(items.keys) } }
}

@Suite struct PushRelayTests {
    @Test func opensTheValidVectorsAndRefusesTheRest() throws {
        let file = try vectors()
        #expect(file.info == "wilco-push v1")
        var opened = 0, refused = 0
        for v in file.vectors {
            let sk = try Curve25519.KeyAgreement.PrivateKey(rawRepresentation: try #require(Data(base64Encoded: v.sk)))
            #expect(PushRelay.publicKeyString(sk) == v.pk, "\(v.name)")
            #expect(PushRelay.keyID(sk.publicKey) == v.kid, "\(v.name)")
            if v.valid {
                let pt = try PushRelay.open(v.envelope, with: sk)
                #expect(String(decoding: pt, as: UTF8.self) == (v.plaintext ?? ""), "\(v.name)")
                opened += 1
            } else {
                #expect(throws: (any Error).self, "\(v.name): \(v.envelope)") { try PushRelay.open(v.envelope, with: sk) }
                refused += 1
            }
        }
        #expect(opened > 0 && refused > 0)
    }

    @Test func decodesThePayload() throws {
        let json = #"{"kind":"article","server":"https://rss.example.org","sent_at":1766234567,"title":"Field Notes","body":"The patience of a news desk","entry":"1797936443000667","feed":12,"thread":"feed-12","extra":{"x":1}}"#
        let p = try JSONDecoder().decode(PushRelay.Payload.self, from: Data(json.utf8))
        #expect(p.kind == "article" && p.server == "https://rss.example.org" && p.sentAt == 1766234567)
        #expect(p.title == "Field Notes" && p.body == "The patience of a news desk")
        #expect(p.entry == "1797936443000667" && p.feed == 12 && p.thread == "feed-12")
        let sent = Date(timeIntervalSince1970: 1766234567)
        #expect(p.isFresh(now: sent.addingTimeInterval(6 * 86400)))
        #expect(!p.isFresh(now: sent.addingTimeInterval(7 * 86400 + 1)))
        #expect(!p.isFresh(now: sent.addingTimeInterval(-7200)))

        let several = try JSONDecoder().decode(PushRelay.Payload.self, from: Data(#"{"kind":"articles","server":"https://rss.example.org","sent_at":1,"title":"Field Notes","body":"3 new articles","feed":12}"#.utf8))
        #expect(several.entry == nil && several.thread == nil)
    }

    /// A push as the relay sends it, sealed to `key`.
    private func push(_ payload: String, to key: Curve25519.KeyAgreement.PrivateKey) throws -> [AnyHashable: Any] {
        let env = try PushRelay.seal(Data(payload.utf8), to: key.publicKey)
        let wp = try JSONSerialization.jsonObject(with: JSONEncoder().encode(env))
        return ["aps": ["alert": ["title": "Correspondent", "body": "New articles in your feeds"], "mutable-content": 1], "wp": wp]
    }

    @Test func opensAPushIntoTheNotification() throws {
        let keys = PushKeys(storage: MemoryStorage(), defaultsSuite: "push-tests-\(UUID().uuidString)")
        keys.setServer(URL(string: "https://RSS.example.org")!)
        let now = Date()
        let info = try push(#"{"kind":"article","server":"https://rss.example.org","sent_at":\#(Int(now.timeIntervalSince1970)),"title":"Field Notes","body":"News","entry":"42","feed":12,"thread":"feed-12"}"#,
                            to: keys.current(now: now))
        guard case .opened(let p) = keys.examine(info, now: now) else { Issue.record("didn't open"); return }

        let content = UNMutableNotificationContent()
        content.title = "Correspondent"
        content.body = "New articles in your feeds"
        content.userInfo = info
        PushRelay.fill(content, with: p)
        #expect(content.title == "Field Notes" && content.body == "News" && content.threadIdentifier == "feed-12")
        #expect(content.userInfo["entry"] as? String == "42")
        #expect((content.userInfo["feed"] as? NSNumber)?.int64Value == 12)
        #expect(content.userInfo["wp"] == nil)
    }

    @Test func refusesOtherServersOldPushesAndUnknownKeys() throws {
        let keys = PushKeys(storage: MemoryStorage(), defaultsSuite: "push-tests-\(UUID().uuidString)")
        let now = Date()
        let fresh = Int(now.timeIntervalSince1970)
        let mine = keys.current(now: now)
        let body = #"{"kind":"test","server":"https://rss.example.org","sent_at":\#(fresh),"title":"T"}"#
        #expect(keys.examine(try push(body, to: mine), now: now) == .failed("other-server")) // signed out
        keys.setServer(URL(string: "https://rss.example.org")!)
        #expect(keys.examine(try push(body, to: mine), now: now) != .failed("other-server"))
        #expect(keys.examine(try push(#"{"kind":"test","server":"https://evil.example.org","sent_at":\#(fresh)}"#, to: mine), now: now) == .failed("other-server"))
        #expect(keys.examine(try push(#"{"kind":"test","server":"https://rss.example.org","sent_at":\#(fresh - 8 * 86400)}"#, to: mine), now: now) == .failed("stale"))
        #expect(keys.examine(try push(body, to: Curve25519.KeyAgreement.PrivateKey()), now: now) == .failed("unknown-key"))
        #expect(keys.examine(["aps": [:]], now: now) == .failed("no-wp"))
    }

    @Test func rotatesAndKeepsThePreviousKeyAWeek() throws {
        let storage = MemoryStorage()
        let keys = PushKeys(storage: storage, defaultsSuite: "push-tests-\(UUID().uuidString)")
        let t0 = Date(timeIntervalSince1970: 1_766_000_000)
        let first = keys.current(now: t0)
        #expect(keys.current(now: t0).rawRepresentation == first.rawRepresentation) // kept until rotated
        let firstID = PushRelay.keyID(first.publicKey)
        #expect(keys.currentID == firstID && firstID.count == 16)

        let second = keys.rotate(now: t0.addingTimeInterval(60))
        let third = keys.rotate(now: t0.addingTimeInterval(120))
        #expect(keys.currentID == PushRelay.keyID(third.publicKey))
        #expect(keys.privateKey(id: firstID) != nil && keys.privateKey(id: PushRelay.keyID(second.publicKey)) != nil)

        _ = keys.current(now: t0.addingTimeInterval(7 * 86400 + 121))
        #expect(keys.privateKey(id: firstID) == nil && keys.privateKey(id: PushRelay.keyID(second.publicKey)) == nil)
        #expect(keys.current(now: t0.addingTimeInterval(7 * 86400 + 121)).rawRepresentation == third.rawRepresentation)
        #expect(storage.accounts == [PushRelay.keyID(third.publicKey)])
    }

    @Test func comparesServersByHost() {
        #expect(PushRelay.sameHost("https://rss.example.org", "https://RSS.example.org/"))
        #expect(PushRelay.sameHost("https://rss.example.org:8443", "http://rss.example.org"))
        #expect(!PushRelay.sameHost("https://rss.example.org", "https://example.org"))
        #expect(!PushRelay.sameHost("", "https://example.org"))
    }
}

// In ClientTests, which runs one at a time: FakeServer's routes are shared.
extension ClientTests {
    @Test func readsThePushSupportAndRegistersTheKey() async throws {
        FakeServer.routes = [
            "GET /api/v1/push": (200, #"{"web":true,"apple":true,"relay":true}"#),
            "POST /api/v1/push/apple": (204, ""),
        ]
        FakeServer.seen = []
        let c = Client(server: server, token: "t", session: FakeServer.session())
        #expect(await c.pushSupport() == Client.PushSupport(apple: true, relay: true))
        #expect(await c.appleNotificationsAvailable())
        try await c.registerDevice("abcd", environment: "sandbox", publicKey: "a2V5", bundleId: "org.arenzana.correspondent")
        let req = try #require(FakeServer.seen.last)
        let body = try JSONSerialization.jsonObject(with: req.httpBody ?? Data()) as? [String: String]
        #expect(body == ["token": "abcd", "environment": "sandbox", "publicKey": "a2V5", "bundleId": "org.arenzana.correspondent"])

        FakeServer.routes["GET /api/v1/push"] = (200, #"{"apple":true}"#)
        #expect(await c.pushSupport() == Client.PushSupport(apple: true, relay: false))
    }
}
