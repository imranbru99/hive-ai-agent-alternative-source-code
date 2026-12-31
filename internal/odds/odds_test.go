package odds

import (
	"math"
	"testing"
)

func TestRange(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.0006 }
	if l, h := Range(8, 10); !near(l, 0.4902) || !near(h, 0.9433) { // published value for Wilson without correction
		t.Error(l, h)
	}
	if l, h := Range(0, 0); l != 0 || h != 1 {
		t.Error(l, h)
	}
	if l, h := Range(10, 10); h != 1 || l > 0.73 || l < 0.71 {
		t.Error(l, h)
	}
	// Newcombe 1998, example (a): 56/70 against 48/80, 0.0524 to 0.3339
	if r := Compare(48, 80, 56, 70); !near(r.Low, 0.0524) || !near(r.High, 0.3339) || r.Say != "better" {
		t.Errorf("%+v", r)
	}
}

func TestNoWinnerWithFewCases(t *testing.T) {
	for _, x := range [][4]int64{{0, 19, 19, 19}, {0, 1000, 19, 19}, {0, 0, 5, 5}, {0, 0, 0, 0}, {3, 3, 0, 0}} {
		if r := Compare(x[0], x[1], x[2], x[3]); r.Say != "few" {
			t.Errorf("%v: %+v", x, r)
		}
	}
	for x, want := range map[[4]int64]string{{15, 20, 18, 20}: "open", {18, 20, 2, 20}: "worse", {2, 20, 18, 20}: "better", {20, 20, 20, 20}: "open"} {
		if r := Compare(x[0], x[1], x[2], x[3]); r.Say != want || r.Low > r.Diff || r.High < r.Diff {
			t.Errorf("%v: %+v", x, r)
		}
	}
}
