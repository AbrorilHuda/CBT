package exam

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
)

var (
	// mediaRelPattern allows relative paths under /media/ using safe path segments (no "..", no leading dot).
	mediaRelPattern = regexp.MustCompile(`^(?:[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)(?:/[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)*$`)
	mediaSrcPattern = regexp.MustCompile(`^/media/(?:[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)(?:/[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)*$`)
	dimPattern      = regexp.MustCompile(`^\d{1,4}$`)
	spanPattern     = regexp.MustCompile(`^\d{1,3}$`)

	questionHTMLPolicy = newQuestionHTMLPolicy()
)

func newQuestionHTMLPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements(
		"p", "br",
		"strong", "em", "u",
		"sub", "sup",
		"ul", "ol", "li",
		"table", "thead", "tbody", "tr", "th", "td",
		"img",
	)
	p.AllowRelativeURLs(true)
	p.AllowURLSchemes() // Disallow all external/script schemes (http, https, javascript, data, etc.)
	p.AllowAttrs("src").Matching(mediaSrcPattern).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	p.AllowAttrs("width", "height").Matching(dimPattern).OnElements("img")
	p.AllowAttrs("colspan", "rowspan").Matching(spanPattern).OnElements("th", "td")
	return p
}

// SanitizeQuestionHTML strips any HTML tags/attributes outside the CAT content allowlist.
// Safe inline/display TeX delimiters \( ... \) and \[ ... \] are preserved as text.
func SanitizeQuestionHTML(raw string) string {
	if raw == "" {
		return ""
	}
	return questionHTMLPolicy.Sanitize(raw)
}

// SanitizeOptionsJSON sanitizes the "teks" HTML field inside each option object of opsi_json.
func SanitizeOptionsJSON(rawJSON string) (string, error) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || trimmed == "[]" || trimmed == "null" {
		return trimmed, nil
	}
	var opts []map[string]any
	if err := json.Unmarshal([]byte(trimmed), &opts); err != nil {
		return "", err
	}
	for i := range opts {
		if teks, ok := opts[i]["teks"].(string); ok {
			opts[i]["teks"] = SanitizeQuestionHTML(teks)
		}
	}
	out, err := json.Marshal(opts)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// NormalizeMediaName validates and normalizes a media path relative to the media directory.
// Returns "" if the input is empty or fails safe-path validation (e.g. contains "..").
func NormalizeMediaName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "/media/")
	s = strings.TrimPrefix(s, "/")
	if !mediaRelPattern.MatchString(s) {
		return ""
	}
	return s
}

func extractMediaFromHTML(raw string, seen map[string]struct{}) {
	if !strings.Contains(raw, "/media/") {
		return
	}
	z := html.NewTokenizer(strings.NewReader(raw))
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			tn, hasAttr := z.TagName()
			if !hasAttr || string(tn) != "img" {
				continue
			}
			for {
				k, v, more := z.TagAttr()
				if string(k) == "src" {
					val := strings.TrimSpace(string(v))
					if mediaSrcPattern.MatchString(val) {
						name := strings.TrimPrefix(val, "/media/")
						seen[name] = struct{}{}
					}
				}
				if !more {
					break
				}
			}
		}
	}
}

// ExtractMediaNames returns the deduplicated, sorted list of safe media file names
// referenced by a question's media column, HTML body, and options JSON.
func ExtractMediaNames(mediaField, isiHTML, opsiJSON string) []string {
	seen := make(map[string]struct{})
	if name := NormalizeMediaName(mediaField); name != "" {
		seen[name] = struct{}{}
	}
	extractMediaFromHTML(isiHTML, seen)

	trimmed := strings.TrimSpace(opsiJSON)
	if trimmed != "" && trimmed != "[]" && trimmed != "null" {
		var opts []map[string]any
		if err := json.Unmarshal([]byte(trimmed), &opts); err == nil {
			for _, o := range opts {
				if teks, ok := o["teks"].(string); ok {
					extractMediaFromHTML(teks, seen)
				}
				if m, ok := o["media"].(string); ok {
					if name := NormalizeMediaName(m); name != "" {
						seen[name] = struct{}{}
					}
				}
			}
		}
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
