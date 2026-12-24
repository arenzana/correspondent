package content

import (
	"strings"
	"testing"
)

func TestImageSources(t *testing.T) {
	for in, want := range map[string]string{
		`<img srcset="/a.jpg 1x, /b.jpg 2x">`:                                                               "https://s.example/b.jpg",
		`<img srcset="/s.jpg 400w, /m.jpg 1200w, /l.jpg 3000w">`:                                            "https://s.example/m.jpg",
		`<img srcset="/l.jpg 3000w, /xl.jpg 5000w">`:                                                        "https://s.example/l.jpg",
		`<img srcset="https://c.example/w_400,c_fit/a.jpg 400w, https://c.example/w_800,c_fit/a.jpg 800w">`: "https://c.example/w_800,c_fit/a.jpg",
		`<img srcset="/only.jpg">`:                                                                          "https://s.example/only.jpg",
		`<img src="data:image/gif;base64,R0" data-src="/real.jpg">`:                                         "https://s.example/real.jpg",
		`<picture><source srcset="/p.webp 1x"><img alt="x"></picture>`:                                      "https://s.example/p.webp",
		`<img src="/own.jpg" srcset="/big.jpg 2x">`:                                                         "https://s.example/own.jpg",
	} {
		r := Process(in, "https://s.example/p/")
		if !strings.Contains(r.HTML, `src="`+want+`"`) || r.ImageURL != want {
			t.Errorf("%s\n got %s (%s)\nwant %s", in, r.HTML, r.ImageURL, want)
		}
	}
	for _, bad := range []string{`<img srcset="javascript:alert(1) 1x">`, `<img data-src="javascript:alert(1)">`, `<img srcset=" , ,, ">`} {
		if r := Process(bad, "https://s.example/"); strings.Contains(r.HTML, "javascript") || r.ImageURL != "" {
			t.Errorf("%s gave %s (%s)", bad, r.HTML, r.ImageURL)
		}
	}
}

func TestFromText(t *testing.T) {
	got := FromText("One <b> & two\r\nline\n\n\nNext\n")
	if want := "<p>One &lt;b&gt; &amp; two<br>line</p><p>Next</p>"; got != want {
		t.Errorf("got %s", got)
	}
}
