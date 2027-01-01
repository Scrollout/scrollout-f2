package page

import (
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func usedKeys(t *testing.T) map[string]string {
	t.Helper()
	used := map[string]string{}
	// A template uses a text as {{t "key"}}, and Go code as TextKey("key").
	usedKey := regexp.MustCompile(`(?:\bt |TextKey\()"([^"]+)"`)
	note := func(name string, content []byte, err error) {
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range usedKey.FindAllSubmatch(content, -1) {
			used[string(found[1])] = name
		}
	}
	templates, err := fs.Glob(adminui.Files, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range templates {
		content, readErr := fs.ReadFile(adminui.Files, name)
		note(name, content, readErr)
	}
	// The features have the other keys.
	sources := os.DirFS("..")
	err = fs.WalkDir(sources, ".", func(name string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			content, readErr := fs.ReadFile(sources, name)
			note(name, content, readErr)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return used
}

func TestEachTextIsThereAndUsed(t *testing.T) {
	t.Parallel()
	texts, err := loadTexts()
	if err != nil {
		t.Fatal(err)
	}
	used := usedKeys(t)
	if len(used) < 30 {
		t.Errorf("found only %d keys in the code", len(used))
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		if _, found := texts[TextKey(key)]; !found {
			t.Errorf("%s uses the text %q, and texts/en.json does not have it", used[key], key)
		}
	}
	for key, text := range texts {
		checkText(t, used, key, text)
	}
}

// checkText checks one entry of texts/en.json.
func checkText(t *testing.T, used map[string]string, key TextKey, text string) {
	t.Helper()
	if _, found := used[string(key)]; !found {
		t.Errorf("nothing uses the text %q", key)
	}
	if strings.TrimSpace(text) != text || text == "" {
		t.Errorf("the text %q is empty or has spaces around it", key)
	}
}

// All words of a page come from texts/en.json (FR-015).
func TestNoTemplateHasItsOwnText(t *testing.T) {
	t.Parallel()
	markup := regexp.MustCompile(`(?s)\{\{.*?\}\}|<[^>]*>`)
	// An action has a text in quotes only as a key, as the name of a template, or in a comparison.
	allowed := regexp.MustCompile(`\b(?:t|define|block|template|eq \.\w+) "[^"]*"`)
	ownText := regexp.MustCompile("(?s)\\{\\{[^}]*[\"`].*?\\}\\}")
	letters := regexp.MustCompile(`\pL+`)
	attribute := regexp.MustCompile(`(?:aria-label|title|alt|placeholder)="[^{"]`)
	templates, err := fs.Glob(adminui.Files, "templates/*.html")
	expect.NoError(t, err)
	for _, name := range templates {
		content, err := fs.ReadFile(adminui.Files, name)
		expect.NoError(t, err)
		if words := letters.FindAllString(markup.ReplaceAllString(string(content), " "), -1); len(words) > 0 {
			t.Errorf("%s has its own text: %q", name, words)
		}
		if actions := ownText.FindAllString(allowed.ReplaceAllString(string(content), ""), -1); len(actions) > 0 {
			t.Errorf("%s has its own text in an action: %q", name, actions)
		}
		if attribute.Match(content) {
			t.Errorf("%s has its own text in an attribute", name)
		}
	}
}
