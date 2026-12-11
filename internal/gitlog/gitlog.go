// Package gitlog streams commit history out of the git CLI.
//
// busfactor shells out to git instead of using a pure-Go implementation:
// `git log --numstat` is heavily optimised C, streams, and handles every
// repository format git itself understands (packfiles, alternates, partial
// clones, worktrees, ...). We parse its NUL-delimited output incrementally so
// memory stays flat no matter how long the history is.
package gitlog

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// FileChange is one entry of `git log --numstat` for a commit.
type FileChange struct {
	Path    string // path after the commit
	OldPath string // previous path when git detected a rename/copy, else ""
	Added   int    // -1 for binary files
	Deleted int    // -1 for binary files
}

// Commit is a single non-merge commit.
type Commit struct {
	Hash  string
	Time  int64 // author time, unix seconds
	Name  string
	Email string
	Files []FileChange
}

// Options controls how history is read.
type Options struct {
	Dir     string // repository (any path inside it, or a bare repo)
	Rev     string // revision to walk from; default HEAD
	Renames bool   // ask git to detect renames (slower on huge repos, more accurate)
	Since   string // optional --since value
	Jobs    int    // parallel git processes; 0 = number of CPUs (max 16), 1 = sequential
}

// header separator characters used in --format.
const (
	recordSep = '\x1e'
	fieldSep  = "\x1f"
)

// git builds a git command with settings that make output stable regardless of
// the user's configuration.
func git(ctx context.Context, dir string, args ...string) *exec.Cmd {
	base := []string{
		"-C", dir,
		"-c", "core.quotepath=off",
		"-c", "log.showSignature=false",
		"-c", "color.ui=false",
		"-c", "diff.renameLimit=2000",
	}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	return cmd
}

// Output runs git and returns stdout, wrapping stderr into the error.
func Output(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := git(ctx, dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return out, nil
}

// CheckGit verifies that git is installed.
func CheckGit() error {
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git not found in PATH: busfactor needs the git CLI")
	}
	return nil
}

// RepoInfo describes the repository being analysed.
type RepoInfo struct {
	Root    string // top-level dir (or git dir for bare repos)
	Name    string // directory name, used in titles
	Head    string // full commit hash of Rev
	Bare    bool
	Shallow bool
}

// Inspect resolves the repository root and revision.
func Inspect(ctx context.Context, dir, rev string) (RepoInfo, error) {
	if rev == "" {
		rev = "HEAD"
	}
	var info RepoInfo
	out, err := Output(ctx, dir, "rev-parse", "--is-bare-repository", "--is-shallow-repository", "--absolute-git-dir")
	if err != nil {
		return info, fmt.Errorf("not a git repository (%s)", dir)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 3 {
		return info, fmt.Errorf("unexpected rev-parse output: %q", out)
	}
	info.Bare = lines[0] == "true"
	info.Shallow = lines[1] == "true"
	gitDir := lines[2]
	if info.Bare {
		info.Root = gitDir
	} else {
		top, err := Output(ctx, dir, "rev-parse", "--show-toplevel")
		if err != nil {
			return info, err
		}
		info.Root = strings.TrimSpace(string(top))
	}
	info.Name = repoName(info.Root)
	head, err := Output(ctx, dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return info, fmt.Errorf("revision %q not found (empty repository?)", rev)
	}
	info.Head = strings.TrimSpace(string(head))
	return info, nil
}

func repoName(root string) string {
	root = strings.TrimRight(root, "/\\")
	if i := strings.LastIndexAny(root, "/\\"); i >= 0 {
		root = root[i+1:]
	}
	root = strings.TrimSuffix(root, ".git")
	if root == "" {
		return "repo"
	}
	return root
}

// ListFiles returns all blob paths in the tree of rev.
func ListFiles(ctx context.Context, dir, rev string) ([]string, error) {
	if rev == "" {
		rev = "HEAD"
	}
	out, err := Output(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", rev)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		// "<mode> SP <type> SP <object> TAB <file>"
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			continue
		}
		meta := bytes.Fields(rec[:tab])
		if len(meta) < 2 || string(meta[1]) != "blob" {
			continue // submodules (commit) etc.
		}
		files = append(files, string(rec[tab+1:]))
	}
	return files, nil
}

// ReadFile returns the content of path at rev, or (nil, nil) if it does not exist.
func ReadFile(ctx context.Context, dir, rev, path string) ([]byte, error) {
	if rev == "" {
		rev = "HEAD"
	}
	if _, err := Output(ctx, dir, "cat-file", "-e", rev+":"+path); err != nil {
		return nil, nil //nolint:nilerr // missing file is not an error
	}
	return Output(ctx, dir, "cat-file", "blob", rev+":"+path)
}

// Stream runs `git log` and calls fn for every non-merge commit, newest first.
// The Commit passed to fn is reused between calls; copy what you keep.
//
// For large histories the commit list is split into chunks that are diffed by
// several git processes in parallel (diffing is git's bottleneck); results
// are still delivered to fn sequentially and in the original order.
func Stream(ctx context.Context, opts Options, fn func(*Commit) error) error {
	rev := opts.Rev
	if rev == "" {
		rev = "HEAD"
	}
	jobs := opts.Jobs
	if jobs <= 0 {
		jobs = min(runtime.NumCPU(), 16)
	}
	if jobs > 1 {
		args := []string{"rev-list", "--no-merges"}
		if opts.Since != "" {
			args = append(args, "--since="+opts.Since)
		}
		out, err := Output(ctx, opts.Dir, append(args, rev, "--")...)
		if err != nil {
			return err
		}
		hashes := bytes.Fields(out)
		if len(hashes) >= parallelThreshold {
			return streamParallel(ctx, opts, hashes, jobs, fn)
		}
	}
	args := logArgs(opts)
	if opts.Since != "" {
		args = append(args, "--since="+opts.Since)
	}
	args = append(args, "--no-merges", rev, "--")
	return runLog(ctx, opts.Dir, args, nil, fn)
}

// Tuning for parallel streaming (variables so tests can shrink them).
var (
	parallelThreshold = 4000
	chunkSize         = 1500
)

func logArgs(opts Options) []string {
	args := []string{
		"log", "--numstat", "-z", "--no-textconv", "--no-ext-diff",
		"--format=" + string(recordSep) + "%H" + fieldSep + "%at" + fieldSep + "%aN" + fieldSep + "%aE",
	}
	if opts.Renames {
		return append(args, "-M")
	}
	return append(args, "--no-renames")
}

// runLog runs git with args (stdin optional) and parses its output.
func runLog(ctx context.Context, dir string, args []string, stdin io.Reader, fn func(*Commit) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := git(ctx, dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdin = stdin
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	perr := Parse(stdout, fn)
	if perr != nil {
		cancel()
		_, _ = io.Copy(io.Discard, stdout)
		_ = cmd.Wait()
		return perr
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git log: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

type chunkResult struct {
	data []byte
	err  error
}

func streamParallel(ctx context.Context, opts Options, hashes [][]byte, jobs int, fn func(*Commit) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n := (len(hashes) + chunkSize - 1) / chunkSize
	results := make([]chan chunkResult, n)
	for i := range results {
		results[i] = make(chan chunkResult, 1)
	}
	// tokens bound how far workers may run ahead of the consumer.
	tokens := make(chan struct{}, jobs*2)
	work := make(chan int)
	go func() {
		defer close(work)
		for i := 0; i < n; i++ {
			select {
			case tokens <- struct{}{}:
			case <-ctx.Done():
				return
			}
			select {
			case work <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	args := append(logArgs(opts), "--no-walk=unsorted", "--stdin")
	for w := 0; w < jobs; w++ {
		go func() {
			for i := range work {
				lo, hi := i*chunkSize, min((i+1)*chunkSize, len(hashes))
				in := bytes.Join(hashes[lo:hi], []byte{'\n'})
				in = append(in, '\n')
				cmd := git(ctx, opts.Dir, args...)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				cmd.Stdin = bytes.NewReader(in)
				out, err := cmd.Output()
				if err != nil {
					err = fmt.Errorf("git log: %v: %s", err, strings.TrimSpace(stderr.String()))
				}
				results[i] <- chunkResult{data: out, err: err}
			}
		}()
	}
	for i := 0; i < n; i++ {
		var r chunkResult
		select {
		case r = <-results[i]:
		case <-ctx.Done():
			return ctx.Err()
		}
		if r.err != nil {
			return r.err
		}
		if err := Parse(bytes.NewReader(r.data), fn); err != nil {
			return err
		}
		<-tokens
	}
	return nil
}

// parseBufSize is the read buffer for Parse (a variable so tests can force
// tokens to straddle buffer refills).
var parseBufSize = 1 << 20

// Parse decodes the output of the git log invocation used by Stream.
func Parse(r io.Reader, fn func(*Commit) error) error {
	br := bufio.NewReaderSize(r, parseBufSize)
	var c Commit
	have := false
	flush := func() error {
		if !have {
			return nil
		}
		have = false
		return fn(&c)
	}
	readTok := func() ([]byte, error) {
		tok, err := br.ReadSlice(0)
		if err == bufio.ErrBufferFull {
			// pathological: a token longer than the buffer; fall back to ReadBytes.
			// Copy first: ReadBytes refills the buffer tok points into.
			head := append([]byte{}, tok...)
			rest, err2 := br.ReadBytes(0)
			tok = append(head, rest...)
			err = err2
		}
		if err != nil {
			if err == io.EOF && len(tok) > 0 {
				return tok, nil
			}
			return nil, err
		}
		return tok[:len(tok)-1], nil
	}
	for {
		tok, err := readTok()
		if err == io.EOF {
			return flush()
		}
		if err != nil {
			return err
		}
		tok = bytes.TrimLeft(tok, "\n")
		if len(tok) == 0 {
			continue
		}
		if tok[0] == recordSep {
			if err := flush(); err != nil {
				return err
			}
			parts := strings.SplitN(string(tok[1:]), fieldSep, 4)
			if len(parts) != 4 {
				return fmt.Errorf("gitlog: malformed header %q", tok)
			}
			c.Hash = parts[0]
			c.Time, _ = strconv.ParseInt(parts[1], 10, 64)
			c.Name = parts[2]
			c.Email = parts[3]
			c.Files = c.Files[:0]
			have = true
			continue
		}
		// numstat: "added\tdeleted\tpath" or "added\tdeleted\t" + old\0new\0
		t1 := bytes.IndexByte(tok, '\t')
		if t1 < 0 {
			return fmt.Errorf("gitlog: malformed numstat %q", tok)
		}
		t2 := bytes.IndexByte(tok[t1+1:], '\t')
		if t2 < 0 {
			return fmt.Errorf("gitlog: malformed numstat %q", tok)
		}
		t2 += t1 + 1
		fc := FileChange{Added: atoi(tok[:t1]), Deleted: atoi(tok[t1+1 : t2])}
		path := tok[t2+1:]
		if len(path) == 0 {
			// ReadSlice results are only valid until the next read: copy.
			oldp, err := readTok()
			if err != nil {
				return fmt.Errorf("gitlog: truncated rename: %w", err)
			}
			fc.OldPath = string(oldp)
			newp, err := readTok()
			if err != nil {
				return fmt.Errorf("gitlog: truncated rename: %w", err)
			}
			fc.Path = string(newp)
		} else {
			fc.Path = string(path)
		}
		if have {
			c.Files = append(c.Files, fc)
		}
	}
}

func atoi(b []byte) int {
	if len(b) == 1 && b[0] == '-' {
		return -1
	}
	n := 0
	for _, ch := range b {
		if ch < '0' || ch > '9' {
			return -1
		}
		n = n*10 + int(ch-'0')
	}
	return n
}
