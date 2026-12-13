package exam

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSanitizeQuestionHTML_BlocksXSSAndExternalMedia(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		forbidden []string
	}{
		{
			name:      "script tag",
			input:     `<p>Halo</p><script>alert('xss')</script>`,
			forbidden: []string{"<script", "alert("},
		},
		{
			name:      "onerror event handler",
			input:     `<img src="/media/ok.webp" onerror="alert(1)" onclick="steal()">`,
			forbidden: []string{"onerror", "onclick", "alert(", "steal("},
		},
		{
			name:      "javascript url",
			input:     `<a href="javascript:alert(1)">klik</a><img src="javascript:alert(2)">`,
			forbidden: []string{"javascript:", "<a", "alert("},
		},
		{
			name:      "external http and data url",
			input:     `<img src="http://evil.local/x.png"><img src="https://evil.local/y.png"><img src="data:image/svg+xml,<svg/>">`,
			forbidden: []string{"http://", "https://", "data:", "evil.local"},
		},
		{
			name:      "path traversal in media src",
			input:     `<img src="/media/../cat.db"><img src="/media/sub/../../secret">`,
			forbidden: []string{"..", "cat.db", "secret"},
		},
		{
			name:      "svg and iframe",
			input:     `<svg onload="alert(1)"></svg><iframe src="/media/a.html"></iframe>`,
			forbidden: []string{"<svg", "onload", "<iframe"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeQuestionHTML(tc.input)
			lower := strings.ToLower(got)
			for _, bad := range tc.forbidden {
				if strings.Contains(lower, strings.ToLower(bad)) {
					t.Fatalf("sanitized HTML %q still contains forbidden %q", got, bad)
				}
			}
		})
	}
}

func TestSanitizeQuestionHTML_PreservesAllowlistAndTeX(t *testing.T) {
	input := `<p>Perhatikan rumus \(E = mc^2\) dan <strong>H<sub>2</sub>O</strong> serta x<sup>2</sup>.</p>` +
		`<p>Integral: \[\int_0^1 x^2\,dx = \frac{1}{3}\]</p>` +
		`<ul><li><em>Satu</em></li><li><u>Dua</u><br>Baris</li></ul>` +
		`<ol><li>Pertama</li></ol>` +
		`<table><thead><tr><th colspan="2">Data</th></tr></thead><tbody><tr><td>1</td><td rowspan="2">2</td></tr></tbody></table>` +
		`<img src="/media/soal-04.webp" alt="grafik" width="320" height="200">`

	got := SanitizeQuestionHTML(input)
	mustContain := []string{
		`\(E = mc^2\)`,
		`\[\int_0^1 x^2\,dx = \frac{1}{3}\]`,
		`<strong>H<sub>2</sub>O</strong>`,
		`x<sup>2</sup>`,
		`<em>Satu</em>`,
		`<u>Dua</u>`,
		`<br>`,
		`<ul>`, `<ol>`, `<li>`,
		`<table>`, `<thead>`, `<tbody>`, `<tr>`, `<th colspan="2">`, `<td rowspan="2">`,
		`src="/media/soal-04.webp"`,
		`alt="grafik"`,
		`width="320"`,
		`height="200"`,
	}
	for _, want := range mustContain {
		if !strings.Contains(got, want) {
			t.Fatalf("sanitized HTML missing %q\ngot: %s", want, got)
		}
	}
}

func TestSanitizeOptionsJSONAndExtractMediaNames(t *testing.T) {
	rawOpsi := `[
		{"kode":"A","teks":"<p>Opsi A <img src=\"/media/opsi-a.webp\" onerror=\"alert(1)\"></p><script>x()</script>"},
		{"kode":"B","teks":"<p>Rumus \\(a^2 + b^2 = c^2\\) <img src=\"http://evil/x.png\"></p>"}
	]`
	clean, err := SanitizeOptionsJSON(rawOpsi)
	if err != nil {
		t.Fatalf("SanitizeOptionsJSON: %v", err)
	}
	if strings.Contains(clean, "<script") || strings.Contains(clean, "onerror") || strings.Contains(clean, "http://evil") {
		t.Fatalf("sanitized options still unsafe: %s", clean)
	}
	var parsed []map[string]any
	if err := json.Unmarshal([]byte(clean), &parsed); err != nil {
		t.Fatalf("unmarshal sanitized options: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("expected 2 options, got %d", len(parsed))
	}
	if !strings.Contains(parsed[0]["teks"].(string), `/media/opsi-a.webp`) {
		t.Fatalf("expected safe media src preserved in option A: %v", parsed[0]["teks"])
	}

	isi := `<p>Lihat <img src="/media/inline-1.webp"> dan <img src="/media/soal-01.webp"> dan <img src="/media/../bad.png"></p>`
	names := ExtractMediaNames("soal-01.webp", isi, clean)
	want := []string{"inline-1.webp", "opsi-a.webp", "soal-01.webp"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("ExtractMediaNames = %v, want %v", names, want)
	}
}
