import CryptoKit
import Foundation
import Security
import UserNotifications

// End-to-end encrypted notifications through the push relay
// (docs/PUSH-RELAY.md; the protocol is ~/dev/wilco-push docs/SPEC.md v1).
// Used by the app (the device key it registers) and by its Notification
// Service Extension (opening what arrives).

/// HPKE base mode: DHKEM(X25519, HKDF-SHA256), HKDF-SHA256,
/// ChaCha20-Poly1305, info "wilco-push v1", aad = the key id.
public enum PushRelay {
    static let info = Data("wilco-push v1".utf8)
    static let suite = HPKE.Ciphersuite(kem: .Curve25519_HKDF_SHA256, kdf: .HKDF_SHA256, aead: .chaChaPoly)
    /// Older than this, a payload is a replay and shows nothing of its own.
    public static let maxAge: TimeInterval = 7 * 86400

    /// The `wp` object of a push.
    public struct Envelope: Codable, Sendable, Equatable {
        public let v: Int
        public let k: String
        public let e: String
        public let c: String

        public init(v: Int, k: String, e: String, c: String) {
            self.v = v
            self.k = k
            self.e = e
            self.c = c
        }
    }

    public enum Failure: Error, Equatable { case version, unknownKey, malformed }

    /// Lowercase hex of the first 8 bytes of SHA-256(raw public key).
    public static func keyID(_ publicKey: Curve25519.KeyAgreement.PublicKey) -> String {
        SHA256.hash(data: publicKey.rawRepresentation).prefix(8).map { String(format: "%02x", $0) }.joined()
    }

    /// Standard base64 of the 32 raw public key bytes, as registered.
    public static func publicKeyString(_ key: Curve25519.KeyAgreement.PrivateKey) -> String {
        key.publicKey.rawRepresentation.base64EncodedString()
    }

    public static func open(_ env: Envelope, with key: Curve25519.KeyAgreement.PrivateKey) throws -> Data {
        guard env.v == 1 else { throw Failure.version }
        let kid = keyID(key.publicKey)
        guard env.k == kid else { throw Failure.unknownKey }
        guard let enc = Data(base64Encoded: env.e), enc.count == 32,
              let ct = Data(base64Encoded: env.c), ct.count >= 16 else { throw Failure.malformed }
        var recipient = try HPKE.Recipient(privateKey: key, ciphersuite: suite, info: info, encapsulatedKey: enc)
        return try recipient.open(ct, authenticating: Data(kid.utf8))
    }

    /// What a server does; here for tests.
    public static func seal(_ plaintext: Data, to publicKey: Curve25519.KeyAgreement.PublicKey) throws -> Envelope {
        var sender = try HPKE.Sender(recipientKey: publicKey, ciphersuite: suite, info: info)
        let kid = keyID(publicKey)
        let ct = try sender.seal(plaintext, authenticating: Data(kid.utf8))
        return Envelope(v: 1, k: kid, e: sender.encapsulatedKey.base64EncodedString(), c: ct.base64EncodedString())
    }

    /// The plaintext, Correspondent v1. Unknown fields are ignored.
    public struct Payload: Decodable, Sendable, Equatable {
        public var kind: String
        public var server: String
        public var sentAt: Int64
        public var title: String?
        public var body: String?
        public var entry: String?
        public var feed: Int64?
        public var thread: String?

        enum CodingKeys: String, CodingKey {
            case kind, server, title, body, entry, feed, thread
            case sentAt = "sent_at"
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            kind = try c.decode(String.self, forKey: .kind)
            server = try c.decode(String.self, forKey: .server)
            sentAt = try c.decode(Int64.self, forKey: .sentAt)
            title = try c.decodeIfPresent(String.self, forKey: .title)
            body = try c.decodeIfPresent(String.self, forKey: .body)
            // A string by the contract; a number is taken too.
            if let s = try? c.decodeIfPresent(String.self, forKey: .entry) { entry = s }
            else if let n = try? c.decodeIfPresent(Int64.self, forKey: .entry) { entry = String(n) }
            feed = try c.decodeIfPresent(Int64.self, forKey: .feed)
            thread = try c.decodeIfPresent(String.self, forKey: .thread)
        }

        /// Sent within the last 7 days, and not from the future (an hour of clock skew allowed).
        public func isFresh(now: Date = .now) -> Bool {
            let age = now.timeIntervalSince1970 - Double(sentAt)
            return age < PushRelay.maxAge && age > -3600
        }
    }

    /// Why a push opened or not (no content, only the step), for logs.
    public enum Outcome: Sendable, Equatable {
        case opened(Payload)
        case failed(String)
    }

    /// Opens the `wp` object of a push: a known key, a fresh payload, and
    /// from the server the app is signed in to (compared by host).
    public static func examine(_ userInfo: [AnyHashable: Any],
                               key: (String) -> Curve25519.KeyAgreement.PrivateKey?,
                               server: String?,
                               now: Date = .now) -> Outcome {
        guard let wp = userInfo["wp"] as? [String: Any] else { return .failed("no-wp") }
        guard let data = try? JSONSerialization.data(withJSONObject: wp),
              let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return .failed("bad-envelope") }
        guard env.v == 1 else { return .failed("version \(env.v)") }
        guard let k = key(env.k) else { return .failed("unknown-key") }
        let plain: Data
        do { plain = try open(env, with: k) } catch { return .failed("open: \(error)") }
        guard let p = try? JSONDecoder().decode(Payload.self, from: plain) else { return .failed("decode") }
        guard p.isFresh(now: now) else { return .failed("stale") }
        guard let server, sameHost(p.server, server) else { return .failed("other-server") }
        return .opened(p)
    }

    /// Whether two server addresses name the same host.
    public static func sameHost(_ a: String, _ b: String) -> Bool {
        guard let ha = URL(string: a)?.host()?.lowercased(), !ha.isEmpty,
              let hb = URL(string: b)?.host()?.lowercased() else { return false }
        return ha == hb
    }

    /// The decrypted text, with `entry` and `feed` where a direct
    /// notification has them, so the app's tap handling opens the article.
    public static func fill(_ content: UNMutableNotificationContent, with p: Payload) {
        if let t = p.title, !t.isEmpty { content.title = t }
        content.body = p.body ?? ""
        if let thread = p.thread, !thread.isEmpty { content.threadIdentifier = thread }
        var info = content.userInfo
        info.removeValue(forKey: "wp")
        if let entry = p.entry { info["entry"] = entry }
        if let feed = p.feed { info["feed"] = NSNumber(value: feed) }
        content.userInfo = info
    }
}

/// Where the device keys' bytes are kept: the shared Keychain, or memory in tests.
public protocol PushKeyStorage: Sendable {
    func read(_ account: String) -> Data?
    func write(_ data: Data, account: String)
    func delete(_ account: String)
}

/// This device's push keys and the signed-in server, shared with the
/// Notification Service Extension through the Keychain access group both
/// have (org.arenzana.correspondent.shared). The rotation bookkeeping is
/// the app's alone, in its own defaults.
public struct PushKeys: Sendable {
    public static let shared = PushKeys(storage: KeychainPushKeyStorage(service: "org.arenzana.correspondent.pushkey"),
                                        defaultsSuite: nil)

    let storage: any PushKeyStorage
    /// nil: the app's standard defaults.
    let defaultsSuite: String?

    public init(storage: any PushKeyStorage, defaultsSuite: String?) {
        self.storage = storage
        self.defaultsSuite = defaultsSuite
    }

    private var defaults: UserDefaults { defaultsSuite.flatMap(UserDefaults.init(suiteName:)) ?? .standard }
    private static let currentKey = "push.key"          // key id
    private static let retiredKey = "push.retired"      // key id: unix seconds it goes
    private static let serverAccount = "server"         // the signed-in server, for the extension

    /// The current key, made if there's none.
    public func current(now: Date = .now) -> Curve25519.KeyAgreement.PrivateKey {
        prune(now: now)
        if let id = currentID, let k = privateKey(id: id) { return k }
        return rotate(now: now)
    }

    /// A new key (sign-in, notifications turned back on). Earlier ones keep
    /// opening notifications already on their way for 7 days.
    @discardableResult
    public func rotate(now: Date = .now) -> Curve25519.KeyAgreement.PrivateKey {
        let d = defaults
        var retired = d.dictionary(forKey: Self.retiredKey) as? [String: Double] ?? [:]
        if let old = currentID { retired[old] = now.timeIntervalSince1970 + PushRelay.maxAge }
        let k = Curve25519.KeyAgreement.PrivateKey()
        let id = PushRelay.keyID(k.publicKey)
        storage.write(k.rawRepresentation, account: id)
        d.set(id, forKey: Self.currentKey)
        d.set(retired, forKey: Self.retiredKey)
        prune(now: now)
        return k
    }

    public var currentID: String? { defaults.string(forKey: Self.currentKey) }

    /// The key a push names; the extension's only way in. Key ids are 16 hex
    /// characters, which keeps the server's account name out of reach.
    public func privateKey(id: String) -> Curve25519.KeyAgreement.PrivateKey? {
        guard id.count == 16, id.allSatisfy(\.isHexDigit) else { return nil }
        return storage.read(id).flatMap { try? Curve25519.KeyAgreement.PrivateKey(rawRepresentation: $0) }
    }

    /// Deletes retired keys past their 7 days.
    func prune(now: Date) {
        let d = defaults
        guard var retired = d.dictionary(forKey: Self.retiredKey) as? [String: Double], !retired.isEmpty else { return }
        for (id, until) in retired where now.timeIntervalSince1970 >= until && id != currentID {
            storage.delete(id)
            retired.removeValue(forKey: id)
        }
        d.set(retired, forKey: Self.retiredKey)
    }

    /// The server the app is signed in to (nil when signed out).
    public func setServer(_ url: URL?) {
        if let url { storage.write(Data(url.absoluteString.utf8), account: Self.serverAccount) } else { storage.delete(Self.serverAccount) }
    }

    public var server: String? { storage.read(Self.serverAccount).map { String(decoding: $0, as: UTF8.self) } }

    /// Opens a push with these keys, for this server.
    public func examine(_ userInfo: [AnyHashable: Any], now: Date = .now) -> PushRelay.Outcome {
        PushRelay.examine(userInfo, key: privateKey(id:), server: server, now: now)
    }
}

/// The data protection Keychain, in the default access group: the first of
/// the target's keychain-access-groups, the group the app and its
/// extensions share. This device only, readable after first unlock so a
/// locked phone still opens notifications. An unsigned Mac build (no
/// entitlements) falls back to the login keychain; its extension then
/// shows the relay's own text.
public struct KeychainPushKeyStorage: PushKeyStorage {
    let service: String

    public init(service: String) { self.service = service }

    private func base(_ account: String, dataProtection: Bool) -> [String: Any] {
        var q: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                kSecAttrService as String: service,
                                kSecAttrAccount as String: account]
        if dataProtection { q[kSecUseDataProtectionKeychain as String] = true }
        return q
    }

    public func read(_ account: String) -> Data? {
        for dp in [true, false] {
            var q = base(account, dataProtection: dp)
            q[kSecReturnData as String] = true
            q[kSecMatchLimit as String] = kSecMatchLimitOne
            var out: AnyObject?
            if SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data { return d }
        }
        return nil
    }

    public func write(_ data: Data, account: String) {
        delete(account)
        for dp in [true, false] {
            var q = base(account, dataProtection: dp)
            q[kSecValueData as String] = data
            q[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            if SecItemAdd(q as CFDictionary, nil) != errSecMissingEntitlement { return }
        }
    }

    public func delete(_ account: String) {
        SecItemDelete(base(account, dataProtection: true) as CFDictionary)
        SecItemDelete(base(account, dataProtection: false) as CFDictionary)
    }
}
