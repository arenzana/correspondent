package ingest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arenzana/correspondent/internal/store"
)

func TestFollowsATextFile(t *testing.T) {
	var body, kind atomic.Value
	body.Store("one\ntwo\n")
	kind.Store("text/plain; charset=utf-8")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", kind.Load().(string))
		w.Write([]byte(body.Load().(string)))
	}))
	defer srv.Close()
	svc, st, uid := newService(t)
	ctx := context.Background()
	address := srv.URL + "/NEWS.txt"

	c, err := svc.Discover(ctx, uid, address)
	if err != nil || len(c) != 1 || !c[0].Text || c[0].Title != "NEWS.txt (127.0.0.1)" {
		t.Fatalf("discover: %+v %v", c, err)
	}
	id, err := svc.Subscribe(ctx, uid, c[0].URL, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	poll := func() (store.Feed, []store.Entry) {
		t.Helper()
		f, err := st.Feed(ctx, uid, id)
		if err != nil {
			t.Fatal(err)
		}
		svc.Poll(ctx, *f)
		f, _ = st.Feed(ctx, uid, id)
		es, _, err := st.Entries(ctx, store.Filter{UserID: uid, FeedID: id, Limit: 50}, true)
		if err != nil {
			t.Fatal(err)
		}
		return *f, es
	}
	f, es := poll() // unchanged since subscribing
	if !f.Text || f.LastError != "" || len(es) != 1 || es[0].Read || !strings.Contains(es[0].Content, "one\ntwo") {
		t.Fatalf("first version: %+v %+v", f, es)
	}
	// Each change is an article, even one that undoes the last.
	for i, v := range []string{"one\nTWO", "one\ntwo", "one\nTWO"} {
		body.Store(v)
		if _, es = poll(); len(es) != i+2 || es[0].Title != "1 line added, 1 removed" || !strings.Contains(es[0].Content, "<ins>+ ") {
			t.Fatalf("change %d: %d articles, %+v", i, len(es), es[0])
		}
	}
	// A page in the file's place is an error, not a change.
	kind.Store("text/html")
	body.Store("<!DOCTYPE html><p>gone")
	if f, es = poll(); f.LastError == "" || len(es) != 4 {
		t.Fatalf("html in its place: %+v, %d articles", f, len(es))
	}
}

// A feed that has articles stays a feed when its address serves text.
func TestFeedServingTextStaysAFeed(t *testing.T) {
	var broken atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("Back soon"))
			return
		}
		w.Write([]byte(rssBody("a")))
	}))
	defer srv.Close()
	svc, st, uid := newService(t)
	ctx := context.Background()
	id, err := svc.Subscribe(ctx, uid, srv.URL, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	broken.Store(true)
	f, _ := st.Feed(ctx, uid, id)
	svc.Poll(ctx, *f)
	if f, _ = st.Feed(ctx, uid, id); f.Text || f.LastError == "" {
		t.Fatalf("%+v", f)
	}
}
