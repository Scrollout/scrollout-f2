package revisions

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/Scrollout/scrollout-f2-shared/assert"
)

const (
	revisionFolder = "revisions"
	stateFile      = "current.json"
	partSuffix     = ".part"
)

// Folder is the copy on the disk of this server. A file with its final name is complete.
type Folder struct {
	root *os.Root
	// Each step on the disk goes through this function, so a test can stop the work before any step.
	do func(step string, action func() error) error
}

// sealed is the content of each file.
type sealed struct {
	SHA256  string          `json:"sha256"`
	Content json.RawMessage `json:"content"`
}

// savedState is the content of current.json.
type savedState struct {
	Current Number            `json:"current"`
	Refused map[Number]Reason `json:"refused"`
	// The refused revisions of the last list.
	Marked []Number `json:"marked"`
}

// OpenFolder prepares the folder. It must exist.
func OpenFolder(name string) (*Folder, error) {
	if err := assert.Text("name", name); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open the settings folder: %w", err)
	}
	if err := root.Mkdir(revisionFolder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, errors.Join(fmt.Errorf("prepare the settings folder: %w", err), root.Close())
	}
	return &Folder{root: root, do: work}, nil
}

func work(_ string, action func() error) error { return action() }

// Close releases the folder.
func (f *Folder) Close() error { return f.root.Close() }

func revisionFile(number Number) string { return path.Join(revisionFolder, number.String()+".json") }

// numbers lists the revisions with a complete file, and removes the parts that a stop left.
func (f *Folder) numbers() ([]Number, error) {
	entries, err := fs.ReadDir(f.root.FS(), revisionFolder)
	if err != nil {
		return nil, err
	}
	var numbers []Number
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), partSuffix) {
			// If this fails, the part stays without harm: nobody reads it.
			_ = f.root.Remove(path.Join(revisionFolder, entry.Name()))
			continue
		}
		if number, err := ParseNumber(strings.TrimSuffix(entry.Name(), ".json")); err == nil {
			numbers = append(numbers, number)
		}
	}
	slices.Sort(numbers)
	return numbers, nil
}

func (f *Folder) readRevision(number Number) ([]byte, error) { return f.read(revisionFile(number)) }

func (f *Folder) writeRevision(number Number, content []byte) error {
	if err := errors.Join(
		assert.Parameter("number", number > 0, "use the number of a revision"),
		assert.Parameter("content", len(content) > 0, "use the answer of config-read"),
	); err != nil {
		return err
	}
	return f.write(revisionFile(number), content)
}

// removeRevision returns without an error only if the file is gone, also after a power failure.
func (f *Folder) removeRevision(number Number) error {
	if err := assert.Parameter("number", number > 0, "use the number of a revision"); err != nil {
		return err
	}
	if err := f.do("remove", func() error { return f.root.Remove(revisionFile(number)) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return f.syncFolder(revisionFolder)
}

func (f *Folder) readState() (savedState, error) {
	var state savedState
	content, err := f.read(stateFile)
	if err != nil {
		return state, err
	}
	// Not in one line: Go does not say if it copies the state before or after this call.
	err = json.Unmarshal(content, &state)
	return state, err
}

// read checks the checksum.
func (f *Folder) read(name string) ([]byte, error) {
	content, err := f.root.ReadFile(name)
	if err != nil {
		return nil, err
	}
	var file sealed
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", name, err)
	}
	if checksum(file.Content) != file.SHA256 {
		return nil, fmt.Errorf("%s is damaged: wrong checksum", name)
	}
	return file.Content, nil
}

// write gives the file its final name only after its content is on the disk.
func (f *Folder) write(name string, content []byte) error {
	var compact bytes.Buffer
	if err := json.Compact(&compact, content); err != nil {
		return err
	}
	file := slices.Concat([]byte(`{"sha256":"`+checksum(compact.Bytes())+`","content":`), compact.Bytes(), []byte("}\n"))
	if err := f.do("write", func() error { return f.writePart(name+partSuffix, file) }); err != nil {
		return err
	}
	if err := f.do("rename", func() error { return f.root.Rename(name+partSuffix, name) }); err != nil {
		return err
	}
	return f.syncFolder(path.Dir(name))
}

func (f *Folder) writePart(name string, content []byte) (err error) {
	file, err := f.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = file.Write(content)
	return errors.Join(err, f.do("sync file", file.Sync))
}

// syncFolder brings new and removed names to the disk.
func (f *Folder) syncFolder(name string) (err error) {
	folder, err := f.root.Open(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, folder.Close()) }()
	return f.do("sync", folder.Sync)
}

func checksum(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
