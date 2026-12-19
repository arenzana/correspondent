package demo

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/arenzana/correspondent/internal/store"
)

// fakeIngest subscribes and "fetches" three articles per feed, failing one.
type fakeIngest struct{ st *store.Store }

func (f fakeIngest) Subscribe(ctx context.Context, uid int64, url, title string, folder *int64) (int64, error) {
	if url == "https://down.example/feed" {
		return 0, errors.New("unreachable")
	}
	id, err := f.st.AddFeed(ctx, uid, url, title, folder)
	if err != nil {
		return 0, err
	}
	var entries []store.NewEntry
	for i := range 30 {
		entries = append(entries, store.NewEntry{GUID: url + string(rune('a'+i)), Title: "Article", Enclosures: "[]"})
	}
	_, _, err = f.st.UpsertEntries(ctx, id, entries, time.Time{})
	return id, err
}

func TestReset(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.CreateUser(ctx, "ada", "password-ada-1")
	review, _ := st.CreateUser(ctx, "appreview", "password-unknown-1")
	st.SetDemo(ctx, review, true)
	s := &Service{Store: st, Ingest: fakeIngest{st}, Log: slog.New(slog.DiscardHandler), Feeds: []Feed{
		{"Technology", "https://one.example/feed"}, {"Technology", "https://two.example/feed"}, {"Science", "https://down.example/feed"},
	}}

	// Whatever the reviewer left, a reset brings back the samples.
	st.AddFeed(ctx, review, "https://reviewer.example/feed", "", nil)
	st.SetPrefs(ctx, review, `{"theme":"night"}`)
	session, _ := st.CreateSession(ctx, review, "web", time.Hour)
	for range 2 { // and twice is the same as once
		s.ResetAll(ctx)
	}
	feeds, _ := st.Feeds(ctx, review)
	if len(feeds) != 2 {
		t.Fatalf("%d feeds", len(feeds))
	}
	folders, _ := st.Folders(ctx, review)
	if len(folders) != 2 {
		t.Fatalf("%d folders (a sample that failed keeps its folder)", len(folders))
	}
	if u, _ := st.UserByID(ctx, review); u.Prefs != "{}" {
		t.Fatalf("prefs %s", u.Prefs)
	}
	unread, _, _ := st.EntryIDs(ctx, store.Filter{UserID: review, State: store.StateUnread})
	starred, _, _ := st.EntryIDs(ctx, store.Filter{UserID: review, State: store.StateStarred})
	if len(unread) != 2*Unread || len(starred) != 1 {
		t.Fatalf("%d unread, %d starred", len(unread), len(starred))
	}
	if _, err := st.SessionUser(ctx, session, "web"); err != nil {
		t.Fatal("the reset signed the reviewer out")
	}
	// Other accounts are left alone.
	if ids, _ := st.DemoAccounts(ctx); len(ids) != 1 {
		t.Fatal(ids)
	}
}

func TestNextReset(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-19T03:59:00Z":      "2026-12-19T04:00:00Z",
		"2026-12-19T04:00:00Z":      "2026-12-20T04:00:00Z",
		"2026-12-31T22:00:00Z":      "2027-01-01T04:00:00Z",
		"2026-12-19T05:30:00+02:00": "2026-12-19T04:00:00Z", // 03:30 UTC
	} {
		n, _ := time.Parse(time.RFC3339, now)
		if got := NextReset(n).Format(time.RFC3339); got != want {
			t.Errorf("after %s: %s, want %s", now, got, want)
		}
	}
}
