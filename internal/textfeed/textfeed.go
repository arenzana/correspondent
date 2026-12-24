// Package textfeed follows a plain text file (a changelog, a policy, a word
// list) as a feed: its first version is an article, and so is what changed
// in each later one.
package textfeed

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/arenzana/correspondent/internal/content"
)

const (
	// maxFile is the largest file followed: each feed keeps a copy.
	maxFile = 1 << 20
	// maxLines bounds what one article shows.
	maxLines = 1500
	// maxCells bounds the comparison's table; past it, the part that
	// differs is shown as removed and added whole.
	maxCells = 4_000_000
	around   = 3 // unchanged lines shown around a change
)

// Read returns a response's text if it is a plain text file, by its type
// and its content, with line endings and trailing space made uniform.
func Read(body []byte, contentType string) (string, bool) {
	kind, _, err := mime.ParseMediaType(contentType)
	if err != nil || (kind != "text/plain" && kind != "text/markdown" && kind != "text/x-markdown") || len(body) > maxFile {
		return "", false
	}
	if !utf8.Valid(body) {
		r, err := charset.NewReader(bytes.NewReader(body), contentType)
		if err != nil {
			return "", false
		}
		if body, err = io.ReadAll(r); err != nil {
			return "", false
		}
	}
	text := strings.TrimPrefix(string(body), "\ufeff")
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = strings.TrimRight(text, " \t\n")
	// Markup served as text is a broken feed or page, not a text file.
	if text == "" || strings.ContainsRune(text, 0) || strings.HasPrefix(strings.TrimSpace(text), "<") {
		return "", false
	}
	return text, true
}

// Name is what to call a file: its name and its site.
func Name(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	if base := path.Base(u.Path); base != "." && base != "/" {
		return base + " (" + host + ")"
	}
	return host
}

// Whole is a file's first article.
func Whole(text string) (htmlText, excerpt string) {
	lines := strings.Split(text, "\n")
	cut := len(lines) > maxLines
	if cut {
		lines = lines[:maxLines]
	}
	var b strings.Builder
	b.WriteString("<pre>\n" + html.EscapeString(strings.Join(lines, "\n")) + "</pre>")
	if cut {
		b.WriteString("<p>The file goes on.</p>")
	}
	return b.String(), content.Excerpt(strings.Join(strings.Fields(strings.Join(lines[:min(len(lines), 40)], " ")), " "), 320)
}

type op struct {
	kind byte // ' ', '+' or '-'
	line string
}

// Changes describes how a file changed. Each line starts with + or −, so
// it reads the same in an app that doesn't style <ins> and <del>.
func Changes(before, after string) (title, htmlText, excerpt string) {
	ops := diff(strings.Split(before, "\n"), strings.Split(after, "\n"))
	added, removed := 0, 0
	show := make([]bool, len(ops))
	var words []string
	for i, o := range ops {
		if o.kind == ' ' {
			continue
		}
		if o.kind == '+' {
			added++
		} else {
			removed++
		}
		if t := strings.Join(strings.Fields(o.line), " "); t != "" && o.kind == '+' && len(words) < 20 {
			words = append(words, t)
		}
		for j := max(0, i-around); j <= min(len(ops)-1, i+around); j++ {
			show[j] = true
		}
	}
	var b strings.Builder
	open, shown, cut := false, 0, false
	for i, o := range ops {
		if !show[i] {
			if open {
				b.WriteString("</pre>")
				open = false
			}
			continue
		}
		if shown == maxLines {
			cut = true
			break
		}
		shown++
		if !open {
			b.WriteString("<pre>\n")
			open = true
		} else {
			b.WriteByte('\n')
		}
		line := html.EscapeString(o.line)
		switch o.kind {
		case '+':
			b.WriteString("<ins>+ " + line + "</ins>")
		case '-':
			b.WriteString("<del>− " + line + "</del>")
		default:
			b.WriteString("  " + line)
		}
	}
	if open {
		b.WriteString("</pre>")
	}
	if cut {
		b.WriteString("<p>There are more changes than fit here.</p>")
	}
	switch {
	case removed == 0:
		title = lines(added) + " added"
	case added == 0:
		title = lines(removed) + " removed"
	default:
		title = fmt.Sprintf("%s added, %d removed", lines(added), removed)
	}
	return title, b.String(), content.Excerpt(strings.Join(words, " "), 320)
}

func lines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}

// diff compares lines by their longest common subsequence.
func diff(a, b []string) []op {
	var head, tail []op
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		head = append(head, op{' ', a[0]})
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		tail = append(tail, op{' ', a[len(a)-1]})
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	out := head
	i, j := 0, 0
	if len(a)*len(b) <= maxCells {
		w := len(b) + 1
		common := make([]int32, (len(a)+1)*w) // of a[i:] and b[j:]
		for i := len(a) - 1; i >= 0; i-- {
			for j := len(b) - 1; j >= 0; j-- {
				if a[i] == b[j] {
					common[i*w+j] = common[(i+1)*w+j+1] + 1
				} else {
					common[i*w+j] = max(common[(i+1)*w+j], common[i*w+j+1])
				}
			}
		}
		for i < len(a) && j < len(b) {
			switch {
			case a[i] == b[j]:
				out = append(out, op{' ', a[i]})
				i, j = i+1, j+1
			case common[(i+1)*w+j] >= common[i*w+j+1]:
				out = append(out, op{'-', a[i]})
				i++
			default:
				out = append(out, op{'+', b[j]})
				j++
			}
		}
	}
	for ; i < len(a); i++ {
		out = append(out, op{'-', a[i]})
	}
	for ; j < len(b); j++ {
		out = append(out, op{'+', b[j]})
	}
	for k := len(tail) - 1; k >= 0; k-- {
		out = append(out, tail[k])
	}
	return out
}
