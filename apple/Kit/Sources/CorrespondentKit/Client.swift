import Foundation

/// A refusal from the server, with its message for the reader.
public struct APIError: Error, LocalizedError, Sendable {
    public var status: Int
    public var message: String
    public var errorDescription: String? { message }

    /// The token was revoked or the account disabled: sign in again.
    public var signedOut: Bool { status == 401 }

    public init(status: Int, message: String) {
        self.status = status
        self.message = message
    }
}

/// Talks to one Correspondent server with a personal API token, through
/// the same /api/v1 the web app, corr and Reeder's companion use.
public final class Client: Sendable {
    public let server: URL
    public let token: String
    private let session: URLSession

    public init(server: URL, token: String, session: URLSession = .shared) {
        self.server = server
        self.token = token
        self.session = session
    }

    /// Exchanges a username and password, or an access code an admin made,
    /// for a token named after this device; neither is kept. A token from a
    /// code ends when the code is revoked.
    public static func signIn(server: URL, username: String, password: String = "", code: String? = nil, device: String,
                              session: URLSession = .shared) async throws -> (token: String, username: String) {
        struct Out: Decodable { var token: String; var username: String }
        let anonymous = Client(server: server, token: "", session: session)
        var body = ["username": username, "name": device, "scope": "write"]
        if let code { body["code"] = code } else { body["password"] = password }
        let out: Out = try await anonymous.call("POST", "/tokens/login", body: body)
        return (out.token, out.username)
    }

    /// The server's privacy policy, a plain page anyone can read.
    public static func privacyURL(_ server: URL) -> URL { server.appendingPathComponent("privacy") }

    /// Normalizes what a reader types as the server address.
    public static func serverURL(_ typed: String) -> URL? {
        var s = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return nil }
        if !s.contains("://") { s = "https://" + s }
        while s.hasSuffix("/") { s.removeLast() }
        guard let u = URL(string: s), let scheme = u.scheme, ["https", "http"].contains(scheme), u.host != nil else { return nil }
        return u
    }

    // MARK: Calls

    public func me() async throws -> Me { try await call("GET", "/me") }

    public func tree() async throws -> Tree { try await call("GET", "/tree") }

    public struct Query: Sendable, Hashable {
        public var view: String?
        public var feed: Int64?
        public var folder: Int64?
        public var search: String?
        public var limit = 60
        public var cursor: String?
        public var content = false
        public init(view: String? = nil, feed: Int64? = nil, folder: Int64? = nil, search: String? = nil,
                    limit: Int = 60, cursor: String? = nil, content: Bool = false) {
            self.view = view
            self.feed = feed
            self.folder = folder
            self.search = search
            self.limit = limit
            self.cursor = cursor
            self.content = content
        }
    }

    public func entries(_ q: Query) async throws -> Page {
        var items: [URLQueryItem] = [URLQueryItem(name: "limit", value: String(q.limit))]
        if let v = q.view { items.append(URLQueryItem(name: "view", value: v)) }
        if let f = q.feed { items.append(URLQueryItem(name: "feed", value: String(f))) }
        if let f = q.folder { items.append(URLQueryItem(name: "folder", value: String(f))) }
        if let s = q.search, !s.isEmpty { items.append(URLQueryItem(name: "q", value: s)) }
        if let c = q.cursor, !c.isEmpty { items.append(URLQueryItem(name: "cursor", value: c)) }
        if q.content { items.append(URLQueryItem(name: "content", value: "1")) }
        var page: Page = try await call("GET", "/entries", query: items)
        page.entries = page.entries.map { e in var e = e; e.content = e.content ?? (q.content ? "" : nil); return e }
        return page
    }

    public func entry(_ id: EntryID) async throws -> Entry {
        try await article("GET", "/entries/\(id)")
    }

    /// One article with its text and attachments.
    private func article(_ method: String, _ path: String) async throws -> Entry {
        struct Out: Decodable { var entry: Entry; var enclosures: [Enclosure]? }
        let out: Out = try await call(method, path)
        var e = out.entry
        e.content = e.content ?? ""
        e.enclosures = out.enclosures ?? []
        return e
    }

    /// Back to the text the feed published, after loading the full article.
    public func feedText(_ id: EntryID) async throws -> Entry {
        try await article("DELETE", "/entries/\(id)/full")
    }

    /// read, unread, star or unstar; returns how many changed.
    @discardableResult
    public func setState(_ action: String, _ ids: [EntryID]) async throws -> Int {
        struct Out: Decodable { var changed: Int }
        let out: Out = try await call("POST", "/entries/state", body: ["action": action, "ids": ids] as [String: any Sendable])
        return out.changed
    }

    /// Marks a list read up to the newest article the reader saw (before).
    public func markAllRead(feed: Int64? = nil, folder: Int64? = nil, view: String? = nil, search: String? = nil,
                            before: String) async throws -> [EntryID] {
        struct Out: Decodable { var ids: [EntryID] }
        var body: [String: String] = ["before": before]
        if let feed { body["feed"] = String(feed) }
        if let folder { body["folder"] = String(folder) }
        if let view { body["view"] = view }
        if let search, !search.isEmpty { body["q"] = search }
        let out: Out = try await call("POST", "/entries/mark-all-read", body: body)
        return out.ids
    }

    public func fullArticle(_ id: EntryID) async throws -> Entry {
        try await article("POST", "/entries/\(id)/full")
    }

    /// The article's short summary: the shared one, or written now by the reader's AI.
    public func summarize(_ id: EntryID) async throws -> String {
        struct Out: Decodable { var summary: String }
        let out: Out = try await call("POST", "/entries/\(id)/summary")
        return out.summary
    }

    // MARK: Integrations

    /// The reader's services articles are sent to (added and changed on the web).
    public func integrations() async throws -> [Integration] {
        struct Out: Decodable { var integrations: [Integration] }
        let out: Out = try await call("GET", "/integrations")
        return out.integrations
    }

    /// Queues an article for one of the reader's services; the server sends
    /// it, retrying while the service is down.
    public func send(_ id: EntryID, to integration: Int64) async throws -> Delivery {
        struct Out: Decodable { var delivery: Delivery }
        let out: Out = try await call("POST", "/entries/\(id)/send", body: ["integration": String(integration)])
        return out.delivery
    }

    /// Where an article was sent, or is being sent.
    public func deliveries(_ id: EntryID) async throws -> [Delivery] {
        struct Out: Decodable { var deliveries: [Delivery] }
        let out: Out = try await call("GET", "/entries/\(id)/deliveries")
        return out.deliveries
    }

    /// An article as a Markdown note, for Obsidian.
    public func markdown(_ id: EntryID) async throws -> String {
        struct Out: Decodable { var markdown: String }
        let out: Out = try await call("GET", "/entries/\(id)/markdown")
        return out.markdown
    }

    // MARK: Subscriptions

    /// The feeds a site offers. With ai, a page with no feed is read by the
    /// reader's AI (which counts toward its daily limit).
    public func discover(_ address: String, ai: Bool = false) async throws -> [Candidate] {
        struct Out: Decodable { var candidates: [Candidate]? }
        let out: Out = try await call("POST", ai ? "/discover/ai" : "/discover", body: ["url": address])
        return out.candidates ?? []
    }

    /// Subscribes; a folder name is created if it doesn't exist.
    @discardableResult
    public func subscribe(_ c: Candidate, title: String? = nil, folder: String? = nil) async throws -> Int64 {
        struct Out: Decodable { var id: Int64 }
        var body: [String: any Sendable] = ["url": c.url, "title": title ?? c.title, "page": c.page]
        if let folder, !folder.isEmpty { body["folderName"] = folder }
        let out: Out = try await call("POST", "/feeds", body: body)
        return out.id
    }

    /// Changes a feed: only the fields given.
    public struct FeedChange: Sendable {
        public var title: String?
        /// A folder by name (created if needed), or noFolder to take it out.
        public var folder: String?
        public var noFolder = false
        public var paused: Bool?
        public var fullText: Bool?
        public var notify: Bool?
        /// A new address for the feed.
        public var url: String?
        public init(title: String? = nil, folder: String? = nil, noFolder: Bool = false, paused: Bool? = nil, fullText: Bool? = nil, notify: Bool? = nil, url: String? = nil) {
            self.notify = notify
            self.url = url
            self.title = title
            self.folder = folder
            self.noFolder = noFolder
            self.paused = paused
            self.fullText = fullText
        }
    }

    public func updateFeed(_ id: Int64, _ change: FeedChange) async throws {
        var body: [String: any Sendable] = [:]
        if let t = change.title { body["title"] = t }
        if let f = change.folder { body["folderName"] = f }
        if change.noFolder { body["noFolder"] = true }
        if let p = change.paused { body["paused"] = p }
        if let f = change.fullText { body["fullText"] = f }
        if let n = change.notify { body["notify"] = n }
        if let u = change.url { body["url"] = u }
        let _: Empty = try await call("PATCH", "/feeds/\(id)", body: body)
    }

    public func unsubscribe(_ id: Int64) async throws { let _: Empty = try await call("DELETE", "/feeds/\(id)") }

    public func refreshFeed(_ id: Int64) async throws { let _: Empty = try await call("POST", "/feeds/\(id)/refresh") }

    public func renameFolder(_ id: Int64, _ name: String) async throws {
        let _: Empty = try await call("PATCH", "/folders/\(id)", body: ["name": name])
    }

    /// Deletes a folder; its feeds are kept, outside any folder.
    /// Subscribes to the feeds in an OPML file; returns how many were new.
    public func importOPML(_ file: Data) async throws -> Int {
        struct Out: Decodable { var added: Int }
        return try JSONDecoder().decode(Out.self, from: try await data("POST", "/opml", raw: file)).added
    }

    /// Every subscription, with its folder, as an OPML file.
    public func exportOPML() async throws -> Data { try await data("GET", "/opml") }

    public func createFolder(_ name: String) async throws {
        let _: Empty = try await call("POST", "/folders", body: ["name": name])
    }

    /// Writes a new parser for a page read without a feed, whose page changed.
    public func rebuildFeed(_ id: Int64) async throws {
        let _: Empty = try await call("POST", "/feeds/\(id)/rebuild")
    }

    public func deleteFolder(_ id: Int64) async throws { let _: Empty = try await call("DELETE", "/folders/\(id)") }

    // MARK: Saved searches

    public func saveSearch(_ query: String, name: String = "") async throws -> SavedSearch {
        struct Out: Decodable { var search: SavedSearch }
        let out: Out = try await call("POST", "/searches", body: ["query": query, "name": name])
        return out.search
    }

    public func renameSearch(_ id: Int64, _ name: String) async throws {
        let _: Empty = try await call("PATCH", "/searches/\(id)", body: ["name": name])
    }

    public func deleteSearch(_ id: Int64) async throws { let _: Empty = try await call("DELETE", "/searches/\(id)") }

    /// Changes some preferences. The server keeps them as one document the
    /// web app and other devices also write, so only these keys are sent
    /// (a merge patch); a server from before 0.19.0 gets the old read,
    /// change and write back instead.
    public func savePrefs(_ changes: [String: any Sendable]) async throws {
        do {
            _ = try await data("PATCH", "/prefs", raw: try JSONSerialization.data(withJSONObject: changes))
        } catch let e as APIError where e.status == 404 || e.status == 405 {
            try await replacePrefs(changes)
        }
    }

    private func replacePrefs(_ changes: [String: any Sendable]) async throws {
        let me = try await data("GET", "/me")
        let root = (try JSONSerialization.jsonObject(with: me)) as? [String: Any]
        var prefs = root?["prefs"] as? [String: Any] ?? [:]
        for (k, v) in changes { prefs[k] = v }
        let body = try JSONSerialization.data(withJSONObject: prefs)
        _ = try await data("PUT", "/prefs", raw: body)
    }

    // MARK: Notifications

    /// How this server can notify the Apple apps: at all (`apple`), and
    /// whether through the push relay (`relay`), end-to-end encrypted to
    /// the device's public key.
    public struct PushSupport: Decodable, Sendable, Equatable {
        public var apple: Bool
        public var relay: Bool

        public init(apple: Bool, relay: Bool) {
            self.apple = apple
            self.relay = relay
        }

        enum CodingKeys: String, CodingKey { case apple, relay }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            apple = try c.decodeIfPresent(Bool.self, forKey: .apple) ?? false
            relay = try c.decodeIfPresent(Bool.self, forKey: .relay) ?? false
        }
    }

    public func pushSupport() async -> PushSupport {
        let out: PushSupport? = try? await call("GET", "/push")
        return out ?? PushSupport(apple: false, relay: false)
    }

    /// Whether this server can notify the Apple apps.
    public func appleNotificationsAvailable() async -> Bool {
        await pushSupport().apple
    }

    /// Registers this device's APNs token (hex); environment is
    /// production or sandbox (development builds). publicKey is the
    /// device's push key (standard base64 of its 32 raw X25519 bytes) and
    /// bundleId the app's, which the server gives the relay as the topic.
    public func registerDevice(_ token: String, environment: String, publicKey: String? = nil, bundleId: String? = nil) async throws {
        var body = ["token": token, "environment": environment]
        if let publicKey { body["publicKey"] = publicKey }
        if let bundleId { body["bundleId"] = bundleId }
        let _: Empty = try await call("POST", "/push/apple", body: body)
    }

    public func unregisterDevice(_ token: String) async throws {
        let _: Empty = try await call("DELETE", "/push/apple", body: ["token": token, "environment": "production"])
    }

    /// Sends a test notification to the reader's devices; returns how many got it.
    public func testNotification() async throws -> Int {
        struct Out: Decodable { var sent: Int }
        let out: Out = try await call("POST", "/push/test")
        return out.sent
    }

    // MARK: Read aloud

    /// The article's audio, made now with the reader's text-to-speech key if
    /// there's none yet. Only for an article the reader picks.
    public func makeAudio(_ id: EntryID) async throws {
        struct Out: Decodable { var url: String }
        let _: Out = try await call("POST", "/entries/\(id)/audio")
    }

    /// Whether the article already has audio, never making any (for a queue).
    public func hasAudio(_ id: EntryID) async -> Bool {
        struct Out: Decodable { var url: String }
        let out: Out? = try? await call("POST", "/entries/\(id)/audio", query: [URLQueryItem(name: "make", value: "0")])
        return out != nil
    }

    /// The article's audio (MP3), once it exists.
    public func audio(_ id: EntryID) async throws -> Data {
        try await data("GET", "/entries/\(id)/audio")
    }

    /// Deletes the account and everything in it, confirmed with its
    /// username and its password or an access code. This token goes too.
    public func deleteAccount(username: String, password: String = "", code: String? = nil) async throws {
        var body = ["username": username]
        if let code { body["code"] = code } else { body["password"] = password }
        let _: Empty = try await call("DELETE", "/account", body: body)
    }

    /// Revokes this device's token.
    public func signOut() async throws {
        let _: Empty = try await call("DELETE", "/tokens/current")
    }

    /// An address the server gave (icons, images), made absolute.
    public func absolute(_ path: String) -> URL? {
        if path.isEmpty { return nil }
        if let u = URL(string: path), u.scheme != nil { return u }
        return URL(string: path, relativeTo: server.appendingPathComponent("/"))?.absoluteURL
    }

    // MARK: Plumbing

    struct Empty: Decodable {}
    struct Failure: Decodable { var error: String }

    func request(_ method: String, _ path: String, query: [URLQueryItem] = [], body: (any Sendable)? = nil) throws -> URLRequest {
        var comps = URLComponents(url: server.appendingPathComponent("api/v1" + path), resolvingAgainstBaseURL: false)!
        if !query.isEmpty { comps.queryItems = query }
        var req = URLRequest(url: comps.url!)
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        if !token.isEmpty { req.setValue("Bearer " + token, forHTTPHeaderField: "Authorization") }
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
        }
        req.timeoutInterval = 60
        return req
    }

    /// A call whose body is sent and returned as is.
    func data(_ method: String, _ path: String, raw: Data? = nil) async throws -> Data {
        var req = try request(method, path)
        if let raw {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = raw
        }
        let (data, resp) = try await session.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let message = (try? JSONDecoder().decode(Failure.self, from: data))?.error ?? "The server answered \(status)."
            throw APIError(status: status, message: message)
        }
        return data
    }

    func call<T: Decodable>(_ method: String, _ path: String, query: [URLQueryItem] = [], body: (any Sendable)? = nil) async throws -> T {
        let (data, resp) = try await session.data(for: request(method, path, query: query, body: body))
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let message = (try? JSONDecoder().decode(Failure.self, from: data))?.error ?? "The server answered \(status)."
            throw APIError(status: status, message: message)
        }
        if status == 204 || data.isEmpty, let empty = Empty() as? T { return empty }
        return try JSONDecoder().decode(T.self, from: data)
    }
}
