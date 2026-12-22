# Notifications through the push relay

Only a server holding Correspondent's APNs key can notify the App Store
app directly. Every other server, self-hosted ones included, sends through
the **push relay** at `https://push.arenzana.org`, which holds the key.
Notifications are end-to-end encrypted to each device, so the relay sees
only a device token and ciphertext.

The relay is a Cloudflare Worker that shares its code with the Phon
podcast app's relay (deployed separately, as `correspondent-push`, allowing
only the topic `org.arenzana.correspondent`). Its protocol, which
`internal/push/relayclient` implements: a server registers once
(`POST /v1/servers`, giving a server id and secret), then sends batches of
up to 100 notifications (`POST /v1/push`: device token, topic, environment,
sealed envelope, optional collapse id) and gets a result for each (`sent`,
`gone`, `retry`, `rejected`, `rate_limited`). The encryption is HPKE base
mode, DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, ChaCha20-Poly1305, `info` =
`wilco-push v1` (a protocol constant), `aad` = key id; the reference is
`internal/push/pushcrypto`, with test vectors. The relay shows "Correspondent"
/ "New articles in your feeds" when a device can't open a notification, and
never logs tokens or envelopes. This file is what Correspondent adds on top.

```
 app ──(1) public key + token──▶ Correspondent server ──(2) token + sealed envelope──▶ relay ──▶ APNs ──▶ app (extension opens it)
```

## Which way a server sends

| Server has | Sends to Apple devices |
|---|---|
| An APNs key (`CORRESPONDENT_APNS_KEY_FILE` …) | Directly, as before (rss.arenzana.org) |
| No key, relay on (the default) | Through the relay, to devices that gave a public key |
| No key, `CORRESPONDENT_PUSH_RELAY=off` | Not at all; the apps hide the switch |

`CORRESPONDENT_PUSH_RELAY` is the relay's base URL (default
`https://push.arenzana.org`) or `off`. The server registers with the relay
itself the first time it needs to (`POST /v1/servers`, name "Correspondent
at <host>"), and keeps the credentials in its settings table
(`push.relay_id`, `push.relay_secret`); after a `401` it registers again.

`GET /api/v1/push` (the web's and apps' check) reports `"apple": true` when
either way works, and `"relay": true` when it's the relay, so the apps know
to send a public key.

## Device registration (app → server)

`POST /api/v1/push/apple` grows two optional fields:

```json
{"token": "<hex>", "environment": "production", "publicKey": "<base64 of 32 raw X25519 bytes>",
 "bundleId": "org.arenzana.correspondent"}
```

The server keeps `publicKey` and `bundleId` with the device, and the
origin the device registered through: scheme and host as the app reached
the server (a trusted proxy's `X-Forwarded-Proto` and `X-Forwarded-Host`
count), else `CORRESPONDENT_PUBLIC_URL`. A device without a public key can
only be reached directly (with the server's own key). `bundleId` is sent
to the relay as `topic`; a device that gave none is sent
`org.arenzana.correspondent`, the only topic this relay allows. A topic is
always sent.

`publicKey` is standard base64 of 32 bytes (else `400`); `bundleId` is
reverse-DNS, at most 155 characters (else `400`). Each registration
replaces the device's stored key, bundle ID and origin.

## The key on the device

- An X25519 key pair (`Curve25519.KeyAgreement.PrivateKey`), made when
  notifications are turned on, kept in the Keychain in an access group the
  app and its Notification Service Extension share.
- Key id = lowercase hex of the first 8 bytes of SHA-256(raw public key).
- A new key on each sign-in (and on turning notifications off and on); the
  previous one is kept 7 days so notifications already sent still open.

## Payload (the plaintext, Correspondent v1)

UTF-8 JSON, at most 2048 bytes before sealing (the server shortens `body`).

```json
{"kind": "article", "server": "https://rss.example.org", "sent_at": 1766234567,
 "title": "Field Notes", "body": "The patience of a news desk",
 "entry": "1797936443000667", "feed": 12, "thread": "feed-12"}
```

| Field | Meaning |
|---|---|
| `kind` | `article` (one new article), `articles` (several in one feed), `test` (Settings › Send a test notification) |
| `server` | The origin the device registered from (else `CORRESPONDENT_PUBLIC_URL`), so it matches the address the app is signed in to even through a LAN name or alias. The extension shows nothing from a server the app isn't signed in to (compared by host) |
| `sent_at` | Unix seconds; the extension drops payloads older than 7 days |
| `title`, `body` | What to show |
| `entry` | The article to open on tap, as a string; `article` only. Without it a tap opens Unread |
| `feed` | The feed, for grouping; absent for `test` |
| `thread` | `thread-identifier`, `feed-<id>`, so a feed's notifications group together; absent for `test` |

Unknown fields are ignored. All three kinds are `push_type: alert`. The
`collapse_id` is opaque: the first 16 hex characters of HMAC-SHA256 of
the notification's tag (`feed-<id>`, or `test`) under a random key the
server keeps (`push.relay_collapse_key`), never a title. The relay secret
is kept sealed with the server's keyring (the `keyring` file beside the
database, kept out of backups); if it can't be opened the server registers
again.

The extension puts `title`, `body`, `thread` in the notification and
`entry`/`feed` in `userInfo` under the same keys a direct notification
uses, so the existing tap handling opens the article. If it can't open the
envelope (unknown key, tampered, too old, another server) it leaves the
relay's fixed text: "Correspondent", "New articles in your feeds".
