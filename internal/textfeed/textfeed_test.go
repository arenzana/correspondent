package textfeed

import (
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	if s, ok := Read([]byte("\ufeffa\r\nb \n\n"), "text/plain; charset=utf-8"); !ok || s != "a\nb" {
		t.Errorf("%q %v", s, ok)
	}
	if s, ok := Read([]byte("ma\xf1ana"), "text/plain; charset=iso-8859-1"); !ok || s != "mañana" {
		t.Errorf("latin-1: %q %v", s, ok)
	}
	for body, kind := range map[string]string{"hello": "text/html", "<rss>": "text/plain", "a\x00b": "text/plain", "  ": "text/plain", "x": ""} {
		if _, ok := Read([]byte(body), kind); ok {
			t.Errorf("%q as %q was read as a text file", body, kind)
		}
	}
}

func TestChanges(t *testing.T) {
	before := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15"
	after := strings.Replace(strings.Replace(before, "\n2\n", "\n2\n<b>new</b>\n", 1), "\n14\n", "\nfourteen\n", 1)
	title, h, excerpt := Changes(before, after)
	if title != "2 lines added, 1 removed" || excerpt != "<b>new</b> fourteen" {
		t.Errorf("%q %q", title, excerpt)
	}
	for _, want := range []string{"<ins>+ &lt;b&gt;new&lt;/b&gt;</ins>", "<del>− 14</del>", "<ins>+ fourteen</ins>"} {
		if !strings.Contains(h, want) {
			t.Errorf("no %s in %s", want, h)
		}
	}
	if strings.Count(h, "<pre>") != 2 || strings.Contains(h, "  8\n") {
		t.Errorf("want two hunks without the unchanged middle: %s", h)
	}
	if title, _, _ := Changes("a\nb", "a"); title != "1 line removed" {
		t.Error(title)
	}
	// Too different to compare line by line: still bounded and complete.
	if title, h, _ := Changes(strings.Repeat("a\n", 3000)+"x", strings.Repeat("b\n", 3000)+"y"); title != "3001 lines added, 3001 removed" || !strings.Contains(h, "more changes") {
		t.Error(title)
	}
}
