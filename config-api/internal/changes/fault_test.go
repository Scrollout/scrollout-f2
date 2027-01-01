package changes_test

import (
	_ "embed"
	"errors"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/changes/changestest"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database"
	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/database/databasetest"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

var (
	//go:embed testdata/faults.sql
	faults string
	//go:embed testdata/one_revision.sql
	oneRevision string
)

const superuser = "postgres"

// wantFault needs an error with this text, or a good answer if the text is empty. No fault may look like an absent domain.
func wantFault(t *testing.T, what string, err error, want string) {
	t.Helper()
	if want == "" {
		expect.NoError(t, err)
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) || errors.Is(err, database.ErrNotFound) {
		t.Errorf("%s: got the error %v, want %q", what, err, want)
	}
}

// PostgreSQL can fail at each step of a transaction, and a row can be damaged. Then each call names the step, and a save stores nothing.
func TestAFaultAtEachStepOfATransaction(t *testing.T) {
	t.Parallel()
	const lock, inUse, tag = "lock: ", "read the values in use: ", "read the tag: "
	wants := map[string]struct{ domains, domain, list, save string }{
		"no lock":                            {save: lock},
		"no read of the revisions":           {domains: inUse, domain: inUse, save: inUse},
		"no read of the change records":      {domains: "read the last changes: ", domain: tag, list: "read the changes: ", save: tag},
		"no new revision":                    {save: "insert the revision: "},
		"no new change record":               {save: "insert the change record: "},
		"a revision of another form":         {domains: "stored settings: ", domain: "stored settings: ", save: "stored settings: "},
		"a revision without a next hop":      {domains: `stored settings of "a.example"`, domain: `stored settings of "a.example"`, save: `stored settings of "a.example"`},
		"a change record of another form":    {list: "stored values: "},
		"a change record without a next hop": {list: "stored values: "},
		"a lost change record":               {domains: "last change of a.example: ", save: changes.ErrDomainChanged.Error()},
	}
	parts := strings.Split(faults, "\n-- fault: ")[1:]
	expect.Equal(t, "number of faults", len(parts), len(wants))
	for _, part := range parts {
		name, statements, _ := strings.Cut(part, "\n")
		want, isKnown := wants[name]
		_ = t.Run(name, func(t *testing.T) {
			t.Parallel()
			expect.Equal(t, "the fault has its results", isKnown, true)
			opened := databasetest.New(t)
			s := system{
				expect.Must(changes.NewStore(opened.Open(t, databasetest.Reader))), expect.Must(changes.NewStore(opened.Open(t, databasetest.Writer))),
			}
			first := s.save(t, "a.example", "h1", 0)
			expect.NoError(t, opened.Run(t.Context(), superuser, statements))

			_, err := s.reader.Domains(t.Context())
			wantFault(t, "Domains", err, want.domains)
			_, _, err = s.reader.Domain(t.Context(), first.Domain)
			wantFault(t, "Domain", err, want.domain)
			_, err = s.reader.Changes(t.Context(), first.Domain, 1<<62, 10)
			wantFault(t, "Changes", err, want.list)
			_, err = s.writer.Save(t.Context(), changestest.Request(t, "a.example", "h2", first.Revision))
			wantFault(t, "Save", err, want.save)
			if want.save != "" {
				expect.NoError(t, opened.Run(t.Context(), superuser, oneRevision))
			}
		})
	}
}
