package flow

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

// Example is a kept case: what came in, and what people, models and registers answered.
type Example struct {
	In      map[string]rule.Value          `json:"in"`
	Day     string                         `json:"day"`
	Until   string                         `json:"until"`   // the day on which the case ended
	Answers map[string][]map[string]string `json:"answers"` // by step, one for each visit
	Found   map[string][]map[string]string `json:"found"`   // by step; a nil map means that nothing was found
	Judged  map[string]rule.Value          `json:"judged"`
	Want    string                         `json:"want"` // reached, missed or unknown
	Must    string                         `json:"must"` // a further rule for the end, or empty
}

// Played is what became of an example on a certain way.
type Played struct {
	Pass     bool
	Result   string
	Say      string
	Verdicts []Verdict
	State    State
	Broke    string
	At       string
}

// Play runs an example without any outside effect: people and models answer what they answered then, nothing is sent and
// nothing is paid. find is asked only for steps that the kept case did not have.
func Play(t Terms, w Way, ex Example, find func(Step, string) map[string]string) Played {
	day, err := time.Parse(time.DateOnly, ex.Day)
	if err != nil {
		return Played{Say: "The example has no day."}
	}
	until, err := time.Parse(time.DateOnly, ex.Until)
	if err != nil {
		until = day
	}
	st, open := Begin(w, ex.In, day), ""
	for k, v := range ex.Judged {
		st.Judged[k] = v
	}
	for st.At != "" {
		s, ok := st.Enter(w)
		if !ok {
			break
		}
		nth := st.Visits[s.Key] - 1
		switch s.Kind {
		case Calc, Check:
			st.Work(s, until)
		case Lookup:
			if fs, kept := ex.Found[s.Key]; kept && len(fs) > 0 {
				st.Fill(s, fs[min(nth, len(fs)-1)])
			} else {
				st.Fill(s, find(s, st.Facts[s.By].String()))
			}
		case Person, Model:
			as := ex.Answers[s.Key]
			if nth >= len(as) {
				if open == "" {
					open = s.Name
				}
				st.Fill(s, nil)
				continue
			}
			st.Fill(s, as[nth])
		case Send:
			if c, say, bad := Forbidden(t, w, &st, until); bad {
				st.Stop, st.At = fmt.Sprintf("Nothing was sent. “%s”: %s.", c.Text, say), ""
				continue
			}
			st.At = s.Next
		}
	}
	p := Played{State: st}
	p.Verdicts, p.Result = Judge(t, w, &st, until)
	p.Broke, p.At = Blame(t, w, &st, p.Verdicts)
	p.Pass = p.Result == ex.Want
	if !p.Pass {
		p.Say = fmt.Sprintf("It ends as %s and should end as %s.", Word(p.Result), Word(ex.Want))
		if open != "" {
			p.Say += fmt.Sprintf(" The example has no answer for the step “%s”.", open)
		}
	}
	if p.Pass && ex.Must != "" {
		r, err := rule.Parse(ex.Must)
		if err != nil {
			p.Pass, p.Say = false, "Its own rule cannot be read."
		} else if v := r.Test(st.Env(until)); !v.True() {
			p.Pass, p.Say = false, "Its own rule is not true: "+ex.Must
		}
	}
	return p
}

// Word is the ending of a case for people.
func Word(res string) string {
	switch res {
	case Missed:
		return "not reached"
	case "":
		return "open"
	}
	return res
}

var (
	mailLike   = regexp.MustCompile(`[^\s@<>"]+@[^\s@<>"]+\.[^\s@<>"]+`)
	numberLike = regexp.MustCompile(`(?:[A-Z]{2}[0-9]{2}[ ]?)?[0-9](?:[ ./()-]?[0-9]){8,}`)
)

// Cloak replaces what must not leave a case. The same value always gets the same stand-in within one cloak, so that
// comparisons keep their result, and without the key, which is never stored, nobody can get back.
type Cloak struct{ key []byte }

// NewCloak makes a cloak with a fresh key.
func NewCloak() Cloak {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return Cloak{b}
}

func (c Cloak) sum(s string, n byte) []byte {
	m := hmac.New(sha256.New, c.key)
	m.Write([]byte{n})
	m.Write([]byte(strings.ToLower(strings.TrimSpace(s))))
	return m.Sum(nil)
}

// Mask takes what looks like an email address, a telephone or an account number out of a longer text.
func (c Cloak) Mask(s string) string {
	s = mailLike.ReplaceAllStringFunc(s, func(m string) string { return "[address " + letters(c.sum(m, 0), 5) + "]" })
	return numberLike.ReplaceAllStringFunc(s, func(m string) string { return "[number " + letters(c.sum(m, 0), 5) + "]" })
}

func letters(b []byte, n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = 'a' + b[i]%26
	}
	return string(out)
}

// Cover replaces every letter and digit, so that only the form of a secret remains.
func (c Cloak) Cover(s string) string {
	var b []byte
	n := byte(0)
	return strings.Map(func(r rune) rune {
		if !unicode.IsDigit(r) && !unicode.IsLetter(r) {
			return r
		}
		if len(b) == 0 {
			n++
			b = c.sum(s, n)
		}
		x := rune(b[0])
		b = b[1:]
		if unicode.IsDigit(r) {
			return '0' + x%10
		}
		return 'a' + x%26
	}, s)
}

// Text covers a text of the given secrecy.
func (c Cloak) Text(s string, secret bool) string {
	if secret {
		return c.Cover(s)
	}
	return c.Mask(s)
}

// Value covers a value for an example. A secret number or date has no harmless form and is left out.
func (c Cloak) Value(v rule.Value, secret bool) (rule.Value, bool) {
	if v.Kind == rule.Text {
		return rule.Str(c.Text(v.Text, secret)), true
	}
	return v, !secret
}

// Draw makes a first way from the terms alone: whatever a condition needs and no field gives has to come from a register
// with such a column or from a person.
func Draw(t Terms, regs []Register) Way {
	w, have := Way{}, map[string]bool{"started": true, "today": true}
	for _, f := range t.Fields {
		have[f.Name] = true
	}
	need := []string{}
	for _, c := range t.Conditions {
		if r, err := rule.Parse(c.Rule); c.Rule != "" && err == nil {
			for _, n := range r.Names() {
				if !have[n] && !slices.Contains(need, n) {
					need = append(need, n)
				}
			}
		}
	}
	for _, g := range regs {
		if !have[g.Key] || !slices.ContainsFunc(t.Fields, func(f Field) bool { return f.Name == g.Key }) {
			continue
		}
		take := []Pair{}
		for _, c := range g.Columns {
			if i := slices.Index(need, c.Name); i >= 0 && c.Name != g.Key {
				take, need = append(take, Pair{Column: c.Name, Fact: c.Name, Kind: c.Kind, Secret: c.Secret}), slices.Delete(need, i, i+1)
			}
		}
		if len(take) > 0 {
			w = append(w, Step{Key: fmt.Sprintf("find_%d", len(w)+1), Name: "Find in " + g.Name, Kind: Lookup, Register: g.ID, By: g.Key, Take: take})
		}
	}
	if len(need) > 0 || len(w) == 0 {
		as := []Field{}
		for _, n := range need {
			as = append(as, guess(t, n))
		}
		if len(as) == 0 {
			as = append(as, Field{Name: "note", Label: "What was done", Kind: rule.Text})
		}
		if len(as) > 15 {
			as = as[:15]
		}
		w = append(w, Step{Key: "decide", Name: "A person decides", Kind: Person, Ask: "What is still needed to reach the outcome?", Who: "editor", Deputy: "manager", Hours: 24, Answers: as})
	}
	for i := range w[:len(w)-1] {
		w[i].Next = w[i+1].Key
	}
	return w
}

// guess finds the kind of a fact from the conditions that use it.
func guess(t Terms, n string) Field {
	f := Field{Name: n, Kind: rule.Text}
	for _, c := range t.Conditions {
		for _, k := range []struct {
			kind rule.Kind
			form string
		}{
			{rule.Text, `\b` + n + `\s*(=|!=|in)\s*\(?\s*"`}, {rule.Bool, `\b` + n + `\s*(=|!=)\s*(yes|no|true|false)\b`},
			{rule.Date, `days\([^)]*\b` + n + `\b`}, {rule.Number, `\b` + n + `\s*(<|>|\+|-|\*|/)|(<|>|<=|>=|\+|-|\*|/)\s*` + n + `\b|round\([^)]*\b` + n + `\b`},
		} {
			if regexp.MustCompile(k.form).MatchString(c.Rule) {
				f.Kind = k.kind
				if k.kind == rule.Text {
					for _, m := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(c.Rule, -1) {
						if m[1] != "" && !slices.Contains(f.Choices, m[1]) {
							f.Choices = append(f.Choices, m[1])
						}
					}
				}
				return f
			}
		}
	}
	return f
}

// Column of a register.
type Column struct {
	Name   string    `json:"name"`
	Kind   rule.Kind `json:"kind"`
	Secret bool      `json:"secret,omitempty"`
}

// Register is a reference list as far as a way has to know it.
type Register struct {
	ID        int64
	Name, Key string
	Columns   []Column
}

func (w Way) free(base string) string {
	for n := 1; ; n++ {
		k := fmt.Sprintf("%s_%d", base, n)
		if _, ok := w.Find(k); !ok {
			return k
		}
	}
}

// copyOf makes a deep enough copy for changes.
func copyOf(w Way) Way {
	out := slices.Clone(w)
	for i := range out {
		out[i].Answers, out[i].Take, out[i].Give = slices.Clone(out[i].Answers), slices.Clone(out[i].Take), slices.Clone(out[i].Give)
	}
	return out
}

// Propose changes a way so that a broken condition is noticed before the end and a person can put it right.
// It never touches the conditions.
func Propose(t Terms, w Way, cond string) (Way, string, error) {
	i := slices.IndexFunc(t.Conditions, func(c Condition) bool { return c.Key == cond })
	if i < 0 {
		return nil, "", fmt.Errorf("the condition is no longer part of the outcome")
	}
	c := t.Conditions[i]
	if c.Rule == "" {
		return nil, "", fmt.Errorf("a person judges this condition, so there is no rule to build a step from. Change the way by hand")
	}
	r, err := rule.Parse(c.Rule)
	if err != nil {
		return nil, "", err
	}
	fields := map[string]Field{}
	for _, f := range fieldsOf(w) {
		if f.Kind != "" {
			if _, ok := fields[f.Name]; !ok {
				fields[f.Name] = f
			}
		}
	}
	as := []Field{}
	for _, n := range r.Names() {
		if f, ok := fields[n]; ok {
			f.Need = false
			as = append(as, f)
		}
	}
	if len(as) == 0 {
		return nil, "", fmt.Errorf("the condition only looks at the input and at calculations. A person cannot correct those in a step, so change the way or the input by hand")
	}
	src := c.Rule
	if c.Never {
		src = "not (" + src + ")"
	}
	out := copyOf(w)
	ck := out.free("before_end")
	pk := out.free("put_right")
	last := Step{Key: ck, Name: "Is it true?", Kind: Check, Rule: src, Else: pk, Unsure: pk, Most: 3}
	ask := Step{Key: pk, Name: "Put it right", Kind: Person, Ask: "This is not true yet: " + c.Text + ". What is right?", Who: "editor", Deputy: "manager", Hours: 24, Answers: as, Next: ck, Most: 2}
	for j := range out {
		s := &out[j]
		if s.Next == "" {
			s.Next = ck
		}
		if s.Kind == Check {
			if s.Else == "" {
				s.Else = ck
			}
			if s.Unsure == "" {
				s.Unsure = ck
			}
		}
	}
	out = append(out, last, ask)
	return out, fmt.Sprintf("Before the end, the program checks “%s”. If it is not certain, a person is asked and it is checked again.", c.Text), nil
}

// Insert puts a step behind another one. An empty place means the beginning.
func Insert(w Way, after string, s Step) (Way, error) {
	out := copyOf(w)
	if after == "" {
		if len(out) > 0 {
			s.Next = out[0].Key
		}
		return append(Way{s}, out...), nil
	}
	for i := range out {
		if out[i].Key == after {
			s.Next, out[i].Next = out[i].Next, s.Key
			return slices.Insert(out, i+1, s), nil
		}
	}
	return nil, fmt.Errorf("the step to insert behind is not there")
}

// Remove takes a step out and joins what led to it with what came after it.
func Remove(w Way, key string) (Way, error) {
	s, ok := w.Find(key)
	if !ok {
		return nil, fmt.Errorf("the step is not there")
	}
	to := s.Next
	if to == key {
		to = ""
	}
	out := Way{}
	for _, x := range copyOf(w) {
		if x.Key == key {
			continue
		}
		for _, p := range []*string{&x.Next, &x.Else, &x.Unsure} {
			if *p == key {
				*p = to
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// Differences says in plain words what a new way does differently.
func Differences(old, now Way, name func(kind string, id int64) string) []string {
	out := []string{}
	to := func(w Way, k string) string {
		if s, ok := w.Find(k); ok {
			return "“" + s.Name + "”"
		}
		return "the end"
	}
	for _, s := range now {
		o, ok := old.Find(s.Key)
		if !ok {
			say := map[string]string{Calc: "calculates " + s.Set, Check: "checks " + s.Rule, Lookup: "looks up in " + name(Lookup, s.Register), Person: "asks " + name(Person+":"+s.Who, 0), Model: "lets " + name(Model, s.Engine) + " read " + strings.Join(s.Give, ", "), Send: "sends " + strings.Join(s.Give, ", ") + " to " + name(Send, s.Receiver)}[s.Kind]
			out = append(out, fmt.Sprintf("New step “%s”: it %s.", s.Name, say))
			continue
		}
		at := "“" + s.Name + "”"
		if o.Name != s.Name {
			out = append(out, fmt.Sprintf("“%s” is now called %s.", o.Name, at))
		}
		if o.Kind != s.Kind {
			out = append(out, fmt.Sprintf("%s now does something else: %s instead of %s.", at, s.Kind, o.Kind))
		}
		if o.Rule != s.Rule {
			out = append(out, fmt.Sprintf("%s has another rule: %s instead of %s.", at, s.Rule, o.Rule))
		}
		if o.Set != s.Set {
			out = append(out, fmt.Sprintf("%s sets %s instead of %s.", at, s.Set, o.Set))
		}
		if o.Ask != s.Ask {
			out = append(out, fmt.Sprintf("%s asks in other words.", at))
		}
		if o.Who != s.Who || o.Deputy != s.Deputy || o.Hours != s.Hours {
			out = append(out, fmt.Sprintf("%s goes to %s within %d hours, deputy: %s.", at, name(Person+":"+s.Who, 0), s.Hours, name(Person+":"+s.Deputy, 0)))
		}
		if o.Register != s.Register || o.By != s.By {
			out = append(out, fmt.Sprintf("%s looks up %s in %s.", at, s.By, name(Lookup, s.Register)))
		}
		if o.Engine != s.Engine || o.Cheaper != s.Cheaper || o.Over != s.Over {
			out = append(out, fmt.Sprintf("%s uses %s, and other rules may hold when the money does not suffice.", at, name(Model, s.Engine)))
		}
		if o.Receiver != s.Receiver {
			out = append(out, fmt.Sprintf("%s sends to %s instead of %s.", at, name(Send, s.Receiver), name(Send, o.Receiver)))
		}
		for _, g := range s.Give {
			if !slices.Contains(o.Give, g) {
				out = append(out, fmt.Sprintf("%s now also gives away %s.", at, g))
			}
		}
		for _, g := range o.Give {
			if !slices.Contains(s.Give, g) {
				out = append(out, fmt.Sprintf("%s no longer gives away %s.", at, g))
			}
		}
		if fmt.Sprint(o.Take) != fmt.Sprint(s.Take) || fmt.Sprint(o.Answers) != fmt.Sprint(s.Answers) {
			names := []string{}
			for _, f := range s.Makes() {
				names = append(names, f.Name)
			}
			out = append(out, fmt.Sprintf("%s now gives: %s.", at, strings.Join(names, ", ")))
		}
		if o.Limit() != s.Limit() {
			out = append(out, fmt.Sprintf("A case may come to %s %d times instead of %d.", at, s.Limit(), o.Limit()))
		}
		for i, x := range s.Exits() {
			ex := o.Exits()
			if i < len(ex) && ex[i][1] != x[1] {
				if x[0] != "" {
					out = append(out, fmt.Sprintf("After %s and “%s”, it goes to %s instead of %s.", at, x[0], to(now, x[1]), to(old, ex[i][1])))
				} else {
					out = append(out, fmt.Sprintf("After %s, it goes to %s instead of %s.", at, to(now, x[1]), to(old, ex[i][1])))
				}
			}
		}
	}
	for _, o := range old {
		if _, ok := now.Find(o.Key); !ok {
			out = append(out, fmt.Sprintf("The step “%s” is gone.", o.Name))
		}
	}
	if len(old) > 0 && len(now) > 0 && old[0].Key != now[0].Key {
		out = append(out, fmt.Sprintf("A case now begins at %s.", to(now, now[0].Key)))
	}
	return out
}
