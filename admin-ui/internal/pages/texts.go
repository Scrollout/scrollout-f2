package pages

import (
	"encoding/json"
	"fmt"

	adminui "github.com/Scrollout/scrollout-f2-gateway/admin-ui"
)

// textKey names one text of texts/en.json. A test finds each missing and each unused key.
type textKey string

type texts map[textKey]string

func loadTexts() (texts, error) {
	content, err := adminui.Files.ReadFile("texts/en.json")
	if err != nil {
		return nil, fmt.Errorf("read the texts: %w", err)
	}
	var found texts
	if err := json.Unmarshal(content, &found); err != nil {
		return nil, fmt.Errorf("read the texts: %w", err)
	}
	return found, nil
}

// text is the function `t` of the templates.
func (t texts) text(key textKey) (string, error) {
	text, found := t[key]
	if !found {
		return "", fmt.Errorf("the text %q does not exist", key)
	}
	return text, nil
}
