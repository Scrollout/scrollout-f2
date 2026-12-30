package store

import (
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-gateway/config-api/internal/domain"
	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// PostgreSQL never gives these rows. If it does, no mail server and no person may see them.
func TestARowThatCannotBeIsAFault(t *testing.T) {
	t.Parallel()
	list := func(change func(*PublishedList)) func() error {
		wrong := PublishedList{NewestApplied: 1, Revisions: []domain.RevisionNumber{1, 2, 3}, Refused: []domain.RevisionNumber{2}}
		change(&wrong)
		return wrong.check
	}
	change := func(before domain.RevisionNumber, wrong Change) func() error {
		return func() error { return wrong.check(before) }
	}
	expect.NoError(t, list(func(*PublishedList) {})())
	expect.NoError(t, list(func(l *PublishedList) { *l = PublishedList{} })())
	expect.NoError(t, change(6, Change{Revision: 7, Action: ActionAdd})())
	expect.NoError(t, change(6, Change{Revision: 7, Action: ActionChange, Old: &Values{}})())
	expect.NoError(t, Results{Applied: []domain.RevisionNumber{1}, Failed: []domain.RevisionNumber{2}}.check())
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "PublishedList", Parameter: "NewestApplied", Call: list(func(l *PublishedList) { l.NewestApplied = -1 })},
		{Function: "PublishedList", Parameter: "Revisions", Call: list(func(l *PublishedList) { l.Revisions = []domain.RevisionNumber{2, 1} })},
		{Function: "PublishedList", Parameter: "Refused", Call: list(func(l *PublishedList) { l.Refused = []domain.RevisionNumber{4} })},
		{Function: "Change", Parameter: "Revision", Call: change(7, Change{Revision: 7, Action: ActionAdd})},
		{Function: "Change", Parameter: "Action", Call: change(6, Change{Revision: 7, Action: ActionChange})},
		{Function: "Change", Parameter: "Action", Call: change(6, Change{Revision: 7, Action: ActionAdd, Old: &Values{}})},
		{Function: "Results", Parameter: "Failed", Call: Results{Applied: []domain.RevisionNumber{1, 2}, Failed: []domain.RevisionNumber{2}}.check},
		{Function: "PublishedRevision", Parameter: "Base", Call: PublishedRevision{Number: 7, Base: 7}.check},
	})
	if err := (PublishedRevision{Number: 7, Base: 7}).check(); err != nil && strings.Contains(err.Error(), "7") {
		t.Errorf("the error has the value: %v", err)
	}
}
