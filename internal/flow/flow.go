// Package flow holds the way from the input of a case to its end: what has to be true at the end,
// the steps that lead there, and how a finished case is judged.
package flow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

// Field is a typed fact that somebody or something has to supply.
type Field struct {
	Name    string    `json:"name"`
	Label   string    `json:"label"`
	Kind    rule.Kind `json:"kind"`
	Choices []string  `json:"choices,omitempty"`
	Need    bool      `json:"need,omitempty"`   // a case cannot begin without it
	Secret  bool      `json:"secret,omitempty"` // shown to managers only, never sent to a model
}

// Read turns a sent text into a value of the field.
func (f Field) Read(s string) (rule.Value, error) {
	v, err := rule.Read(f.Kind, s)
	if err != nil {
		return v, fmt.Errorf("%s: %w", f.Title(), err)
	}
	if v.Known() && len(f.Choices) > 0 {
		for _, c := range f.Choices {
			if rule.Same(c, v.Text) {
				return rule.Str(c), nil
			}
		}
		return v, fmt.Errorf("%s: choose one of %s", f.Title(), strings.Join(f.Choices, ", "))
	}
	if len(v.Text) > 20000 {
		return v, fmt.Errorf("%s: at most 20,000 signs fit", f.Title())
	}
	return v, nil
}

// Title is the label, or the name if there is none.
func (f Field) Title() string {
	if f.Label != "" {
		return f.Label
	}
	return strings.ReplaceAll(f.Name, "_", " ")
}

// Condition is something that has to be true at the end, or must never be true.
type Condition struct {
	Key   string `json:"key"`
	Text  string `json:"text"`
	Rule  string `json:"rule,omitempty"` // empty: a person answers
	Never bool   `json:"never,omitempty"`
}

// Terms describe the outcome.
type Terms struct {
	Fields     []Field     `json:"fields"`
	Conditions []Condition `json:"conditions"`
	Judge      string      `json:"judge"`      // who answers the conditions that need a person
	CaseCost   int64       `json:"case_cost"`  // most a case may spend on models, in millionths of a dollar, 0: nothing
	MonthCost  int64       `json:"month_cost"` // the same for all cases of a month
	AnswerCost int64       `json:"answer_cost"`
	Alarm      int64       `json:"alarm"` // percent of the last 20 cases that have to be reached
	Zone       string      `json:"zone"`
}

// Pair takes a column of a register into a fact.
type Pair struct {
	Column string    `json:"column"`
	Fact   string    `json:"fact"`
	Kind   rule.Kind `json:"kind"`
	Secret bool      `json:"secret,omitempty"`
}

// The kinds of steps.
const (
	Calc   = "calc"
	Check  = "check"
	Lookup = "lookup"
	Person = "person"
	Model  = "model"
	Send   = "send"
)

// Kinds lists the kinds of steps with a short explanation.
var Kinds = [][2]string{{Lookup, "Look up in a register"}, {Calc, "Calculate"}, {Check, "Check and branch"}, {Person, "Ask a person"}, {Model, "Read with a model"}, {Send, "Send to a receiver"}}

// Step is one step of the way.
type Step struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Next string `json:"next"` // empty: the end
	Most int    `json:"most,omitempty"`

	Rule   string `json:"rule,omitempty"` // calc and check
	Set    string `json:"set,omitempty"`  // calc
	Else   string `json:"else,omitempty"` // check: where to go when it is not so
	Unsure string `json:"unsure,omitempty"`

	Register int64  `json:"register,omitempty"`
	By       string `json:"by,omitempty"`
	Take     []Pair `json:"take,omitempty"`

	Ask     string  `json:"ask,omitempty"` // person: the question, model: the task
	Who     string  `json:"who,omitempty"` // a role, or u and the number of a person
	Deputy  string  `json:"deputy,omitempty"`
	Hours   int64   `json:"hours,omitempty"`
	Answers []Field `json:"answers,omitempty"`

	Engine   int64    `json:"engine,omitempty"`
	Cheaper  int64    `json:"cheaper,omitempty"`
	Over     string   `json:"over,omitempty"` // when the money does not suffice: cheaper, person, stop
	Give     []string `json:"give,omitempty"` // model and send: the facts that leave
	Receiver int64    `json:"receiver,omitempty"`
}

// Limit is how often a case may come to this step.
func (s Step) Limit() int {
	if s.Most <= 0 {
		return 3
	}
	return s.Most
}

// Makes lists the facts a step can set.
func (s Step) Makes() []Field {
	switch s.Kind {
	case Calc:
		return []Field{{Name: s.Set}}
	case Lookup:
		out := []Field{}
		for _, p := range s.Take {
			out = append(out, Field{Name: p.Fact, Kind: p.Kind, Secret: p.Secret})
		}
		return out
	case Person, Model:
		return s.Answers
	case Send:
		return nil
	}
	return nil
}

// Way is the graph of steps. A case begins at the first one.
type Way []Step

// Find looks a step up.
func (w Way) Find(key string) (Step, bool) {
	for _, s := range w {
		if s.Key == key {
			return s, true
		}
	}
	return Step{}, false
}

// Exits lists where a step can lead, with the reason.
func (s Step) Exits() [][2]string {
	if s.Kind == Check {
		return [][2]string{{"yes", s.Next}, {"no", s.Else}, {"unknown", s.Unsure}}
	}
	return [][2]string{{"", s.Next}}
}

// Given are the names that exist without any step.
var Given = []Field{{Name: "started", Label: "Day on which the case began", Kind: rule.Date}, {Name: "today", Label: "Present day", Kind: rule.Date}}

// Known lists every fact a case can have, with its kind. A calculation has no kind before it is made.
func Known(t Terms, w Way) []Field {
	out := slices.Concat(Given, t.Fields)
	for _, s := range w {
		for _, f := range s.Makes() {
			if !slices.ContainsFunc(out, func(x Field) bool { return x.Name == f.Name }) {
				out = append(out, f)
			}
		}
	}
	return out
}

// Hidden tells which facts must not be shown: secret fields, secret columns and everything calculated from them.
func Hidden(t Terms, w Way) map[string]bool {
	out := map[string]bool{}
	for _, f := range Known(t, w) {
		if f.Secret {
			out[f.Name] = true
		}
	}
	for _, s := range w {
		for _, f := range s.Makes() {
			if f.Secret {
				out[f.Name] = true
			}
		}
	}
	for again := true; again; {
		again = false
		for _, s := range w {
			if s.Kind != Calc || out[s.Set] {
				continue
			}
			if r, err := rule.Parse(s.Rule); err == nil && slices.ContainsFunc(r.Names(), func(n string) bool { return out[n] }) {
				out[s.Set], again = true, true
			}
		}
	}
	return out
}

func clean(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200b || r == 0xfeff {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, " "))), " ")
	if r := []rune(s); len(r) > n {
		s = strings.TrimSpace(string(r[:n]))
	}
	return s
}

// Line makes one tidy line of at most n letters.
func Line(s string, n int) string { return clean(s, n) }

func checkFields(fs []Field, where string) error {
	seen := map[string]bool{}
	for i, f := range fs {
		if !rule.GoodName(f.Name) || f.Name == "started" || f.Name == "today" {
			return fmt.Errorf("%s: “%s” cannot be the name of a fact. Use small letters, digits and _, beginning with a letter", where, f.Name)
		}
		if seen[f.Name] {
			return fmt.Errorf("%s: the name %s stands there twice", where, f.Name)
		}
		seen[f.Name] = true
		if !slices.Contains([]rule.Kind{rule.Text, rule.Number, rule.Date, rule.Bool}, f.Kind) {
			return fmt.Errorf("%s: %s needs a kind", where, f.Name)
		}
		fs[i].Label = clean(f.Label, 80)
		cs := []string{}
		for _, c := range f.Choices {
			if c = clean(c, 60); c != "" && !slices.ContainsFunc(cs, func(x string) bool { return rule.Same(x, c) }) {
				cs = append(cs, c)
			}
		}
		if len(cs) > 0 && f.Kind != rule.Text {
			return fmt.Errorf("%s: only a text can have choices, and %s is none", where, f.Name)
		}
		if len(cs) > 20 {
			return fmt.Errorf("%s: at most 20 choices", where)
		}
		fs[i].Choices = cs
	}
	return nil
}

func isRole(s string) bool { return s == "editor" || s == "manager" || s == "owner" }

// Tidy checks the terms and brings them into one form.
func (t *Terms) Tidy() error {
	if len(t.Fields) == 0 {
		return fmt.Errorf("a case needs at least one field")
	}
	if len(t.Fields) > 30 || len(t.Conditions) > 20 {
		return fmt.Errorf("at most 30 fields and 20 conditions")
	}
	if err := checkFields(t.Fields, "Fields"); err != nil {
		return err
	}
	if len(t.Conditions) == 0 {
		return fmt.Errorf("write down at least one thing that has to be true at the end")
	}
	seen, must := map[string]bool{}, false
	for i := range t.Conditions {
		c := &t.Conditions[i]
		c.Text, c.Rule = clean(c.Text, 160), strings.TrimSpace(c.Rule)
		if c.Text == "" {
			return fmt.Errorf("condition %d has no sentence", i+1)
		}
		if c.Key == "" || seen[c.Key] {
			for n := 1; c.Key == "" || seen[c.Key]; n++ {
				c.Key = fmt.Sprintf("c%d", n)
				if slices.ContainsFunc(t.Conditions, func(x Condition) bool { return x.Key == c.Key && x.Text != c.Text }) {
					c.Key = ""
				}
			}
		}
		seen[c.Key] = true
		if c.Never && c.Rule == "" {
			return fmt.Errorf("“%s”: what must never happen needs a rule, because it is checked before anything is sent", c.Text)
		}
		must = must || !c.Never
		if c.Rule != "" {
			if _, err := rule.Parse(c.Rule); err != nil {
				return fmt.Errorf("“%s”: %w", c.Text, err)
			}
		}
	}
	if !must {
		return fmt.Errorf("say at least one thing that has to be true, not only what must never happen")
	}
	if !isRole(t.Judge) {
		t.Judge = "manager"
	}
	if t.CaseCost < 0 || t.MonthCost < 0 || t.AnswerCost < 0 || t.CaseCost > 1e9 || t.MonthCost > 1e12 || t.AnswerCost > 1e9 {
		return fmt.Errorf("the limits have to be amounts from 0 up")
	}
	if t.Alarm < 0 || t.Alarm > 100 {
		return fmt.Errorf("the alarm is a percentage from 0 to 100")
	}
	if t.Zone == "" {
		t.Zone = "UTC"
	}
	if _, err := time.LoadLocation(t.Zone); err != nil || t.Zone == "Local" {
		return fmt.Errorf("%q is not a time zone like Europe/Berlin", clean(t.Zone, 40))
	}
	return nil
}

// Tidy checks a way against the terms it serves.
func (w Way) Tidy(t Terms) error {
	if len(w) == 0 {
		return fmt.Errorf("the way has no steps yet")
	}
	if len(w) > 40 {
		return fmt.Errorf("at most 40 steps")
	}
	known := map[string]rule.Kind{}
	for _, f := range Known(t, w) {
		known[f.Name] = f.Kind
	}
	names := func(src, where string) error {
		r, err := rule.Parse(src)
		if err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		for _, n := range r.Names() {
			if _, ok := known[n]; !ok {
				return fmt.Errorf("%s: no field and no step gives “%s”", where, n)
			}
		}
		return nil
	}
	seen, hidden := map[string]bool{}, Hidden(t, w)
	for i := range w {
		s := &w[i]
		if s.Name = clean(s.Name, 60); s.Name == "" {
			return fmt.Errorf("a step has no name")
		}
		at := "Step “" + s.Name + "”"
		if !rule.GoodName(s.Key) || seen[s.Key] {
			return fmt.Errorf("%s: its key is missing or stands there twice", at)
		}
		seen[s.Key] = true
		if s.Most < 0 || s.Most > 20 {
			return fmt.Errorf("%s: a case may come here 1 to 20 times", at)
		}
		for _, x := range s.Exits() {
			if _, ok := w.Find(x[1]); x[1] != "" && !ok {
				return fmt.Errorf("%s leads to a step that is not there", at)
			}
		}
		if err := checkFields(s.Answers, at); err != nil {
			return err
		}
		for _, f := range s.Makes() {
			if slices.ContainsFunc(Given, func(g Field) bool { return g.Name == f.Name }) {
				return fmt.Errorf("%s: %s is set by the program", at, f.Name)
			}
			for _, o := range slices.Concat(t.Fields, fieldsOf(w)) {
				if o.Name == f.Name && o.Kind != "" && f.Kind != "" && o.Kind != f.Kind {
					return fmt.Errorf("%s: %s is of another kind elsewhere", at, f.Name)
				}
			}
		}
		switch s.Kind {
		case Calc:
			if !rule.GoodName(s.Set) {
				return fmt.Errorf("%s: name the fact that gets the result, with small letters, digits and _", at)
			}
			if err := names(s.Rule, at); err != nil {
				return err
			}
		case Check:
			if err := names(s.Rule, at); err != nil {
				return err
			}
		case Lookup:
			if s.Register <= 0 || len(s.Take) == 0 || len(s.Take) > 20 {
				return fmt.Errorf("%s: choose a register and at least one column to take", at)
			}
			if _, ok := known[s.By]; !ok {
				return fmt.Errorf("%s: choose the fact to look up with", at)
			}
			for _, p := range s.Take {
				if !rule.GoodName(p.Fact) || p.Column == "" {
					return fmt.Errorf("%s: each column needs a fact with small letters, digits and _", at)
				}
			}
		case Person, Model:
			if s.Ask = strings.TrimSpace(s.Ask); s.Ask == "" || len(s.Ask) > 4000 {
				return fmt.Errorf("%s: write what is asked, in up to 4,000 signs", at)
			}
			if len(s.Answers) == 0 || len(s.Answers) > 15 {
				return fmt.Errorf("%s: name 1 to 15 answers", at)
			}
			if s.Kind == Person {
				if s.Hours == 0 {
					s.Hours = 24
				}
				if s.Hours < 1 || s.Hours > 2000 || !who(s.Who) || s.Deputy != "" && !who(s.Deputy) {
					return fmt.Errorf("%s: choose who answers, and 1 to 2,000 hours", at)
				}
				break
			}
			if s.Engine <= 0 || len(s.Give) == 0 {
				return fmt.Errorf("%s: choose a model and at least one fact it may read", at)
			}
			if !slices.Contains([]string{"cheaper", "person", "stop"}, s.Over) || s.Over == "cheaper" && s.Cheaper <= 0 {
				return fmt.Errorf("%s: choose what happens when the money does not suffice", at)
			}
			fallthrough
		case Send:
			if s.Kind == Send && (s.Receiver <= 0 || len(s.Give) == 0) {
				return fmt.Errorf("%s: choose a receiver and at least one fact to send", at)
			}
			for _, g := range s.Give {
				if _, ok := known[g]; !ok {
					return fmt.Errorf("%s: no field and no step gives “%s”", at, g)
				}
				if hidden[g] && s.Kind == Model {
					return fmt.Errorf("%s: %s is secret and is never given to a model", at, g)
				}
			}
		default:
			return fmt.Errorf("%s has an unknown kind", at)
		}
	}
	for _, c := range t.Conditions {
		if c.Rule != "" {
			if err := names(c.Rule, "Condition “"+c.Text+"”"); err != nil {
				return err
			}
		}
	}
	reach := map[string]bool{}
	var walk func(string)
	walk = func(k string) {
		if s, ok := w.Find(k); ok && !reach[k] {
			reach[k] = true
			for _, x := range s.Exits() {
				walk(x[1])
			}
		}
	}
	walk(w[0].Key)
	for _, s := range w {
		if !reach[s.Key] {
			return fmt.Errorf("no way leads to the step “%s”", s.Name)
		}
	}
	return nil
}

func fieldsOf(w Way) []Field {
	out := []Field{}
	for _, s := range w {
		out = append(out, s.Makes()...)
	}
	return out
}

func who(s string) bool {
	if isRole(s) {
		return true
	}
	return len(s) > 1 && s[0] == 'u' && strings.Trim(s[1:], "0123456789") == ""
}

// Hash names the exact content of a way.
func (w Way) Hash() string {
	b, _ := json.Marshal(w)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:6])
}

// Trace is one visited step with the facts it changed.
type Trace struct {
	Key string   `json:"key"`
	Set []string `json:"set,omitempty"`
}

// State is where a case stands.
type State struct {
	Facts  map[string]rule.Value `json:"facts"`
	Visits map[string]int        `json:"visits"`
	Judged map[string]rule.Value `json:"judged"`
	Path   []Trace               `json:"path"`
	At     string                `json:"at"`
	Stop   string                `json:"stop,omitempty"` // why the way was left early
	Day    string                `json:"day"`            // on which the case began
}

// Begin puts a case at the first step.
func Begin(w Way, in map[string]rule.Value, day time.Time) State {
	st := State{Facts: map[string]rule.Value{}, Visits: map[string]int{}, Judged: map[string]rule.Value{}, Day: day.Format(time.DateOnly)}
	for k, v := range in {
		if v.Known() {
			st.Facts[k] = v
		}
	}
	st.Facts["started"] = rule.DayOf(day)
	if len(w) > 0 {
		st.At = w[0].Key
	}
	return st
}

// Env gives rules access to the facts.
func (st *State) Env(today time.Time) rule.Facts {
	return func(n string) (rule.Value, bool) {
		if n == "today" {
			return rule.DayOf(today), true
		}
		v, ok := st.Facts[n]
		return v, ok
	}
}

// MostSteps ends every circle, whatever the single steps allow.
const MostSteps = 200

// Enter counts the visit of the present step. It returns false when the case may not come here again.
func (st *State) Enter(w Way) (Step, bool) {
	s, ok := w.Find(st.At)
	if !ok {
		st.Stop, st.At = "The next step does not exist.", ""
		return s, false
	}
	if st.Visits[s.Key] >= s.Limit() || len(st.Path) >= MostSteps {
		st.Stop, st.At = fmt.Sprintf("The case came to “%s” %d times and would go round in a circle.", s.Name, st.Visits[s.Key]+1), ""
		return s, false
	}
	st.Visits[s.Key]++
	st.Path = append(st.Path, Trace{Key: s.Key})
	return s, true
}

// Work does a step that needs nothing from outside. It returns a sentence for the record.
func (st *State) Work(s Step, today time.Time) (string, []string) {
	r, err := rule.Parse(s.Rule)
	if err != nil {
		st.At = s.Next
		return "The rule cannot be read.", nil
	}
	if s.Kind == Calc {
		v := r.Eval(st.Env(today))
		if !v.Known() {
			delete(st.Facts, s.Set)
			st.At = s.Next
			return "Could not be calculated: " + v.Text + ".", nil
		}
		if v.Kind == rule.Number { // keep what is shown, so that no later step works with other digits
			if x, err := rule.Read(rule.Number, v.String()); err == nil {
				v = x
			} else {
				delete(st.Facts, s.Set)
				st.At = s.Next
				return "Could not be calculated: the number is too long.", nil
			}
		}
		st.put(s.Set, v)
		st.At = s.Next
		return "", []string{s.Set}
	}
	switch v := r.Test(st.Env(today)); {
	case v.True():
		st.At = s.Next
		return "yes", nil
	case v.False():
		st.At = s.Else
		return "no", nil
	default:
		st.At = s.Unsure
		return "unknown: " + v.Text, nil
	}
}

func (st *State) put(n string, v rule.Value) {
	st.Facts[n] = v
	if i := len(st.Path) - 1; i >= 0 {
		st.Path[i].Set = append(st.Path[i].Set, n)
	}
}

// Fill enters the answers to a step that had to wait, and goes on. An answer that does not fit its field is left out and named.
func (st *State) Fill(s Step, got map[string]string) (set, bad []string) {
	for _, f := range s.Makes() {
		v, err := f.Read(got[f.Name])
		if err != nil || !v.Known() {
			delete(st.Facts, f.Name)
			if err != nil {
				bad = append(bad, f.Name)
			}
			continue
		}
		st.put(f.Name, v)
		set = append(set, f.Name)
	}
	st.At = s.Next
	return set, bad
}

// Forbidden tests what must never be true. It returns the first condition that is true or cannot be ruled out.
func Forbidden(t Terms, w Way, st *State, today time.Time) (Condition, string, bool) {
	hide := Hidden(t, w)
	for _, c := range t.Conditions {
		if !c.Never {
			continue
		}
		r, err := rule.Parse(c.Rule)
		if err != nil {
			return c, "its rule cannot be read", true
		}
		if v := r.Test(st.Env(today)); v.True() {
			return c, "it would be true", true
		} else if !v.Known() {
			return c, "it cannot be ruled out: " + why(r, v, hide), true
		}
	}
	return Condition{}, "", false
}

func why(r *rule.Rule, v rule.Value, hide map[string]bool) string {
	if slices.ContainsFunc(r.Names(), func(n string) bool { return hide[n] }) {
		return "a hidden fact is missing or does not fit"
	}
	return v.Text
}

// The answers to a condition and the endings of a case.
const (
	True    = "true"
	False   = "false"
	Unknown = "unknown"
	Reached = "reached"
	Missed  = "missed"
)

// Verdict is the answer to one condition with its proof.
type Verdict struct {
	Key   string `json:"key"`
	Text  string `json:"text"`
	Rule  string `json:"rule"`
	Never bool   `json:"never"`
	State string `json:"state"`
	Proof string `json:"proof"`
	Why   string `json:"why"`
}

// Judge answers every condition. A person's answers stand in the state.
func Judge(t Terms, w Way, st *State, today time.Time) ([]Verdict, string) {
	out, res, hide := []Verdict{}, Reached, Hidden(t, w)
	for _, c := range t.Conditions {
		v := Verdict{Key: c.Key, Text: c.Text, Rule: c.Rule, Never: c.Never, State: Unknown}
		var a rule.Value
		if c.Rule == "" {
			if a = st.Judged[c.Key]; !a.Known() {
				v.Why = "nobody has answered"
			} else {
				v.Proof = "Answered by a person"
			}
		} else if r, err := rule.Parse(c.Rule); err != nil {
			v.Why = "the rule cannot be read"
		} else {
			env := st.Env(today)
			a = r.Test(env)
			v.Proof = r.Show(env, func(n string) bool { return hide[n] })
			if !a.Known() {
				v.Why = why(r, a, hide)
			}
		}
		if a.Known() {
			if a.Yes != c.Never {
				v.State = True
			} else {
				v.State = False
			}
		}
		out = append(out, v)
	}
	for _, v := range out {
		if v.State == False {
			return out, Missed
		}
		if v.State == Unknown {
			res = Unknown
		}
	}
	return out, res
}

// Blame finds the first condition that is not true and the step where the trouble began: the last visited step that set
// one of its facts, or, if a fact is missing, the last visited step that should have given it.
func Blame(t Terms, w Way, st *State, vs []Verdict) (cond, step string) {
	i := slices.IndexFunc(vs, func(v Verdict) bool { return v.State == False })
	if i < 0 {
		i = slices.IndexFunc(vs, func(v Verdict) bool { return v.State == Unknown })
	}
	if i < 0 {
		return "", ""
	}
	cond = vs[i].Key
	last := ""
	if len(st.Path) > 0 {
		last = st.Path[len(st.Path)-1].Key
	}
	r, err := rule.Parse(vs[i].Rule)
	if err != nil {
		return cond, last
	}
	names, gone := r.Names(), []string{}
	for _, n := range names {
		if _, ok := st.Facts[n]; !ok && n != "today" {
			gone = append(gone, n)
		}
	}
	for j := len(st.Path) - 1; j >= 0; j-- {
		s, _ := w.Find(st.Path[j].Key)
		if len(gone) > 0 {
			if slices.ContainsFunc(s.Makes(), func(f Field) bool { return slices.Contains(gone, f.Name) }) {
				return cond, s.Key
			}
		} else if slices.ContainsFunc(st.Path[j].Set, func(n string) bool { return slices.Contains(names, n) }) {
			return cond, s.Key
		}
	}
	return cond, last
}
