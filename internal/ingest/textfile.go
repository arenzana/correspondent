package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/arenzana/correspondent/internal/content"
	"github.com/arenzana/correspondent/internal/feed"
	"github.com/arenzana/correspondent/internal/fetch"
	"github.com/arenzana/correspondent/internal/store"
	"github.com/arenzana/correspondent/internal/textfeed"
)

var errNotText = errors.New("the address no longer serves a text file")

// textCandidate offers a plain text file to follow for its changes.
func textCandidate(resp *fetch.Response) (Candidate, bool) {
	text, ok := textfeed.Read(resp.Body, resp.ContentType)
	if !ok {
		return Candidate{}, false
	}
	_, excerpt := textfeed.Whole(text)
	return Candidate{URL: resp.FinalURL, Title: textfeed.Name(resp.FinalURL), SiteURL: resp.FinalURL, ItemCount: 1,
		Description: content.Excerpt(excerpt, 140), Text: true}, true
}

// parseText reads a text file's new version: one article for what changed
// since the last, or none if nothing did. It returns the version to keep.
func (s *Service) parseText(ctx context.Context, resp *fetch.Response, f store.Feed) (*feed.Parsed, string, error) {
	text, ok := textfeed.Read(resp.Body, resp.ContentType)
	if !ok {
		return nil, "", errNotText
	}
	before, err := s.Store.TextBody(ctx, f.ID)
	if err != nil {
		return nil, "", err
	}
	p := &feed.Parsed{Title: textfeed.Name(resp.FinalURL), SiteURL: resp.FinalURL}
	if before == text {
		return p, text, nil
	}
	now := time.Now()
	e := store.NewEntry{URL: resp.FinalURL, PublishedAt: now, Enclosures: "[]"}
	if before == "" {
		e.Title = p.Title
		e.Content, e.Excerpt = textfeed.Whole(text)
		if t, err := http.ParseTime(resp.LastModified); err == nil && t.Before(now) {
			e.PublishedAt = t
		}
	} else {
		e.Title, e.Content, e.Excerpt = textfeed.Changes(before, text)
	}
	e.Content = content.Process(e.Content, resp.FinalURL).HTML
	sum := sha256.Sum256([]byte(before + "\x00" + text))
	e.ContentHash = hex.EncodeToString(sum[:])[:32]
	// A file can change back and forth, so its text alone doesn't name a change.
	e.GUID = "text:" + strconv.FormatInt(now.UnixMicro(), 10) + ":" + e.ContentHash
	p.Items = []store.NewEntry{e}
	return p, text, nil
}
