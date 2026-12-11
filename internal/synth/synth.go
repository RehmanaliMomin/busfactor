// Package synth builds synthetic git repositories via `git fast-import`. It is
// used by the tests and by the demo generator, so no real person's history is
// ever needed to exercise busfactor.
package synth

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// Commit describes one synthetic commit.
type Commit struct {
	Name, Email string
	When        time.Time
	Message     string
	// Write maps path -> full new content.
	Write map[string]string
	// Delete lists paths to remove.
	Delete []string
	// Rename maps old path -> new path (content unchanged).
	Rename map[string]string
}

// Build creates a non-bare repository at dir (created if needed) containing the
// given commits on branch main, and checks out the working tree.
func Build(dir string, commits []Commit) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := run(dir, nil, "init", "-q", "-b", "main"); err != nil {
		// git < 2.28 has no -b
		if err2 := run(dir, nil, "init", "-q"); err2 != nil {
			return err
		}
		_ = run(dir, nil, "symbolic-ref", "HEAD", "refs/heads/main")
	}
	var buf bytes.Buffer
	for i, c := range commits {
		ts := c.When.Unix()
		msg := c.Message
		if msg == "" {
			msg = fmt.Sprintf("commit %d", i+1)
		}
		fmt.Fprintf(&buf, "commit refs/heads/main\n")
		fmt.Fprintf(&buf, "author %s <%s> %d +0000\n", c.Name, c.Email, ts)
		fmt.Fprintf(&buf, "committer %s <%s> %d +0000\n", c.Name, c.Email, ts)
		fmt.Fprintf(&buf, "data %d\n%s\n", len(msg), msg)
		olds := make([]string, 0, len(c.Rename))
		for o := range c.Rename {
			olds = append(olds, o)
		}
		sort.Strings(olds)
		for _, o := range olds {
			fmt.Fprintf(&buf, "R %s %s\n", quote(o), quote(c.Rename[o]))
		}
		for _, d := range c.Delete {
			fmt.Fprintf(&buf, "D %s\n", quote(d))
		}
		paths := make([]string, 0, len(c.Write))
		for p := range c.Write {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			content := c.Write[p]
			fmt.Fprintf(&buf, "M 100644 inline %s\ndata %d\n%s\n", quote(p), len(content), content)
		}
		buf.WriteString("\n")
	}
	buf.WriteString("done\n")
	if err := run(dir, &buf, "fast-import", "--quiet", "--done"); err != nil {
		return err
	}
	return run(dir, nil, "reset", "-q", "--hard", "main")
}

func quote(p string) string {
	if strings.ContainsAny(p, " \"\n\\") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(p) + `"`
	}
	return p
}

func run(dir string, stdin *bytes.Buffer, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=synth", "GIT_AUTHOR_EMAIL=synth@synth.invalid",
		"GIT_COMMITTER_NAME=synth", "GIT_COMMITTER_EMAIL=synth@synth.invalid",
	)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

// Content returns n lines of filler text unique to seed, for realistic diffs.
func Content(seed string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "// %s line %d\n", seed, i)
	}
	return b.String()
}
