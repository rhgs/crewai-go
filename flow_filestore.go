package crewai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FileFlowStore is a stdlib-only FlowStore on the local file system.
// Layout:
//
//	{root}/
//	  {runID}/
//	    0000000001.json   # one checkpoint per file, named by Seq
//	    0000000002.json
//
// Each checkpoint is written to a temporary file, synced, then published
// with a hard link that fails if the name exists. That makes Save atomic
// (readers never see a partial file) and gives the optimistic Seq check
// across processes sharing the root (D-P10): two processes saving the same
// Seq cannot both win. The file system must support hard links.
//
// Files are created 0600 and directories 0700. Checkpoints hold the flow
// state, which may include sensitive data. The root is caller-trusted:
// never pass a model-controlled path.
type FileFlowStore struct {
	root     string
	keep     int
	maxBytes int
	readOnly bool
	mu       sync.Mutex
}

// FileFlowStoreOption configures OpenFileFlowStore.
type FileFlowStoreOption func(*FileFlowStore)

// WithFlowKeep keeps only the last n checkpoints of each run, deleting
// older ones after every save (D-P12). n <= 0 keeps everything (default).
// Pruned checkpoints are gone from History and Load.
func WithFlowKeep(n int) FileFlowStoreOption {
	return func(s *FileFlowStore) {
		if n > 0 {
			s.keep = n
		}
	}
}

// WithFlowReadOnly opens the store for reading only (D-I6): the root must
// already exist (nothing is created), Save fails with an error matching
// ErrFlowStore, and leftover temporary files are never cleaned up. Load,
// History and Runs work as usual. Use it to inspect a store that a running
// flow may be writing to.
func WithFlowReadOnly() FileFlowStoreOption {
	return func(s *FileFlowStore) { s.readOnly = true }
}

// DefaultMaxFlowCheckpointBytes caps one encoded checkpoint (8 MiB).
const DefaultMaxFlowCheckpointBytes = 8 << 20

// WithFlowMaxCheckpointBytes caps the size of one encoded checkpoint.
// Larger checkpoints fail to save, and larger files fail to load before
// they are decoded. n <= 0 keeps DefaultMaxFlowCheckpointBytes.
func WithFlowMaxCheckpointBytes(n int) FileFlowStoreOption {
	return func(s *FileFlowStore) {
		if n > 0 {
			s.maxBytes = n
		}
	}
}

// OpenFileFlowStore opens (or creates, with mode 0700) a FileFlowStore
// rooted at dir. The mode of an existing dir is left as it is. With
// WithFlowReadOnly the root must exist and nothing is created.
func OpenFileFlowStore(dir string, opts ...FileFlowStoreOption) (*FileFlowStore, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, fmt.Errorf("%w: empty root", ErrFlowStore)
	}
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return nil, errFlowStore("root", err)
	}
	s := &FileFlowStore{root: abs, maxBytes: DefaultMaxFlowCheckpointBytes}
	for _, o := range opts {
		o(s)
	}
	if s.readOnly {
		fi, err := os.Stat(abs)
		if err != nil {
			return nil, errFlowStore("root", err) // the caller chose this path
		}
		if !fi.IsDir() {
			return nil, fmt.Errorf("%w: root is not a directory", ErrFlowStore)
		}
		return s, nil
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, errFlowStore("root", err) // the caller chose this path
	}
	return s, nil
}

// Root returns the absolute root directory of the store.
func (s *FileFlowStore) Root() string { return s.root }

const flowCheckpointExt = ".json"

func flowCheckpointName(seq int) string {
	return fmt.Sprintf("%010d%s", seq, flowCheckpointExt)
}

// parseFlowCheckpointName returns the Seq of a checkpoint file name, or
// false for any other file (temporary files included).
func parseFlowCheckpointName(name string) (int, bool) {
	base, ok := strings.CutSuffix(name, flowCheckpointExt)
	if !ok || len(base) != 10 {
		return 0, false
	}
	for i := 0; i < len(base); i++ {
		if base[i] < '0' || base[i] > '9' {
			return 0, false
		}
	}
	seq, err := strconv.Atoi(base)
	if err != nil || seq <= 0 {
		return 0, false
	}
	return seq, true
}

// fsErr wraps an I/O error in ErrFlowStore with paths made relative to
// the root, so errors and flow_completed events do not reveal where the
// store lives.
func (s *FileFlowStore) fsErr(op string, err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		err = &fs.PathError{Op: pe.Op, Path: s.rel(pe.Path), Err: pe.Err}
	case errors.As(err, &le):
		err = &os.LinkError{Op: le.Op, Old: s.rel(le.Old), New: s.rel(le.New), Err: le.Err}
	}
	return errFlowStore(op, err)
}

func (s *FileFlowStore) rel(path string) string {
	if r, err := filepath.Rel(s.root, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return filepath.Base(path)
}

func (s *FileFlowStore) runDir(runID string) (string, error) {
	if err := validFlowRunID(runID); err != nil {
		return "", err
	}
	return filepath.Join(s.root, runID), nil
}

// seqs lists the checkpoint sequence numbers of a run, ascending. A
// missing run directory is an empty run.
func (s *FileFlowStore) seqs(dir string) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, s.fsErr("list", err)
	}
	var out []int
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if seq, ok := parseFlowCheckpointName(e.Name()); ok {
			out = append(out, seq)
		}
	}
	slices.Sort(out)
	return out, nil
}

// Save implements FlowStore.
func (s *FileFlowStore) Save(ctx context.Context, cp FlowCheckpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.readOnly {
		return fmt.Errorf("%w: store is read-only", ErrFlowStore)
	}
	dir, err := s.runDir(cp.RunID)
	if err != nil {
		return err
	}
	if cp.Seq <= 0 {
		return fmt.Errorf("%w: run %s: seq %d", ErrFlowConflict, cp.RunID, cp.Seq)
	}
	data, err := json.Marshal(cp)
	if err != nil {
		return errFlowStore("encode", err)
	}
	if len(data) > s.maxBytes {
		return fmt.Errorf("%w: checkpoint is %d bytes, limit %d", ErrFlowStore, len(data), s.maxBytes)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s.fsErr("mkdir", err)
	}
	seqs, err := s.seqs(dir)
	if err != nil {
		return err
	}
	last := 0
	if len(seqs) > 0 {
		last = seqs[len(seqs)-1]
	}
	if cp.Seq != last+1 {
		return fmt.Errorf("%w: run %s: seq %d after %d", ErrFlowConflict, cp.RunID, cp.Seq, last)
	}
	if err := publishFile(dir, flowCheckpointName(cp.Seq), data); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: run %s: seq %d saved by another writer", ErrFlowConflict, cp.RunID, cp.Seq)
		}
		return s.fsErr("write", err)
	}
	if s.keep > 0 {
		s.prune(dir, append(seqs, cp.Seq))
	}
	removeStaleTemps(dir)
	return nil
}

// publishFile writes data to a temporary file in dir, syncs it and links
// it to name. The link fails with fs.ErrExist if name already exists.
func publishFile(dir, name string, data []byte) (err error) {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmpName, filepath.Join(dir, name)); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// syncDir makes the new directory entry durable where the platform allows
// it; errors are ignored (not every platform can sync a directory).
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// staleTempAge is how old a leftover temporary file must be before Save
// removes it. Younger ones may belong to a writer that is still running.
const staleTempAge = time.Hour

// removeStaleTemps deletes temporary files left by writers that died
// between writing and publishing. They hold a full checkpoint, so they
// must not stay on disk forever. Errors are ignored.
func removeStaleTemps(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-staleTempAge)
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), ".tmp-") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// prune deletes all but the last s.keep checkpoints. Failures are ignored:
// a leftover old checkpoint is harmless.
func (s *FileFlowStore) prune(dir string, seqs []int) {
	if len(seqs) <= s.keep {
		return
	}
	for _, seq := range seqs[:len(seqs)-s.keep] {
		_ = os.Remove(filepath.Join(dir, flowCheckpointName(seq)))
	}
}

// read loads and decodes one checkpoint file, refusing oversize files
// before decoding them.
func (s *FileFlowStore) read(dir, runID string, seq int) (FlowCheckpoint, error) {
	path := filepath.Join(dir, flowCheckpointName(seq))
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return FlowCheckpoint{}, fmt.Errorf("%w: run %s seq %d", ErrFlowNotFound, runID, seq)
	}
	if err != nil {
		return FlowCheckpoint{}, s.fsErr("stat", err)
	}
	if !fi.Mode().IsRegular() {
		// Listing ignores anything but regular files; Load does the same.
		return FlowCheckpoint{}, fmt.Errorf("%w: run %s seq %d is not a regular file", ErrFlowStore, runID, seq)
	}
	f, err := os.Open(path)
	if err != nil {
		return FlowCheckpoint{}, s.fsErr("open", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(s.maxBytes)+1))
	if err != nil {
		return FlowCheckpoint{}, s.fsErr("read", err)
	}
	if len(data) > s.maxBytes {
		return FlowCheckpoint{}, fmt.Errorf("%w: run %s seq %d exceeds %d bytes", ErrFlowStore, runID, seq, s.maxBytes)
	}
	var cp FlowCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return FlowCheckpoint{}, errFlowStore(fmt.Sprintf("decode run %s seq %d", runID, seq), err)
	}
	if cp.RunID != runID || cp.Seq != seq {
		return FlowCheckpoint{}, fmt.Errorf("%w: file %s/%s holds run %q seq %d", ErrFlowStore, runID, flowCheckpointName(seq), cp.RunID, cp.Seq)
	}
	return cp, nil
}

// Load implements FlowStore.
func (s *FileFlowStore) Load(ctx context.Context, runID string, seq int) (FlowCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return FlowCheckpoint{}, err
	}
	dir, err := s.runDir(runID)
	if err != nil {
		return FlowCheckpoint{}, err
	}
	if seq <= 0 {
		seqs, err := s.seqs(dir)
		if err != nil {
			return FlowCheckpoint{}, err
		}
		if len(seqs) == 0 {
			return FlowCheckpoint{}, fmt.Errorf("%w: run %s", ErrFlowNotFound, runID)
		}
		seq = seqs[len(seqs)-1]
	}
	return s.read(dir, runID, seq)
}

// History implements FlowStore. A checkpoint deleted by a concurrent prune
// between listing and reading is skipped.
func (s *FileFlowStore) History(ctx context.Context, runID string, after, limit int) ([]FlowCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := s.runDir(runID)
	if err != nil {
		return nil, err
	}
	limit = flowHistoryLimit(limit)
	seqs, err := s.seqs(dir)
	if err != nil {
		return nil, err
	}
	out := []FlowCheckpoint{}
	for _, seq := range seqs {
		if seq <= after {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cp, err := s.read(dir, runID, seq)
		if errors.Is(err, ErrFlowNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, cp)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// Runs returns up to limit run IDs of the store that sort after after,
// in ascending order (D-I7); pass the last ID of a page as after to get
// the next one. A limit <= 0 means 50; limits above 500 are capped at 500.
// Only directories whose names are valid run IDs are listed: files,
// symbolic links and other names are skipped. Runs is not part of
// FlowStore.
func (s *FileFlowStore) Runs(ctx context.Context, after string, limit int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit = flowHistoryLimit(limit)
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, s.fsErr("list", err)
	}
	out := []string{}
	for _, e := range entries { // ReadDir sorts by name
		name := e.Name()
		if !e.IsDir() || name <= after || validFlowRunID(name) != nil {
			continue
		}
		out = append(out, name)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}
