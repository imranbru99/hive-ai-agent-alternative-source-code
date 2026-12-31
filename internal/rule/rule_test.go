package rule

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func facts(m map[string]string) Facts {
	kinds := map[string]Kind{"n": Number, "a": Number, "b": Number, "yes1": Bool, "d": Date, "e": Date, "t": Text, "gone": Text, "u": Text}
	return func(k string) (Value, bool) {
		s, ok := m[k]
		if !ok {
			return Value{}, false
		}
		v, err := Read(kinds[k], s)
		return v, err == nil
	}
}

func TestRules(t *testing.T) {
	f := facts(map[string]string{"n": "1250.00", "a": "0.1", "b": "0.2", "yes1": "yes", "d": "2027-03-28", "e": "2027-04-02", "t": "İstanbul Straße", "u": "PAY"})
	for src, want := range map[string]string{
		"a + b = 0.3": "yes", "n > 1000 and yes1": "yes", "not yes1": "no", "1/3*3 = 1": "yes",
		"round(2.345, 2)": "2.35", "round(-2.345, 2)": "-2.35", "round(0.5, 0)": "1", "n * 1.19": "1487.50",
		"days(d, e)": "5", "adddays(d, 5) = e": "yes", "days(date(\"2024-02-28\"), date(\"2024-03-01\"))": "2",
		`u = "pay"`: "yes", `u in ("send back", "pay")`: "yes", `contains(t, "straße")`: "yes", `starts(t, "İst")`: "yes",
		"missing(gone)": "yes", "not missing(n)": "yes", "min(3, 2, 5)": "2", "max(d, e) = e": "yes", "1 + 2 * 3": "7", "(1 + 2) * 3": "9", "-n < 0": "yes", "weekday(d)": "7",
	} {
		r, err := Parse(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if g := r.Eval(f).String(); g != want {
			t.Errorf("%s = %s, want %s", src, g, want)
		}
	}
}

// What cannot be evaluated is unknown and never true, also behind “or”, “not” and a comparison.
func TestUnknownIsNeverTrue(t *testing.T) {
	f := facts(map[string]string{"n": "1", "yes1": "yes", "t": "x"})
	for src, want := range map[string]string{
		"gone = gone": "unknown", "not (gone = \"a\")": "unknown", "gone != \"a\"": "unknown", "n / 0 = 1": "unknown", "n / 0 = n / 0": "unknown",
		"n = t": "unknown", "t > 1": "unknown", "n": "unknown", "t": "unknown",
		"yes1 or gone = \"a\"": "yes", "gone = \"a\" or yes1": "yes", "yes1 and gone = \"a\"": "unknown", "not yes1 and gone = \"a\"": "no", "gone = \"a\" and not yes1": "no", "not yes1 or gone = \"a\"": "unknown",
		"days(d, e) < 5": "unknown", "gone in (\"a\")": "unknown", "round(n, 99) = 1": "unknown",
	} {
		r, err := Parse(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		v := r.Test(f)
		g := "unknown"
		if v.Known() {
			g = v.String()
		} else if v.Text == "" {
			t.Errorf("%s: no reason", src)
		}
		if g != want {
			t.Errorf("%s = %s, want %s", src, g, want)
		}
	}
}

func TestReadIsStrict(t *testing.T) {
	for _, x := range []struct {
		k  Kind
		s  string
		ok bool
	}{{Number, "1250.00", true}, {Number, "1,250", false}, {Number, "1e9", false}, {Number, "0x10", false}, {Number, "1/3", false}, {Number, "NaN", false}, {Number, "-3.5", true}, {Number, "٣", false}, {Number, strings.Repeat("9", 400), false},
		{Date, "2027-02-29", false}, {Date, "2028-02-29", true}, {Date, "1.2.2027", false}, {Bool, "yes", true}, {Bool, "maybe", false}} {
		if v, err := Read(x.k, x.s); (err == nil && v.Known()) != x.ok {
			t.Errorf("%s %q: %v %v", x.k, x.s, v, err)
		}
	}
	if v, err := Read(Number, " "); err != nil || v.Known() {
		t.Error("an empty number has to be unknown")
	}
}

func TestShowHides(t *testing.T) {
	r, err := Parse(`(t = "a" or n > 5) and not missing(gone)`)
	if err != nil {
		t.Fatal(err)
	}
	s := r.Show(facts(map[string]string{"t": "secret", "n": "7"}), func(n string) bool { return n == "t" })
	if strings.Contains(s, "secret") || !strings.Contains(s, "[t]") || !strings.Contains(s, "7 > 5") {
		t.Error(s)
	}
}

func TestValuesSurviveStorage(t *testing.T) {
	for _, v := range []Value{Int(3), YesNo(false), Str("a\u202e"), DayOf(time.Date(2027, 3, 1, 23, 59, 0, 0, time.FixedZone("x", 50400))), Not("why")} {
		b, _ := json.Marshal(v)
		var w Value
		if err := json.Unmarshal(b, &w); err != nil || w.String() != v.String() || w.Known() != v.Known() {
			t.Errorf("%s: %v %v", b, w, err)
		}
	}
	if DayOf(time.Date(2027, 3, 1, 23, 59, 0, 0, time.FixedZone("x", 50400))).String() != "2027-03-01" {
		t.Error("the day changed its time zone")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{`a = 1`, `not (a or b) and c in (1, "x")`, `round(a / 3, 2) >= -1.50`, `((((`, `"`, "a = \"\u202e\"", "İ", "days(a,b)"} {
		f.Add(s)
	}
	env := facts(map[string]string{"a": "0.1", "b": "3", "n": "-2", "t": "İ", "d": "2027-01-01", "yes1": "no"})
	f.Fuzz(func(t *testing.T, s string) {
		began := time.Now()
		r, err := Parse(s)
		if err != nil {
			return
		}
		v := r.Test(env)
		if time.Since(began) > time.Second {
			t.Fatal("a rule took too long")
		}
		if v.True() && v.False() {
			t.Fatal("both")
		}
		_ = r.Show(env, nil)
		_ = r.Eval(func(string) (Value, bool) { return Value{}, false })
	})
}
