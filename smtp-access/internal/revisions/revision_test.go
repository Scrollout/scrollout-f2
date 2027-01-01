package revisions

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/levels"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func level(number int) levels.Level {
	found, _ := levels.Parse(number)
	return found
}

// Each accepted revision is safe for all later steps: they do not check it again.
func FuzzDecode(f *testing.F) {
	const good = `{"formatVersion":1,"revision":7,"baseRevision":6,"domains":[` +
		`{"domain":"a.example","nextHop":{"host":"mail.a.example","port":25},"spamLevel":5},` +
		`{"domain":"b.example","nextHop":{"host":"2001:db8::1","port":2525},"spamLevel":10},` +
		`{"domain":"c.example","nextHop":{"host":"h","port":25},"spamLevel":1}]}`
	f.Add(int64(7), []byte(good))
	f.Add(int64(8), []byte(good))
	f.Add(int64(1), []byte(`{"formatVersion":1,"revision":1,"baseRevision":0,"domains":[]}`))
	for _, wrong := range [][2]string{
		{`"a.example"`, `"a.example\n"`}, {`"a.example"`, `"a..example"`}, {"mail.a.example", "mail a.example"}, {"2525", "70000"}, {"10}", "11}"},
		{`"baseRevision":6`, `"baseRevision":7`}, {`"baseRevision":6`, `"baseRevision":-1`},
	} {
		f.Add(int64(7), []byte(strings.Replace(good, wrong[0], wrong[1], 1)))
	}
	f.Add(int64(7), []byte(`{"formatVersion":2}`))
	f.Add(int64(7), []byte(`null`))
	f.Add(int64(7), []byte(strings.Replace(good, `"port"`, `"new":{},"port"`, 1)))
	f.Fuzz(func(t *testing.T, number int64, body []byte) {
		got, reason, err := decode(Number(number), body)
		if err != nil {
			if got != nil || reason == "" {
				t.Errorf("a refused revision gives %v and the reason %q", got, reason)
			}
			return
		}
		expect.Equal(t, "reason of an accepted revision", reason, Reason(""))
		checkNumbers(t, Number(number), got)
		for name, settings := range got.domains {
			checkDomain(t, name.String(), settings.Level)
			checkNextHop(t, settings.NextHop)
		}
	})
}

// The next functions have their own form of each rule, so a fault in the code does not hide here.

func checkNumbers(t *testing.T, asked Number, got *Revision) {
	t.Helper()
	if got.Number != asked || got.Base < 0 || got.Base >= got.Number {
		t.Errorf("asked for revision %d, got %d, built from %d", asked, got.Number, got.Base)
	}
}

func isHostName(text string) bool {
	return regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)*$`).MatchString(text) && len(text) <= 253
}

func checkDomain(t *testing.T, name string, level levels.Level) {
	t.Helper()
	if !isHostName(name) || !strings.Contains(name, ".") {
		t.Errorf("accepted the domain %q", name)
	}
	if limit := level.RejectLimit(); !slices.Contains([]levels.Score{5, 7, 9.5}, limit) {
		t.Errorf("accepted the domain %q with the reject limit %v", name, limit)
	}
}

func checkNextHop(t *testing.T, hop NextHop) {
	t.Helper()
	if _, noAddress := netip.ParseAddr(hop.host); noAddress != nil && !isHostName(hop.host) {
		t.Errorf("accepted the next hop %q", hop.host)
	}
	if hop.port == 0 {
		t.Errorf("accepted the next hop %q with the port 0", hop.host)
	}
}

// Old clients work with newer servers. A change that an old one must not ignore gets a new format number.
func TestAFieldOfANewerServerIsIgnoredAndLogged(t *testing.T) {
	t.Parallel()
	for name, place := range map[string]string{"revision": `"revision"`, "domain": `"spamLevel"`, "next hop": `"port"`} {
		from := newSource(2)
		from.content[2] = strings.Replace(revision(2, 1), place, `"newField":{"a":[1]},`+place, 1)
		s, log := start(t, t.TempDir(), from), new(strings.Builder)
		s.logger = slog.New(slog.NewTextHandler(log, nil))
		s.round(t)
		s.round(t)
		s.expect(t, name, 2, []Number{}, []Number{})
		expect.Equal(t, name+": settings", s.Current().domains[DomainName{"d2.example"}], Domain{NextHop{"h", 25}, level(5)})
		expect.Equal(t, name+": lines with the field", strings.Count(log.String(), "newField"), 1)
		s = s.restart(t)
		s.expect(t, name+", after a restart", 2, []Number{}, nil)
	}
}

func TestARevisionWithOnlyKnownFieldsGivesNoWarning(t *testing.T) {
	t.Parallel()
	s, log := start(t, t.TempDir(), newSource(2)), new(strings.Builder)
	s.logger = slog.New(slog.NewTextHandler(log, nil))
	s.round(t)
	if strings.Contains(log.String(), "WARN") {
		t.Error(log)
	}
}

// Postfix keeps the case that the sender wrote, so each lookup must find the domain in each case.
func TestTheNameOfADomain(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"a.example": "a.example", "A.Example": "a.example", "": "", "example": "", ".example": "", "a.example.": "", "a..example": "",
		"a.example\n": "", "[192.0.2.1]": "", "ä.example": "", strings.Repeat("a.", 127) + "a": "",
	} {
		got, valid := ParseDomainName(text)
		expect.Equal(t, text, got.String(), want)
		expect.Equal(t, text+", valid", valid, want != "")
	}
	content := []byte(`{"formatVersion":1,"revision":2,"baseRevision":1,"domains":[` +
		`{"domain":"a.example","nextHop":{"host":"h","port":25},"spamLevel":5}]}`)
	revision := expect.Must(Decode(2, content))
	name, _ := ParseDomainName("A.EXAMPLE")
	_, found := revision.Domain(name)
	expect.Equal(t, "the domain in upper case", found, true)
	_, found = revision.Domain(DomainName{})
	expect.Equal(t, "no name", found, false)
	_, err := Decode(2, bytes.Replace(content, []byte("a.example"), []byte("A.example"), 1))
	expect.Equal(t, "a published name in upper case is refused", err != nil, true)
}

func TestOnlyAPositiveNumberIsARevision(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Number{"1": 1, "9223372036854775807": math.MaxInt64, "0": 0, "-5": 0, "07": 0, "": 0, "9223372036854775808": 0} {
		if got, err := ParseNumber(text); got != want || (err == nil) != (want != 0) {
			t.Errorf("%q gives %d, %v", text, got, err)
		}
	}
}

func TestTheLimitsOfASetting(t *testing.T) {
	t.Parallel()
	longest := strings.Repeat("a.", 126) + "a"
	for name, test := range map[string]struct {
		domain string
		host   string
		port   int
		level  int
		isGood bool
	}{
		"lowest port":              {"a.example", "h", 1, 5, true},
		"highest port":             {"a.example", "h", 65535, 5, true},
		"port 0":                   {"a.example", "h", 0, 5, false},
		"port too high":            {"a.example", "h", 65536, 5, false},
		"IPv4 address":             {"a.example", "192.0.2.1", 25, 5, true},
		"IPv6 address":             {"a.example", "2001:db8::1", 25, 5, true},
		"address with a zone":      {"a.example", "fe80::1%eth0", 25, 5, false},
		"no next hop":              {"a.example", "", 25, 5, false},
		"longest name":             {longest, longest, 25, 5, true},
		"domain is too long":       {longest + "a", "h", 25, 5, false},
		"next hop is too long":     {"a.example", longest + "a", 25, 5, false},
		"domain without a dot":     {"example", "h", 25, 5, false},
		"lowest level":             {"a.example", "h", 25, 1, true},
		"highest level":            {"a.example", "h", 25, 10, true},
		"level that is not known":  {"a.example", "h", 25, 4, false},
		"domain with a wrong sign": {"a_b.example", "h", 25, 5, false},
	} {
		content := expect.Must(json.Marshal(map[string]any{"formatVersion": 1, "revision": 2, "baseRevision": 1, "domains": []any{map[string]any{
			"domain": test.domain, "nextHop": map[string]any{"host": test.host, "port": test.port}, "spamLevel": test.level,
		}}}))
		revision, err := Decode(2, content)
		if (err == nil) != test.isGood {
			t.Errorf("%s: %v", name, err)
		}
		var got Domain
		if err == nil {
			got = revision.domains[DomainName{test.domain}]
		}
		want := Domain{}
		if test.isGood {
			want = Domain{NextHop{test.host, uint16(test.port)}, level(test.level)} //nolint:gosec // Each good port fits.
		}
		expect.Equal(t, name, got, want)
	}
}

// The brackets stop a lookup of MX records in Postfix.
func TestPostfixReadsTheTextOfANextHop(t *testing.T) {
	t.Parallel()
	for want, hop := range map[string]NextHop{"[mail.a.example]:25": {"mail.a.example", 25}, "[2001:db8::1]:65535": {"2001:db8::1", 65535}} {
		expect.Equal(t, "text", hop.String(), want)
	}
}
