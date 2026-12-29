package apiclient

import (
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

func TestWrongParametersAreRefused(t *testing.T) {
	t.Parallel()
	// Nothing answers here. So an answer of the network shows a value that nobody refused.
	client := expect.Must(New("http://127.0.0.1:1"))
	ctx, values := t.Context(), DomainValues{NextHop: "mail.a.example", SpamLevel: 5}
	created := func(address string) func() error { return func() error { _, err := New(address); return err } }
	change := func(etag string) func() error {
		return func() error { _, err := client.ChangeDomain(ctx, token, "a.example", etag, values); return err }
	}
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "New", Parameter: "address", Call: created("")},
		{Function: "New", Parameter: "address", Call: created("api.example")},
		{Function: "GetCurrentUser", Parameter: "token", Call: func() error { _, err := client.GetCurrentUser(ctx, ""); return err }},
		{Function: "ListDomains", Parameter: "token", Call: func() error { _, err := client.ListDomains(ctx, ""); return err }},
		{Function: "GetDomain", Parameter: "token", Call: func() error { _, err := client.GetDomain(ctx, "", "a.example"); return err }},
		{Function: "GetChange", Parameter: "token", Call: func() error { _, err := client.GetChange(ctx, "", 1); return err }},
		{Function: "GetChange", Parameter: "revision", Call: func() error { _, err := client.GetChange(ctx, token, 0); return err }},
		{Function: "LastChange", Parameter: "token", Call: func() error { _, err := client.LastChange(ctx, "", "a.example"); return err }},
		{Function: "NewestChanges", Parameter: "token", Call: func() error { _, err := client.NewestChanges(ctx, "", "a.example"); return err }},
		{Function: "AddDomain", Parameter: "token", Call: func() error { _, err := client.AddDomain(ctx, "", "a.example", values); return err }},
		{Function: "ChangeDomain", Parameter: "token", Call: func() error { _, err := client.ChangeDomain(ctx, "", "a.example", etag, values); return err }},
		{Function: "ChangeDomain", Parameter: "etag", Call: change("")},
		{Function: "ChangeDomain", Parameter: "etag", Call: change("5")},
		{Function: "ChangeDomain", Parameter: "etag", Call: change("\"5\"\r\nX: y")},
	})
}
