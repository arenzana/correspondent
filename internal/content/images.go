package content

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxImageWidth is the widest srcset candidate worth taking: twice the
// reading column.
const maxImageWidth = 1600

// chooseSource gives an image that has no address of its own (or only an
// inline placeholder, as lazy-loading scripts leave) the one it keeps
// elsewhere: a data-src, its srcset, or the <source>s of its <picture>.
// srcset itself is never kept, since the policy can't check its addresses.
func chooseSource(img *html.Node) {
	if src := strings.TrimSpace(attr(img, "src")); src != "" && !strings.HasPrefix(strings.ToLower(src), "data:") {
		return
	}
	for _, key := range []string{"data-src", "data-lazy-src", "data-original"} {
		if v := strings.TrimSpace(attr(img, key)); v != "" && !strings.HasPrefix(strings.ToLower(v), "data:") {
			setAttr(img, "src", v)
			return
		}
	}
	sets := []string{attr(img, "srcset"), attr(img, "data-srcset")}
	if p := img.Parent; p != nil && p.DataAtom == atom.Picture {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.DataAtom == atom.Source {
				sets = append(sets, attr(c, "srcset"), attr(c, "data-srcset"))
			}
		}
	}
	for _, set := range sets {
		if u := fromSrcset(set); u != "" {
			setAttr(img, "src", u)
			return
		}
	}
}

// fromSrcset picks an image from a srcset: the largest up to maxImageWidth,
// or else the smallest above it. Addresses may contain commas, so it reads
// them as browsers do: up to white space, with trailing commas dropped.
func fromSrcset(set string) string {
	var best string
	var bestSize float64
	for {
		set = strings.TrimLeft(set, " \t\r\n\f,")
		if set == "" {
			return best
		}
		end := strings.IndexAny(set, " \t\r\n\f")
		if end < 0 {
			end = len(set)
		}
		u, descriptor := set[:end], ""
		set = set[end:]
		if trimmed := strings.TrimRight(u, ","); trimmed != u {
			u = trimmed
		} else {
			descriptor, set, _ = strings.Cut(set, ",")
		}
		if u == "" || strings.HasPrefix(strings.ToLower(u), "data:") {
			continue
		}
		size := srcsetSize(strings.TrimSpace(descriptor))
		if best == "" || (size <= maxImageWidth && (size > bestSize || bestSize > maxImageWidth)) ||
			(size > maxImageWidth && bestSize > maxImageWidth && size < bestSize) {
			best, bestSize = u, size
		}
	}
}

// srcsetSize is a candidate's width in pixels; a density counts as that
// many reading columns.
func srcsetSize(descriptor string) float64 {
	for _, d := range strings.Fields(descriptor) {
		n, err := strconv.ParseFloat(d[:len(d)-1], 64)
		if err != nil {
			continue
		}
		switch d[len(d)-1] {
		case 'w':
			return n
		case 'x':
			return n * maxImageWidth / 2
		}
	}
	return maxImageWidth / 2
}

// FromText turns plain text into HTML: a blank line starts a paragraph,
// and a line break stays one.
func FromText(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	var b strings.Builder
	var lines []string
	flush := func() {
		if len(lines) > 0 {
			b.WriteString("<p>" + strings.Join(lines, "<br>") + "</p>")
			lines = nil
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			flush()
			continue
		}
		lines = append(lines, html.EscapeString(line))
	}
	flush()
	return b.String()
}
