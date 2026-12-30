package pages

import (
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
)

var colourToken = regexp.MustCompile(`(--color-[a-z-]+):\s*#([0-9a-f]{6});`)

// luminance is the relative luminance of WCAG 2.1.
func luminance(t *testing.T, colour string) float64 {
	t.Helper()
	sum := 0.0
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		value, err := strconv.ParseUint(colour[2*i:2*i+2], 16, 8)
		if err != nil {
			t.Fatal(err)
		}
		part := float64(value) / 255
		if part <= 0.04045 {
			part /= 12.92
		} else {
			part = math.Pow((part+0.055)/1.055, 2.4)
		}
		sum += weight * part
	}
	return sum
}

func colours(css string) map[string]string {
	found := map[string]string{}
	for _, token := range colourToken.FindAllStringSubmatch(css, -1) {
		found[token[1]] = token[2]
	}
	return found
}

// WCAG 1.4.3 asks for 4.5:1 for text, and 1.4.11 for 3:1 for the edge of a control and the focus ring.
func TestContrastOfAllColours(t *testing.T) {
	t.Parallel()
	content, err := fs.ReadFile(adminui.Files, "static/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	light, dark, found := strings.Cut(string(content), "prefers-color-scheme: dark")
	if !found {
		t.Fatal("tokens.css has no dark mode")
	}
	pairs := []pair{{"--color-on-accent", "--color-accent", 4.5}}
	for _, back := range []string{"--color-background", "--color-surface"} {
		for _, text := range []string{"--color-text", "--color-text-muted", "--color-accent", "--color-error", "--color-success", "--color-waiting"} {
			pairs = append(pairs, pair{text, back, 4.5})
		}
		pairs = append(pairs, pair{"--color-border", back, 3})
	}
	for mode, css := range map[string]string{"light": light, "dark": dark} {
		values := colours(css)
		if len(values) != 10 {
			t.Errorf("%s: got %d colours, want the 10 of the contract", mode, len(values))
		}
		for _, p := range pairs {
			p.check(t, mode, values)
		}
	}
}

// pair is a colour on another one, and the least contrast.
type pair struct {
	front, back string
	least       float64
}

func (p pair) check(t *testing.T, mode string, values map[string]string) {
	t.Helper()
	if values[p.front] == "" || values[p.back] == "" {
		t.Errorf("%s: %s or %s is missing", mode, p.front, p.back)
		return
	}
	front, back := luminance(t, values[p.front]), luminance(t, values[p.back])
	if ratio := (max(front, back) + 0.05) / (min(front, back) + 0.05); ratio < p.least {
		t.Errorf("%s: %s on %s has %.2f:1, and needs %.1f:1", mode, p.front, p.back, ratio, p.least)
	}
}
