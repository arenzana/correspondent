package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/arenzana/correspondent/internal/push"
	"github.com/arenzana/correspondent/internal/push/pushcrypto"
	"github.com/arenzana/correspondent/internal/store"
)

// pushStatus returns the key a browser needs to subscribe, and whether the
// device identified by ?endpoint= is registered.
func (a *API) pushStatus(w http.ResponseWriter, r *http.Request) {
	if a.Push == nil {
		fail(w, http.StatusNotImplemented, "Notifications are not available on this server.")
		return
	}
	key, err := a.Push.PublicKey(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	subscribed := false
	if ep := r.URL.Query().Get("endpoint"); ep != "" {
		subscribed, _ = a.Store.HasPushSubscription(r.Context(), userID(r), ep)
	}
	apple, relay := a.Push.Apple()
	out := map[string]any{"publicKey": key, "subscribed": subscribed, "apple": apple}
	if relay {
		out["relay"] = true
	}
	reply(w, out)
}

// bundleID matches a reverse-DNS bundle ID such as org.arenzana.correspondent.
var bundleID = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)

// appleDevice registers (POST) or forgets (DELETE) an Apple app's device
// token for notifications. A device gives its public key when the server
// sends through the push relay, which can reach it only sealed to that key.
func (a *API) appleDevice(w http.ResponseWriter, r *http.Request) {
	if ok, _ := a.applePush(); !ok {
		fail(w, http.StatusNotImplemented, "Notifications to the Apple apps aren't set up on this server.")
		return
	}
	var in struct {
		Token       string `json:"token"`
		Environment string `json:"environment"`
		PublicKey   string `json:"publicKey"`
		BundleID    string `json:"bundleId"`
	}
	if !decode(w, r, &in) {
		return
	}
	// A device token is hex, 64 characters today; allow for longer ones.
	if len(in.Token) < 32 || len(in.Token) > 200 || strings.Trim(strings.ToLower(in.Token), "0123456789abcdef") != "" {
		fail(w, http.StatusBadRequest, "Invalid device token.")
		return
	}
	if r.Method == http.MethodDelete {
		a.result(w, a.Store.DeleteAPNSDevice(r.Context(), userID(r), in.Token))
		return
	}
	if in.Environment != "production" && in.Environment != "sandbox" {
		fail(w, http.StatusBadRequest, "The environment is production or sandbox.")
		return
	}
	d := store.APNSDevice{Token: in.Token, Environment: in.Environment, BundleID: in.BundleID, Origin: a.deviceOrigin(r)}
	if in.PublicKey != "" {
		key, err := pushcrypto.ParsePublicKey(in.PublicKey)
		if err != nil {
			fail(w, http.StatusBadRequest, "Invalid public key.")
			return
		}
		d.PublicKey = key
	}
	if in.BundleID != "" && (len(in.BundleID) > 155 || !bundleID.MatchString(in.BundleID)) {
		fail(w, http.StatusBadRequest, "Invalid bundle ID.")
		return
	}
	a.result(w, a.Store.SaveAPNSDevice(r.Context(), userID(r), d))
}

// deviceOrigin is the address the app reached the server at, as it signed
// in: sealed notifications name it, and the app shows only those from the
// server it is signed in to. A trusted proxy's X-Forwarded-Proto and
// X-Forwarded-Host count; CORRESPONDENT_PUBLIC_URL is the fallback.
func (a *API) deviceOrigin(r *http.Request) string {
	scheme, host := "http", r.Host
	if a.Secure || r.TLS != nil {
		scheme = "https"
	}
	if a.ClientIP.FromProxy(r) {
		first := func(h string) string { v, _, _ := strings.Cut(r.Header.Get(h), ","); return strings.TrimSpace(v) }
		if p := first("X-Forwarded-Proto"); p == "https" || p == "http" {
			scheme = p
		}
		if h := first("X-Forwarded-Host"); h != "" {
			host = h
		}
	}
	if u, err := url.Parse(scheme + "://" + host); err == nil && u.Host == host && host != "" && u.Path == "" {
		return scheme + "://" + host
	}
	if u, err := url.Parse(a.PublicURL); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return ""
}

func (a *API) applePush() (ok, relay bool) {
	if a.Push == nil {
		return false, false
	}
	return a.Push.Apple()
}

func (a *API) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	if a.Push == nil {
		fail(w, http.StatusNotImplemented, "Notifications are not available on this server.")
		return
	}
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !push.AllowedEndpoint(in.Endpoint) || len(in.Endpoint) > 2048 {
		fail(w, http.StatusBadRequest, "That isn't a push service this server sends to.")
		return
	}
	// A P-256 public key is 65 bytes; the auth secret 16.
	if p, err := base64.RawURLEncoding.DecodeString(in.Keys.P256dh); err != nil || len(p) != 65 {
		fail(w, http.StatusBadRequest, "Invalid subscription key.")
		return
	}
	if p, err := base64.RawURLEncoding.DecodeString(in.Keys.Auth); err != nil || len(p) != 16 {
		fail(w, http.StatusBadRequest, "Invalid subscription secret.")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		a.Push.SetSubject(r.Context(), origin)
	}
	ua := r.UserAgent()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	if err := a.Store.SavePushSubscription(r.Context(), userID(r), in.Endpoint, in.Keys.P256dh, in.Keys.Auth, ua); err != nil {
		a.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if !decode(w, r, &in) {
		return
	}
	a.result(w, a.Store.DeletePushSubscription(r.Context(), userID(r), in.Endpoint))
}

// pushTest sends a notification to the user's devices, to check the setup.
func (a *API) pushTest(w http.ResponseWriter, r *http.Request) {
	if a.Push == nil {
		fail(w, http.StatusNotImplemented, "Notifications are not available on this server.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	n, err := a.Push.Send(ctx, userID(r), push.Payload{
		Title: "Correspondent", Body: "Notifications are working on this device.", URL: "/", Tag: "test",
		Icon: "/icons/wire/icon-192.png",
	})
	if err != nil {
		a.internal(w, err)
		return
	}
	reply(w, map[string]any{"sent": n})
}
