package report

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/font"
)

func xmlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			if r < 0x20 && r != '\t' && r != '\n' {
				continue // not allowed in XML 1.0
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SVG renders the shareable card as a standalone SVG document.
func SVG(r *Report) string {
	c := buildCard(r)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-label="%s">`,
		cardW, cardH, cardW, cardH, xmlEscape(fmt.Sprintf("busfactor report for %s: bus factor %d", r.Repo, r.Overall.BusFactor)))
	b.WriteString("\n<defs><linearGradient id=\"bg\" x1=\"0\" y1=\"0\" x2=\"1\" y2=\"1\">")
	fmt.Fprintf(&b, `<stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient></defs>`, c.BgFrom, c.BgTo)
	fmt.Fprintf(&b, "\n<rect width=\"%d\" height=\"%d\" rx=\"24\" fill=\"url(#bg)\"/>\n", cardW, cardH)
	b.WriteString(`<g font-family="'Go', 'Inter', 'Segoe UI', 'Helvetica Neue', Helvetica, Arial, sans-serif">` + "\n")
	for _, it := range c.Items {
		switch v := it.(type) {
		case cRect:
			fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="%s"/>`+"\n",
				num(v.X), num(v.Y), num(v.W), num(v.H), num(v.R), v.Fill)
		case cText:
			anchor := ""
			if v.Anchor != "" && v.Anchor != "start" {
				anchor = ` text-anchor="` + v.Anchor + `"`
			}
			weight := ""
			if v.Bold {
				weight = ` font-weight="700"`
			}
			fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="%s"%s fill="%s"%s>%s</text>`+"\n",
				num(v.X), num(v.Y), num(v.Size), weight, v.Fill, anchor, xmlEscape(v.S))
		}
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// WritePNG renders the shareable card as PNG (pure Go, no cgo).
func WritePNG(w io.Writer, r *Report) error {
	c := buildCard(r)
	img := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
	from, to := hexColor(c.BgFrom), hexColor(c.BgTo)
	for y := 0; y < cardH; y++ {
		for x := 0; x < cardW; x++ {
			t := (float64(x)/cardW + float64(y)/cardH) / 2
			img.SetRGBA(x, y, lerp(from, to, t))
		}
	}
	for _, it := range c.Items {
		switch v := it.(type) {
		case cRect:
			fillRoundRect(img, v.X, v.Y, v.W, v.H, v.R, hexColor(v.Fill))
		case cText:
			f := face(v.Size, v.Bold)
			x := v.X
			wdt := measure(v.S, v.Size, v.Bold)
			switch v.Anchor {
			case "middle":
				x -= wdt / 2
			case "end":
				x -= wdt
			}
			d := &font.Drawer{Dst: img, Src: image.NewUniform(hexColor(v.Fill)), Face: f}
			d.Dot.X, d.Dot.Y = fixedPt(x), fixedPt(v.Y)
			d.DrawString(v.S)
		}
	}
	return png.Encode(w, img)
}

func hexColor(s string) color.RGBA {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return color.RGBA{A: 255}
	}
	v, _ := strconv.ParseUint(s, 16, 32)
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}

// fillRoundRect draws an anti-aliased rounded rectangle.
func fillRoundRect(img *image.RGBA, x, y, w, h, r float64, c color.RGBA) {
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	x1, y1 := int(math.Ceil(x+w)), int(math.Ceil(y+h))
	r = math.Min(r, math.Min(w, h)/2)
	for py := max(y0, 0); py < min(y1, cardH); py++ {
		for px := max(x0, 0); px < min(x1, cardW); px++ {
			cx, cy := float64(px)+0.5, float64(py)+0.5
			// distance outside the rounded rect (negative inside)
			qx := math.Abs(cx-(x+w/2)) - (w/2 - r)
			qy := math.Abs(cy-(y+h/2)) - (h/2 - r)
			d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
			a := math.Max(0, math.Min(1, 0.5-d))
			if a <= 0 {
				continue
			}
			bg := img.RGBAAt(px, py)
			img.SetRGBA(px, py, color.RGBA{
				R: uint8(float64(c.R)*a + float64(bg.R)*(1-a)),
				G: uint8(float64(c.G)*a + float64(bg.G)*(1-a)),
				B: uint8(float64(c.B)*a + float64(bg.B)*(1-a)),
				A: 255,
			})
		}
	}
}
