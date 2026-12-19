// Package demo keeps demo accounts, such as the one Apple's App Review
// signs in to, in a known sample state: a handful of public feeds in
// folders, articles already fetched, a few read and a few starred. Every
// night each demo account goes back to that state, whatever the last
// reviewer changed.
package demo

import (
	"context"
	"log/slog"
	"time"

	"github.com/arenzana/correspondent/internal/store"
)

// Feed is one sample subscription.
type Feed struct{ Folder, URL string }

// Samples are public, long-lived feeds with ordinary, broadly suitable
// articles: technology, science, design and culture.
var Samples = []Feed{
	{"Technology", "https://daringfireball.net/feeds/main"},
	{"Technology", "https://feeds.arstechnica.com/arstechnica/index"},
	{"Technology", "https://simonwillison.net/atom/everything/"},
	{"Science", "https://www.quantamagazine.org/feed/"},
	{"Science", "https://www.nasa.gov/feed/"},
	{"Design", "https://www.smashingmagazine.com/feed/"},
	{"Design", "https://alistapart.com/main/feed/"},
	{"Culture", "https://feeds.kottke.org/main"},
	{"Culture", "https://www.theverge.com/rss/index.xml"},
}

// Unread is how many of each feed's newest articles stay unread; older ones
// are marked read, as a reader keeping up would have them.
const Unread = 5

// Subscriber subscribes and fetches a feed at once (ingest.Service).
type Subscriber interface {
	Subscribe(ctx context.Context, userID int64, url, title string, folderID *int64) (int64, error)
}

// Service resets demo accounts.
type Service struct {
	Store  *store.Store
	Ingest Subscriber
	Log    *slog.Logger
	Feeds  []Feed // nil: Samples
}

// Reset empties a demo account (keeping it, its access codes and its
// sessions) and subscribes it to the samples again. A sample that can't be
// fetched now is still followed; the poller tries it again later.
func (s *Service) Reset(ctx context.Context, userID int64) error {
	if err := s.Store.ClearAccountData(ctx, userID, false); err != nil {
		return err
	}
	feeds := s.Feeds
	if feeds == nil {
		feeds = Samples
	}
	for _, f := range feeds {
		folder, err := s.Store.EnsureFolder(ctx, userID, f.Folder)
		if err != nil {
			return err
		}
		if _, err := s.Ingest.Subscribe(ctx, userID, f.URL, "", &folder); err != nil {
			s.Log.Warn("demo sample feed", "url", f.URL, "err", err)
		}
	}
	return s.livedIn(ctx, userID)
}

// livedIn leaves each feed's newest Unread articles unread, marks older
// ones read and stars a few, so every list in the app has something in it.
func (s *Service) livedIn(ctx context.Context, userID int64) error {
	feeds, err := s.Store.Feeds(ctx, userID)
	if err != nil {
		return err
	}
	var star []int64
	for i, f := range feeds {
		ids, _, err := s.Store.EntryIDs(ctx, store.Filter{UserID: userID, FeedID: f.ID, Limit: 2000})
		if err != nil {
			return err
		}
		// A first fetch leaves only the newest few of each feed unread.
		if _, err := s.Store.SetState(ctx, userID, "unread", ids[:min(len(ids), Unread)]); err != nil {
			return err
		}
		if len(ids) > Unread {
			if _, err := s.Store.SetState(ctx, userID, "read", ids[Unread:]); err != nil {
				return err
			}
		}
		// One starred article in every other feed: one unread, the next read.
		if i%2 == 0 && len(ids) > 1 {
			star = append(star, ids[min(len(ids)-1, 1+(i/2)%2*Unread)])
		}
	}
	_, err = s.Store.SetState(ctx, userID, "star", star)
	return err
}

// ResetAll resets every demo account.
func (s *Service) ResetAll(ctx context.Context) {
	ids, err := s.Store.DemoAccounts(ctx)
	if err != nil {
		s.Log.Error("demo accounts", "err", err)
		return
	}
	for _, id := range ids {
		if err := s.Reset(ctx, id); err != nil {
			s.Log.Error("demo reset", "user", id, "err", err)
		} else {
			s.Log.Info("demo account reset", "user", id)
		}
	}
}

// ResetHour is when, in UTC, demo accounts are reset: 04:00, the middle of
// the night in Europe and the evening before in California.
const ResetHour = 4

// NextReset is the first reset time after now.
func NextReset(now time.Time) time.Time {
	now = now.UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), ResetHour, 0, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

// Nightly resets every demo account at ResetHour each day until ctx ends.
func (s *Service) Nightly(ctx context.Context) {
	for {
		t := time.NewTimer(time.Until(NextReset(time.Now())))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
			s.ResetAll(ctx)
		}
	}
}
