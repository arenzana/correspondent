package api

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

// PrivacyUpdated is when the policy's wording last changed.
const PrivacyUpdated = "19 December 2026"

// Privacy serves the privacy policy: a plain page, readable without
// JavaScript or an account, that says what this server keeps and why. It
// describes what the code does, so it holds for any server running it;
// PrivacyContact names whoever runs this one.
func (a *API) Privacy(w http.ResponseWriter, r *http.Request) {
	host := ""
	if u, err := url.Parse(a.PublicURL); err == nil {
		host = u.Host
	}
	contact := strings.TrimSpace(a.PrivacyContact)
	var link string
	switch {
	case strings.HasPrefix(contact, "https://"), strings.HasPrefix(contact, "http://"):
		link = contact
	case strings.Contains(contact, "@") && !strings.ContainsAny(contact, " <>\"'"):
		link = "mailto:" + contact
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	privacyPage.Execute(w, map[string]any{"Host": host, "Contact": contact, "Link": template.URL(link), "Updated": PrivacyUpdated,
		"Proxied": a.Images != nil, "PageAI": a.Ingest != nil && a.Ingest.Jev != nil})
}

var privacyPage = template.Must(template.New("privacy").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Privacy · Correspondent</title>
<style>
  :root { color-scheme: light dark; --ink: #1B2230; --slate: #5A6475; --fog: #EEF1F5; --accent: #2742C7; }
  @media (prefers-color-scheme: dark) { :root { --ink: #E6E9EF; --slate: #A3ACBB; --fog: #14181F; --accent: #8EA2FF; } }
  body { margin: 0; background: var(--fog); color: var(--ink); font: 17px/1.6 Georgia, "Times New Roman", serif; }
  main { max-width: 40em; margin: 0 auto; padding: 48px 20px 72px; }
  h1, h2 { font-family: -apple-system, system-ui, "Segoe UI", sans-serif; line-height: 1.25; }
  h1 { font-size: 30px; margin: 0 0 4px; }
  h2 { font-size: 19px; margin: 36px 0 8px; }
  p.meta { color: var(--slate); margin: 0 0 28px; font-family: -apple-system, system-ui, sans-serif; font-size: 14px; }
  a { color: var(--accent); }
  li { margin: 6px 0; }
</style>
</head>
<body>
<main>
<h1>Privacy</h1>
<p class="meta">Correspondent{{if .Host}} at {{.Host}}{{end}} · updated {{.Updated}}</p>

<p>Correspondent is a feed reader. This page says what the server{{if .Host}} at {{.Host}}{{end}} keeps about you,
why, and how to remove it. It applies to the website and to the Correspondent apps for iPhone, iPad and Mac,
which keep no more than this.</p>

<p><strong>In short:</strong> no ads, no tracking, no analytics, and your data is never sold or shared for
marketing. The server keeps what it needs to be your reader, and nothing else.</p>

<h2>What the server keeps</h2>
<ul>
  <li><strong>Your account:</strong> your username and a hashed password (never the password itself). There is
    no email address or real name.</li>
  <li><strong>Passkeys,</strong> if you add them: their public keys and the names you give them. The private
    keys never leave your devices.</li>
  <li><strong>Your reading:</strong> the feeds and folders you follow, the articles fetched for them, which
    ones you have read or starred, your saved searches and your settings.</li>
  <li><strong>Signed-in devices:</strong> a label such as “Safari on iPhone”, made from your browser's
    description of itself, and when each was last used, so you can see and end them in Settings. Sign-in
    tokens are stored only as hashes.</li>
  <li><strong>Notifications,</strong> if you turn them on: the address Apple or your browser gives the server
    for sending them to that device.</li>
  <li><strong>A rough location,</strong> only if you pick the Sun theme and allow it: rounded to about 11 km,
    used to know when the sun sets where you are. Refuse, and the time zone is used instead.</li>
  <li><strong>Keys and connections you add:</strong> your own AI or read-aloud provider key, and the
    details of services you send articles to. They are stored encrypted and used only when you ask.</li>
</ul>
<p>Your IP address is used for a few minutes to slow down repeated failed sign-ins; it is not stored with
your account.</p>

<h2>Who else sees anything</h2>
<ul>
  <li><strong>Websites you follow</strong> see the server fetch their feeds, not you.{{if .Proxied}} Images
    in articles are loaded through the server too.{{else}} Images in articles load directly from their
    websites, which see your device's address as with any web page.{{end}}</li>
  <li><strong>AI features are optional and off until you add your own key.</strong> When you ask for a
    summary, or for help reading a site that has no feed, the article or page text (public material from the
    website) goes to the AI provider you chose, under your key and that provider's terms. Read aloud sends the
    article text to the speech provider you chose the same way. Summaries and audio are kept and shared
    across the server by the text they were made from, never with your name.</li>
{{if .PageAI}}  <li><strong>The server asks an AI model</strong> (TypeSafe) which parts of a fetched web page are the
    article and which are site navigation. Only the public page's text is sent, never anything about you.</li>
{{end}}  <li><strong>Services you connect</strong> receive the articles you send them.</li>
  <li><strong>Apple</strong> delivers notifications to the apps, and may send the developer crash reports if
    you have chosen to share them with app developers in your device's settings.</li>
</ul>
<p>Nothing else is sent anywhere. There are no third-party scripts, trackers or advertising identifiers.</p>

<h2>Deleting your account</h2>
<p>In Settings › Account, on the web or in the apps, choose <strong>Delete account</strong>. Your feeds,
articles, history, settings, keys, passkeys, devices and tokens are removed from the server at once. Copies
in the server's backups are overwritten as backups rotate. If you can't sign in, ask the person who runs
the server{{if .Contact}} (below){{end}}.</p>

<h2>Children</h2>
<p>Correspondent is not directed at children and accounts are by invitation only.</p>

<h2>Questions</h2>
{{if .Contact}}<p>Write to {{if .Link}}<a href="{{.Link}}">{{.Contact}}</a>{{else}}{{.Contact}}{{end}}.</p>
{{else}}<p>Ask the person who runs this server and invited you.</p>
{{end}}
</main>
</body>
</html>
`))
