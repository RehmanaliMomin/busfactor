package gitlog

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/RehmanaliMomin/busfactor/internal/synth"
)

func TestParse(t *testing.T) {
	old := parseBufSize
	t.Cleanup(func() { parseBufSize = old })
	for _, size := range []int{1 << 20, 16, 17, 23} {
		parseBufSize = size
		testParse(t)
	}
}

func testParse(t *testing.T) {
	raw := "\x1eaaa\x1f100\x1fAlice A\x1falice@x.test\x00\n" +
		"3\t1\tsrc/a b.go\x00" +
		"-\t-\timg.png\x00" +
		"0\t0\t\x00old/name.go\x00new/name.go\x00" +
		"0\t0\t\x00a/very/long/old/path/name.go\x00b/very/long/new/path/name.go\x00" +
		"\x1ebbb\x1f90\x1fBob\x1fbob@x.test\x00\n" + // empty commit
		"\x1eccc\x1f80\x1fCarol\x1fcarol@x.test\x00\n" +
		"1\t0\tweird\tname\x00"
	var got []Commit
	err := Parse(strings.NewReader(raw), func(c *Commit) error {
		cp := *c
		cp.Files = append([]FileChange(nil), c.Files...)
		got = append(got, cp)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Commit{
		{Hash: "aaa", Time: 100, Name: "Alice A", Email: "alice@x.test", Files: []FileChange{
			{Path: "src/a b.go", Added: 3, Deleted: 1},
			{Path: "img.png", Added: -1, Deleted: -1},
			{Path: "new/name.go", OldPath: "old/name.go"},
			{Path: "b/very/long/new/path/name.go", OldPath: "a/very/long/old/path/name.go"},
		}},
		{Hash: "bbb", Time: 90, Name: "Bob", Email: "bob@x.test", Files: []FileChange{}},
		{Hash: "ccc", Time: 80, Name: "Carol", Email: "carol@x.test", Files: []FileChange{{Path: "weird\tname", Added: 1}}},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d commits", len(got))
	}
	for i := range want {
		if len(want[i].Files) == 0 && len(got[i].Files) == 0 {
			got[i].Files = want[i].Files
		}
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("commit %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestParseMalformed(t *testing.T) {
	if err := Parse(strings.NewReader("\x1eonly-hash\x00"), func(*Commit) error { return nil }); err == nil {
		t.Error("expected error for malformed header")
	}
}

func buildRepo(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	base := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	var cs []synth.Commit
	for i := 0; i < n; i++ {
		w := map[string]string{fmt.Sprintf("d%d/f%d.txt", i%7, i%13): fmt.Sprint("v", i)}
		c := synth.Commit{Name: fmt.Sprint("Dev ", i%5), Email: fmt.Sprintf("dev%d@x.test", i%5), When: base.Add(time.Duration(i) * time.Hour), Write: w}
		if i == n/2 {
			c.Rename = map[string]string{"d0/f0.txt": "moved/f0.txt"}
		}
		cs = append(cs, c)
	}
	if err := synth.Build(dir, cs); err != nil {
		t.Fatal(err)
	}
	return dir
}

func collect(t *testing.T, opts Options) []string {
	t.Helper()
	var out []string
	err := Stream(context.Background(), opts, func(c *Commit) error {
		var fs []string
		for _, f := range c.Files {
			fs = append(fs, f.OldPath+">"+f.Path)
		}
		out = append(out, fmt.Sprintf("%s %d %s %s %v", c.Hash, c.Time, c.Name, c.Email, fs))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestParallelMatchesSequential(t *testing.T) {
	dir := buildRepo(t, 300)
	oldT, oldC := parallelThreshold, chunkSize
	parallelThreshold, chunkSize = 10, 37
	defer func() { parallelThreshold, chunkSize = oldT, oldC }()
	for _, renames := range []bool{false, true} {
		seq := collect(t, Options{Dir: dir, Jobs: 1, Renames: renames})
		par := collect(t, Options{Dir: dir, Jobs: 4, Renames: renames})
		if len(seq) != 300 {
			t.Fatalf("sequential saw %d commits", len(seq))
		}
		if !reflect.DeepEqual(seq, par) {
			t.Errorf("renames=%v: parallel output differs from sequential", renames)
		}
	}
}

func TestInspectAndListFiles(t *testing.T) {
	dir := buildRepo(t, 20)
	info, err := Inspect(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if info.Bare || info.Shallow || len(info.Head) != 40 {
		t.Errorf("info = %+v", info)
	}
	files, err := ListFiles(context.Background(), dir, "HEAD")
	if err != nil || len(files) == 0 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	if b, _ := ReadFile(context.Background(), dir, "", "nope"); b != nil {
		t.Error("missing file should return nil")
	}
	if _, err := Inspect(context.Background(), t.TempDir(), ""); err == nil {
		t.Error("expected error outside a repository")
	}
}
