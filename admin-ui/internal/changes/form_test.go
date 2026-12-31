package changes

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/internal/apiclient"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Both sides of a comparison go through this function: the text of a person, and the text that the API stored.
func FuzzStoredForm(f *testing.F) {
	for text, want := range map[string]apiclient.NextHop{
		"Mail.A.example.": "mail.a.example:25", "mail.a.example:0025": "mail.a.example:25", "[2001:DB8::0:1]": "[2001:db8::1]:25",
		"[::ffff:192.0.2.1]:2525": "192.0.2.1:2525", "2001:db8::1": "[2001:db8::1]:25",
		// No next hop, so it stays.
		"0]0": "0]0",
	} {
		expect.Equal(f, text, storedForm(apiclient.NextHop(text)), want)
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		once := storedForm(apiclient.NextHop(text))
		expect.Equal(t, "the stored form, read again", storedForm(once), once)
	})
}
