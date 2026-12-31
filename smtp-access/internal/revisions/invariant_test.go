package revisions

import (
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// No normal step gives these states. Then the round must end before it writes current.json or removes a file.
func TestARoundWithAStateThatCannotBeStopsBeforeItWrites(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(r *Revisions){
		"in use is loaded":           func(r *Revisions) { r.active = 99 },
		"loaded revision has a file": func(r *Revisions) { delete(r.files, r.active) },
		"has its own number":         func(r *Revisions) { r.loaded[r.active] = &Revision{Number: 99} },
		"in use is not refused":      func(r *Revisions) { r.refused[r.active] = InvalidContent },
	} {
		s := start(t, t.TempDir(), newSource(3))
		s.round(t)
		before := string(s.saved)
		// A round with a good state removes 2.
		s.source.list.Refused = []Number{2}
		damage(s.Revisions)
		if err := s.Round(t.Context()); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: got %v", name, err)
		}
		if string(s.saved) != before {
			t.Errorf("%s: current.json is new: %s", name, s.saved)
		}
		expect.Equal(t, name+": files", s.filesOnDisk(t), "1 2 3")
	}
}

func TestARevisionWithoutANumberOrAContentGetsNoFile(t *testing.T) {
	t.Parallel()
	expect.RefuseAll(t, []expect.WrongCall{
		{Function: "writeRevision", Parameter: "number", Call: func() error { return (&Folder{}).writeRevision(0, []byte("a")) }},
		{Function: "writeRevision", Parameter: "content", Call: func() error { return (&Folder{}).writeRevision(1, nil) }},
		{Function: "removeRevision", Parameter: "number", Call: func() error { return (&Folder{}).removeRevision(0) }},
	})
}
