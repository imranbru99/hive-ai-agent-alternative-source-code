package app

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/flow"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/odds"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

// csvSafe keeps a spreadsheet from running a cell as a formula.
func csvSafe(s string) string {
	t := strings.TrimLeft(s, " \t\r\n\u00a0\ufeff\u3000")
	if t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0]) || s != "" && strings.ContainsRune("\t\r", rune(s[0])) {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "'" + s
		}
	}
	return s
}

func plural(n int64, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return platform.Big(n) + " " + one + "s"
}

// money reads dollars into millionths.
func money(s, what string) (int64, error) {
	v, err := rule.Read(rule.Number, s)
	if err != nil {
		return 0, userErr("%s has to be an amount like 0.25.", what)
	}
	if !v.Known() {
		return 0, nil
	}
	v = rule.Value{Kind: rule.Number, Num: rule.Round(v.Num, 6), Scale: 6}
	n, err := strconv.ParseInt(strings.Replace(v.String(), ".", "", 1), 10, 64)
	if err != nil || n < 0 || n > 1e12 {
		return 0, userErr("%s has to be an amount from 0 to 1,000,000.", what)
	}
	return n, nil
}

func plain(n int64) string {
	s := strings.TrimRight(fmt.Sprintf("%d.%06d", n/1e6, n%1e6), "0")
	if i := strings.Index(s, "."); len(s)-i < 3 {
		s += strings.Repeat("0", 3-(len(s)-i))
	}
	return s
}

func each(c *ctx, k string, i int) string {
	if v := c.R.Form[k]; i < len(v) {
		return strings.TrimSpace(v[i])
	}
	return ""
}

func readFields(c *ctx, pre string) []flow.Field {
	out := []flow.Field{}
	_ = c.F("name")
	for i := range c.R.Form[pre+"name"] {
		n := each(c, pre+"name", i)
		if n == "" {
			continue
		}
		f := flow.Field{Name: n, Label: each(c, pre+"label", i), Kind: rule.Kind(each(c, pre+"kind", i)), Need: each(c, pre+"need", i) == "yes", Secret: each(c, pre+"secret", i) == "yes"}
		for _, x := range strings.Split(each(c, pre+"choices", i), ";") {
			if x = strings.TrimSpace(x); x != "" {
				f.Choices = append(f.Choices, x)
			}
		}
		out = append(out, f)
	}
	return out
}

func readTerms(c *ctx) (flow.Terms, error) {
	t := flow.Terms{Fields: readFields(c, "f"), Judge: c.F("judge"), Zone: c.F("zone")}
	for i := range c.R.Form["ctext"] {
		if each(c, "ctext", i) == "" && each(c, "crule", i) == "" {
			continue
		}
		t.Conditions = append(t.Conditions, flow.Condition{Key: each(c, "ckey", i), Text: each(c, "ctext", i), Rule: each(c, "crule", i), Never: each(c, "ctype", i) == "never"})
	}
	var err error
	if t.CaseCost, err = money(c.F("case_cost"), "The limit for a case"); err != nil {
		return t, err
	}
	if t.MonthCost, err = money(c.F("month_cost"), "The limit for a month"); err != nil {
		return t, err
	}
	if t.AnswerCost, err = money(c.F("answer_cost"), "The cost of an answer"); err != nil {
		return t, err
	}
	if s := c.F("alarm"); s != "" {
		if t.Alarm, err = strconv.ParseInt(s, 10, 64); err != nil {
			return t, userErr("The alarm is a percentage from 0 to 100.")
		}
	}
	return t, told(t.Tidy())
}

var kinds = [][2]string{{"text", "Text"}, {"number", "Number"}, {"date", "Date"}, {"yesno", "Yes or no"}}

var zones = []string{"UTC", "Europe/London", "Europe/Berlin", "Europe/Paris", "Europe/Istanbul", "Africa/Cairo", "Africa/Lagos", "Africa/Nairobi", "Asia/Dubai", "Asia/Karachi", "Asia/Kolkata", "Asia/Dhaka", "Asia/Singapore", "Asia/Tokyo", "Australia/Sydney", "America/New_York", "America/Chicago", "America/Los_Angeles", "America/Sao_Paulo", "Pacific/Auckland"}

func termsForm(o Row, t flow.Terms) Row {
	for range 2 {
		t.Conditions = append(t.Conditions, flow.Condition{})
	}
	t.Fields = append(t.Fields, flow.Field{Kind: rule.Text})
	zs := slices.Clone(zones)
	if t.Zone != "" && !slices.Contains(zs, t.Zone) {
		zs = append(zs, t.Zone)
	}
	return Row{"O": o, "T": t, "Kinds": kinds, "Zones": zs, "CaseCost": plain(t.CaseCost), "MonthCost": plain(t.MonthCost), "AnswerCost": plain(t.AnswerCost), "Functions": strings.Join(rule.Functions(), ", ")}
}

func (s *service) outcome(c *ctx) (Row, error) {
	o, err := s.a.DB.One("SELECT * FROM outcomes WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
	if err == nil && o == nil {
		err = platform.ErrNotFound
	}
	return o, err
}

// Dot is one case in a drawing.
type Dot struct{ Href, State, Title string }

func (s *service) dots(where string, n int, args ...any) []Dot {
	rs, _ := s.a.DB.All("SELECT id,title,status,result FROM cases WHERE "+where+" ORDER BY id DESC LIMIT "+strconv.Itoa(n), args...)
	out := []Dot{}
	for _, r := range slices.Backward(rs) {
		st := r.S("result")
		if st == "" {
			st = "open"
		}
		out = append(out, Dot{fmt.Sprintf("/app/cases/%d", r.I("id")), st, r.S("title") + ": " + flow.Word(r.S("result"))})
	}
	return out
}

const costSQL = "(SELECT COALESCE(SUM(cost),0) FROM outs WHERE case_id=c.id)+(SELECT COALESCE(SUM(cost),0) FROM marks WHERE case_id=c.id AND kind='answer')"

// tally counts ended cases.
func (s *service) tally(where string, args ...any) Row {
	r, _ := s.a.DB.One("SELECT COUNT(*) n, COALESCE(SUM(result='reached'),0) hit, COALESCE(SUM(result='missed'),0) missed, COALESCE(SUM(result='unknown'),0) unknown, COALESCE(SUM("+costSQL+"),0) cost, COALESCE(AVG(ended_at-created_at),0) secs FROM cases c WHERE status='ended' AND "+where, args...)
	if r == nil {
		r = Row{}
	}
	lo, hi := odds.Range(r.I("hit"), r.I("n"))
	r["low"], r["high"] = fmt.Sprintf("%.0f", lo*100), fmt.Sprintf("%.0f", hi*100)
	if n := r.I("n"); n > 0 {
		r["rate"], r["each"] = fmt.Sprintf("%.0f", float64(r.I("hit"))*100/float64(n)), Dollars(r.I("cost")/n)
	}
	if h := r.I("hit"); h > 0 {
		r["perhit"] = Dollars(r.I("cost") / h)
	}
	r["took"] = took(r.I("secs"))
	return r
}

func took(sec int64) string {
	switch {
	case sec < 60:
		return "under a minute"
	case sec < 7200:
		return plural(sec/60, "minute")
	case sec < 172800:
		return plural(sec/3600, "hour")
	}
	return plural(sec/86400, "day")
}

// trial compares the version on trial with the one in force. Only cases that began during the trial, under the present
// terms, count, so both sides saw the same time and the same conditions.
func (s *service) trial(o Row) Row {
	if o.I("trial_id") == 0 {
		return nil
	}
	side := func(way int64) (Row, int64) {
		w := "c.way_id=? AND c.created_at>=? AND c.terms_n=?"
		return s.tally(w, way, o.I("trial_at"), o.I("terms_n")), s.a.DB.Int("SELECT COUNT(*) FROM cases c WHERE status<>'ended' AND "+w, way, o.I("trial_at"), o.I("terms_n"))
	}
	old, oldOpen := side(o.I("live_id"))
	now, nowOpen := side(o.I("trial_id"))
	r := odds.Compare(old.I("hit"), old.I("n"), now.I("hit"), now.I("n"))
	say := map[string]string{
		"few":    fmt.Sprintf("Too few cases to say anything. Each side needs at least %d ended cases.", odds.Least),
		"open":   "No difference can be shown yet. The range includes zero, so chance alone could explain what you see.",
		"better": "The version on trial reaches the outcome more often. Chance alone is an unlikely explanation.",
		"worse":  "The version on trial reaches the outcome less often. Chance alone is an unlikely explanation.",
	}[r.Say]
	return Row{"Old": old, "New": now, "OldOpen": oldOpen, "NewOpen": nowOpen, "Say": say, "Verdict": r.Say, "Diff": fmt.Sprintf("%+.0f", r.Diff*100), "Low": fmt.Sprintf("%+.0f", r.Low*100), "High": fmt.Sprintf("%+.0f", r.High*100), "Both": old.I("n") > 0 && now.I("n") > 0}
}

// failures groups the ended cases that did not reach the outcome by the condition that broke and the step where it began.
func (s *service) failures(o Row, days int64) []Row {
	rs, _ := s.a.DB.All("SELECT broke,broke_at,COUNT(*) n,COALESCE(SUM(result='unknown'),0) unknown,MAX(id) last,MAX(ended_at) at,terms_n,way_id FROM cases WHERE outcome_id=? AND status='ended' AND result<>'reached' AND ended_at>=? GROUP BY broke,broke_at,terms_n ORDER BY n DESC,last DESC LIMIT 50", o.I("id"), s.now()-days*86400)
	for _, r := range rs {
		l, _ := s.a.DB.One("SELECT title,terms,way_id FROM cases WHERE id=?", r.I("last"))
		t := termsOf(l)
		w, _ := s.a.DB.One("SELECT steps FROM ways WHERE id=?", l.I("way_id"))
		r["title"], r["cond"], r["step"], r["never"] = l.S("title"), "", "", false
		for _, k := range t.Conditions {
			if k.Key == r.S("broke") {
				r["cond"], r["never"] = k.Text, k.Never
			}
		}
		if st, ok := wayOf(w).Find(r.S("broke_at")); ok {
			r["step"] = st.Name
		}
		r["kept"] = s.a.DB.Int("SELECT COUNT(*) FROM examples e JOIN cases c ON c.id=e.case_id WHERE e.outcome_id=? AND c.broke=? AND c.broke_at=?", o.I("id"), r.S("broke"), r.S("broke_at"))
		r["now"] = r.I("terms_n") == o.I("terms_n")
	}
	return rs
}

func (s *service) outcomeRoutes() {
	a := s.a
	a.Member("GET /app/outcomes", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT * FROM outcomes WHERE workspace_id=? ORDER BY status DESC,name", c.WSID())
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["dots"], r["t"] = s.dots("outcome_id=? AND status='ended'", 30, r.I("id")), s.tally("outcome_id=? AND ended_at>=?", r.I("id"), s.now()-30*86400)
			r["open"] = a.DB.Int("SELECT COUNT(*) FROM cases WHERE outcome_id=? AND status<>'ended'", r.I("id"))
			r["conds"] = len(termsOf(r).Conditions)
		}
		return c.Render("outcomes", Row{"Title": "Outcomes", "Rows": rs})
	})
	a.Member("GET /app/outcomes/export.csv", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT * FROM outcomes WHERE workspace_id=? ORDER BY id", c.WSID())
		if err != nil {
			return err
		}
		lines := [][]string{{"outcome", "name", "state", "edition", "ended in 30 days", "reached", "not reached", "unknown", "cost of a case"}}
		for _, r := range rs {
			t := s.tally("outcome_id=? AND ended_at>=?", r.I("id"), s.now()-30*86400)
			lines = append(lines, []string{r.S("id"), r.S("name"), r.S("status"), r.S("terms_n"), t.S("n"), t.S("hit"), t.S("missed"), t.S("unknown"), strings.TrimPrefix(t.S("each"), "$")})
		}
		return sendCSV(c, "outcomes", lines)
	})
	a.Member("GET /app/cases/export.csv", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT c.*,o.name outcome,w.n version,"+costSQL+" cost FROM cases c JOIN outcomes o ON o.id=c.outcome_id JOIN ways w ON w.id=c.way_id WHERE c.workspace_id=? ORDER BY c.id", c.WSID())
		if err != nil {
			return err
		}
		lines := [][]string{{"case", "title", "reference", "outcome", "state", "version", "edition", "began", "ended", "cost in dollars"}}
		for _, r := range rs {
			lines = append(lines, []string{r.S("id"), r.S("title"), r.S("ref"), r.S("outcome"), stateWord(r), r.S("version"), r.S("terms_n"), stamp(r.I("created_at")), stamp(r.I("ended_at")), plain(r.I("cost"))})
		}
		return sendCSV(c, "cases", lines)
	})
	a.Member("GET /app/outcomes/new", "manager", func(c *ctx) error {
		d := termsForm(Row{"unit": "case"}, flow.Terms{Judge: "manager", Zone: "UTC", Fields: []flow.Field{{Kind: rule.Text, Need: true}}, Conditions: []flow.Condition{{}}})
		d["Title"] = "New outcome"
		return c.Render("terms_edit", d)
	})
	a.Member("POST /app/outcomes", "manager", func(c *ctx) error {
		t, err := readTerms(c)
		if err != nil {
			return err
		}
		name, unit := flow.Line(c.F("name"), 120), flow.Line(c.F("unit"), 40)
		if name == "" {
			return userErr("Say in one sentence what has to be true at the end.")
		}
		if unit == "" {
			unit = "case"
		}
		var id int64
		err = s.do(c, func(x *act) error {
			if err := x.room("outcomes", "outcomes"); err != nil {
				return err
			}
			now := s.now()
			if id, err = x.Insert("outcomes", Row{"workspace_id": x.ws, "name": name, "unit": unit, "purpose": platform.Trunc(1000, c.F("purpose")), "terms": jsonOf(t), "user_id": x.uid, "created_at": now}); err != nil {
				return err
			}
			if _, err := x.Insert("terms_log", Row{"outcome_id": id, "n": 1, "terms": jsonOf(t), "user_id": x.uid, "created_at": now}); err != nil {
				return err
			}
			x.audit("Outcome described", name)
			_, err := x.draft(id, 0, flow.Draw(t, x.registers()), "Drawn by the program from the conditions", "program")
			return err
		})
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", id), "The outcome is described. The program has drawn a first way from the conditions. Look at it and change it as you like.")
	})
	a.Member("GET /app/outcomes/{id}", "viewer", func(c *ctx) error {
		o, err := s.outcome(c)
		if err != nil {
			return err
		}
		t, id := termsOf(o), o.I("id")
		ways, err := a.DB.All("SELECT id,n,status,note,origin,created_at,user_id,was_live FROM ways WHERE outcome_id=? ORDER BY n DESC", id)
		if err != nil {
			return err
		}
		warn := ""
		if o.I("live_id") > 0 {
			w, _ := a.DB.One("SELECT steps FROM ways WHERE id=?", o.I("live_id"))
			if err := wayOf(w).Tidy(t); err != nil {
				warn = upper(err.Error()) + ". New cases still run, but what the way does not give stays unknown."
			}
		}
		spent := a.DB.Int("SELECT COALESCE(SUM(cost),0) FROM outs WHERE outcome_id=? AND month=? AND kind='model'", id, s.month())
		doors, _ := a.DB.All("SELECT * FROM doors WHERE outcome_id=? ORDER BY id", id)
		ex, _ := a.DB.All("SELECT id,name,status FROM examples WHERE outcome_id=? ORDER BY id DESC LIMIT 200", id)
		return c.Render("outcome", Row{"Title": o.S("name"), "O": o, "T": t, "Ways": ways, "Warn": warn, "Dots": s.dots("outcome_id=? AND status='ended'", 60, id),
			"Month": s.tally("outcome_id=? AND ended_at>=?", id, s.now()-30*86400), "Trial": s.trial(o), "Failures": s.failures(o, 90), "Spent": Dollars(spent), "Limit": Dollars(t.MonthCost), "CaseLimit": Dollars(t.CaseCost), "AnswerCost": Dollars(t.AnswerCost), "SpentPct": pct(spent, t.MonthCost),
			"Doors": doors, "Examples": ex, "Names": s.names(c.WSID()), "Open": a.DB.Int("SELECT COUNT(*) FROM cases WHERE outcome_id=? AND status<>'ended'", id), "Model": a.DB.Int("SELECT COUNT(*) FROM engines WHERE workspace_id=?", c.WSID()) > 0, "Judge": whoName(nil, t.Judge)})
	})
	a.Member("GET /app/outcomes/{id}/terms", "manager", func(c *ctx) error {
		o, err := s.outcome(c)
		if err != nil {
			return err
		}
		d := termsForm(o, termsOf(o))
		d["Title"] = "Change the conditions"
		return c.Render("terms_edit", d)
	})
	a.Member("POST /app/outcomes/{id}/terms", "manager", func(c *ctx) error {
		t, err := readTerms(c)
		if err != nil {
			return err
		}
		name, unit := flow.Line(c.F("name"), 120), flow.Line(c.F("unit"), 40)
		if name == "" || unit == "" {
			return userErr("Name the outcome and what a case is called.")
		}
		same := false
		err = s.do(c, func(x *act) error {
			o, err := x.load("outcomes", c.ID("id"))
			if err != nil {
				return err
			}
			if c.F("n") != o.S("terms_n") {
				return userErr("Somebody has changed the conditions in the meantime. Open the page again.")
			}
			if err := x.Run("UPDATE outcomes SET name=?,unit=?,purpose=? WHERE id=?", name, unit, platform.Trunc(1000, c.F("purpose")), o.I("id")); err != nil {
				return err
			}
			if same = jsonOf(t) == o.S("terms"); same {
				return nil
			}
			n := o.I("terms_n") + 1
			if _, err := x.Insert("terms_log", Row{"outcome_id": o.I("id"), "n": n, "terms": jsonOf(t), "user_id": x.uid, "created_at": s.now()}); err != nil {
				return err
			}
			x.audit("Conditions changed", fmt.Sprintf("%s, edition %d", name, n))
			return x.Run("UPDATE outcomes SET terms=?,terms_n=? WHERE id=?", jsonOf(t), n, o.I("id"))
		})
		if err != nil {
			return err
		}
		msg := "Saved as a new edition. Cases that are already running keep the conditions they began with."
		if same {
			msg = "Saved. The conditions are unchanged."
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", c.ID("id")), msg)
	})
	a.Member("POST /app/outcomes/{id}/status", "manager", func(c *ctx) error {
		to := c.F("status")
		if to != "open" && to != "closed" {
			return userErr("Choose open or closed.")
		}
		if err := s.do(c, func(x *act) error {
			o, err := x.load("outcomes", c.ID("id"))
			if err != nil {
				return err
			}
			x.audit("Outcome "+to, o.S("name"))
			return x.Run("UPDATE outcomes SET status=? WHERE id=?", to, o.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", c.ID("id")), map[string]string{"open": "It takes new cases again.", "closed": "It takes no new cases. Running ones go on to their end."}[to])
	})
	a.Member("POST /app/outcomes/{id}/delete", "owner", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			o, err := x.load("outcomes", c.ID("id"))
			if err != nil {
				return err
			}
			if flow.Line(c.F("confirm"), 200) != o.S("name") {
				return userErr("Type the name of the outcome to delete it with all its cases.")
			}
			x.audit("Outcome deleted", o.S("name"))
			if err := x.Run("DELETE FROM outs WHERE outcome_id=?", o.I("id")); err != nil {
				return err
			}
			return x.Run("DELETE FROM outcomes WHERE id=?", o.I("id"))
		}); err != nil {
			return err
		}
		return c.Go("/app/outcomes", "The outcome and all its cases are deleted.")
	})
	a.Member("GET /app/outcomes/{id}/cases.csv", "viewer", func(c *ctx) error {
		o, err := s.outcome(c)
		if err != nil {
			return err
		}
		return s.casesCSV(c, o)
	})
	a.Member("GET /app/outcomes/{id}/outcome.json", "viewer", func(c *ctx) error {
		o, err := s.outcome(c)
		if err != nil {
			return err
		}
		ways, _ := a.DB.All("SELECT n,status,note,steps FROM ways WHERE outcome_id=? ORDER BY n", o.I("id"))
		vs := []Row{}
		for _, w := range ways {
			vs = append(vs, Row{"n": w.I("n"), "status": w.S("status"), "note": w.S("note"), "steps": wayOf(w)})
		}
		c.W.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="outcome-%d.json"`, o.I("id")))
		return c.JSON(http.StatusOK, Row{"name": o.S("name"), "unit": o.S("unit"), "purpose": o.S("purpose"), "edition": o.I("terms_n"), "terms": termsOf(o), "versions": vs})
	})
	a.Member("GET /app/failures", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT * FROM outcomes WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		list := []Row{}
		for _, r := range rs {
			if fs := s.failures(r, 90); len(fs) > 0 {
				r["groups"], r["mx"] = fs, fs[0].I("n")
				list = append(list, r)
			}
		}
		return c.Render("failures", Row{"Title": "Failures", "Rows": list})
	})
	a.Member("GET /app/alarms", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT a.*,o.name outcome,u.name person FROM alarms a JOIN outcomes o ON o.id=a.outcome_id LEFT JOIN users u ON u.id=a.user_id AND a.user_id>0 WHERE a.workspace_id=? ORDER BY a.status,a.id DESC LIMIT 200", c.WSID())
		if err != nil {
			return err
		}
		return c.Render("alarms", Row{"Title": "Alarms", "Rows": rs})
	})
	a.Member("POST /app/alarms/{id}", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			r, err := x.load("alarms", c.ID("id"))
			if err != nil {
				return err
			}
			x.audit("Alarm seen", platform.Trunc(120, r.S("say")))
			return x.Run("UPDATE alarms SET status='seen',user_id=?,seen_at=? WHERE id=? AND status='open'", x.uid, s.now(), r.I("id"))
		}); err != nil {
			return err
		}
		return c.Go("/app/alarms", "Marked as seen. If it happens again, a new alarm is raised.")
	})
}

func pct(a, b int64) int64 {
	if b <= 0 {
		return 0
	}
	return min(100, a*100/b)
}

func sendCSV(c *ctx, name string, lines [][]string) error {
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	w := csv.NewWriter(c.W)
	for _, l := range lines {
		for i := range l {
			l[i] = csvSafe(l[i])
		}
		if err := w.Write(l); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func (s *service) casesCSV(c *ctx, o Row) error {
	rs, err := s.a.DB.All("SELECT c.*,w.n version,w.steps,"+costSQL+" cost FROM cases c JOIN ways w ON w.id=c.way_id WHERE c.outcome_id=? ORDER BY c.id", o.I("id"))
	if err != nil {
		return err
	}
	fs := termsOf(o).Fields
	head := []string{"case", "title", "reference", "began", "ended", "result", "version", "edition", "cost in dollars", "condition that broke", "step where it began"}
	for _, f := range fs {
		head = append(head, f.Name)
	}
	lines := [][]string{head}
	for _, r := range rs {
		t, way := termsOf(r), wayOf(r)
		hide, in := flow.Hidden(t, way), from[map[string]rule.Value](r.S("input"))
		for _, f := range fs {
			hide[f.Name] = hide[f.Name] || f.Secret
		}
		cond := ""
		for _, k := range t.Conditions {
			if k.Key == r.S("broke") {
				cond = k.Text
			}
		}
		st, _ := way.Find(r.S("broke_at"))
		line := []string{r.S("id"), r.S("title"), r.S("ref"), stamp(r.I("created_at")), stamp(r.I("ended_at")), flow.Word(r.S("result")), r.S("version"), r.S("terms_n"), plain(r.I("cost")), cond, st.Name}
		for _, f := range fs {
			v := in[f.Name].String()
			if hide[f.Name] && !c.Can("manager") {
				v = "hidden"
			}
			line = append(line, v)
		}
		lines = append(lines, line)
	}
	return sendCSV(c, fmt.Sprintf("cases-%d", o.I("id")), lines)
}

func (s *service) board(c *ctx) (string, Row, error) {
	ws, month := c.WSID(), s.now()-30*86400
	rs, err := s.a.DB.All("SELECT * FROM outcomes WHERE workspace_id=? AND live_id>0 ORDER BY status DESC,id LIMIT 12", ws)
	if err != nil {
		return "", nil, err
	}
	for _, r := range rs {
		r["dots"], r["t"], r["trial"] = s.dots("outcome_id=? AND status='ended'", 40, r.I("id")), s.tally("outcome_id=? AND ended_at>=?", r.I("id"), month), s.trial(r)
	}
	asks, err := s.asks(c, true)
	if err != nil {
		return "", nil, err
	}
	if len(asks) > 6 {
		asks = asks[:6]
	}
	alarms, _ := s.a.DB.All("SELECT * FROM alarms WHERE workspace_id=? AND status='open' ORDER BY id DESC LIMIT 5", ws)
	return "dashboard", Row{"Title": "Is it true at the end?", "Rows": rs, "Asks": asks, "Alarms": alarms, "All": s.tally("workspace_id=? AND ended_at>=?", ws, month),
		"Running": s.dots("workspace_id=? AND status<>'ended'", 200, ws), "RunningN": s.a.DB.Int("SELECT COUNT(*) FROM cases WHERE workspace_id=? AND status<>'ended'", ws), "Any": s.a.DB.Int("SELECT COUNT(*) FROM outcomes WHERE workspace_id=?", ws) > 0}, nil
}
