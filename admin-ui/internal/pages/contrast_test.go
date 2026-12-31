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
	colourToken := regexp.MustCompile(`(--color-[a-z-]+):\s*#([0-9a-f]{6});`)
	for _, token := range colourToken.FindAllStringSubmatch(css, -1) {
		found[token[1]] = token[2]
	}
	return found
}

// usedPairs finds each colour of a text, an edge or the focus ring in app.css.
func usedPairs(t *testing.T, css string) map[pair]bool {
	t.Helper()
	found := map[pair]bool{}
	rule := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	use := regexp.MustCompile(`(?m)^\s*(color|outline|border[a-z-]*):[^;]*var\((--color-[a-z-]+)\)`)
	hasFocusRing := false
	for _, block := range rule.FindAllStringSubmatch(css, -1) {
		for _, used := range use.FindAllStringSubmatch(block[2], -1) {
			property, colour := used[1], used[2]
			backs, least := []string{"--color-background", "--color-surface"}, 3.0
			if property == "color" {
				least = 4.5
				// Only the main button has its own background.
				if strings.Contains(block[2], "background: var(--color-accent)") {
					backs = []string{"--color-accent"}
				}
			}
			for _, back := range backs {
				found[pair{colour, back, least}] = true
			}
			hasFocusRing = hasFocusRing || property == "outline" && strings.TrimSpace(block[1]) == ":focus-visible"
		}
	}
	if !hasFocusRing {
		t.Error("app.css has no focus ring with a colour of tokens.css")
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
	look, err := fs.ReadFile(adminui.Files, "static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	pairs := usedPairs(t, string(look))
	for mode, css := range map[string]string{"light": light, "dark": dark} {
		values := colours(css)
		if len(values) != 10 {
			t.Errorf("%s: got %d colours, want the 10 of the contract", mode, len(values))
		}
		for p := range pairs {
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
