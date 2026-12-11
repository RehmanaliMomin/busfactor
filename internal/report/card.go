package report

import (
	"fmt"
	"math"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The shareable card is described once as a list of primitives and rendered
// to SVG or PNG, so both outputs share a layout. Text is measured with the Go
// fonts (BSD licensed, embedded), which keeps PNG rendering pure Go.

const (
	cardW = 1200
	cardH = 630
)

type cRect struct {
	X, Y, W, H, R float64
	Fill          string
}

type cText struct {
	X, Y   float64
	Size   float64
	Bold   bool
	Fill   string
	Anchor string // start | middle | end
	S      string
}

type card struct {
	BgFrom, BgTo string
	Items        []any
}

var (
	fontOnce sync.Once
	fReg     *opentype.Font
	fBold    *opentype.Font
	faceMu   sync.Mutex
	faces    = map[string]font.Face{}
)

func loadFonts() {
	fontOnce.Do(func() {
		var err error
		if fReg, err = opentype.Parse(goregular.TTF); err != nil {
			panic(err)
		}
		if fBold, err = opentype.Parse(gobold.TTF); err != nil {
			panic(err)
		}
	})
}

func face(size float64, bold bool) font.Face {
	loadFonts()
	key := fmt.Sprintf("%v/%v", size, bold)
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faces[key]; ok {
		return f
	}
	src := fReg
	if bold {
		src = fBold
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err)
	}
	faces[key] = f
	return f
}

func measure(s string, size float64, bold bool) float64 {
	w := font.MeasureString(face(size, bold), s)
	return float64(w) / 64
}

func fit(s string, size float64, bold bool, maxW float64) string {
	if measure(s, size, bold) <= maxW {
		return s
	}
	rs := []rune(s)
	for len(rs) > 1 {
		rs = rs[:len(rs)-1]
		if measure(string(rs)+"…", size, bold) <= maxW {
			return string(rs) + "…"
		}
	}
	return "…"
}

func wrapMeasured(s string, size float64, bold bool, maxW float64, maxLines int) []string {
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for i, w := range words {
		try := w
		if cur != "" {
			try = cur + " " + w
		}
		if cur != "" && measure(try, size, bold) > maxW {
			lines = append(lines, cur)
			cur = w
			if len(lines) == maxLines {
				rest := strings.Join(words[i:], " ")
				lines[maxLines-1] = fit(lines[maxLines-1]+" "+rest, size, bold, maxW)
				return lines
			}
			continue
		}
		cur = try
	}
	if cur != "" {
		lines = append(lines, fit(cur, size, bold, maxW))
	}
	return lines
}

func levelColor(bf int) string {
	switch Level(bf) {
	case "critical":
		return "#ff5c5c"
	case "warning":
		return "#ffb020"
	default:
		return "#3ddc84"
	}
}

const (
	cBus   = "#f5b301"
	cText1 = "#f8fafc"
	cText2 = "#94a3b8"
	cPanel = "#1e2440"
)

func buildCard(r *Report) card {
	c := card{BgFrom: "#0b1020", BgTo: "#1b1f3b"}
	add := func(it any) { c.Items = append(c.Items, it) }
	pad := 56.0
	// Header.
	add(cRect{X: pad, Y: 44, W: 150, H: 40, R: 8, Fill: cBus})
	add(cText{X: pad + 75, Y: 72, Size: 22, Bold: true, Fill: "#111827", Anchor: "middle", S: "busfactor"})
	add(cText{X: pad + 170, Y: 74, Size: 30, Bold: true, Fill: cText1, S: fit(r.Repo, 30, true, 560)})
	meta := "@ " + r.Head
	if !r.LatestCommit.IsZero() {
		meta += " · " + r.LatestCommit.Format("2006-01-02")
	}
	add(cText{X: cardW - pad, Y: 72, Size: 18, Fill: cText2, Anchor: "end", S: meta})

	// Big number panel.
	bf := r.Overall.BusFactor
	col := levelColor(bf)
	add(cRect{X: pad, Y: 120, W: 320, H: 360, R: 28, Fill: cPanel})
	add(cRect{X: pad + 110, Y: 140, W: 100, H: 6, R: 3, Fill: col})
	add(cText{X: pad + 160, Y: 192, Size: 24, Bold: true, Fill: cText2, Anchor: "middle", S: "BUS FACTOR"})
	num := fmt.Sprint(bf)
	add(cText{X: pad + 160, Y: 380, Size: 200, Bold: true, Fill: col, Anchor: "middle", S: num})
	add(cText{X: pad + 160, Y: 445, Size: 28, Bold: true, Fill: col, Anchor: "middle", S: strings.ToUpper(r.Overall.Level)})

	// Right column.
	x := pad + 320 + 48
	maxW := cardW - pad - x
	head := r.Headline
	if r.Serious || head == "" {
		head = SeriousSummary(r)
	}
	y := 160.0
	for _, ln := range wrapMeasured(head, 30, true, maxW, 3) {
		add(cText{X: x, Y: y, Size: 30, Bold: true, Fill: cText1, S: ln})
		y += 40
	}
	y += 26
	add(cText{X: x, Y: y, Size: 18, Bold: true, Fill: cText2, S: "TOP RISKS"})
	y += 12
	shown := 0
	for _, rk := range r.Risks {
		if shown == 3 {
			break
		}
		if rk.Kind == RiskShadowOwner || rk.Kind == RiskOwnerStamp {
			continue
		}
		shown++
		y += 42
		add(cRect{X: x, Y: y - 28, W: 8, H: 34, R: 4, Fill: riskColor(rk)})
		right := riskTag(rk)
		rw := measure(right, 20, false)
		add(cText{X: x + 22, Y: y, Size: 24, Bold: true, Fill: cText1, S: fit(rk.Path, 24, true, maxW-rw-46)})
		add(cText{X: cardW - pad, Y: y, Size: 20, Fill: cText2, Anchor: "end", S: right})
	}
	if shown == 0 {
		y += 42
		add(cText{X: x, Y: y, Size: 24, Bold: true, Fill: "#3ddc84", S: "No critical risks found."})
	}

	if len(r.Overall.KeyPeople) > 0 {
		label := "KEY PEOPLE  "
		lw := measure(label, 18, true)
		add(cText{X: x, Y: 470, Size: 18, Bold: true, Fill: cText2, S: label})
		add(cText{X: x + lw, Y: 470, Size: 22, Fill: cText1, S: fit(strings.Join(r.Overall.KeyPeople, ", "), 22, false, maxW-lw)})
	}

	// Footer.
	add(cRect{X: pad, Y: 528, W: cardW - 2*pad, H: 2, R: 1, Fill: "#2b3357"})
	stats := fmt.Sprintf("%s · %s · %s · %d departed", plural(r.Stats.Commits, "commit", "commits"),
		plural(r.Stats.Files, "file", "files"), plural(r.Stats.People, "person", "people"), r.Stats.Departed)
	add(cText{X: pad, Y: 580, Size: 22, Fill: cText2, S: stats})
	add(cText{X: cardW - pad, Y: 580, Size: 22, Bold: true, Fill: cBus, Anchor: "end", S: "github.com/RehmanaliMomin/busfactor"})
	return c
}

func riskColor(rk Risk) string {
	if rk.Kind == RiskConcentrated {
		return "#ffb020"
	}
	return "#ff5c5c"
}

func riskTag(rk Risk) string {
	pctS := fmt.Sprintf("%d%%", int(math.Round(rk.Share*100)))
	first := strings.Fields(rk.Person)
	who := rk.Person
	if len(first) > 0 {
		who = first[0]
	}
	switch rk.Kind {
	case RiskArchaeological:
		return fmt.Sprintf("bus factor 0 · %s left %dmo ago", who, rk.Months)
	case RiskOrphaned:
		return "bus factor 0 · no author"
	case RiskSingleOwner:
		return fmt.Sprintf("bus factor 1 · %s %s", who, pctS)
	case RiskConcentrated:
		return fmt.Sprintf("bus factor %d · %s %s", rk.BusFactor, who, pctS)
	case RiskOwnerDeparted:
		return "CODEOWNER " + rk.Owner + " left"
	case RiskOwnerGhost:
		return "CODEOWNER " + rk.Owner + " never seen"
	}
	return ""
}

// fixedPt converts pixels to 26.6 fixed point.
func fixedPt(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v * 64)) }
