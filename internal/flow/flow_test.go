package flow

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

var on = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func terms(t *testing.T, conds ...Condition) Terms {
	x := Terms{Fields: []Field{{Name: "amount", Kind: rule.Number, Need: true}, {Name: "num", Kind: rule.Text}, {Name: "iban", Kind: rule.Text, Secret: true}}, Conditions: conds}
	if err := x.Tidy(); err != nil {
		t.Fatal(err)
	}
	return x
}

func nothing(Step, string) map[string]string { return nil }

func TestJudge(t *testing.T) {
	x := terms(t, Condition{Text: "small", Rule: "amount < 10"}, Condition{Text: "never", Rule: `iban = "bad"`, Never: true}, Condition{Text: "nice"})
	w := Way{{Key: "p", Name: "P", Kind: Person, Ask: "?", Who: "editor", Answers: []Field{{Name: "note", Kind: rule.Text}}}}
	if err := w.Tidy(x); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ amount, iban, nice, want string }{
		{"5", "good", "yes", Reached}, {"50", "good", "yes", Missed}, {"5", "bad", "yes", Missed}, {"5", "", "yes", Unknown}, {"5", "good", "", Unknown}, {"50", "", "", Missed}, {"5", "good", "no", Missed},
	} {
		st := Begin(w, map[string]rule.Value{"amount": val(rule.Number, c.amount), "iban": val(rule.Text, c.iban)}, on)
		if c.nice != "" {
			st.Judged[x.Conditions[2].Key] = val(rule.Bool, c.nice)
		}
		vs, res := Judge(x, w, &st, on)
		if res != c.want {
			t.Errorf("%+v: %s %+v", c, res, vs)
		}
		if b, _ := json.Marshal(vs); strings.Contains(string(b), `\"bad\"`) && strings.Contains(string(b), `"proof":"\"bad`) {
			t.Error("the proof shows a secret value")
		}
	}
}

func val(k rule.Kind, s string) rule.Value { v, _ := rule.Read(k, s); return v }

func TestCirclesEnd(t *testing.T) {
	x := terms(t, Condition{Text: "c", Rule: "amount = 1"})
	w := Way{{Key: "a", Name: "Round", Kind: Calc, Rule: "amount + 1", Set: "x", Next: "a"}}
	p := Play(x, w, Example{In: map[string]rule.Value{"amount": rule.Int(1)}, Day: "2027-03-01", Want: Reached}, nothing)
	if p.State.Visits["a"] != 3 || p.State.Stop == "" {
		t.Errorf("%+v", p.State)
	}
	long := Way{}
	for i := range 40 {
		k := "s" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		long = append(long, Step{Key: k, Name: k, Kind: Calc, Rule: "1", Set: "x", Most: 20})
	}
	for i := range long {
		long[i].Next = long[(i+1)%40].Key
	}
	p = Play(x, long, Example{In: map[string]rule.Value{"amount": rule.Int(1)}, Day: "2027-03-01"}, nothing)
	if len(p.State.Path) != MostSteps {
		t.Error(len(p.State.Path))
	}
}

func TestBlame(t *testing.T) {
	x := terms(t, Condition{Key: "k", Text: "fits", Rule: `choice = "back" or amount = ordered`})
	w := Way{{Key: "find", Name: "Find", Kind: Lookup, Register: 1, By: "num", Take: []Pair{{Column: "ordered", Fact: "ordered", Kind: rule.Number}}, Next: "ask"}, {Key: "ask", Name: "Ask", Kind: Person, Ask: "?", Who: "editor", Answers: []Field{{Name: "choice", Kind: rule.Text}}, Next: "day"}, {Key: "day", Name: "Day", Kind: Calc, Rule: "today", Set: "at"}}
	if err := w.Tidy(x); err != nil {
		t.Fatal(err)
	}
	ex := Example{In: map[string]rule.Value{"amount": rule.Int(5), "num": rule.Str("1")}, Day: "2027-03-01", Answers: map[string][]map[string]string{"ask": {{"choice": "pay"}}}, Found: map[string][]map[string]string{"find": {{"ordered": "6"}}}, Want: Missed}
	if p := Play(x, w, ex, nothing); !p.Pass || p.Broke != "k" || p.At != "ask" {
		t.Errorf("wrong decision: %+v", p)
	}
	ex.Found, ex.Want = map[string][]map[string]string{"find": {nil}}, Unknown
	if p := Play(x, w, ex, nothing); !p.Pass || p.At != "find" {
		t.Errorf("missing fact: %+v", p)
	}
	better, say, err := Propose(x, w, "k")
	if err != nil || say == "" {
		t.Fatal(err)
	}
	if err := better.Tidy(x); err != nil {
		t.Fatal(err)
	}
	if w[2].Next != "" {
		t.Error("the proposal changed the version it came from")
	}
	ex.Found, ex.Want = map[string][]map[string]string{"find": {{"ordered": "6"}}}, Reached
	if p := Play(x, better, ex, nothing); p.Pass || !strings.Contains(p.Say, "no answer") {
		t.Errorf("%+v", p)
	}
	ex.Answers["put_right_1"] = []map[string]string{{"choice": "back"}}
	if p := Play(x, better, ex, nothing); !p.Pass {
		t.Errorf("%+v", p)
	}
	if d := Differences(w, better, func(string, int64) string { return "x" }); len(d) != 3 {
		t.Error(d)
	}
	if d := Differences(w, w, func(string, int64) string { return "x" }); len(d) != 0 {
		t.Error(d)
	}
}

func TestForbidden(t *testing.T) {
	x := terms(t, Condition{Text: "a", Rule: "amount > 0"}, Condition{Text: "n", Rule: `iban = "bad"`, Never: true})
	w := Way{{Key: "s", Name: "S", Kind: Send, Receiver: 1, Give: []string{"amount"}}}
	for iban, want := range map[string]bool{"bad": true, "": true, "good": false} {
		st := Begin(w, map[string]rule.Value{"iban": val(rule.Text, iban)}, on)
		if _, say, bad := Forbidden(x, w, &st, on); bad != want || strings.Contains(say, "iban") {
			t.Error(iban, say, bad)
		}
	}
}

func TestSecretsStayAwayFromModels(t *testing.T) {
	x := terms(t, Condition{Text: "a", Rule: "amount > 0"})
	m := Step{Key: "m", Name: "M", Kind: Model, Ask: "?", Engine: 1, Over: "stop", Give: []string{"copy2"}, Answers: []Field{{Name: "r", Kind: rule.Text}}}
	w := Way{{Key: "a", Name: "A", Kind: Calc, Rule: "iban", Set: "copy1", Next: "b"}, {Key: "b", Name: "B", Kind: Calc, Rule: "copy1", Set: "copy2", Next: "m"}, m}
	if err := w.Tidy(x); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("a copy of a secret reached a model: %v", err)
	}
	w[0].Rule = "num"
	if err := w.Tidy(x); err != nil {
		t.Error(err)
	}
}

func TestCloak(t *testing.T) {
	c, d := NewCloak(), NewCloak()
	a := "DE89 3704 0044 0532 0130 00"
	if g := c.Cover(a); g == a || len(g) != len(a) || g != c.Cover(a) || g != c.Cover(strings.ToLower(a)) || g == d.Cover(a) || g == c.Cover("DE89 3704 0044 0532 0130 01") {
		t.Error(g)
	}
	m := c.Mask("Write to noor.haddad@aster.example or +49 170 1234567, invoice TT-3107 of 2027-03-01")
	if strings.Contains(m, "noor") || strings.Contains(m, "1234567") || !strings.Contains(m, "TT-3107") {
		t.Error(m)
	}
	if c.Mask("call 0301234567") == c.Mask("call 0301234568") || c.Mask("call 0301234567") != c.Mask("call 0301234567") {
		t.Error("different numbers must stay different, equal ones equal")
	}
	for _, s := range []string{"İĞŞ 12", "אבג 123", "\u202e", "ﬀ", strings.Repeat("x1", 200)} {
		if len([]rune(c.Cover(s))) != len([]rune(s)) {
			t.Errorf("%q", s)
		}
	}
	if _, ok := c.Value(rule.Int(5), true); ok {
		t.Error("a secret number was kept")
	}
}

func TestDraw(t *testing.T) {
	x := terms(t, Condition{Text: "a", Rule: `decision in ("pay", "back")`}, Condition{Text: "b", Rule: "amount <= ordered"}, Condition{Text: "c", Rule: "days(sent_on, today) < 3"}, Condition{Text: "d"})
	w := Draw(x, []Register{{ID: 4, Name: "Orders", Key: "num", Columns: []Column{{Name: "num", Kind: rule.Text}, {Name: "ordered", Kind: rule.Number}}}, {ID: 5, Name: "Other", Key: "zzz", Columns: []Column{{Name: "decision"}}}})
	if err := w.Tidy(x); err != nil || len(w) != 2 || w[0].Kind != Lookup || w[1].Answers[0].Kind != rule.Text || len(w[1].Answers[0].Choices) != 2 || w[1].Answers[1].Kind != rule.Date {
		t.Errorf("%v %+v", err, w)
	}
	if w := Draw(terms(t, Condition{Text: "only a person"}), nil); w.Tidy(terms(t, Condition{Text: "only a person"})) != nil {
		t.Error("a way without facts")
	}
}

func TestTidyRefuses(t *testing.T) {
	for _, x := range []Terms{
		{}, {Fields: []Field{{Name: "a", Kind: rule.Text}}}, {Fields: []Field{{Name: "Ä", Kind: rule.Text}}, Conditions: []Condition{{Text: "x"}}}, {Fields: []Field{{Name: "today", Kind: rule.Date}}, Conditions: []Condition{{Text: "x"}}},
		{Fields: []Field{{Name: "a", Kind: "code"}}, Conditions: []Condition{{Text: "x"}}}, {Fields: []Field{{Name: "a", Kind: rule.Text}}, Conditions: []Condition{{Text: "x", Rule: "a ="}}},
		{Fields: []Field{{Name: "a", Kind: rule.Text}}, Conditions: []Condition{{Text: "x", Never: true}}}, {Fields: []Field{{Name: "a", Kind: rule.Text}}, Conditions: []Condition{{Text: "x", Rule: "a = \"1\"", Never: true}}},
		{Fields: []Field{{Name: "a", Kind: rule.Text}}, Conditions: []Condition{{Text: "x"}}, Zone: "Mars/Base"}, {Fields: []Field{{Name: "a", Kind: rule.Text}}, Conditions: []Condition{{Text: "x"}}, Zone: "../../etc/passwd"}, {Fields: []Field{{Name: "a", Kind: rule.Text}}, Conditions: []Condition{{Text: "x"}}, CaseCost: -1},
	} {
		if err := x.Tidy(); err == nil {
			t.Errorf("%+v was accepted", x)
		}
	}
	x := terms(t, Condition{Text: "a", Rule: "amount > 0"})
	for _, w := range []Way{{}, {{Key: "a", Name: "A", Kind: Calc, Rule: "gone", Set: "x"}}, {{Key: "a", Name: "A", Kind: Calc, Rule: "1", Set: "today"}}, {{Key: "a", Name: "A", Kind: Calc, Rule: "1", Set: "x", Next: "zz"}}, {{Key: "a", Name: "A", Kind: Calc, Rule: "1", Set: "x"}, {Key: "b", Name: "B", Kind: Calc, Rule: "1", Set: "y"}}, {{Key: "a", Name: "A", Kind: "shell"}}, {{Key: "a", Name: "A", Kind: Person, Ask: "?", Who: "viewer", Answers: []Field{{Name: "b", Kind: rule.Text}}}}} {
		if err := w.Tidy(x); err == nil {
			t.Errorf("%+v was accepted", w)
		}
	}
}
