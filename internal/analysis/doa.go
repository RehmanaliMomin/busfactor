package analysis

import "math"

// Degree-of-Authorship model (Fritz et al., TOSEM 2014), as used by the
// truck-factor algorithm of Avelino et al. (ICPC 2016):
//
//	DOA(d, f) = 3.293 + 1.098·FA + 0.164·DL − 0.321·ln(1 + AC)
//
//	FA: 1 if d created f, else 0
//	DL: number of changes d made to f
//	AC: number of changes other developers made to f
//
// A developer is an *author* of f when their DOA, normalised by the highest DOA
// on f, exceeds 0.75 and the absolute DOA is at least 3.293.
//
// busfactor optionally applies exponential recency decay to DL and AC (each
// change weighs 0.5^(age/half-life)), so knowledge fades when people stop
// touching code. With half-life = 0 the model is exactly the published one.
const (
	doaBase      = 3.293
	doaFA        = 1.098
	doaDL        = 0.164
	doaAC        = 0.321
	normThresh   = 0.75
	absThreshold = 3.293
)

// DOA computes the degree of authorship.
func DOA(firstAuthor bool, dl, ac float64) float64 {
	fa := 0.0
	if firstAuthor {
		fa = 1
	}
	return doaBase + doaFA*fa + doaDL*dl - doaAC*math.Log1p(ac)
}

// IsAuthor applies the Avelino et al. thresholds.
func IsAuthor(doa, maxDOA float64) bool {
	if maxDOA <= 0 {
		return false
	}
	return doa/maxDOA > normThresh && doa >= absThreshold
}
