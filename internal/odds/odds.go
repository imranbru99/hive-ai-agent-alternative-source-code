// Package odds compares two versions by how often they reached their goal, and says when the numbers are too small.
package odds

import "math"

// Least is the number of ended cases each side needs before anything is said.
const Least = 20

const z = 1.959964 // 95 percent

// Range is the 95 percent range of a rate after Wilson. Without cases it is everything from 0 to 1.
func Range(hit, all int64) (low, high float64) {
	if all <= 0 {
		return 0, 1
	}
	n, p := float64(all), float64(hit)/float64(all)
	mid, half := p+z*z/(2*n), z*math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
	low, high = max(0, (mid-half)/(1+z*z/n)), min(1, (mid+half)/(1+z*z/n))
	if hit == all { // without the last digits that a computer loses
		high = 1
	}
	return low, high
}

// Result of a comparison. The difference is new minus old.
type Result struct {
	OldHit, OldAll, NewHit, NewAll int64
	Diff, Low, High                float64
	Say                            string // few, open, better, worse
}

// Compare looks at the difference with the method of Newcombe.
func Compare(oldHit, oldAll, newHit, newAll int64) Result {
	r := Result{OldHit: oldHit, OldAll: oldAll, NewHit: newHit, NewAll: newAll, Low: -1, High: 1, Say: "few"}
	if oldAll == 0 || newAll == 0 {
		return r
	}
	p1, p2 := float64(oldHit)/float64(oldAll), float64(newHit)/float64(newAll)
	l1, u1 := Range(oldHit, oldAll)
	l2, u2 := Range(newHit, newAll)
	r.Diff = p2 - p1
	r.Low = r.Diff - math.Sqrt((p2-l2)*(p2-l2)+(u1-p1)*(u1-p1))
	r.High = r.Diff + math.Sqrt((u2-p2)*(u2-p2)+(p1-l1)*(p1-l1))
	switch {
	case oldAll < Least || newAll < Least:
	case r.Low > 0:
		r.Say = "better"
	case r.High < 0:
		r.Say = "worse"
	default:
		r.Say = "open"
	}
	return r
}
