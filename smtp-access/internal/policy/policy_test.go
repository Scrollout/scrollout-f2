package policy

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions"
	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions/revisionstest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// Postfix acts on this text, so it is written out here.
const (
	noObjection = "DUNNO"
	relayDenied = "550 5.7.1 Relay access denied"
	unavailable = "451 4.3.0 Service unavailable - try again later"
)

func newPolicy(t *testing.T) (*Policy, *revisionstest.Settings) {
	t.Helper()
	settings := &revisionstest.Settings{}
	return expect.Must(New(slog.New(slog.DiscardHandler), settings)), settings
}

func ask(t *testing.T, p *Policy, text string) string {
	t.Helper()
	answer, err := p.Answer(t.Context(), bufio.NewReader(strings.NewReader(text)))
	if err != nil {
		return err.Error()
	}
	action, complete := strings.CutSuffix(strings.TrimPrefix(string(answer), "action="), "\n\n")
	if !complete {
		t.Errorf("answer %q has no end", answer)
	}
	return action
}

func recipient(instance, address string) string {
	return fmt.Sprintf("request=smtpd_access_policy\nprotocol_state=RCPT\nsender=a=b@x\nrecipient=%s\ninstance=%s\nclient_address=192.0.2.1\n\n", address, instance)
}

func TestAMessageKeepsItsRevisionAndItsDomain(t *testing.T) {
	t.Parallel()
	p, settings := newPolicy(t)
	expect.Equal(t, "no settings yet", ask(t, p, recipient("0", "u@a.example")), unavailable)
	settings.Use(t, 7, "a.example", "b.example")
	expect.Equal(t, "first recipient", ask(t, p, recipient("1", "u@A.Example")), "PREPEND X-F2-Revision: 7")
	settings.Use(t, 8, "b.example", "c.example")
	expect.Equal(t, "second recipient, after a change", ask(t, p, recipient("1", "v@a.example")), noObjection)
	const secondDomain = "451 4.3.0 Multiple destination domains per transaction are not supported"
	expect.Equal(t, "other domain", ask(t, p, recipient("1", "v@b.example")), secondDomain)
	expect.Equal(t, "domain of a newer revision", ask(t, p, recipient("1", "v@c.example")), relayDenied)
	expect.Equal(t, "next message", ask(t, p, recipient("2", "v@a.example")), relayDenied)
	expect.Equal(t, "its hosted recipient", ask(t, p, recipient("2", "v@c.example")), "PREPEND X-F2-Revision: 8")
	settings.Remove(7)
	expect.Equal(t, "the revision failed", ask(t, p, recipient("1", "v@a.example")), unavailable)
}

func TestOtherRequests(t *testing.T) {
	t.Parallel()
	p, settings := newPolicy(t)
	settings.Use(t, 7, "a.example")
	const start = "request=smtpd_access_policy\nprotocol_state=RCPT\n"
	expect.Equal(t, "subdomain", ask(t, p, recipient("1", "u@x.a.example")), relayDenied)
	expect.Equal(t, "address without a domain", ask(t, p, recipient("1", "postmaster")), relayDenied)
	expect.Equal(t, "two @", ask(t, p, recipient("1", `"u@other.example"@a.example`)), relayDenied)
	expect.Equal(t, "no instance", ask(t, p, start+"recipient=u@a.example\n\n"), unavailable)
	expect.Equal(t, "no recipient", ask(t, p, start+"instance=2\n\n"), unavailable)
	expect.Equal(t, "other kind", ask(t, p, "request=x\nprotocol_state=RCPT\ninstance=2\nrecipient=u@a.example\n\n"), unavailable)
	expect.Equal(t, "other state", ask(t, p, "request=smtpd_access_policy\nprotocol_state=DATA\ninstance=2\nrecipient=u@a.example\n\n"), noObjection)
	expect.Equal(t, "end of the connection", ask(t, p, ""), io.EOF.Error())
	expect.Equal(t, "half a line", ask(t, p, "request"), io.ErrUnexpectedEOF.Error())
	expect.Equal(t, "no empty line", ask(t, p, start), io.ErrUnexpectedEOF.Error())
	expect.Equal(t, "broken line", ask(t, p, "a\n\n"), `line "a" has no name`)
	largest := start + "x=" + strings.Repeat("a", 64<<10-len(start)-4) + "\n\n"
	expect.Equal(t, "largest one", ask(t, p, largest), unavailable)
	expect.Equal(t, "one byte more", ask(t, p, "a"+largest), "the request is too large")
	expect.Equal(t, "too many lines", ask(t, p, strings.Repeat("a=b\n", 20000)+"\n"), "the request is too large")
}

// Postfix rejects these forms itself, so they must not set the domain of the message.
func TestARejectedRecipientDoesNotSetTheDomain(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"u%x.example@a.example", "x.example!u@a.example", "u@x.example@a.example", "u@c.example"} {
		p, settings := newPolicy(t)
		expect.Equal(t, address+", no settings yet", ask(t, p, recipient("1", address)), unavailable)
		settings.Use(t, 7, "a.example", "b.example")
		expect.Equal(t, address, ask(t, p, recipient("1", address)), relayDenied)
		expect.Equal(t, "the next recipient after "+address, ask(t, p, recipient("1", "u@b.example")), "PREPEND X-F2-Revision: 7")
		expect.Equal(t, address+", after it", ask(t, p, recipient("1", address)), relayDenied)
	}
}

// slow needs 1.5 s to find the settings.
type slow struct{ *revisionstest.Settings }

func (s slow) Current() *revisions.Revision {
	time.Sleep(1500 * time.Millisecond)
	return s.Settings.Current()
}

// pause gives nothing after a time.
type pause time.Duration

func (p pause) Read([]byte) (int, error) { time.Sleep(time.Duration(p)); return 0, io.EOF }

// The security team looks up the complete addresses. A bounce has no sender.
func TestTheLogHasTheCompleteAddresses(t *testing.T) {
	t.Parallel()
	for _, sender := range []string{"a=b@x", ""} {
		var log strings.Builder
		p := expect.Must(New(slog.New(slog.NewJSONHandler(&log, nil)), &revisionstest.Settings{}))
		_ = ask(t, p, strings.Replace(recipient("1", "User@A.Example"), "sender=a=b@x", "sender="+sender, 1))
		var line map[string]any
		expect.NoError(t, json.Unmarshal([]byte(log.String()), &line))
		for name, want := range map[string]string{"sender": sender, "recipient": "User@A.Example", "domain": "a.example", "sourceAddress": "192.0.2.1"} {
			expect.Equal(t, name+" of the log line", line[name], any(want))
		}
	}
}

// The load test compares this time with its threshold. It has the decision, but not the wait for the request.
func TestTheLogHasTheTimeOfEachAnswer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var log strings.Builder
		p := expect.Must(New(slog.New(slog.NewJSONHandler(&log, nil)), slow{&revisionstest.Settings{}}))
		_, err := p.Answer(t.Context(), bufio.NewReader(io.MultiReader(pause(time.Minute), strings.NewReader(recipient("1", "u@a.example")))))
		expect.NoError(t, err)
		var line struct {
			Domain     string `json:"domain"`
			DurationMs int64  `json:"durationMs"`
		}
		expect.NoError(t, json.Unmarshal([]byte(log.String()), &line))
		if line.Domain != "a.example" || line.DurationMs != 1500 {
			t.Errorf("log line %s, want a.example and 1500 ms", log.String())
		}
	})
}

func TestMessagesAreForgotten(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, settings := newPolicy(t)
		settings.Use(t, 7, "a.example")
		const first = "PREPEND X-F2-Revision: 7"
		expect.Equal(t, "message 1", ask(t, p, recipient("1", "u@a.example")), first)
		time.Sleep(5 * time.Minute)
		expect.Equal(t, "message 2", ask(t, p, recipient("2", "u@a.example")), first)
		time.Sleep(5*time.Minute - time.Second)
		expect.Equal(t, "message 1, before 10 minutes", ask(t, p, recipient("1", "v@a.example")), noObjection)
		time.Sleep(time.Second)
		expect.Equal(t, "message 1, after 10 minutes", ask(t, p, recipient("1", "v@a.example")), first)
		expect.Equal(t, "message 2, after 5 minutes", ask(t, p, recipient("2", "v@a.example")), noObjection)
	})
}

func TestTheNumberOfMessagesHasALimit(t *testing.T) {
	t.Parallel()
	m := newMessages(time.Hour, 2)
	for _, instance := range []string{"1", "2", "3"} {
		m.add(instance, message{})
	}
	_, first := m.find("1")
	_, second := m.find("2")
	if first || !second || len(m.known) != 2 || len(m.order) != 2 {
		t.Errorf("over the limit: %t %t, %d messages", first, second, len(m.known))
	}
}

func FuzzReadRequest(f *testing.F) {
	f.Add(recipient("1", "u@a.example"))
	f.Add("a=\n\nb")
	f.Fuzz(func(t *testing.T, text string) {
		reader := bufio.NewReaderSize(strings.NewReader(text), 16)
		got, err := readRequest(reader)
		if err != nil {
			if text != "" && errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("%q counts as an orderly end", text)
			}
			return
		}
		rest, _ := io.ReadAll(reader)
		used := strings.TrimSuffix(text, string(rest))
		if !strings.HasSuffix(used, "\n") || strings.Contains(strings.TrimSuffix(used, "\n"), "\n\n") {
			t.Errorf("read %q", used)
		}
		values := expect.Must(json.Marshal([]string{got.kind, got.state, got.instance, got.sender, got.recipient, got.client}))
		if strings.Contains(string(values), `\n`) && !strings.Contains(used, `\n`) {
			t.Errorf("a value has a line break: %s", values)
		}
	})
}
