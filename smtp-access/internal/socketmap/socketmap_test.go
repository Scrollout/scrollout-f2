package socketmap

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func netstring(text string) string { return fmt.Sprintf("%d:%s,", len(text), text) }

func ask(t *testing.T, maps *Maps, text string) string {
	t.Helper()
	answer, err := maps.Answer(t.Context(), bufio.NewReader(strings.NewReader(text)))
	if err != nil {
		return err.Error()
	}
	return string(answer)
}

func TestAnswers(t *testing.T) {
	t.Parallel()
	settings := &revisionstest.Settings{}
	maps := expect.Must(New(settings.Current))
	expect.Equal(t, "without settings", ask(t, maps, netstring("domains a.example")), netstring("TEMP no settings"))
	expect.Equal(t, "a bounce without settings", ask(t, maps, netstring("bounces To: s@out.example")), netstring("TEMP no settings"))
	settings.Use(t, 7, "a.example")
	for text, want := range map[string]string{
		"domains a.example":             "OK yes",
		"domains A.EXAMPLE":             "OK yes",
		"domains x.a.example":           "NOTFOUND ",
		"domains *":                     "NOTFOUND ",
		"domains":                       "NOTFOUND ",
		"domains u@a.example":           "NOTFOUND ",
		"nexthops u@a.example":          "OK relay:[next.a.example]:2525",
		"nexthops U@A.Example":          "OK relay:[next.a.example]:2525",
		`nexthops "a b@x"@a.example`:    "OK relay:[next.a.example]:2525",
		"nexthops a.example":            "NOTFOUND ",
		"nexthops *":                    "NOTFOUND ",
		"nexthops u@x.a.example":        "NOTFOUND ",
		"nexthops u@a.example@b.sample": "NOTFOUND ",
		"other a.example":               "PERM unknown map",
		// Only a bounce to an outside sender gets a way out.
		"bounces To: s@out.example":              "OK FILTER smtp:",
		`bounces To: "a b@a.example"@out.sample`: "OK FILTER smtp:",
		"bounces to: s@x.a.example":              "OK FILTER smtp:",
		"bounces To: u@a.example":                "NOTFOUND ",
		"bounces TO: U@A.Example":                "NOTFOUND ",
		`bounces To: "x@out.example"@a.example`:  "NOTFOUND ",
		"bounces To: s":                          "NOTFOUND ",
		"bounces To:":                            "NOTFOUND ",
		"bounces From: s@out.example":            "NOTFOUND ",
		"bounces X-To: s@out.example":            "NOTFOUND ",
		"bounces Subject: To: s@out.example":     "NOTFOUND ",
		"bounces":                                "NOTFOUND ",
	} {
		expect.Equal(t, text, ask(t, maps, netstring(text)), netstring(want))
	}
	for text, want := range map[string]string{
		"": io.EOF.Error(), "1": io.ErrUnexpectedEOF.Error(), "3:ab": io.ErrUnexpectedEOF.Error(), "1:ab": "the request has no end",
		":a,": `':' is not a length`, "-1:": `'-' is not a length`, "99999999999999999999:": "the request is too large",
	} {
		expect.Equal(t, fmt.Sprintf("answer to %q", text), ask(t, maps, text), want)
	}
}

// checkStart reads any text. If it has a value, the text must start with the netstring of this value. Only zeros before the length can differ.
func checkStart(t *testing.T, text string) {
	t.Helper()
	got, err := readNetstring(bufio.NewReader(strings.NewReader(text)))
	if err == nil && !strings.HasPrefix(strings.TrimLeft(text, "0"), strings.TrimLeft(netstring(got), "0")) {
		t.Errorf("%q gives %q", text, got)
	}
}

func FuzzReadNetstring(f *testing.F) {
	f.Add("3:a b,", "rest")
	f.Add("0:,", "")
	f.Fuzz(func(t *testing.T, text, rest string) {
		checkStart(t, text)
		if len(text) > 60000 {
			return
		}
		reader := bufio.NewReader(strings.NewReader(netstring(text) + rest))
		got, err := readNetstring(reader)
		left, _ := io.ReadAll(reader)
		if err != nil || got != text || string(left) != rest {
			t.Errorf("%q, %q, %v", got, left, err)
		}
	})
}

func TestARequestHasALimit(t *testing.T) {
	t.Parallel()
	maps := expect.Must(New((&revisionstest.Settings{}).Current))
	expect.Equal(t, "largest one", ask(t, maps, netstring(strings.Repeat("a", 64<<10))), netstring("TEMP no settings"))
	expect.Equal(t, "one byte more", ask(t, maps, netstring(strings.Repeat("a", 64<<10+1))), "the request is too large")
}
