package api

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivacyContact(t *testing.T) {
	for contact, want := range map[string]string{
		"privacy@example.org":         `<a href="mailto:privacy@example.org">privacy@example.org</a>`,
		"https://example.org/contact": `<a href="https://example.org/contact">`,
		"Ask Ada at the club":         `Write to Ask Ada at the club.`,
		`<script>x</script>`:          `&lt;script&gt;`,
		"":                            "Ask the person who runs this server",
	} {
		a := &API{PublicURL: "https://rss.example.org", PrivacyContact: contact}
		w := httptest.NewRecorder()
		a.Privacy(w, httptest.NewRequest("GET", "/privacy", nil))
		b, _ := io.ReadAll(w.Result().Body)
		page := string(b)
		if !strings.Contains(page, want) || !strings.Contains(page, "at rss.example.org") {
			t.Errorf("contact %q: page lacks %q", contact, want)
		}
		if strings.Contains(page, "<script>") {
			t.Errorf("contact %q got through unescaped", contact)
		}
	}
}
