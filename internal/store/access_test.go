package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := newCode()
		if err != nil {
			t.Fatal(err)
		}
		if n := NormalizeCode(c); len(n) != codeLength || strings.Count(c, "-") != codeLength/4-1 {
			t.Fatalf("code %q", c)
		}
		if strings.ContainsAny(c, "01ilo") {
			t.Fatalf("code %q has a hard-to-read character", c)
		}
		if seen[c] {
			t.Fatalf("code %q twice", c)
		}
		seen[c] = true
	}
	if NormalizeCode(" AB-cd 9 ") != "abcd9" {
		t.Fatal("NormalizeCode")
	}
}

func TestAccessCodes(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	admin, _ := s.CreateUser(ctx, "ada", "password-ada-1")
	review, _ := s.CreateUser(ctx, "appreview", "password-unknown-1")

	code, info, err := s.CreateAccessCode(ctx, review, "App Review", admin, 0)
	if err != nil || info.ExpiresAt != 0 || info.Username != "appreview" {
		t.Fatalf("create: %+v %v", info, err)
	}
	if _, _, err := s.CreateAccessCode(ctx, 999, "", admin, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("code for no account: %v", err)
	}

	// Typed loosely, with or without the username.
	for _, typed := range []string{code, strings.ToUpper(code), strings.ReplaceAll(code, "-", " ")} {
		u, codeID, err := s.CheckAccessCode(ctx, "appreview", typed)
		if err != nil || u.ID != review || codeID != info.ID {
			t.Fatalf("check %q: %v %v", typed, u, err)
		}
	}
	if _, _, err := s.CheckAccessCode(ctx, "", code); err != nil {
		t.Fatalf("without username: %v", err)
	}
	if _, _, err := s.CheckAccessCode(ctx, "ada", code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("someone else's username: %v", err)
	}
	last := "2"
	if strings.HasSuffix(code, last) {
		last = "3"
	}
	if _, _, err := s.CheckAccessCode(ctx, "appreview", code[:len(code)-1]+last); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong code: %v", err)
	}
	list, _ := s.AccessCodes(ctx)
	if len(list) != 1 || list[0].Uses != 4 || list[0].LastUsedAt == 0 || list[0].CreatedBy != "ada" {
		t.Fatalf("list %+v", list)
	}

	// Sessions and tokens opened with a code end when it's revoked.
	session, _ := s.CreateSession(ctx, review, "web", time.Hour)
	token, _, _ := s.CreateToken(ctx, review, "iPhone", ScopeWrite)
	other, _ := s.CreateSession(ctx, review, "web", time.Hour) // not from the code
	s.TieToAccessCode(ctx, session, info.ID)
	s.TieToAccessCode(ctx, token, info.ID)
	if _, err := s.SessionUser(ctx, session, "web"); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeAccessCode(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, session, "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session outlived its code: %v", err)
	}
	if _, _, err := s.TokenUser(ctx, token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token outlived its code: %v", err)
	}
	if _, err := s.SessionUser(ctx, other, "web"); err != nil {
		t.Fatalf("an unrelated session ended: %v", err)
	}
	if _, _, err := s.CheckAccessCode(ctx, "", code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked code still works: %v", err)
	}

	// An expired code opens nothing, and what it opened stops working.
	code2, info2, _ := s.CreateAccessCode(ctx, review, "", admin, time.Hour)
	session2, _ := s.CreateSession(ctx, review, "web", time.Hour)
	s.TieToAccessCode(ctx, session2, info2.ID)
	s.db.ExecContext(ctx, `UPDATE access_codes SET expires_at = ? WHERE id = ?`, time.Now().Unix()-1, info2.ID)
	if _, _, err := s.CheckAccessCode(ctx, "", code2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired code: %v", err)
	}
	if _, err := s.SessionUser(ctx, session2, "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session outlived its expired code: %v", err)
	}
	if list, _ := s.AccessCodes(ctx); len(list) != 0 {
		t.Fatalf("expired code listed: %+v", list)
	}

	// A disabled account says so only after a right code.
	code3, _, _ := s.CreateAccessCode(ctx, review, "", admin, 0)
	s.SetDisabled(ctx, review, true)
	if _, _, err := s.CheckAccessCode(ctx, "", code3); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	// Codes go with their account.
	s.DeleteAccount(ctx, review)
	var n int
	s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_codes`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d codes outlived their account", n)
	}
}

func TestDemoAccount(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	s.CreateUser(ctx, "ada", "password-ada-1")
	review, _ := s.CreateUser(ctx, "appreview", "password-unknown-1")
	if err := s.SetDemo(ctx, review, true); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.UserByID(ctx, review); !u.Demo || !s.IsDemo(ctx, review) {
		t.Fatal("not a demo account")
	}
	if ids, _ := s.DemoAccounts(ctx); len(ids) != 1 || ids[0] != review {
		t.Fatalf("demo accounts %v", ids)
	}

	// It follows a bounded number of feeds.
	for i := range DemoMaxFeeds {
		if _, err := s.AddFeed(ctx, review, "https://example.org/"+string(rune('a'+i)), "", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddFeed(ctx, review, "https://example.org/one-more", "", nil); !errors.Is(err, ErrDemoLimit) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, err := s.AddFeed(ctx, review, "https://example.org/a", "", nil); err != nil {
		t.Fatalf("a feed it already follows: %v", err)
	}

	// Clearing keeps the account and its codes, and empties the rest.
	code, _, _ := s.CreateAccessCode(ctx, review, "", 0, 0)
	session, _ := s.CreateSession(ctx, review, "web", time.Hour)
	s.CreateToken(ctx, review, "x", ScopeRead)
	s.SetPrefs(ctx, review, `{"theme":"night"}`)
	s.SetAPIPassword(ctx, review, "app-password-1")
	if err := s.ClearAccountData(ctx, review, false); err != nil {
		t.Fatal(err)
	}
	if feeds, _ := s.Feeds(ctx, review); len(feeds) != 0 {
		t.Fatalf("%d feeds left", len(feeds))
	}
	if tokens, _ := s.Tokens(ctx, review); len(tokens) != 0 {
		t.Fatal("tokens left")
	}
	if u, _ := s.UserByID(ctx, review); u.Prefs != "{}" || u.HasAPI {
		t.Fatalf("user %+v", u)
	}
	if _, err := s.SessionUser(ctx, session, "web"); err != nil {
		t.Fatal("a nightly clear signed the reviewer out")
	}
	if _, _, err := s.CheckAccessCode(ctx, "", code); err != nil {
		t.Fatal("the code went with the data")
	}
	s.ClearAccountData(ctx, review, true)
	if _, err := s.SessionUser(ctx, session, "web"); !errors.Is(err, ErrNotFound) {
		t.Fatal("endSessions kept the session")
	}
}
