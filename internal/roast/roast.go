package roast

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"

	"github.com/RehmanaliMomin/busfactor/internal/report"
)

// picker chooses templates deterministically from a seed without repeating
// a template within one report.
type picker struct {
	seed string
	used map[string]bool
}

func (p *picker) pick(category string, key string, opts []string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(p.seed + "\x00" + category + "\x00" + key))
	start := int(h.Sum64() % uint64(len(opts)))
	for i := 0; i < len(opts); i++ {
		t := opts[(start+i)%len(opts)]
		if !p.used[t] {
			p.used[t] = true
			return t
		}
	}
	return opts[start]
}

// Namer shortens full names to first names when that is unambiguous.
type Namer struct{ first map[string]int }

// NewNamer indexes the report's people.
func NewNamer(r *report.Report) Namer {
	n := Namer{first: map[string]int{}}
	for _, p := range r.People {
		n.first[firstName(p.Name)]++
	}
	return n
}

// Short returns the friendly form of a name.
func (n Namer) Short(full string) string {
	f := firstName(full)
	if f != "" && n.first[f] == 1 && len(f) > 1 {
		return f
	}
	return full
}

func firstName(s string) string {
	fs := strings.Fields(s)
	if len(fs) < 2 {
		return s
	}
	return fs[0]
}

// Action returns what stops working if a directory's owner disappears.
func Action(dir string) string {
	d := strings.TrimSuffix(dir, "/")
	parts := strings.Split(d, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if a, ok := actions[strings.ToLower(parts[i])]; ok {
			return a
		}
	}
	return "touch " + d + "/"
}

func fill(t string, vars map[string]string) string {
	for k, v := range vars {
		t = strings.ReplaceAll(t, "{"+k+"}", v)
	}
	return t
}

func joinNames(ns []string) string {
	switch len(ns) {
	case 0:
		return "nobody in particular"
	case 1:
		return ns[0]
	case 2:
		return ns[0] + " and " + ns[1]
	}
	if len(ns) > 4 {
		ns = ns[:4]
		return strings.Join(ns, ", ") + " and friends"
	}
	return strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}

// Apply fills r.Headline and every risk's Roast from built-in templates.
// Existing non-empty roasts (e.g. from an AI provider) are kept.
func Apply(r *report.Report, seed string) {
	if seed == "" {
		seed = r.Repo
	}
	pk := &picker{seed: seed, used: map[string]bool{}}
	nm := NewNamer(r)
	short := func(ns []string) []string {
		out := make([]string, len(ns))
		for i, n := range ns {
			out[i] = nm.Short(n)
		}
		return out
	}
	if r.Headline == "" {
		r.Headline = Headline(r, pk, short)
	}
	for i := range r.Risks {
		if r.Risks[i].Roast == "" {
			r.Risks[i].Roast = riskLine(r.Risks[i], pk, nm)
		}
	}
	if r.Spotlight == "" {
		r.Spotlight = PersonLine(r, seed)
	}
}

// Headline produces the top-of-report line.
func Headline(r *report.Report, pk *picker, short func([]string) []string) string {
	if pk == nil {
		pk = &picker{seed: r.Repo, used: map[string]bool{}}
	}
	if short == nil {
		nm := NewNamer(r)
		short = func(ns []string) []string {
			out := make([]string, len(ns))
			for i, n := range ns {
				out[i] = nm.Short(n)
			}
			return out
		}
	}
	o := r.Overall
	keys := short(o.KeyPeople)
	vars := map[string]string{
		"n": fmt.Sprint(o.BusFactor), "names": joinNames(keys), "months": fmt.Sprint(r.DormantMonth),
	}
	if len(keys) > 0 {
		vars["name"] = keys[0]
	}
	var cat string
	switch {
	case r.DormantMonth > 0:
		cat = "dormant"
	case o.BusFactor == 0:
		cat = "zero"
	case o.BusFactor == 1:
		cat = "one"
	case o.BusFactor == 2:
		cat = "two"
	case o.BusFactor <= 4:
		cat = "few"
	default:
		cat = "many"
	}
	return fill(pk.pick("headline", cat, headlines[cat]), vars)
}

func riskLine(rk report.Risk, pk *picker, nm Namer) string {
	dir := strings.TrimSuffix(rk.Path, "/")
	vars := map[string]string{
		"dir": dir, "name": nm.Short(rk.Person), "action": Action(rk.Path),
		"pct": fmt.Sprint(int(math.Round(rk.Share * 100))), "months": fmt.Sprint(rk.Months),
		"files": fmt.Sprint(rk.Files), "n": fmt.Sprint(rk.BusFactor), "owner": rk.Owner, "pattern": rk.Path,
	}
	var set []string
	switch rk.Kind {
	case report.RiskArchaeological:
		set = archaeological
	case report.RiskOrphaned:
		set = orphaned
	case report.RiskSingleOwner:
		set = singleOwner
		if !strings.HasPrefix(Action(rk.Path), "touch ") {
			// Prefer the lottery line when we know what breaks, once.
			if !pk.used[singleOwner[0]] {
				pk.used[singleOwner[0]] = true
				return fill(singleOwner[0], vars)
			}
		}
	case report.RiskConcentrated:
		set = concentrated
	case report.RiskOwnerDeparted:
		set = ownerDeparted
	case report.RiskOwnerGhost:
		set = ownerGhost
	case report.RiskOwnerStamp:
		set = ownerStamp
	case report.RiskShadowOwner:
		set = shadowOwner
	default:
		return ""
	}
	return fill(pk.pick(rk.Kind, rk.Path+rk.Person+rk.Owner, set), vars)
}

// PersonLine returns a roast for someone who is the sole key person in many
// directories, or "".
func PersonLine(r *report.Report, seed string) string {
	nm := NewNamer(r)
	for _, p := range r.People {
		if len(p.SoleKeyFor) >= 3 && !p.Departed {
			pk := &picker{seed: seed, used: map[string]bool{}}
			return fill(pk.pick("person", p.Name, soleKeyPerson), map[string]string{
				"name": nm.Short(p.Name), "count": fmt.Sprint(len(p.SoleKeyFor)),
			})
		}
	}
	return ""
}
