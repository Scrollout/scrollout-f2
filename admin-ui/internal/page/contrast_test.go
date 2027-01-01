package page

import (
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
	"github.com/Scrollout/scrollout-f2-shared/expect"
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

// colourUse is one property with a colour, and the rule that has it.
type colourUse struct {
	selector, content, property, colour string
}

// colourUses finds each colour of a text, an edge or the focus ring.
func colourUses(css string) []colourUse {
	var found []colourUse
	rule := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	use := regexp.MustCompile(`(?m)^\s*(color|outline|border[a-z-]*):[^;]*var\((--color-[a-z-]+)\)`)
	for _, block := range rule.FindAllStringSubmatch(css, -1) {
		for _, used := range use.FindAllStringSubmatch(block[2], -1) {
			found = append(found, colourUse{strings.TrimSpace(block[1]), block[2], used[1], used[2]})
		}
	}
	return found
}

func (u colourUse) isFocusRing() bool {
	return u.property == "outline" && u.selector == ":focus-visible"
}

// pairs gives the colour on each background that it can have.
func (u colourUse) pairs() []pair {
	const background, surface, accent = "--color-background", "--color-surface", "--color-accent"
	switch {
	case u.property != "color":
		return []pair{{u.colour, background, 3}, {u.colour, surface, 3}}
	case strings.Contains(u.content, "background: var("+accent+")"):
		// Only the main button has its own background.
		return []pair{{u.colour, accent, 4.5}}
	default:
		return []pair{{u.colour, background, 4.5}, {u.colour, surface, 4.5}}
	}
}

// usedPairs gives each pair of colours in app.css once.
func usedPairs(t *testing.T, css string) map[pair]bool {
	t.Helper()
	uses := colourUses(css)
	if !slices.ContainsFunc(uses, colourUse.isFocusRing) {
		t.Error("app.css has no focus ring with a colour of tokens.css")
	}
	found := map[pair]bool{}
	for _, use := range uses {
		for _, p := range use.pairs() {
			found[p] = true
		}
	}
	return found
}

// WCAG 1.4.3 asks for 4.5:1 for text, and 1.4.11 for 3:1 for the edge of a control and the focus ring.
func TestContrastOfAllColours(t *testing.T) {
	t.Parallel()
	content, err := fs.ReadFile(adminui.Files, "static/tokens.css")
	expect.NoError(t, err)
	light, dark, found := strings.Cut(string(content), "prefers-color-scheme: dark")
	if !found {
		t.Fatal("tokens.css has no dark mode")
	}
	look, err := fs.ReadFile(adminui.Files, "static/app.css")
	expect.NoError(t, err)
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
