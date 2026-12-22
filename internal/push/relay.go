package push

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/arenzana/correspondent/internal/push/pushcrypto"
	"github.com/arenzana/correspondent/internal/push/relayclient"
	"github.com/arenzana/correspondent/internal/secretbox"
	"github.com/arenzana/correspondent/internal/store"
)

// Settings the relay sender keeps.
const (
	settingRelayID          = "push.relay_id"
	settingRelaySecret      = "push.relay_secret" // sealed with the keyring, base64
	settingRelayCollapseKey = "push.relay_collapse_key"
	relaySecretContext      = "push.relay_secret"
)

// DefaultTopic is the App Store app's bundle ID, sent as the topic for
// devices registered by builds that didn't say which app they are (the
// relay's own default too, but it is always sent).
const DefaultTopic = "org.arenzana.correspondent"

// Retry policy for "retry" results: at most relayRetries more attempts, the
// first after relayRetryBase (or the relay's retry_after), doubling each
// time. Relay.retryBase and retryMin replace the first two in tests.
var (
	relayRetries   = 3
	relayRetryBase = 30 * time.Second
	relayRetryMin  = time.Second      // never sooner, whatever the relay says
	relayRetryMax  = time.Hour        // a longer wait drops the notification
	relayRegWait   = 10 * time.Minute // between registration attempts
)

// Relay sends notifications for the Apple apps through the push relay
// (docs/PUSH-RELAY.md), for servers without an APNs key of their own. Each
// notification is sealed to its device's public key, so the relay sees only
// the device token and ciphertext.
type Relay struct {
	Store *store.Store
	Log   *slog.Logger
	// Keyring seals the relay secret in the settings table. Without one the
	// credentials live only in memory, and the server registers again after
	// a restart.
	Keyring   *secretbox.Box
	BaseURL   string // relayclient.DefaultBaseURL when empty
	Origin    string // CORRESPONDENT_PUBLIC_URL: names the server for devices without a registered origin, and the registration
	HTTP      *http.Client
	UserAgent string

	mu           sync.Mutex
	loaded       bool
	creds        relayclient.Credentials
	collapseKey  []byte
	blockedUntil time.Time
	rateLogged   map[string]time.Time

	regMu sync.Mutex // one registration at a time
	regAt time.Time  // the last attempt

	retryBase, retryMin time.Duration // tests only; zero = the defaults
}

func (r *Relay) retryPolicy() (base, least time.Duration) {
	base, least = relayRetryBase, relayRetryMin
	if r.retryBase > 0 {
		base, least = r.retryBase, r.retryMin
	}
	return base, least
}

// relayItem is one notification on its way, with its device.
type relayItem struct {
	token    string
	n        relayclient.Notification
	attempts int
}

// Send seals p for each of the user's devices that gave a public key and
// sends it through the relay, returning how many the relay delivered on the
// first attempt. Devices without a key (older app builds) are skipped: the
// relay never gets plaintext.
func (r *Relay) Send(ctx context.Context, userID int64, p Payload) int {
	devices, err := r.Store.APNSDevices(ctx, userID)
	if err != nil || len(devices) == 0 {
		return 0
	}
	key, err := r.collapse(ctx)
	if err != nil {
		r.Log.Warn("push relay", "err", err)
		return 0
	}
	kind := pushcrypto.KindArticles
	switch {
	case p.Tag == "test":
		kind = pushcrypto.KindTest
	case p.Entry != "":
		kind = pushcrypto.KindArticle
	}
	// Only one new article has an article to open; a tap on the others
	// opens Unread. The test has no feed.
	entry, feed, thread := p.Entry, p.Feed, ""
	if kind != pushcrypto.KindArticle {
		entry = ""
	}
	if kind == pushcrypto.KindTest {
		feed = 0
	}
	if feed != 0 {
		thread = "feed-" + strconv.FormatInt(feed, 10)
	}
	var collapseID string
	if p.Tag != "" {
		collapseID = relayclient.CollapseID(key, p.Tag)
	}
	now := time.Now().Unix()
	var items []relayItem
	skipped := 0
	for _, d := range devices {
		server := origin(d.Origin)
		if server == "" {
			server = origin(r.Origin)
		}
		if len(d.PublicKey) != 32 || server == "" {
			continue
		}
		env, err := pushcrypto.SealPayload(d.PublicKey, pushcrypto.Payload{
			Kind: kind, Server: server, SentAt: now, Title: p.Title, Body: p.Body,
			Entry: entry, Feed: feed, Thread: thread,
		})
		if err != nil {
			skipped++
			continue
		}
		topic := d.BundleID
		if topic == "" {
			topic = DefaultTopic
		}
		items = append(items, relayItem{token: d.Token, n: relayclient.Notification{
			Token: d.Token, Topic: topic, Environment: d.Environment, PushType: relayclient.Alert,
			Envelope: &env, CollapseID: collapseID,
		}})
	}
	if skipped > 0 {
		r.Log.Warn("push relay: notifications that couldn't be sealed", "count", skipped)
	}
	return r.deliver(ctx, items, true)
}

// origin reduces an address to scheme://host[:port].
func origin(s string) string {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// collapse returns the key collapse IDs are made with, creating it on first use.
func (r *Relay) collapse(ctx context.Context) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.collapseKey == nil {
		k, err := r.Store.Secret(ctx, settingRelayCollapseKey)
		if err != nil {
			return nil, err
		}
		r.collapseKey = k
	}
	return r.collapseKey, nil
}

// client returns a relay client with the current credentials, loading them
// from the settings on first use and registering if there are none.
func (r *Relay) client(ctx context.Context) (relayclient.Client, bool) {
	r.mu.Lock()
	if !r.loaded {
		r.loaded = true
		r.creds = r.load(ctx)
	}
	creds := r.creds
	r.mu.Unlock()
	if creds.ServerID == "" {
		if !r.register(ctx, "") {
			return relayclient.Client{}, false
		}
		r.mu.Lock()
		creds = r.creds
		r.mu.Unlock()
	}
	return relayclient.Client{BaseURL: r.BaseURL, ServerID: creds.ServerID, Secret: creds.Secret,
		HTTP: r.HTTP, UserAgent: r.UserAgent}, true
}

// load reads the stored credentials; an unreadable secret (the keyring was
// lost) counts as none, so the server registers again.
func (r *Relay) load(ctx context.Context) relayclient.Credentials {
	if r.Keyring == nil {
		return relayclient.Credentials{}
	}
	id, err1 := r.Store.Setting(ctx, settingRelayID)
	enc, err2 := r.Store.Setting(ctx, settingRelaySecret)
	if err1 != nil || err2 != nil || id == "" {
		return relayclient.Credentials{}
	}
	sealed, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return relayclient.Credentials{}
	}
	secret, err := r.Keyring.Open(sealed, relaySecretContext)
	if err != nil {
		r.Log.Warn("push relay: the stored secret can't be read here; registering again")
		return relayclient.Credentials{}
	}
	return relayclient.Credentials{ServerID: id, Secret: string(secret)}
}

func (r *Relay) serverID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.creds.ServerID
}

// register makes a new registration, replacing refused ("" when there was
// none). Sends run concurrently: only one registers and the others use its
// result, and a failed attempt waits relayRegWait before the next (each
// registration is a new server on the relay, which limits them per address).
func (r *Relay) register(ctx context.Context, refused string) bool {
	r.regMu.Lock()
	defer r.regMu.Unlock()
	if id := r.serverID(); id != "" && id != refused {
		return true // registered while we waited
	}
	if !r.regAt.IsZero() && time.Since(r.regAt) < relayRegWait {
		return false
	}
	r.regAt = time.Now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	name := "Correspondent"
	if u, err := url.Parse(r.Origin); err == nil && u.Hostname() != "" {
		name += " at " + u.Hostname()
	}
	creds, err := relayclient.Register(ctx, r.BaseURL, name, "", r.HTTP)
	if err != nil {
		r.Log.Warn("push relay: registering failed", "err", err)
		return false
	}
	if r.Keyring != nil {
		sealed := r.Keyring.Seal([]byte(creds.Secret), relaySecretContext)
		if err := r.Store.SetSetting(ctx, settingRelaySecret, base64.StdEncoding.EncodeToString(sealed)); err != nil {
			r.Log.Warn("push relay: can't keep the registration", "err", err)
		} else if err := r.Store.SetSetting(ctx, settingRelayID, creds.ServerID); err != nil {
			r.Log.Warn("push relay: can't keep the registration", "err", err)
		}
	}
	r.mu.Lock()
	r.creds = relayclient.Credentials{ServerID: creds.ServerID, Secret: creds.Secret}
	r.mu.Unlock()
	r.Log.Info("push relay: registered", "server", creds.ServerID)
	return true
}

// deliver sends items and acts on the results; reauth allows one new
// registration after a 401. It logs counts and reasons, never tokens.
func (r *Relay) deliver(ctx context.Context, items []relayItem, reauth bool) (delivered int) {
	if len(items) == 0 {
		return 0
	}
	r.mu.Lock()
	blocked := time.Now().Before(r.blockedUntil)
	r.mu.Unlock()
	if blocked {
		return 0
	}
	c, ok := r.client(ctx)
	if !ok {
		return 0
	}
	ns := make([]relayclient.Notification, len(items))
	for i, it := range items {
		ns[i] = it.n
	}
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	results, _, err := c.Push(pctx, ns)
	cancel()
	if re, ok := errors.AsType[*relayclient.Error](err); ok {
		switch re.StatusCode {
		case http.StatusUnauthorized:
			r.Log.Warn("push relay: credentials refused", "server", c.ServerID)
			if reauth && r.register(ctx, c.ServerID) {
				return r.deliver(ctx, items, false)
			}
		case http.StatusForbidden:
			r.mu.Lock()
			r.blockedUntil = time.Now().Add(time.Hour)
			r.mu.Unlock()
			r.Log.Error("push relay: this server is blocked by the relay; not sending for an hour", "server", c.ServerID)
		}
	}
	var gone, rejected int
	var reasons []string
	var retry []relayItem
	var wait time.Duration
	base, least := r.retryPolicy()
	for i, res := range results {
		it := items[i]
		switch res.Status {
		case relayclient.Sent:
			delivered++
		case relayclient.Gone:
			// The app was removed, or the token is from the other environment
			// (the app registers again with the right one when it next opens).
			r.Store.ForgetAPNSDevice(context.WithoutCancel(ctx), it.token)
			gone++
		case relayclient.Retry:
			w := res.RetryAfter
			if w <= 0 {
				w = base << it.attempts
			}
			w = max(w, least)
			if it.attempts < relayRetries && w <= relayRetryMax {
				it.attempts++
				retry = append(retry, it)
				wait = max(wait, w)
			}
		case relayclient.Rejected:
			// DeviceTokenNotForTopic lands here too: the device registered
			// with the wrong bundle ID. The device itself is fine, so it is
			// kept; it sends its bundle ID again when the app next opens.
			rejected++
			if !slices.Contains(reasons, res.Reason) {
				reasons = append(reasons, res.Reason)
			}
		case relayclient.RateLimited:
			r.rateLimited(res.Reason)
		}
	}
	if gone > 0 || rejected > 0 || len(retry) > 0 {
		r.Log.Warn("push relay", "sent", delivered, "gone", gone, "rejected", rejected, "reasons", reasons, "retrying", len(retry))
	}
	if len(retry) > 0 {
		// One timer for the batch, never a tight loop.
		time.AfterFunc(wait, func() { r.deliver(context.Background(), retry, true) })
	}
	return delivered
}

// rateLimited notes a relay limit, logging each reason at most hourly; the
// notifications are dropped.
func (r *Relay) rateLimited(reason string) {
	r.mu.Lock()
	if r.rateLogged == nil {
		r.rateLogged = map[string]time.Time{}
	}
	log := time.Since(r.rateLogged[reason]) >= time.Hour
	if log {
		r.rateLogged[reason] = time.Now()
	}
	r.mu.Unlock()
	if log {
		r.Log.Warn("push relay: rate limited, notifications dropped", "reason", reason)
	}
}
