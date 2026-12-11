package report

import (
	"bytes"
	"encoding/xml"
	"image/png"
	"strings"
	"testing"
	"time"
)

func tricky() *Report {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &Report{
		Repo: `<script>&"evil"`, Head: "abc1234", AsOf: now, LatestCommit: now,
		Overall:  Summary{BusFactor: 1, Level: "critical", KeyPeople: []string{"Zoë <O'Brien>"}},
		Headline: `If Zoë wins the lottery, nobody can <deploy> & "ship".`,
		Risks: []Risk{{Kind: RiskSingleOwner, Path: "a/<b>/", Files: 3, BusFactor: 1, Person: "Zoë <O'Brien>", Share: 1,
			Roast: "x & y"}},
		People: []PersonRow{{Name: "Zoë <O'Brien>", Commits: 3, FilesAuthored: 3, Share: 1, LastCommit: now.AddDate(0, -2, 0)}},
		Directories: []Dir{{Path: "a/<b>/", Files: 3, BusFactor: 1, TopOwner: "Zoë <O'Brien>", TopShare: 1,
			KeyPeople: []string{"Zoë <O'Brien>"}}},
		Settings: Settings{DepartedMonths: 6},
	}
}

func TestSVGEscapes(t *testing.T) {
	s := SVG(tricky())
	if strings.Contains(s, "<script>") || strings.Contains(s, "<deploy>") {
		t.Error("unescaped text in SVG")
	}
	dec := xml.NewDecoder(strings.NewReader(s))
	for {
		_, err := dec.Token()
		if err != nil {
			if err.Error() != "EOF" {
				t.Fatalf("invalid XML: %v", err)
			}
			break
		}
	}
}

func TestHTMLEscapes(t *testing.T) {
	var b bytes.Buffer
	if err := WriteHTML(&b, tricky()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "<script>&") || strings.Contains(b.String(), "<deploy>") {
		t.Error("unescaped text in HTML")
	}
}

func TestPNG(t *testing.T) {
	var b bytes.Buffer
	if err := WritePNG(&b, tricky()); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(&b)
	if err != nil || img.Bounds().Dx() != cardW {
		t.Fatalf("png: %v", err)
	}
}

func TestTerminal(t *testing.T) {
	var plain, color bytes.Buffer
	r := tricky()
	if err := WriteTerminal(&plain, r, TermOptions{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "\x1b[") {
		t.Error("ANSI codes with color off")
	}
	if !strings.Contains(plain.String(), "x & y") || !strings.Contains(plain.String(), "2 months ago") {
		t.Errorf("terminal:\n%s", plain.String())
	}
	_ = WriteTerminal(&color, r, TermOptions{Color: true})
	if !strings.Contains(color.String(), "\x1b[") {
		t.Error("no ANSI codes with color on")
	}
	r.Serious = true
	plain.Reset()
	_ = WriteTerminal(&plain, r, TermOptions{})
	if strings.Contains(plain.String(), "lottery") || strings.Contains(plain.String(), "x & y") {
		t.Error("serious mode shows roasts")
	}
}

func TestHelpers(t *testing.T) {
	if thousands(1234567) != "1,234,567" || thousands(12) != "12" {
		t.Error("thousands")
	}
	if trunc("abcdefghij", 5) != "ab…ij" || trunc("abc", 5) != "abc" {
		t.Errorf("trunc = %q", trunc("abcdefghij", 5))
	}
	for bf, want := range map[int]string{0: "critical", 1: "critical", 2: "warning", 3: "ok", 5: "healthy"} {
		if Level(bf) != want {
			t.Errorf("Level(%d) = %s", bf, Level(bf))
		}
	}
	ref := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := ago(ref, ref.AddDate(-2, 0, 0)); got != "2.0 years ago" {
		t.Errorf("ago = %q", got)
	}
	lines := wrapMeasured("one two three four five six seven eight nine ten eleven twelve", 30, true, 200, 2)
	if len(lines) != 2 || !strings.HasSuffix(lines[1], "…") {
		t.Errorf("wrap = %q", lines)
	}
}
