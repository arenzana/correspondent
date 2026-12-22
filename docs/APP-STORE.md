# App Store readiness

What App Review needs from Correspondent, and what to paste into App Store
Connect. The app record is "Correspondent: The RSS Reader" (ASC app id
6827581724).

Real readers sign in with a password or a passkey, on a server they choose.
Apple's reviewers can't be given a passkey and shouldn't get a real
password, so they get an **access code** for a **demo account**:

- **Access code:** made by an admin in Admin › Access codes (or with
  `correspondent access-code`), bound to one account, 28 random characters,
  shown once and stored hashed, optional expiry, last use shown, revocable.
  Revoking it signs out every session and app token it opened. Attempts are
  throttled per address like passwords (10 failures in 10 minutes). The
  sign-in screen (web and apps) keeps it behind a quiet "Use an access code".
- **Demo account `appreview`:** has no password anyone knows, follows nine
  public feeds (technology, science, design, culture) with five unread
  articles each and a few starred, and goes back to exactly that state every
  night at 04:00 UTC (or on Admin › Accounts › Reset to samples). Because
  whoever holds the code shares it, it can't keep AI or read-aloud keys,
  integrations, an app password, API tokens or passkeys, and follows at most
  25 feeds. That also bounds its storage, and since AI only ever runs on a
  reader's own key, it costs nothing in AI.
- **Delete account** is in Settings › Account on the web and in the apps
  (Guideline 5.1.1(v)). It asks for the username and the password or access
  code, then removes the account with its feeds, articles, history, settings,
  keys, passkeys, devices and tokens. The last admin can't delete
  themselves. For the demo account, Delete account empties it and signs out
  but keeps the account and its code, so the next review still works; the
  samples come back that night.
- **Privacy policy** at `https://rss.arenzana.org/privacy`, served by the
  server as plain HTML, describing what the code really stores.

> **Status (2026-12-22):** iOS and Mac 1.0 submitted to App Review with
> build 202612221307 (0.28.0, push relay), Public distribution, released
> automatically on approval. App Privacy answers published; privacy contact
> set on rss.arenzana.org. TestFlight build 202612221009 is in Beta App
> Review in the external group "Public".

## Before submitting (Isma)

1. Release and deploy a version with these changes (the usual tag → Image
   workflow → nuremberg flow). Migration `0018_access_codes.sql` runs on start.
2. In `/home/isma/correspondent/compose.yaml` on nuremberg, set
   `CORRESPONDENT_PRIVACY_CONTACT` to the address that should answer privacy
   questions (an email or a link), then `docker compose up -d`. Without it,
   /privacy says to ask whoever runs the server. Open
   https://rss.arenzana.org/privacy and read it once.
3. Make the review account (fetches the nine sample feeds, about 10 s):

   ```sh
   docker compose exec correspondent /correspondent appreview
   ```

4. Make its code in Admin › Access codes: account `appreview`, note
   "App Review", expiry 90 days. Copy it from the box (it's shown once).
   If you'd rather keep it, save it in 1Password (vault `infra`, e.g. item
   "Correspondent App Review") and paste it from there; never commit it.
5. Sign in once yourself with the code, on the iPhone build: server
   `rss.arenzana.org` (already filled in), username `appreview`, "Use an
   access code". Check Unread, Starred, an article, Settings, then sign out.
6. Fill in App Store Connect with the sections below and submit.
7. After approval, revoke the code if you like (Admin › Access codes ›
   Revoke) and make a new one before the next submission. It shows when it
   was last used, so you can see whether review signed in.

## Listing (entered 22 Dec 2026, iOS and Mac 1.0)

The text lives in App Store Connect; change it there. What was set:

- **Subtitle:** Your feeds, on your own server
- **Keywords:** feeds, news, atom, self-hosted, offline, read aloud, read
  later, blogs, newsletters, headlines, widget. No other products' names
  (Guideline 2.3.7), and nothing already in the app name.
- **Promotional text** and **description:** written for this release;
  promotional text can change at any time without review.
- **Category:** News, then Productivity. **Price:** free, in all 175
  territories and new ones as they come.
- **Support URL:** https://github.com/arenzana/correspondent/issues;
  **marketing URL:** https://github.com/arenzana/correspondent;
  **privacy policy:** https://rss.arenzana.org/privacy
- **Copyright:** 2026 Ismael Arenzana

## Screenshots

Uploaded for 1.0 (22 Dec 2026): six iPhone 6.9", two iPad 13", two Mac.
To remake them, see `apple/scripts/appstore/README.md`.

## App Review Information

**Sign-in required:** yes.

| Field | Value |
|---|---|
| User name | `appreview` |
| Password | `<ACCESS CODE FROM ADMIN › ACCESS CODES>` |

**Notes:**

> Correspondent is a feed (RSS) reader. Readers normally sign in with a
> password or a passkey on their own Correspondent server; passkeys can't be
> shared with App Review, so we made you an access code for a demo account.
>
> To sign in: the Server field is already filled in with rss.arenzana.org.
> Enter the username "appreview", tap "Use an access code" below the Sign in
> button, and enter the code above as the access code. Codes aren't case
> sensitive and the dashes are optional.
>
> The demo account follows nine public feeds and is reset to the same state
> every night. Things to try: the Unread and Starred lists, opening an
> article, starring it, adding a feed (Add feed, then a site's address,
> such as sixcolors.com), and Settings.
>
> Account deletion: Settings › Account › Delete account. On the demo account
> it removes everything in it and signs you out, but leaves the account and
> the code working so later reviews can sign in again; its sample feeds come
> back overnight. On any other account it deletes the account itself.
>
> Accounts are created by invitation from the server's admin; there is no
> public sign-up and no purchase of any kind. AI features use only a key the
> reader adds themselves and are off by default. The privacy policy is at
> https://rss.arenzana.org/privacy.

**Contact information:** your name, phone and email (not stored here).

## Privacy policy URL

`https://rss.arenzana.org/privacy` (App Information › Privacy Policy URL,
and the same in the app: sign-in screen and Settings › About).

## App Privacy ("nutrition label")

Tracking: **No.** The app and server use no advertising identifiers, no
third-party analytics or SDKs, and share nothing with data brokers.

Data collected (all **linked to the user**, all **not used for tracking**,
purpose **App Functionality** only):

| Category › Type | Collected? | Why |
|---|---|---|
| Contact Info (name, email, phone, address) | No | Accounts have only a username |
| Health & Fitness, Financial Info, Sensitive Info, Contacts | No | |
| Location › Precise Location | No | |
| Location › Coarse Location | **Yes** | Only if the reader picks the Sun theme and allows location: rounded to about 11 km and saved in their settings to know local sunset |
| User Content › Other User Content | **Yes** | Feeds, folders, saved searches, starred and read state, settings |
| Browsing History | **Yes** | Which articles (from websites outside the app) the reader has read or starred, kept so every device agrees |
| Search History | No | Saved searches are user content above; typed searches aren't kept |
| Identifiers › User ID | **Yes** | The username |
| Identifiers › Device ID | **Yes** | The push token Apple gives the app, kept only to send that device notifications the reader turned on |
| Purchases | No | |
| Usage Data (product interaction, advertising data) | No | Only a "last active" time per signed-in device, shown to the reader; not analytics |
| Diagnostics (crash data, performance) | No | The app collects none; Apple's own crash reporting, if the reader opts in, is Apple's |
| Other Data | **Yes** | Keys and service details the reader adds (their own AI or read-aloud key, integrations), stored encrypted |

Optional answers ASC asks per type: none of the above is used for
third-party advertising, developer advertising, analytics or product
personalization. If ASC asks whether a type is optional for the user,
Coarse Location, Device ID and Other Data are; the rest are needed for the
app to work.

## Other questions App Store Connect asks

- **Export compliance:** the app sets `ITSAppUsesNonExemptEncryption = NO`
  (HTTPS only), so no documentation is needed.
- **Content rights:** set to "uses third-party content", with the rights to
  it: the app shows articles from the feeds a reader follows (publishers put
  feeds out to be read this way), and loading a full article is the same
  request a browser makes for the reader. It ships with no content of its own.
- **Age rating:** 4+ (set 22 Dec 2026). Every content question is None, and
  Unrestricted Web Access is No: links in an article open in Safari, not in
  the app, and there's no chat, ads, purchases or user-generated content. If
  review asks for a higher rating, it's a change to the questionnaire, not a
  new build.
- **Sign in with Apple** isn't required (Guideline 4.8 applies to apps that
  use third-party or social sign-in; Correspondent has only its own accounts).
- **Distribution:** TestFlight stays internal for now. An Unlisted App Store
  listing is the next step if you want to share the app beyond TestFlight;
  this setup makes that review the same as any other.

## Keeping it working

- The code expires after the period you chose: make a new one before each
  submission, or choose "Never" and revoke it by hand.
- `correspondent appreview` is safe to run again: it resets the account and
  keeps its codes.
- If a sample feed dies, edit `Samples` in `internal/demo/demo.go`.
