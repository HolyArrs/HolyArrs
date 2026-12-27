package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// rclonePrefix marks a Library folder read through rclone: remote:<remote>:<path>.
// Only lsjson and cat are ever run, so HolyArrs cannot change the remote.
const rclonePrefix = "remote:"

var rcloneMu sync.RWMutex

// Empty means rclone folders are off.
var rcloneBin, rcloneConf string

// UseRcloneConfig turns rclone folders on with the remotes in file.
func UseRcloneConfig(file string) error {
	bin, err := findRclone()
	if err != nil {
		return err
	}
	rcloneMu.Lock()
	rcloneBin, rcloneConf = bin, file
	rcloneMu.Unlock()
	return nil
}

// The image ships rclone beside HolyArrs; elsewhere it may be on PATH.
func findRclone() (string, error) {
	if self, err := os.Executable(); err == nil {
		if p, err := exec.LookPath(filepath.Join(filepath.Dir(self), "rclone")); err == nil {
			return p, nil
		}
	}
	return exec.LookPath("rclone")
}

func rcloneOn() bool {
	rcloneMu.RLock()
	defer rcloneMu.RUnlock()
	return rcloneBin != ""
}

func isRclone(p string) bool { return strings.HasPrefix(filepath.ToSlash(p), rclonePrefix) }

// A remote that hangs fails like a dropped mount instead of holding a scan.
const (
	rcloneTimeout     = time.Minute
	rcloneListTimeout = 10 * time.Minute
)

// Only a plain remote name: anything else could reach rclone as a flag, a
// conf override ("zurg,url=...") or a local path.
var rcloneRemote = regexp.MustCompile(`^[\w][\w.+@ -]*$`)

func rcloneSplit(p string) (remote, rel string, err error) {
	s := strings.TrimPrefix(filepath.ToSlash(p), rclonePrefix)
	i := strings.Index(s, ":")
	if i < 1 || !rcloneRemote.MatchString(s[:i]) || !rcloneOn() {
		return "", "", &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
	}
	return s[:i+1], strings.Trim(path.Clean("/"+s[i+1:]), "/"), nil
}

// Only exit codes 3 and 4 (not found) become fs.ErrNotExist, so a remote that
// is down never reads as files deleted.
func runRclone(timeout time.Duration, args ...string) ([]byte, error) {
	rcloneMu.RLock()
	bin, conf := rcloneBin, rcloneConf
	rcloneMu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"--config", conf, "--log-level", "ERROR"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 3 || exit.ExitCode() == 4) {
		return nil, fs.ErrNotExist
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return nil, errors.New(rcloneLogLine.ReplaceAllString(msg[strings.LastIndex(msg, "\n")+1:], ""))
	}
	return nil, fmt.Errorf("rclone %s: %w", args[0], err)
}

var rcloneLogLine = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d [A-Z]+ ?: `)

// RcloneProblem is rclone's reason it could not read folder p, or "".
func RcloneProblem(p string, err error) string {
	if err == nil || !isRclone(p) || errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}

type rcloneEntry struct {
	name string
	size int64
	mod  time.Time
	dir  bool
}

func (e rcloneEntry) Name() string       { return e.name }
func (e rcloneEntry) Size() int64        { return e.size }
func (e rcloneEntry) ModTime() time.Time { return e.mod }
func (e rcloneEntry) IsDir() bool        { return e.dir }
func (e rcloneEntry) Sys() any           { return nil }
func (e rcloneEntry) Type() fs.FileMode  { return e.Mode().Type() }
func (e rcloneEntry) Info() (fs.FileInfo, error) {
	return e, nil
}
func (e rcloneEntry) Mode() fs.FileMode {
	if e.dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}

type listing struct {
	at   time.Time
	ents []fs.DirEntry
}

// shortcut: listings are never cleared early, so a file added on the remote
// shows only on a scan after rcloneListKeep.
const rcloneListKeep = 2 * time.Minute

var (
	listMu    sync.Mutex
	listCache = map[string]listing{}
)

type lsjsonItem struct {
	Path    string
	Name    string
	Size    int64
	ModTime time.Time
	IsDir   bool
}

// The whole tree is listed in one call, so a scan costs one rclone run, not
// one per folder.
func folderReadDir(p string) ([]fs.DirEntry, error) {
	if !isRclone(p) {
		return os.ReadDir(p)
	}
	remote, rel, err := rcloneSplit(p)
	if err != nil {
		return nil, err
	}
	key := remote + rel
	listMu.Lock()
	l, ok := listCache[key]
	listMu.Unlock()
	if ok && time.Since(l.at) < rcloneListKeep {
		return l.ents, nil
	}
	out, err := runRclone(rcloneListTimeout, "lsjson", "-R", "--no-mimetype", key)
	if err != nil {
		return nil, &fs.PathError{Op: "readdir", Path: p, Err: err}
	}
	var items []lsjsonItem
	if err := json.Unmarshal(out, &items); err != nil {
		return nil, &fs.PathError{Op: "readdir", Path: p, Err: err}
	}
	tree := map[string][]fs.DirEntry{key: {}}
	for _, it := range items {
		dir := path.Dir(it.Path)
		if dir == "." {
			dir = ""
		}
		if it.IsDir {
			if _, ok := tree[join(key, it.Path)]; !ok {
				tree[join(key, it.Path)] = []fs.DirEntry{}
			}
			it.Size = 0
		}
		tree[join(key, dir)] = append(tree[join(key, dir)], rcloneEntry{name: it.Name, size: max(it.Size, 0), mod: it.ModTime, dir: it.IsDir})
	}
	now := time.Now()
	listMu.Lock()
	// Folders gone from the remote must not stay in memory.
	maps.DeleteFunc(listCache, func(_ string, l listing) bool { return now.Sub(l.at) >= rcloneListKeep })
	for k, ents := range tree {
		slices.SortFunc(ents, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		listCache[k] = listing{at: now, ents: ents}
	}
	listMu.Unlock()
	return tree[key], nil
}

func join(key, rel string) string {
	if rel == "" {
		return key
	}
	if strings.HasSuffix(key, ":") {
		return key + rel
	}
	return key + "/" + rel
}

// Never lists the parent: for a Library folder's own path that would list the
// whole remote.
func folderStat(p string) (fs.FileInfo, error) {
	if !isRclone(p) {
		return os.Stat(p)
	}
	remote, rel, err := rcloneSplit(p)
	if err != nil {
		return nil, err
	}
	if rel != "" {
		parent := path.Dir(rel)
		if parent == "." {
			parent = ""
		}
		listMu.Lock()
		l, ok := listCache[join(remote, parent)]
		listMu.Unlock()
		if ok && time.Since(l.at) < rcloneListKeep {
			for _, e := range l.ents {
				if e.Name() == path.Base(rel) {
					return e.Info()
				}
			}
			return nil, &fs.PathError{Op: "stat", Path: p, Err: fs.ErrNotExist}
		}
	}
	out, err := runRclone(rcloneTimeout, "lsjson", "--stat", "--no-mimetype", join(remote, rel))
	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: p, Err: err}
	}
	var it lsjsonItem
	if err := json.Unmarshal(out, &it); err != nil {
		return nil, &fs.PathError{Op: "stat", Path: p, Err: err}
	}
	name := path.Base(rel)
	if rel == "" {
		name = "."
	}
	if it.IsDir {
		it.Size = 0
	}
	return rcloneEntry{name: name, size: max(it.Size, 0), mod: it.ModTime, dir: it.IsDir}, nil
}

// ReadFolder is os.ReadDir that also reaches rclone folders.
func ReadFolder(p string) ([]fs.DirEntry, error) { return folderReadDir(p) }

// LstatFolder is os.Lstat that also reaches rclone folders.
func LstatFolder(p string) (fs.FileInfo, error) { return folderLstat(p) }

// StatFolder is os.Stat that also reaches rclone folders.
func StatFolder(p string) (fs.FileInfo, error) { return folderStat(p) }

func folderLstat(p string) (fs.FileInfo, error) {
	if !isRclone(p) {
		return os.Lstat(p)
	}
	return folderStat(p)
}

type rcloneDir string

func (d rcloneDir) Open(string) (fs.File, error) { return nil, errors.ErrUnsupported }
func (d rcloneDir) ReadDir(name string) ([]fs.DirEntry, error) {
	return folderReadDir(filepath.Join(string(d), filepath.FromSlash(name)))
}
func (d rcloneDir) Stat(name string) (fs.FileInfo, error) {
	return folderStat(filepath.Join(string(d), filepath.FromSlash(name)))
}

func folderWalk(root string, fn fs.WalkDirFunc) error {
	if !isRclone(root) {
		return filepath.WalkDir(root, fn)
	}
	return fs.WalkDir(rcloneDir(root), ".", func(p string, d fs.DirEntry, err error) error {
		return fn(filepath.Join(root, filepath.FromSlash(p)), d, err)
	})
}

// Remotes have no links, so a path check is enough there.
func folderInside(root, p string, file bool) bool {
	if isRclone(p) {
		rel, err := filepath.Rel(root, p)
		return err == nil && (rel == "." || filepath.IsLocal(rel))
	}
	if file {
		return importer.InsideRealFile(root, p)
	}
	return importer.InsideReal(root, p)
}

// Reads a whole block per rclone run, so a header reader's many small reads
// cost few runs.
type rcloneReader struct {
	key   string
	size  int64
	mu    sync.Mutex
	start int64
	block []byte
}

const rcloneBlock = 1 << 20

func openAt(p string) (io.ReaderAt, int64, error) {
	remote, rel, err := rcloneSplit(p)
	if err != nil {
		return nil, 0, err
	}
	fi, err := folderStat(p)
	if err != nil {
		return nil, 0, err
	}
	if fi.IsDir() {
		return nil, 0, &fs.PathError{Op: "open", Path: p, Err: errors.New("is a folder")}
	}
	return &rcloneReader{key: join(remote, rel), size: fi.Size(), start: -1}, fi.Size(), nil
}

func (r *rcloneReader) ReadAt(b []byte, off int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for n < len(b) {
		at := off + int64(n)
		if at >= r.size {
			return n, io.EOF
		}
		if r.start < 0 || at < r.start || at >= r.start+int64(len(r.block)) {
			if err := r.fill(at - at%rcloneBlock); err != nil {
				return n, err
			}
			if at >= r.start+int64(len(r.block)) {
				return n, io.ErrUnexpectedEOF
			}
		}
		n += copy(b[n:], r.block[at-r.start:])
	}
	return n, nil
}

func (r *rcloneReader) fill(start int64) error {
	count := min(rcloneBlock, r.size-start)
	b, err := runRclone(rcloneTimeout, "cat", "--offset", strconv.FormatInt(start, 10), "--count", strconv.FormatInt(count, 10), r.key)
	if err != nil {
		return err
	}
	r.start, r.block = start, b
	return nil
}

// inspectFacts is importer.InspectFacts that also reads a file on a remote.
func inspectFacts(full, original string) map[string]any {
	if !isRclone(full) {
		return importer.InspectFacts(full, original)
	}
	fi, _ := folderStat(full)
	r, size, err := openAt(full)
	var i mediafiles.Info
	if err == nil {
		i, err = mediafiles.InspectReaderAt(r, size)
	}
	return importer.FactsFrom(full, original, i, err, fi)
}
