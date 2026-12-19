package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

// adminCode makes an access code for uid through the admin API.
func adminCode(t *testing.T, e *env, admin *http.Client, uid int64, days int) (string, int64) {
	t.Helper()
	r := expect(t, e.do(t, admin, "POST", "/api/v1/admin/access-codes", fmt.Sprintf(`{"userId":%d,"note":"App Review","days":%d}`, uid, days), true), 200)
	out := decodeJSON[struct {
		Code string
		Info struct{ ID int64 }
	}](t, r)
	if len(out.Code) < 30 {
		t.Fatalf("code %q", out.Code)
	}
	return out.Code, out.Info.ID
}

func TestAccessCodes(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user(t, "ada")
	bob, _ := e.user(t, "bob")
	ctx := context.Background()
	review, _ := e.store.CreateUser(ctx, "appreview", "password-nobody-knows")

	// Only admins make and revoke codes.
	for _, req := range [][2]string{{"POST", "/api/v1/admin/access-codes"}, {"DELETE", "/api/v1/admin/access-codes/1"}, {"POST", "/api/v1/admin/accounts/1/demo-reset"}} {
		if r := e.do(t, bob, req[0], req[1], `{}`, true); r.StatusCode != http.StatusForbidden {
			t.Errorf("reader %s %s: %d", req[0], req[1], r.StatusCode)
		}
	}
	expect(t, e.do(t, admin, "POST", "/api/v1/admin/access-codes", `{"userId":999}`, true), 404)
	expect(t, e.do(t, admin, "POST", "/api/v1/admin/access-codes", fmt.Sprintf(`{"userId":%d,"days":400}`, review), true), 400)
	code, id := adminCode(t, e, admin, review, 30)

	// The admin sees it, never the code itself.
	list := body(t, e.do(t, admin, "GET", "/api/v1/admin/accounts", "", false))
	if !strings.Contains(list, `"accessCodes":[{"id":`) || strings.Contains(list, code) {
		t.Fatalf("admin list: %s", list)
	}

	// The web: username and code sign in, as the code's account.
	jar, _ := cookiejar.New(nil)
	web := &http.Client{Jar: jar}
	expect(t, e.do(t, web, "POST", "/api/v1/session", fmt.Sprintf(`{"username":"bob","code":%q}`, code), true), 401)
	expect(t, e.do(t, web, "POST", "/api/v1/session", fmt.Sprintf(`{"username":"appreview","code":%q}`, strings.ToUpper(code)), true), 200)
	if me := body(t, e.do(t, web, "GET", "/api/v1/me", "", false)); !strings.Contains(me, `"username":"appreview"`) {
		t.Fatalf("me: %s", me)
	}
	if s := body(t, e.do(t, web, "GET", "/api/v1/sessions", "", false)); !strings.Contains(s, "(access code)") {
		t.Errorf("session isn't labelled: %s", s)
	}

	// The apps: the same exchange for a token.
	r := expect(t, e.do(t, &http.Client{}, "POST", "/api/v1/tokens/login", fmt.Sprintf(`{"username":"appreview","code":%q,"name":"iPhone"}`, code), false), 200)
	token := decodeJSON[struct{ Token string }](t, r).Token
	expect(t, bearer(t, e, token, "GET", "/api/v1/tree", ""), 200)

	// Revoking the code ends both at once.
	expect(t, e.do(t, admin, "DELETE", fmt.Sprintf("/api/v1/admin/access-codes/%d", id), "", true), 204)
	expect(t, e.do(t, web, "GET", "/api/v1/me", "", false), 401)
	expect(t, bearer(t, e, token, "GET", "/api/v1/tree", ""), 401)
	expect(t, e.do(t, &http.Client{}, "POST", "/api/v1/session", fmt.Sprintf(`{"code":%q}`, code), true), 401)
}

func TestAccessCodeThrottled(t *testing.T) {
	e := newEnv(t)
	anon := &http.Client{}
	for i := range 10 {
		r := e.do(t, anon, "POST", "/api/v1/session", `{"username":"x","code":"aaaa-bbbb-cccc-dddd-eeee-ffff-gggg"}`, true)
		if r.StatusCode != 401 {
			t.Fatalf("try %d: %d", i, r.StatusCode)
		}
	}
	expect(t, e.do(t, anon, "POST", "/api/v1/session", `{"code":"x"}`, true), 429)
	expect(t, e.do(t, anon, "POST", "/api/v1/tokens/login", `{"code":"x"}`, false), 429)
}

func TestDeleteOwnAccount(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user(t, "ada")
	bob, _ := e.user(t, "bob")
	ctx := context.Background()
	bobID, _ := e.store.UserIDByName(ctx, "bob")

	expect(t, e.do(t, bob, "DELETE", "/api/v1/account", `{"username":"ada","password":"password-bob"}`, true), 400)
	expect(t, e.do(t, bob, "DELETE", "/api/v1/account", `{"username":"bob","password":"wrong"}`, true), 401)
	expect(t, e.do(t, bob, "DELETE", "/api/v1/account", `{"username":"bob","password":"password-bob"}`, false), 403) // no CSRF header
	expect(t, e.do(t, bob, "DELETE", "/api/v1/account", `{"username":"bob","password":"password-bob"}`, true), 204)
	if _, err := e.store.UserByID(ctx, bobID); err == nil {
		t.Fatal("bob's account is still there")
	}
	expect(t, e.do(t, bob, "GET", "/api/v1/me", "", false), 401)

	// The last admin can't.
	expect(t, e.do(t, admin, "DELETE", "/api/v1/account", `{"username":"ada","password":"password-ada"}`, true), 409)

	// From the apps, with a token and the password again; a read-only token can't.
	carolID, _ := e.store.CreateUser(ctx, "carol", "password-carol")
	read, _, _ := e.store.CreateToken(ctx, carolID, "r", "read")
	expect(t, bearer(t, e, read, "DELETE", "/api/v1/account", `{"username":"carol","password":"password-carol"}`), 403)
	write, _, _ := e.store.CreateToken(ctx, carolID, "w", "write")
	expect(t, bearer(t, e, write, "DELETE", "/api/v1/account", `{"username":"carol","password":"password-carol"}`), 204)
	if _, err := e.store.UserByID(ctx, carolID); err == nil {
		t.Fatal("carol's account is still there")
	}
}

func TestDemoAccount(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.user(t, "ada")
	ctx := context.Background()
	review, _ := e.store.CreateUser(ctx, "appreview", "password-nobody-knows")
	expect(t, e.do(t, admin, "PATCH", fmt.Sprintf("/api/v1/admin/accounts/%d", review), `{"demo":true}`, true), 204)
	resets := 0
	e.api.ResetDemo = func(_ context.Context, uid int64) error {
		if uid != review {
			t.Errorf("reset %d", uid)
		}
		resets++
		return nil
	}
	expect(t, e.do(t, admin, "POST", "/api/v1/admin/accounts/1/demo-reset", "", true), 400) // ada isn't a demo
	expect(t, e.do(t, admin, "POST", fmt.Sprintf("/api/v1/admin/accounts/%d/demo-reset", review), "", true), 204)
	if resets != 1 {
		t.Fatal("not reset")
	}

	code, _ := adminCode(t, e, admin, review, 0)
	jar, _ := cookiejar.New(nil)
	demo := &http.Client{Jar: jar}
	expect(t, e.do(t, demo, "POST", "/api/v1/session", fmt.Sprintf(`{"username":"appreview","code":%q}`, code), true), 200)
	var me struct{ Demo bool }
	json.NewDecoder(e.do(t, demo, "GET", "/api/v1/me", "", false).Body).Decode(&me)
	if !me.Demo {
		t.Fatal("me doesn't say demo")
	}

	// It keeps nothing personal.
	for _, req := range [][3]string{
		{"PUT", "/api/v1/ai", `{"provider":"anthropic","key":"sk-x"}`},
		{"PUT", "/api/v1/speech", `{}`},
		{"PUT", "/api/v1/api-password", `{"password":"app-password-1"}`},
		{"POST", "/api/v1/tokens", `{"name":"x","scope":"read"}`},
		{"POST", "/api/v1/passkeys", `{}`},
		{"POST", "/api/v1/integrations", `{}`},
		{"PUT", "/api/v1/password", `{}`},
	} {
		r := e.do(t, demo, req[0], req[1], req[2], true)
		if r.StatusCode != http.StatusForbidden || !strings.Contains(body(t, r), "demo account") {
			t.Errorf("demo %s %s: %d", req[0], req[1], r.StatusCode)
		}
	}

	// Deleting it empties it and signs out, but the code still works for
	// the next reviewer.
	e.store.AddFeed(ctx, review, "https://example.org/feed", "", nil)
	expect(t, e.do(t, demo, "DELETE", "/api/v1/account", fmt.Sprintf(`{"username":"appreview","code":%q}`, code), true), 204)
	expect(t, e.do(t, demo, "GET", "/api/v1/me", "", false), 401)
	if feeds, _ := e.store.Feeds(ctx, review); len(feeds) != 0 {
		t.Fatal("feeds left")
	}
	expect(t, e.do(t, demo, "POST", "/api/v1/session", fmt.Sprintf(`{"username":"appreview","code":%q}`, code), true), 200)
}
