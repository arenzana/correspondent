package push

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arenzana/correspondent/internal/push/pushcrypto"
	"github.com/arenzana/correspondent/internal/push/relayclient"
	"github.com/arenzana/correspondent/internal/secretbox"
	"github.com/arenzana/correspondent/internal/store"
)

// fakeRelay answers registration and /v1/push. It refuses the credentials
// in refuse with 401, and answers notifications with the statuses queued in
// statuses (sent when empty).
type fakeRelay struct {
	mu         sync.Mutex
	registered int
	names      []string
	auths      []string
	got        [][]relayclient.Notification
	statuses   []map[string]any
	refuse     string
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method + " " + r.URL.Path {
	case "POST /v1/servers":
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		f.names = append(f.names, in["name"])
		f.registered++
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"server_id": "srv_" + string(rune('0'+f.registered)), "secret": "secret-" + string(rune('0'+f.registered)), "quota_per_day": 5000})
		return
	case "POST /v1/push":
	default:
		http.NotFound(w, r)
		return
	}
	auth := r.Header.Get("Authorization")
	f.auths = append(f.auths, auth)
	if auth == "Bearer "+f.refuse {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}
	var in struct {
		Notifications []relayclient.Notification `json:"notifications"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	f.got = append(f.got, in.Notifications)
	res := []map[string]any{}
	for range in.Notifications {
		st := map[string]any{"status": "sent"}
		if len(f.statuses) > 0 {
			st, f.statuses = f.statuses[0], f.statuses[1:]
		}
		res = append(res, st)
	}
	json.NewEncoder(w).Encode(map[string]any{"results": res, "quota": map[string]int{"used_today": 1, "quota_per_day": 5000}})
}

func (f *fakeRelay) pushes() [][]relayclient.Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]relayclient.Notification(nil), f.got...)
}

func (f *fakeRelay) regs() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.registered
}

func (f *fakeRelay) name(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names[i]
}

func (f *fakeRelay) lastAuth() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.auths[len(f.auths)-1]
}

func relaySetup(t *testing.T) (*Notifier, *Relay, *fakeRelay, *store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	uid, _ := st.CreateUser(ctx, "u", "password-123")
	f := &fakeRelay{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	r := &Relay{Store: st, Log: log, Keyring: box, BaseURL: srv.URL, Origin: "https://rss.example.org/"}
	return &Notifier{Store: st, Log: log, Relay: r}, r, f, st, uid
}

func addDevice(t *testing.T, st *store.Store, uid int64, token, bundle string) *ecdh.PrivateKey {
	t.Helper()
	priv, _ := pushcrypto.GenerateKey()
	if err := st.SaveAPNSDevice(context.Background(), uid, store.APNSDevice{Token: token, Environment: "production",
		PublicKey: priv.PublicKey().Bytes(), BundleID: bundle, Origin: "https://reader.lan:8443"}); err != nil {
		t.Fatal(err)
	}
	return priv
}

// TestRelaySend registers on first use, sends one sealed notification per
// device with a key, and the payload opens with the device's private key.
func TestRelaySend(t *testing.T) {
	n, r, f, st, uid := relaySetup(t)
	ctx := context.Background()
	tokA, tokB := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	priv := addDevice(t, st, uid, tokA, "")
	st.SaveAPNSDevice(ctx, uid, store.APNSDevice{Token: tokB, Environment: "sandbox"}) // an old build, no key

	p := Payload{Title: "Field Notes", Body: strings.Repeat("The patience of a news desk. ", 200), Tag: "feed-12", Entry: "1797936443000667", Feed: 12}
	if got, err := n.Send(ctx, uid, p); err != nil || got != 1 {
		t.Fatalf("sent %d, %v", got, err)
	}
	if f.regs() != 1 || f.name(0) != "Correspondent at rss.example.org" {
		t.Fatalf("registration: %d %v", f.regs(), f.names)
	}
	ps := f.pushes()
	if len(ps) != 1 || len(ps[0]) != 1 {
		t.Fatalf("pushes %v: the device without a key must be skipped", ps)
	}
	nt := ps[0][0]
	if nt.Token != tokA || nt.Topic != DefaultTopic || nt.PushType != "alert" || nt.Environment != "production" || nt.Envelope == nil {
		t.Fatalf("notification %+v", nt)
	}
	if len(nt.CollapseID) != 16 || strings.Contains(nt.CollapseID, "feed") {
		t.Fatalf("collapse id %q is not opaque", nt.CollapseID)
	}
	pt, err := pushcrypto.Open(priv, *nt.Envelope)
	if err != nil {
		t.Fatal(err)
	}
	if len(pt) > pushcrypto.MaxPlaintext {
		t.Fatalf("plaintext %d bytes", len(pt))
	}
	var got pushcrypto.Payload
	json.Unmarshal(pt, &got)
	if got.Kind != pushcrypto.KindArticle || got.Server != "https://reader.lan:8443" || got.Title != "Field Notes" ||
		got.Entry != p.Entry || got.Feed != 12 || got.Thread != "feed-12" || time.Since(time.Unix(got.SentAt, 0)) > time.Minute ||
		!strings.HasSuffix(got.Body, "…") {
		t.Fatalf("payload %+v", got)
	}

	// The registration is kept, sealed: a new sender uses it, no new one.
	if v, _ := st.Setting(ctx, settingRelaySecret); v == "" || strings.Contains(v, "secret-1") {
		t.Fatalf("stored secret %q", v)
	}
	r2 := &Relay{Store: st, Log: r.Log, Keyring: r.Keyring, BaseURL: r.BaseURL, Origin: r.Origin}
	if r2.Send(ctx, uid, Payload{Title: "Correspondent", Body: "Working", Tag: "test"}) != 1 || f.regs() != 1 {
		t.Fatalf("second sender registered again: %d", f.regs())
	}
	ps = f.pushes()
	if a := f.lastAuth(); a != "Bearer srv_1.secret-1" {
		t.Fatalf("auth %q", a)
	}
	pt, _ = pushcrypto.Open(priv, *ps[1][0].Envelope)
	got = pushcrypto.Payload{}
	json.Unmarshal(pt, &got)
	if got.Kind != pushcrypto.KindTest || got.Entry != "" || got.Feed != 0 || got.Thread != "" {
		t.Fatalf("test payload %+v", got)
	}
}

// TestRelayOrigin falls back to the public URL for a device registered
// without an origin, sends a batch without an article to open, and uses the
// device's bundle ID as the topic.
func TestRelayOrigin(t *testing.T) {
	n, r, f, st, uid := relaySetup(t)
	r.Origin = "https://rss.example.org/"
	priv, _ := pushcrypto.GenerateKey()
	st.SaveAPNSDevice(context.Background(), uid, store.APNSDevice{Token: strings.Repeat("ab", 32), Environment: "production",
		PublicKey: priv.PublicKey().Bytes(), BundleID: "org.arenzana.correspondent.dev"})
	n.Send(context.Background(), uid, Payload{Title: "Feed", Body: "3 new articles", Tag: "feed-3", Feed: 3, Entry: "99"})
	nt := f.pushes()[0][0]
	var got pushcrypto.Payload
	pt, _ := pushcrypto.Open(priv, *nt.Envelope)
	json.Unmarshal(pt, &got)
	if got.Server != "https://rss.example.org" || got.Kind != pushcrypto.KindArticle || nt.Topic != "org.arenzana.correspondent.dev" {
		t.Fatalf("payload %+v, topic %q", got, nt.Topic)
	}
	n.Send(context.Background(), uid, Payload{Title: "Feed", Body: "3 new articles", Tag: "feed-3", Feed: 3})
	got = pushcrypto.Payload{}
	pt, _ = pushcrypto.Open(priv, *f.pushes()[1][0].Envelope)
	json.Unmarshal(pt, &got)
	if got.Kind != pushcrypto.KindArticles || got.Entry != "" || got.Feed != 3 || got.Thread != "feed-3" {
		t.Fatalf("batch payload %+v", got)
	}

	// Neither: no server to name, nothing sent.
	r.Origin = ""
	if got, _ := n.Send(context.Background(), uid, Payload{Title: "x", Tag: "test"}); got != 0 {
		t.Fatalf("sent %d without an origin", got)
	}
}

// TestRelayReregisters registers again after the relay refuses the stored
// credentials, and resends; credentials refused soon after registering
// don't start a registration loop.
func TestRelayReregisters(t *testing.T) {
	n, r, f, st, uid := relaySetup(t)
	ctx := context.Background()
	st.SetSetting(ctx, settingRelayID, "srv_old")
	st.SetSetting(ctx, settingRelaySecret, base64.StdEncoding.EncodeToString(r.Keyring.Seal([]byte("old"), relaySecretContext)))
	addDevice(t, st, uid, strings.Repeat("ab", 32), "")
	if got, _ := n.Send(ctx, uid, Payload{Title: "a", Tag: "test"}); got != 1 || f.regs() != 0 || f.lastAuth() != "Bearer srv_old.old" {
		t.Fatalf("stored credentials: sent %d, registered %d", got, f.regs())
	}
	f.mu.Lock()
	f.refuse = "srv_old.old"
	f.mu.Unlock()
	if got, _ := n.Send(ctx, uid, Payload{Title: "b", Tag: "test"}); got != 1 {
		t.Fatalf("sent %d after 401", got)
	}
	if f.regs() != 1 || r.serverID() != "srv_1" {
		t.Fatalf("registered %d, server %q", f.regs(), r.serverID())
	}
	if id, _ := st.Setting(ctx, settingRelayID); id != "srv_1" {
		t.Fatalf("stored id %q", id)
	}
	f.mu.Lock()
	f.refuse = "srv_1.secret-1"
	f.mu.Unlock()
	if got, _ := n.Send(ctx, uid, Payload{Title: "c", Tag: "test"}); got != 0 || f.regs() != 1 {
		t.Fatalf("sent %d, registered %d", got, f.regs())
	}
}

// TestRelayResults forgets gone devices, keeps one rejected for the wrong
// topic, and retries a temporary failure.
func TestRelayResults(t *testing.T) {
	n, r, f, st, uid := relaySetup(t)
	r.retryBase = 10 * time.Millisecond
	ctx := context.Background()
	gone, wrong, busy := strings.Repeat("aa", 32), strings.Repeat("bb", 32), strings.Repeat("cc", 32)
	addDevice(t, st, uid, gone, "")
	addDevice(t, st, uid, wrong, "")
	addDevice(t, st, uid, busy, "")
	f.statuses = []map[string]any{
		{"status": "gone", "reason": "Unregistered"},
		{"status": "rejected", "reason": "DeviceTokenNotForTopic"},
		{"status": "retry", "reason": "TooManyRequests"},
	}
	if got, _ := n.Send(ctx, uid, Payload{Title: "a", Tag: "feed-1", Feed: 1}); got != 0 {
		t.Fatalf("sent %d", got)
	}
	devs, _ := st.APNSDevices(ctx, uid)
	var left []string
	for _, d := range devs {
		left = append(left, d.Token)
	}
	if len(left) != 2 || left[0] != wrong || left[1] != busy {
		t.Fatalf("devices left %v: gone must go, the wrong-topic one must stay", left)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(f.pushes()) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	ps := f.pushes()
	if len(ps) != 2 || len(ps[1]) != 1 || ps[1][0].Token != busy {
		t.Fatalf("retry: %v", ps)
	}
}

// TestRelayRetryGivesUp stops after a few attempts.
func TestRelayRetryGivesUp(t *testing.T) {
	n, r, f, st, uid := relaySetup(t)
	r.retryBase = time.Millisecond
	addDevice(t, st, uid, strings.Repeat("aa", 32), "")
	for range 10 {
		f.statuses = append(f.statuses, map[string]any{"status": "retry"})
	}
	n.Send(context.Background(), uid, Payload{Title: "a", Tag: "test"})
	time.Sleep(200 * time.Millisecond)
	if got := len(f.pushes()); got != 1+relayRetries {
		t.Fatalf("%d attempts, want %d", got, 1+relayRetries)
	}
}

// TestRelayUnreadableSecret registers again when the keyring changed.
func TestRelayUnreadableSecret(t *testing.T) {
	n, r, f, st, uid := relaySetup(t)
	addDevice(t, st, uid, strings.Repeat("aa", 32), "")
	n.Send(context.Background(), uid, Payload{Title: "a", Tag: "test"})
	other, _ := secretbox.New(append(make([]byte, 31), 1))
	r2 := &Relay{Store: st, Log: r.Log, Keyring: other, BaseURL: r.BaseURL}
	if r2.Send(context.Background(), uid, Payload{Title: "b", Tag: "test"}) != 1 || f.regs() != 2 {
		t.Fatalf("registered %d", f.regs())
	}
}

func TestNotifierApple(t *testing.T) {
	n := &Notifier{}
	if ok, relay := n.Apple(); ok || relay {
		t.Error("nothing set up")
	}
	n.Relay = &Relay{}
	if ok, relay := n.Apple(); !ok || !relay {
		t.Error("relay")
	}
}
