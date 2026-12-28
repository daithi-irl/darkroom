package library

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// StateDir is the hidden folder in the library for the tool's own files.
const StateDir = ".photo"

// Journal operations.
const (
	opCopied   = "copied"    // inbox -> library
	opSetAside = "set-aside" // inbox -> trash
	opRenamed  = "renamed"   // within the library
	opPeople   = "people"    // From and To are the text of the people file
	opUndone   = "undone"    // From names the batch
)

// Record is one line of the journal, .photo/journal.jsonl in the library. It
// keeps the original names and makes undo possible.
type Record struct {
	Time   time.Time `json:"time"`
	Batch  string    `json:"batch"`
	Op     string    `json:"op"`
	From   string    `json:"from"`
	To     string    `json:"to,omitempty"`
	SHA256 string    `json:"sha256,omitempty"`
}

// session holds the library lock while something changes.
type session struct {
	batch   string
	tmpDir  string
	journal *os.File
	lock    *os.File
}

func journalPath(library string) string {
	return filepath.Join(library, StateDir, "journal.jsonl")
}

func openSession(library string) (*session, error) {
	state := filepath.Join(library, StateDir)
	s := &session{tmpDir: filepath.Join(state, "tmp"), batch: time.Now().Format("20060102-150405.000000000")}
	if err := os.MkdirAll(s.tmpDir, 0o700); err != nil {
		return nil, err
	}
	var err error
	if s.lock, err = os.OpenFile(filepath.Join(state, "lock"), os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(s.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		s.lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("darkroom is already changing this library in another window")
		}
		return nil, fmt.Errorf("lock the library: %w", err)
	}
	// We hold the lock, so anything here was left by an interrupted run.
	stale, _ := filepath.Glob(filepath.Join(s.tmpDir, ".copy-*"))
	for _, p := range stale {
		os.Remove(p)
	}
	if s.journal, err = os.OpenFile(journalPath(library), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600); err != nil {
		s.lock.Close()
		return nil, err
	}
	// A crash can leave half a line; finish it so the next record is readable.
	if info, err := s.journal.Stat(); err == nil && info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := s.journal.ReadAt(last, info.Size()-1); err == nil && last[0] != '\n' {
			s.journal.Write([]byte("\n"))
		}
	}
	return s, nil
}

func (s *session) close() {
	s.journal.Close()
	s.lock.Close()
}

func (s *session) log(op, from, to, sum string) error {
	line, err := json.Marshal(Record{time.Now(), s.batch, op, from, to, sum})
	if err != nil {
		return err
	}
	if _, err := s.journal.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write the journal: %w", err)
	}
	return nil
}

// String describes the change for the user.
func (r Record) String() string {
	if r.Op == opPeople {
		return "relationships in " + PeopleFile
	}
	return r.From + "\n    -> " + r.To
}

// Batch is one command's worth of changes.
type Batch struct {
	ID      string
	Time    time.Time
	Records []Record
}

// Summary describes the batch in a few words.
func (b Batch) Summary() string {
	n := map[string]int{}
	for _, r := range b.Records {
		n[r.Op]++
	}
	switch {
	case n[opCopied] > 0:
		return fmt.Sprintf("filed %d", n[opCopied])
	case n[opRenamed] > 0:
		return fmt.Sprintf("renamed %d", n[opRenamed])
	case n[opPeople] > 0:
		return "changed relationships"
	}
	return fmt.Sprintf("set aside %d", n[opSetAside])
}

// History returns the batches that can be undone, oldest first.
func History(library string) ([]Batch, error) {
	f, err := os.Open(journalPath(library))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Batch
	at := map[string]int{}
	undone := map[string]bool{}
	in := bufio.NewScanner(f)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		var r Record
		if json.Unmarshal(in.Bytes(), &r) != nil {
			continue // a line cut short by a crash
		}
		if r.Op == opUndone {
			undone[r.From] = true
			continue
		}
		i, ok := at[r.Batch]
		if !ok {
			i = len(out)
			at[r.Batch] = i
			out = append(out, Batch{ID: r.Batch, Time: r.Time})
		}
		out[i].Records = append(out[i].Records, r)
	}
	kept := out[:0]
	for _, b := range out {
		if !undone[b.ID] {
			kept = append(kept, b)
		}
	}
	return kept, in.Err()
}
