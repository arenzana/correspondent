package feed

import (
	"strings"
	"testing"
	"time"
)

func TestJSONFeedText(t *testing.T) {
	p, err := Parse([]byte(`{"version":"https://jsonfeed.org/version/1.1","title":"T","items":[
		{"id":"1","title":"a","content_text":"use <b> & go\n\nsecond"},
		{"id":"2","title":"b","content_html":"<p>as <em>is</em></p>","content_text":"as is"}]}`), "https://s.example/feed")
	if err != nil {
		t.Fatal(err)
	}
	if c := p.Items[0].Content; !strings.Contains(c, "use &lt;b&gt; &amp; go</p>") || !strings.Contains(c, "<p>second</p>") {
		t.Errorf("text item: %s", c)
	}
	if c := p.Items[1].Content; !strings.Contains(c, "<em>is</em>") {
		t.Errorf("html item: %s", c)
	}
}

func TestDublinCoreDates(t *testing.T) {
	p, err := Parse([]byte(`<rss version="2.0" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/"><channel><title>T</title>
		<item><title>a</title><guid>1</guid><dcterms:created>2026-01-02T03:04:05Z</dcterms:created><dcterms:modified>2026-05-05</dcterms:modified></item>
		<item><title>b</title><guid>2</guid><dcterms:modified>2026-01-02</dcterms:modified></item>
		<item><title>c</title><guid>3</guid><dc:created>2026-01-02</dc:created></item>
		<item><title>d</title><guid>4</guid><pubDate>Sun, 01 Feb 2026 00:00:00 GMT</pubDate><dcterms:created>2020-01-01</dcterms:created></item>
		<item><title>e</title><guid>5</guid></item></channel></rss>`), "https://s.example/feed")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"2026-01-02", "2026-01-02", "2026-01-02", "2026-02-01", "0001-01-01"} {
		if got := p.Items[i].PublishedAt.UTC().Format(time.DateOnly); got != want {
			t.Errorf("%s: %s, want %s", p.Items[i].Title, got, want)
		}
	}
}
