// Package rule reads and evaluates small rules such as
//
//	amount = order_total or decision = "sent back"
//
// Numbers are exact decimals. A rule has three possible answers: true, false and unknown.
// Whatever cannot be evaluated is unknown and says why. It is never taken for true.
package rule

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind is the kind of a value.
type Kind string

// The kinds of values. An unknown value carries the reason in its text.
const (
	Unknown Kind = "unknown"
	Bool    Kind = "yesno"
	Number  Kind = "number"
	Text    Kind = "text"
	Date    Kind = "date"
)

// Value is the result of a rule or a fact of a case.
type Value struct {
	Kind  Kind
	Yes   bool
	Num   *big.Rat
	Scale int // decimals to show at least
	Text  string
	Day   time.Time
}

const maxScale = 12

// Not builds an unknown value with its reason.
func Not(f string, a ...any) Value { return Value{Kind: Unknown, Text: fmt.Sprintf(f, a...)} }

// YesNo builds a truth value.
func YesNo(b bool) Value { return Value{Kind: Bool, Yes: b} }

// Str builds a text.
func Str(s string) Value { return Value{Kind: Text, Text: s} }

// Int builds a whole number.
func Int(n int64) Value { return Value{Kind: Number, Num: new(big.Rat).SetInt64(n)} }

// DayOf builds a date.
func DayOf(t time.Time) Value {
	y, m, d := t.Date()
	return Value{Kind: Date, Day: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// Known reports whether the value is there.
func (v Value) Known() bool { return v.Kind != Unknown && v.Kind != "" }

// True reports whether the value is a certain yes.
func (v Value) True() bool { return v.Kind == Bool && v.Yes }

// False reports whether the value is a certain no.
func (v Value) False() bool { return v.Kind == Bool && !v.Yes }

// String writes the value the way it can be read again.
func (v Value) String() string {
	switch v.Kind {
	case Bool:
		if v.Yes {
			return "yes"
		}
		return "no"
	case Number:
		return decimal(v.Num, v.Scale)
	case Text:
		return v.Text
	case Date:
		return v.Day.Format(time.DateOnly)
	}
	return ""
}

func decimal(r *big.Rat, scale int) string {
	n, exact := r.FloatPrec()
	if !exact || n > maxScale {
		n = maxScale
	}
	if n < scale {
		n = scale
	}
	s := r.FloatString(min(n, maxScale))
	if strings.Trim(s, "-0.") == "" {
		s = strings.TrimPrefix(s, "-")
	}
	return s
}

type wire struct {
	Kind Kind   `json:"k"`
	Text string `json:"v"`
}

// MarshalJSON keeps the kind next to the text.
func (v Value) MarshalJSON() ([]byte, error) {
	s := v.String()
	if v.Kind == Unknown || v.Kind == "" {
		return json.Marshal(wire{Unknown, v.Text})
	}
	return json.Marshal(wire{v.Kind, s})
}

// UnmarshalJSON reads a kept value. A damaged one becomes unknown.
func (v *Value) UnmarshalJSON(b []byte) error {
	var w wire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	switch w.Kind {
	case Text:
		*v = Str(w.Text)
	case Unknown, "":
		*v = Not("%s", w.Text)
	default:
		x, err := Read(w.Kind, w.Text)
		if err != nil {
			x = Not("the kept value cannot be read")
		}
		*v = x
	}
	return nil
}

var (
	numeral = regexp.MustCompile(`^-?[0-9]{1,18}(\.[0-9]{1,12})?$`)
	dayForm = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

// Read turns what a person or program has sent into a value of the wanted kind. It guesses nothing:
// 1,250.00 and 03/04/2026 mean different things in different countries and are refused.
func Read(k Kind, s string) (Value, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Not("nothing was entered"), nil
	}
	switch k {
	case Number:
		if !numeral.MatchString(s) {
			return Value{}, fmt.Errorf("write the number with digits and a point, like 1250.00")
		}
		r, _ := new(big.Rat).SetString(s)
		_, frac, _ := strings.Cut(s, ".")
		return Value{Kind: Number, Num: r, Scale: len(frac)}, nil
	case Date:
		t, err := time.Parse(time.DateOnly, s)
		if err != nil || !dayForm.MatchString(s) || t.Year() < 1900 {
			return Value{}, fmt.Errorf("write the date as year, month and day, like 2027-03-31")
		}
		return DayOf(t), nil
	case Bool:
		switch strings.ToLower(s) {
		case "yes", "true", "1", "on":
			return YesNo(true), nil
		case "no", "false", "0", "off":
			return YesNo(false), nil
		}
		return Value{}, fmt.Errorf("answer yes or no")
	case Text:
		if !utf8.ValidString(s) {
			return Value{}, fmt.Errorf("the text has damaged letters")
		}
		return Str(s), nil
	}
	return Value{}, fmt.Errorf("unknown kind of value")
}

// Rule is a rule that has been read.
type Rule struct {
	src string
	top *node
}

type node struct {
	op   string // name, value, call, not, neg, in, or one of the signs
	name string
	val  Value
	kids []*node
	in   bool // was written in brackets
}

type token struct {
	kind, text string // word, number, string, sign, end
	at         int
}

var functions = map[string]int{"round": 2, "abs": 1, "min": -1, "max": -1, "days": 2, "adddays": 2, "contains": 2, "starts": 2, "length": 1, "missing": 1, "weekday": 1, "percent": 2, "date": 1}

// Functions names the functions a rule may use.
func Functions() []string {
	out := []string{}
	for k := range functions {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

var words = []string{"and", "or", "not", "in", "yes", "no", "true", "false"}

// GoodName tells whether a word can be the name of a fact.
func GoodName(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > 40 || slices.Contains(words, s) || functions[s] != 0 {
		return false
	}
	for i, r := range s {
		if !(r == '_' && i > 0 || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func cut(src string) ([]token, error) {
	out, rs := []token{}, []rune(src)
	for i := 0; i < len(rs); {
		r, at := rs[i], i
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '"' || r == '“':
			i++
			var b strings.Builder
			for i < len(rs) && rs[i] != '"' && rs[i] != '”' {
				b.WriteRune(rs[i])
				i++
			}
			if i == len(rs) {
				return nil, fmt.Errorf("the text that begins at sign %d has no closing quotation mark", at+1)
			}
			i++
			out = append(out, token{"string", b.String(), at})
		case r >= '0' && r <= '9':
			for i < len(rs) && (rs[i] >= '0' && rs[i] <= '9' || rs[i] == '.') {
				i++
			}
			s := string(rs[at:i])
			if !numeral.MatchString(s) {
				return nil, fmt.Errorf("%q is not a number", s)
			}
			out = append(out, token{"number", s, at})
		case r == '_' || unicode.IsLetter(r):
			for i < len(rs) && (rs[i] == '_' || unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i])) {
				i++
			}
			out = append(out, token{"word", string(rs[at:i]), at})
		default:
			two := ""
			if i+1 < len(rs) {
				two = string(rs[i : i+2])
			}
			if slices.Contains([]string{"!=", "<=", ">="}, two) {
				out, i = append(out, token{"sign", two, at}), i+2
				continue
			}
			s, ok := map[rune]string{'=': "=", '<': "<", '>': ">", '+': "+", '-': "-", '*': "*", '/': "/", '(': "(", ')': ")", ',': ",", '≤': "<=", '≥': ">=", '≠': "!=", '−': "-", '×': "*"}[r]
			if !ok {
				return nil, fmt.Errorf("the sign %q cannot stand in a rule", string(r))
			}
			out, i = append(out, token{"sign", s, at}), i+1
		}
	}
	return append(out, token{"end", "", len(rs)}), nil
}

type reader struct {
	ts    []token
	i     int
	depth int
	count int
}

// Parse reads a rule.
func Parse(src string) (*Rule, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return nil, fmt.Errorf("the rule is empty")
	}
	if len(src) > 2000 {
		return nil, fmt.Errorf("the rule is longer than 2,000 signs")
	}
	if !utf8.ValidString(src) {
		return nil, fmt.Errorf("the rule has damaged letters")
	}
	ts, err := cut(src)
	if err != nil {
		return nil, err
	}
	p := &reader{ts: ts}
	n, err := p.or()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != "end" {
		return nil, fmt.Errorf("%q at sign %d does not fit there", t.text, t.at+1)
	}
	return &Rule{src: src, top: n}, nil
}

func (p *reader) peek() token { return p.ts[p.i] }
func (p *reader) sign(ss ...string) string {
	if t := p.peek(); t.kind == "sign" && slices.Contains(ss, t.text) {
		p.i++
		return t.text
	}
	return ""
}
func (p *reader) word(w string) bool {
	if t := p.peek(); t.kind == "word" && t.text == w {
		p.i++
		return true
	}
	return false
}
func (p *reader) make(op string, kids ...*node) (*node, error) {
	if p.count++; p.count > 300 {
		return nil, fmt.Errorf("the rule has too many parts")
	}
	return &node{op: op, kids: kids}, nil
}

func (p *reader) or() (*node, error) {
	if p.depth++; p.depth > 40 {
		return nil, fmt.Errorf("the brackets are nested too deeply")
	}
	defer func() { p.depth-- }()
	a, err := p.and()
	for err == nil && p.word("or") {
		var b *node
		if b, err = p.and(); err == nil {
			a, err = p.make("or", a, b)
		}
	}
	return a, err
}

func (p *reader) and() (*node, error) {
	a, err := p.not()
	for err == nil && p.word("and") {
		var b *node
		if b, err = p.not(); err == nil {
			a, err = p.make("and", a, b)
		}
	}
	return a, err
}

func (p *reader) not() (*node, error) {
	n := 0
	for p.word("not") {
		if n++; n > 40 {
			return nil, fmt.Errorf("too many times “not”")
		}
	}
	a, err := p.compare()
	for ; err == nil && n > 0; n-- {
		a, err = p.make("not", a)
	}
	return a, err
}

func (p *reader) compare() (*node, error) {
	a, err := p.sum()
	if err != nil {
		return nil, err
	}
	if p.word("in") {
		if p.sign("(") == "" {
			return nil, fmt.Errorf("after “in” comes a list in brackets")
		}
		kids, err := p.list()
		if err != nil {
			return nil, err
		}
		return p.make("in", append([]*node{a}, kids...)...)
	}
	if s := p.sign("=", "!=", "<", "<=", ">", ">="); s != "" {
		b, err := p.sum()
		if err != nil {
			return nil, err
		}
		if t := p.peek(); t.kind == "sign" && slices.Contains([]string{"=", "!=", "<", "<=", ">", ">="}, t.text) {
			return nil, fmt.Errorf("compare two things at a time and join them with “and”")
		}
		return p.make(s, a, b)
	}
	return a, nil
}

func (p *reader) sum() (*node, error) {
	a, err := p.product()
	for err == nil {
		s := p.sign("+", "-")
		if s == "" {
			break
		}
		var b *node
		if b, err = p.product(); err == nil {
			a, err = p.make(s, a, b)
		}
	}
	return a, err
}

func (p *reader) product() (*node, error) {
	a, err := p.atom()
	for err == nil {
		s := p.sign("*", "/")
		if s == "" {
			break
		}
		var b *node
		if b, err = p.atom(); err == nil {
			a, err = p.make(s, a, b)
		}
	}
	return a, err
}

func (p *reader) list() ([]*node, error) {
	kids := []*node{}
	for {
		k, err := p.or()
		if err != nil {
			return nil, err
		}
		kids = append(kids, k)
		if p.sign(")") != "" {
			return kids, nil
		}
		if p.sign(",") == "" {
			return nil, fmt.Errorf("a bracket is not closed")
		}
	}
}

func (p *reader) atom() (*node, error) {
	t := p.peek()
	p.i = min(p.i+1, len(p.ts)-1)
	leaf := func(v Value) (*node, error) {
		n, err := p.make("value")
		if err == nil {
			n.val = v
		}
		return n, err
	}
	switch t.kind {
	case "number":
		v, err := Read(Number, t.text)
		if err != nil {
			return nil, err
		}
		return leaf(v)
	case "string":
		return leaf(Str(t.text))
	case "sign":
		if t.text == "(" {
			n, err := p.or()
			if err != nil {
				return nil, err
			}
			if p.sign(")") == "" {
				return nil, fmt.Errorf("a bracket is not closed")
			}
			n.in = true
			return n, nil
		}
		if t.text == "-" {
			if p.depth++; p.depth > 40 {
				return nil, fmt.Errorf("too many minus signs")
			}
			defer func() { p.depth-- }()
			n, err := p.atom()
			if err != nil {
				return nil, err
			}
			return p.make("neg", n)
		}
	case "word":
		switch t.text {
		case "yes", "true":
			return leaf(YesNo(true))
		case "no", "false":
			return leaf(YesNo(false))
		}
		if want := functions[t.text]; want != 0 && p.sign("(") != "" {
			kids, err := p.list()
			if err != nil {
				return nil, err
			}
			if want > 0 && len(kids) != want {
				return nil, fmt.Errorf("%s needs %d values in its brackets", t.text, want)
			}
			if t.text == "missing" && kids[0].op != "name" {
				return nil, fmt.Errorf("missing(…) takes the name of one fact")
			}
			n, err := p.make("call", kids...)
			if err == nil {
				n.name = t.text
			}
			return n, err
		}
		if !GoodName(t.text) {
			return nil, fmt.Errorf("%q cannot be a name here. Names have small letters, digits and _; texts stand in quotation marks", t.text)
		}
		n, err := p.make("name")
		if err == nil {
			n.name = t.text
		}
		return n, err
	}
	if t.kind == "end" {
		return nil, fmt.Errorf("the rule ends too early")
	}
	return nil, fmt.Errorf("%q at sign %d does not fit there", t.text, t.at+1)
}

// String gives the rule as it was written.
func (r *Rule) String() string { return r.src }

// Names lists the facts the rule looks at, each once, in their order.
func (r *Rule) Names() []string {
	out := []string{}
	var walk func(*node)
	walk = func(n *node) {
		if n.op == "name" && !slices.Contains(out, n.name) {
			out = append(out, n.name)
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(r.top)
	return out
}

// Facts gives the value of a name.
type Facts func(name string) (Value, bool)

// Eval works the rule out.
func (r *Rule) Eval(f Facts) Value { return eval(r.top, f) }

// Test works the rule out and makes sure that the answer is yes, no or unknown.
func (r *Rule) Test(f Facts) Value {
	v := r.Eval(f)
	if v.Known() && v.Kind != Bool {
		return Not("the rule gives “%s” and not yes or no", short(v.String()))
	}
	return v
}

func short(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}

func eval(n *node, f Facts) Value {
	switch n.op {
	case "value":
		return n.val
	case "name":
		v, ok := f(n.name)
		if !ok {
			return Not("%s is not there", n.name)
		}
		if !v.Known() {
			if v.Text == "" {
				return Not("%s is not there", n.name)
			}
			return Not("%s is not there: %s", n.name, v.Text)
		}
		return v
	case "or", "and":
		a, b := truth(eval(n.kids[0], f)), truth(eval(n.kids[1], f))
		if n.op == "or" {
			if a.True() || b.True() {
				return YesNo(true)
			}
		} else if a.False() || b.False() {
			return YesNo(false)
		}
		if !a.Known() {
			return a
		}
		if !b.Known() {
			return b
		}
		return YesNo(n.op == "and")
	case "not":
		a := truth(eval(n.kids[0], f))
		if a.Known() {
			a.Yes = !a.Yes
		}
		return a
	case "call":
		if n.name == "missing" {
			v, ok := f(n.kids[0].name)
			return YesNo(!ok || !v.Known())
		}
		vs := []Value{}
		for _, k := range n.kids {
			v := eval(k, f)
			if !v.Known() {
				return v
			}
			vs = append(vs, v)
		}
		return call(n.name, vs)
	case "in":
		a, open := eval(n.kids[0], f), Value{}
		if !a.Known() {
			return a
		}
		for _, k := range n.kids[1:] {
			switch v := compare("=", a, eval(k, f)); {
			case v.True():
				return v
			case !v.Known():
				open = v
			}
		}
		if open.Kind == Unknown {
			return open
		}
		return YesNo(false)
	case "neg":
		a := eval(n.kids[0], f)
		if !a.Known() {
			return a
		}
		if a.Kind != Number {
			return Not("“%s” is not a number", short(a.String()))
		}
		return Value{Kind: Number, Num: new(big.Rat).Neg(a.Num), Scale: a.Scale}
	}
	a, b := eval(n.kids[0], f), eval(n.kids[1], f)
	if !a.Known() {
		return a
	}
	if !b.Known() {
		return b
	}
	if slices.Contains([]string{"+", "-", "*", "/"}, n.op) {
		return arithmetic(n.op, a, b)
	}
	return compare(n.op, a, b)
}

func truth(v Value) Value {
	if v.Known() && v.Kind != Bool {
		return Not("“%s” is neither yes nor no", short(v.String()))
	}
	return v
}

func arithmetic(op string, a, b Value) Value {
	if a.Kind != Number || b.Kind != Number {
		for _, v := range []Value{a, b} {
			if v.Kind != Number {
				return Not("“%s” is not a number", short(v.String()))
			}
		}
	}
	out := Value{Kind: Number, Num: new(big.Rat), Scale: max(a.Scale, b.Scale)}
	switch op {
	case "+":
		out.Num.Add(a.Num, b.Num)
	case "-":
		out.Num.Sub(a.Num, b.Num)
	case "*":
		out.Num.Mul(a.Num, b.Num)
	case "/":
		if b.Num.Sign() == 0 {
			return Not("a division by zero")
		}
		out.Num.Quo(a.Num, b.Num)
	}
	return bounded(out)
}

// bounded refuses numbers that no business case has, so that a chain of products cannot fill the memory.
func bounded(v Value) Value {
	if v.Num.Num().BitLen() > 4000 || v.Num.Denom().BitLen() > 4000 {
		return Not("the number is too long")
	}
	return v
}

// Same compares two texts the way people do: without outer blanks, and small letters equal capital ones.
func Same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func compare(op string, a, b Value) Value {
	if !a.Known() {
		return a
	}
	if !b.Known() {
		return b
	}
	if a.Kind != b.Kind {
		return Not("“%s” and “%s” are of different kinds", short(a.String()), short(b.String()))
	}
	c := 0
	switch a.Kind {
	case Number:
		c = a.Num.Cmp(b.Num)
	case Date:
		c = a.Day.Compare(b.Day)
	default:
		if op != "=" && op != "!=" {
			return Not("only numbers and dates are larger or smaller")
		}
		if a.Kind == Bool && a.Yes != b.Yes || a.Kind == Text && !Same(a.Text, b.Text) {
			c = 1
		}
	}
	return YesNo(op == "=" && c == 0 || op == "!=" && c != 0 || op == "<" && c < 0 || op == "<=" && c <= 0 || op == ">" && c > 0 || op == ">=" && c >= 0)
}

// Round rounds to a number of decimals; a half goes away from zero, as on an invoice.
func Round(r *big.Rat, places int) *big.Rat {
	p := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil))
	x := new(big.Rat).Mul(r, p)
	neg := x.Sign() < 0
	x.Abs(x).Add(x, big.NewRat(1, 2))
	q := new(big.Rat).SetInt(new(big.Int).Quo(x.Num(), x.Denom()))
	if neg {
		q.Neg(q)
	}
	return q.Quo(q, p)
}

func call(name string, vs []Value) Value {
	want := func(k Kind, is ...int) *Value {
		for _, i := range is {
			if vs[i].Kind != k {
				v := Not("%s cannot work with “%s”", name, short(vs[i].String()))
				return &v
			}
		}
		return nil
	}
	whole := func(v Value, low, high int64) (int, bool) {
		if !v.Num.IsInt() || !v.Num.Num().IsInt64() {
			return 0, false
		}
		n := v.Num.Num().Int64()
		return int(n), n >= low && n <= high
	}
	switch name {
	case "round":
		if v := want(Number, 0, 1); v != nil {
			return *v
		}
		n, ok := whole(vs[1], 0, 6)
		if !ok {
			return Not("round takes 0 to 6 decimals")
		}
		return Value{Kind: Number, Num: Round(vs[0].Num, n), Scale: n}
	case "abs":
		if v := want(Number, 0); v != nil {
			return *v
		}
		return Value{Kind: Number, Num: new(big.Rat).Abs(vs[0].Num), Scale: vs[0].Scale}
	case "min", "max":
		out := vs[0]
		for _, v := range vs {
			c := compare("<", v, out)
			if !c.Known() {
				return c
			}
			if name == "min" && c.Yes || name == "max" && compare(">", v, out).Yes {
				out = v
			}
		}
		if out.Kind != Number && out.Kind != Date {
			return Not("%s works with numbers or dates", name)
		}
		return out
	case "percent":
		if v := want(Number, 0, 1); v != nil {
			return *v
		}
		return arithmetic("/", arithmetic("*", vs[0], Int(100)), vs[1])
	case "days":
		if v := want(Date, 0, 1); v != nil {
			return *v
		}
		return Int(int64(vs[1].Day.Sub(vs[0].Day) / (24 * time.Hour)))
	case "adddays":
		if v := want(Date, 0); v != nil {
			return *v
		}
		if v := want(Number, 1); v != nil {
			return *v
		}
		n, ok := whole(vs[1], -40000, 40000)
		if !ok {
			return Not("adddays takes a whole number of days")
		}
		return Value{Kind: Date, Day: vs[0].Day.AddDate(0, 0, n)}
	case "weekday":
		if v := want(Date, 0); v != nil {
			return *v
		}
		return Int(int64((vs[0].Day.Weekday()+6)%7) + 1)
	case "date":
		if vs[0].Kind == Date {
			return vs[0]
		}
		if v := want(Text, 0); v != nil {
			return *v
		}
		d, err := Read(Date, vs[0].Text)
		if err != nil {
			return Not("“%s” is not a date", short(vs[0].Text))
		}
		return d
	case "contains", "starts":
		if v := want(Text, 0, 1); v != nil {
			return *v
		}
		a, b := strings.ToLower(vs[0].Text), strings.ToLower(strings.TrimSpace(vs[1].Text))
		if b == "" {
			return Not("%s has nothing to look for", name)
		}
		if name == "starts" {
			return YesNo(strings.HasPrefix(strings.TrimSpace(a), b))
		}
		return YesNo(strings.Contains(a, b))
	case "length":
		if v := want(Text, 0); v != nil {
			return *v
		}
		return Int(int64(utf8.RuneCountInString(vs[0].Text)))
	}
	return Not("unknown function")
}

// Show writes the rule with the values in place of the names. Hidden names stay names.
func (r *Rule) Show(f Facts, hidden func(string) bool) string {
	var w func(n *node) string
	quote := func(v Value) string {
		if v.Kind == Text {
			return strconv.Quote(short(v.Text))
		}
		return v.String()
	}
	w = func(n *node) string {
		s := ""
		switch n.op {
		case "value":
			s = quote(n.val)
		case "name":
			v, ok := f(n.name)
			switch {
			case !ok || !v.Known():
				s = "[" + n.name + "?]"
			case hidden != nil && hidden(n.name):
				s = "[" + n.name + "]"
			default:
				s = quote(v)
			}
		case "call", "in":
			ps := []string{}
			for _, k := range n.kids {
				if n.name == "missing" {
					ps = append(ps, k.name)
				} else {
					ps = append(ps, w(k))
				}
			}
			if n.op == "in" {
				s = ps[0] + " in (" + strings.Join(ps[1:], ", ") + ")"
			} else {
				s = n.name + "(" + strings.Join(ps, ", ") + ")"
			}
		case "not":
			s = "not " + w(n.kids[0])
		case "neg":
			s = "-" + w(n.kids[0])
		default:
			s = w(n.kids[0]) + " " + n.op + " " + w(n.kids[1])
		}
		if n.in {
			return "(" + s + ")"
		}
		return s
	}
	return w(r.top)
}
