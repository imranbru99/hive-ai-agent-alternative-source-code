package rule

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// TestUnknownNeverDecides: when a rule answers although a fact is missing, no value of that fact may lead to the opposite.
func TestUnknownNeverDecides(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	pick := func(xs ...string) string { return xs[r.Intn(len(xs))] }
	var num, text, day, yes func(d int) string
	num = func(d int) string {
		if d == 0 {
			return pick("u", "u", "a", "0", "1", "2.50", "-3", "0.1")
		}
		switch r.Intn(7) {
		case 0:
			return "round(" + num(d-1) + ", " + pick("0", "2") + ")"
		case 1:
			return "abs(" + num(d-1) + ")"
		case 2:
			return pick("min", "max") + "(" + num(d-1) + ", " + num(d-1) + ")"
		case 3:
			return "length(" + text(d-1) + ")"
		case 4:
			return "days(" + day(d-1) + ", " + day(d-1) + ")"
		case 5:
			return "percent(" + num(d-1) + ", " + num(d-1) + ")"
		}
		return "(" + num(d-1) + pick(" + ", " - ", " * ", " / ") + num(d-1) + ")"
	}
	text = func(int) string { return pick("s", "s", `"pay"`, `""`, `"Send Back"`) }
	day = func(d int) string {
		if d > 0 && r.Intn(3) == 0 {
			return "adddays(" + day(d-1) + ", " + num(0) + ")"
		}
		return pick("w", "w", `date("2026-12-31")`, `date("2026-02-28")`)
	}
	yes = func(d int) string {
		if d > 0 {
			switch r.Intn(4) {
			case 0:
				return "(" + yes(d-1) + " and " + yes(d-1) + ")"
			case 1:
				return "(" + yes(d-1) + " or " + yes(d-1) + ")"
			case 2:
				return "not (" + yes(d-1) + ")"
			}
		}
		op := pick(" = ", " != ", " < ", " <= ", " > ", " >= ")
		switch r.Intn(6) {
		case 0:
			return text(d) + pick(" = ", " != ") + text(d)
		case 1:
			return day(d) + op + day(d)
		case 2:
			return pick("contains", "starts") + "(" + text(d) + ", " + text(d) + ")"
		case 3:
			return pick("b", "yes", "no")
		}
		return num(d) + op + num(d)
	}
	of := func(k Kind, s string) Value {
		v, err := Read(k, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	values := map[string][]Value{
		"u": {of(Number, "0"), of(Number, "1"), of(Number, "-3"), of(Number, "2.50"), of(Number, "1000000")},
		"s": {Str("pay"), Str("PAY"), Str(""), Str("send back"), Str("İx")},
		"w": {DayOf(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)), DayOf(time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC)), DayOf(time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC))},
		"b": {YesNo(true), YesNo(false)},
	}
	read, decided, bad := 0, 0, 0
	for range 60000 {
		src := yes(3)
		rule, err := Parse(src)
		if err != nil {
			if read == 0 {
				t.Logf("not read: %s: %v", src, err)
			}
			continue
		}
		read++
		for _, gone := range []string{"u", "s", "w", "b"} {
			for _, how := range []bool{true, false} { // not there at all, or there and unknown
				facts := map[string]Value{"a": of(Number, "2")}
				for k, vs := range values {
					facts[k] = vs[r.Intn(len(vs))]
				}
				delete(facts, gone)
				if how {
					facts[gone] = Not("not known yet")
				}
				look := func(n string) (Value, bool) { v, ok := facts[n]; return v, ok }
				got := rule.Test(look)
				if !got.Known() {
					continue
				}
				decided++
				for _, v := range values[gone] {
					facts[gone] = v
					if x := rule.Test(look); x.Known() && x.Yes != got.Yes {
						if bad++; bad < 6 {
							t.Errorf("%s: %v without %s, %v with %s", src, got.Yes, gone, x.Yes, fmt.Sprint(v.String()))
						}
					}
				}
			}
		}
	}
	t.Logf("%d rules, %d answers without a fact, %d contradictions", read, decided, bad)
	if read < 30000 || decided < 10000 {
		t.Fatal("too few rules were tried")
	}
}
