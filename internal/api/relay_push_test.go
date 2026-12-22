package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arenzana/correspondent/internal/push"
	"github.com/arenzana/correspondent/internal/push/pushcrypto"
	"github.com/arenzana/correspondent/internal/push/relayclient"
	"github.com/arenzana/correspondent/internal/ratelimit"
	"github.com/arenzana/correspondent/internal/store"
)

// TestRelayNotifications registers an Apple device with its public key on a
// server without an APNs key, and delivers the test notification sealed to
// it through the relay.
func TestRelayNotifications(t *testing.T) {
	var mu sync.Mutex
	var got []relayclient.Notification
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/v1/servers" {
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"server_id":"srv_1","secret":"s","quota_per_day":5000}`))
			return
		}
		var in struct {
			Notifications []relayclient.Notification `json:"notifications"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		got = append(got, in.Notifications...)
		res := make([]map[string]string, len(in.Notifications))
		for i := range res {
			res[i] = map[string]string{"status": "sent"}
		}
		json.NewEncoder(w).Encode(map[string]any{"results": res})
	}))
	t.Cleanup(relay.Close)

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.DiscardHandler)
	a := &API{Store: st, Log: log, Limiter: ratelimit.New(10, time.Minute),
		ClientIP: ratelimit.ClientIP{Trusted: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}},
		Push:     &push.Notifier{Store: st, Log: log, Relay: &push.Relay{Store: st, Log: log, BaseURL: relay.URL}}}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	e := &aiEnv{srv: srv, store: st}
	alice := e.login(t, "alice")

	status := decodeInto[map[string]any](t, e.call(t, alice, "GET", "/api/v1/push", nil))
	if status["apple"] != true || status["relay"] != true {
		t.Fatalf("status: %v", status)
	}

	priv, _ := pushcrypto.GenerateKey()
	key := base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
	token := strings.Repeat("ab", 32)
	for name, body := range map[string]map[string]string{
		"short key":    {"token": token, "environment": "production", "publicKey": base64.StdEncoding.EncodeToString(make([]byte, 31))},
		"not base64":   {"token": token, "environment": "production", "publicKey": "not base64!"},
		"bundle":       {"token": token, "environment": "production", "bundleId": "no dots here"},
		"bundle slash": {"token": token, "environment": "production", "bundleId": "org.example/x"},
		"long bundle":  {"token": token, "environment": "production", "bundleId": "org." + strings.Repeat("a", 152)},
	} {
		if r := e.call(t, alice, "POST", "/api/v1/push/apple", body); r.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", name, r.StatusCode)
		}
	}

	// Registered through a trusted proxy: the forwarded address is the origin.
	b, _ := json.Marshal(map[string]string{"token": token, "environment": "sandbox", "publicKey": key, "bundleId": "org.arenzana.correspondent"})
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/push/apple", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Correspondent", "1")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "reader.lan:8443")
	if r, err := alice.Do(req); err != nil || r.StatusCode >= 300 {
		t.Fatalf("register: %v %v", r, err)
	}
	devs, _ := st.APNSDevices(ctx, mustUser(t, st, "alice"))
	if len(devs) != 1 || !bytes.Equal(devs[0].PublicKey, priv.PublicKey().Bytes()) || devs[0].BundleID != "org.arenzana.correspondent" ||
		devs[0].Origin != "https://reader.lan:8443" || devs[0].Environment != "sandbox" {
		t.Fatalf("device: %+v", devs)
	}

	sent := decodeInto[map[string]int](t, e.call(t, alice, "POST", "/api/v1/push/test", nil))
	mu.Lock()
	defer mu.Unlock()
	if sent["sent"] != 1 || len(got) != 1 || got[0].Token != token || got[0].Topic != "org.arenzana.correspondent" || got[0].Envelope == nil {
		t.Fatalf("test notification: %v, relay got %+v", sent, got)
	}
	p, err := pushcrypto.OpenPayload(priv, *got[0].Envelope)
	if err != nil || p.Kind != pushcrypto.KindTest || p.Server != "https://reader.lan:8443" || p.Title != "Correspondent" {
		t.Fatalf("payload %+v %v", p, err)
	}
}

// TestDeviceOrigin derives the address the app reached the server at.
func TestDeviceOrigin(t *testing.T) {
	trusted := ratelimit.ClientIP{Trusted: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	for _, c := range []struct {
		name   string
		a      *API
		remote string
		host   string
		hdr    map[string]string
		want   string
	}{
		{"plain", &API{}, "192.0.2.1:1", "reader.lan:8080", nil, "http://reader.lan:8080"},
		{"secure", &API{Secure: true}, "192.0.2.1:1", "rss.example.org", nil, "https://rss.example.org"},
		{"untrusted proxy", &API{ClientIP: trusted}, "192.0.2.1:1", "rss.example.org",
			map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "evil.example"}, "http://rss.example.org"},
		{"trusted proxy", &API{ClientIP: trusted}, "10.1.2.3:1", "backend:8080",
			map[string]string{"X-Forwarded-Proto": "https, http", "X-Forwarded-Host": "alias.example.org"}, "https://alias.example.org"},
		{"bad host falls back", &API{ClientIP: trusted, PublicURL: "https://rss.example.org/"}, "10.1.2.3:1", "backend",
			map[string]string{"X-Forwarded-Host": "a/b"}, "https://rss.example.org"},
	} {
		r := httptest.NewRequest("POST", "/api/v1/push/apple", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if got := c.a.deviceOrigin(r); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestNoAppleNotifications: without an APNs key or the relay, the apps are
// told there's no way, and devices can't register.
func TestNoAppleNotifications(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.DiscardHandler)
	a := &API{Store: st, Log: log, Limiter: ratelimit.New(10, time.Minute), Push: &push.Notifier{Store: st, Log: log}}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	e := &aiEnv{srv: srv, store: st}
	alice := e.login(t, "alice")
	status := decodeInto[map[string]any](t, e.call(t, alice, "GET", "/api/v1/push", nil))
	if status["apple"] != false || status["relay"] != nil {
		t.Fatalf("status: %v", status)
	}
	if r := e.call(t, alice, "POST", "/api/v1/push/apple", map[string]string{"token": strings.Repeat("ab", 32), "environment": "production"}); r.StatusCode != http.StatusNotImplemented {
		t.Fatalf("register: %d", r.StatusCode)
	}
}
