package revisions

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Scrollout/scrollout-f2-shared/expect"
)

// noted gives a folder that notes each step, and stops at the one with this name.
func noted(t *testing.T, stopAt string) (folder *Folder, path string, done *[]string) {
	t.Helper()
	path, done = t.TempDir(), &[]string{}
	folder = expect.Must(OpenFolder(path))
	t.Cleanup(func() { _ = folder.Close() })
	folder.do = steps(func(step string) error {
		*done = append(*done, step)
		if step == stopAt {
			return errStopped
		}
		return nil
	})
	return folder, path, done
}

// A step that fails without an error would report a file that a power failure takes away.
func TestEachStepOnTheDiskReportsItsFault(t *testing.T) {
	t.Parallel()
	for stopAt, want := range map[string][]string{
		"write": {"write"}, "sync file": {"write", "sync file"}, "rename": {"write", "sync file", "rename"},
		"sync": {"write", "sync file", "rename", "sync"}, "": {"write", "sync file", "rename", "sync"},
	} {
		folder, _, done := noted(t, stopAt)
		if err := folder.writeRevision(7, []byte("{}")); errors.Is(err, errStopped) == (stopAt == "") {
			t.Errorf("stop at %q: %v", stopAt, err)
		}
		expect.Equal(t, "steps until "+stopAt, *done, want)
	}
}

func TestARemovalReportsItsFault(t *testing.T) {
	t.Parallel()
	folder, path, done := noted(t, "")
	expect.NoError(t, folder.removeRevision(7)) // An absent file is as good as a removed one.
	expect.NoError(t, folder.writeRevision(7, []byte("{}")))
	*done = nil
	expect.NoError(t, folder.removeRevision(7))
	expect.Equal(t, "steps", *done, []string{"remove", "sync"})
	// The disk cannot remove a folder with content like a file.
	expect.NoError(t, os.MkdirAll(filepath.Join(path, revisionFile(8), "a"), 0o700))
	if err := folder.removeRevision(8); err == nil {
		t.Error("no error for a file that is still there")
	}
}

// If the disk takes a file only in part, the server must know if it can still be there.
func TestAFailedWriteLeavesNoUnknownFile(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		failing []string
		isThere bool
	}{
		"the removal works": {[]string{"rename"}, false},
		"nothing works":     {[]string{"rename", "remove"}, true},
	} {
		s := start(t, t.TempDir(), newSource(1))
		s.folder.do = steps(func(step string) error {
			if slices.Contains(test.failing, step) {
				return errStopped
			}
			return nil
		})
		if err := s.store(expect.Must(Decode(1, []byte(revision(1, 0)))), []byte(revision(1, 0))); !errors.Is(err, errStopped) {
			t.Errorf("%s: %v", name, err)
		}
		expect.Equal(t, name, s.files[1], test.isThere)
	}
}

func TestOnlyAFolderWithoutASyncIsInTheLog(t *testing.T) {
	t.Parallel()
	for stopAt, want := range map[string]int{"": 0, "sync": 1} {
		folder, _, _ := noted(t, stopAt)
		log := new(strings.Builder)
		_, err := Open(t.Context(), slog.New(slog.NewTextHandler(log, nil)), folder, newSource(1))
		expect.NoError(t, err)
		expect.Equal(t, "lines after a stop at "+stopAt, strings.Count(log.String(), "the settings folder is not synced"), want)
	}
}
