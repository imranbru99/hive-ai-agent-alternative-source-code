package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/flow"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

// stateWord says where a case stands.
func stateWord(r Row) string {
	switch r.S("status") {
	case "ended":
		return r.S("result")
	case "person":
		return "asking"
	case "judging":
		return "judging"
	case "out":
		return "outside"
	}
	return "running"
}

// Fact is a value of a case for a page.
type Fact struct {
	Name, Label, Value string
	Hidden             bool
}

func factsOf(t flow.Terms, w flow.Way, vals map[string]rule.Value, all bool) []Fact {
	hide, out := flow.Hidden(t, w), []Fact{}
	for _, f := range flow.Known(t, w) {
		v, ok := vals[f.Name]
		if !ok || f.Name == "started" {
			continue
		}
		x := Fact{Name: f.Name, Label: f.Title(), Value: v.String(), Hidden: hide[f.Name]}
		if x.Hidden && !all {
			x.Value = "hidden"
		}
		out = append(out, x)
	}
	return out
}

type markView struct {
	Row
	Step  string
	Sets  []Fact
	Name  string
	Money string
}

// markText is a mark for a page, without anything the reader must not see.
func markViews(ms []Row, t flow.Terms, w flow.Way, names map[int64]string, all bool) []markView {
	hide, out := flow.Hidden(t, w), []markView{}
	for _, m := range ms {
		v := markView{Row: m}
		if st, ok := w.Find(m.S("step")); ok {
			v.Step = st.Name
		} else {
			for _, k := range t.Conditions {
				if k.Key == m.S("step") {
					v.Step = k.Text
				}
			}
		}
		sets := from[map[string]string](m.S("sets"))
		keys := []string{}
		for k := range sets {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			f := Fact{Name: k, Label: strings.ReplaceAll(k, "_", " "), Value: sets[k], Hidden: hide[k]}
			if f.Hidden && !all {
				f.Value = "hidden"
			}
			v.Sets = append(v.Sets, f)
		}
		if m.I("user_id") > 0 {
			v.Name = names[m.I("user_id")]
			if v.Name == "" {
				v.Name = "Somebody who has left"
			}
		}
		if m.I("cost") > 0 {
			v.Money = Dollars(m.I("cost"))
		}
		out = append(out, v)
	}
	return out
}

func (s *service) caseRoutes() {
	a := s.a
	a.Member("GET /app/cases", "viewer", func(c *ctx) error {
		where, args := "c.workspace_id=?", []any{c.WSID()}
		if id, _ := strconv.ParseInt(c.F("outcome"), 10, 64); id > 0 {
			where, args = where+" AND c.outcome_id=?", append(args, id)
		}
		switch v := c.F("state"); v {
		case flow.Reached, flow.Missed, flow.Unknown:
			where, args = where+" AND c.result=?", append(args, v)
		case "open":
			where += " AND c.status<>'ended'"
		}
		if k := c.F("broke"); k != "" {
			where, args = where+" AND c.broke=? AND c.broke_at=?", append(args, k, c.F("at"))
		}
		if q := c.F("q"); q != "" {
			where, args = where+" AND (instr(lower(c.title),lower(?)) OR c.ref=?)", append(args, q, q)
		}
		pg, _ := strconv.ParseInt(c.F("page"), 10, 64)
		pg = min(max(pg, 1), 100000)
		n := a.DB.Int("SELECT COUNT(*) FROM cases c WHERE "+where, args...)
		rs, err := a.DB.All("SELECT c.id,c.title,c.status,c.result,c.created_at,c.ended_at,c.terms_n,w.n version,w.status wstatus,o.name outcome,o.unit,"+costSQL+" cost FROM cases c JOIN outcomes o ON o.id=c.outcome_id JOIN ways w ON w.id=c.way_id WHERE "+where+" ORDER BY c.id DESC LIMIT 40 OFFSET ?", append(args, (pg-1)*40)...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["state"], r["money"] = stateWord(r), Dollars(r.I("cost"))
		}
		os, _ := a.DB.All("SELECT id,name FROM outcomes WHERE workspace_id=? ORDER BY name", c.WSID())
		q := url.Values{}
		for _, k := range []string{"outcome", "state", "q", "broke", "at"} {
			if c.F(k) != "" {
				q.Set(k, c.F(k))
			}
		}
		page := func(n int64) string {
			q.Set("page", fmt.Sprint(n))
			return "/app/cases?" + q.Encode()
		}
		return c.Render("cases", Row{"Title": "Cases", "Rows": rs, "Outcomes": os, "N": n, "Page": pg, "Prev": page(pg - 1), "Next": page(pg + 1), "HasPrev": pg > 1, "HasNext": pg*40 < n, "Outcome": c.F("outcome"), "State": c.F("state"), "Q": c.F("q"), "Broke": c.F("broke")})
	})
	a.Member("GET /app/cases/new", "editor", func(c *ctx) error {
		os, _ := a.DB.All("SELECT id,name,unit,terms FROM outcomes WHERE workspace_id=? AND status='open' AND live_id>0 ORDER BY name", c.WSID())
		var o Row
		for _, r := range os {
			if r.S("id") == c.F("outcome") || len(os) == 1 {
				o = r
			}
		}
		d := Row{"Title": "New case", "Outcomes": os, "O": o}
		if o != nil {
			d["Title"], d["Fields"] = "New "+o.S("unit"), termsOf(o).Fields
		}
		return c.Render("case_new", d)
	})
	a.Member("POST /app/cases", "editor", func(c *ctx) error {
		oid, _ := strconv.ParseInt(c.F("outcome"), 10, 64)
		var id int64
		var had bool
		if err := s.do(c, func(x *act) error {
			o, err := x.load("outcomes", oid)
			if err != nil {
				return err
			}
			in := map[string]string{}
			for _, f := range termsOf(o).Fields {
				in[f.Name] = c.F("f_" + f.Name)
			}
			id, had, err = x.begin(o, in, c.F("ref"), "person")
			return err
		}); err != nil {
			return err
		}
		msg := "The case has begun."
		if had {
			msg = "A case with this reference exists already. This is it."
		}
		return c.Go(fmt.Sprintf("/app/cases/%d", id), msg)
	})
	a.Member("GET /app/cases/{id}", "viewer", func(c *ctx) error {
		r, err := a.DB.One("SELECT c.*,w.n version,w.steps,w.status wstatus,o.name outcome,o.unit,"+costSQL+" cost FROM cases c JOIN outcomes o ON o.id=c.outcome_id JOIN ways w ON w.id=c.way_id WHERE c.id=? AND c.workspace_id=?", c.ID("id"), c.WSID())
		if err == nil && r == nil {
			err = platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		t, w, st, names := termsOf(r), wayOf(r), from[flow.State](r.S("state")), s.names(c.WSID())
		vs := from[[]flow.Verdict](r.S("verdicts"))
		if r.S("status") != "ended" {
			vs, _ = flow.Judge(t, w, &st, s.today(t))
		}
		ms, err := a.DB.All("SELECT * FROM marks WHERE case_id=? ORDER BY id", r.I("id"))
		if err != nil {
			return err
		}
		asks, err := s.asks(c, false, r.I("id"))
		if err != nil {
			return err
		}
		r["state"] = stateWord(r)
		at, _ := w.Find(st.At)
		began, _ := w.Find(r.S("broke_at"))
		cond, never := "", false
		for _, k := range t.Conditions {
			if k.Key == r.S("broke") {
				cond, never = k.Text, k.Never
			}
		}
		outs, _ := a.DB.All("SELECT * FROM outs WHERE case_id=? ORDER BY id", r.I("id"))
		for _, o := range outs {
			o["money"] = Dollars(o.I("cost"))
			y, _ := w.Find(o.S("step"))
			o["name"] = y.Name
		}
		return c.Render("case", Row{"Title": r.S("title"), "R": r, "Verdicts": vs, "Facts": factsOf(t, w, st.Facts, c.Can("manager")), "Marks": markViews(ms, t, w, names, c.Can("manager")), "Asks": asks, "At": at.Name, "Began": began.Name, "Cond": cond, "Never": never, "Cost": Dollars(r.I("cost")), "Took": took(r.I("ended_at") - r.I("created_at")), "Outs": outs, "Stop": st.Stop,
			"Kept": a.DB.Int("SELECT COALESCE(MAX(id),0) FROM examples WHERE case_id=?", r.I("id"))})
	})
	a.Member("GET /app/cases/{id}/proof.json", "viewer", func(c *ctx) error {
		d, err := s.proof(c.WSID(), c.ID("id"), c.Can("manager"))
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="case-%d.json"`, c.ID("id")))
		return c.JSON(http.StatusOK, d)
	})
	a.Member("POST /app/cases/{id}/stop", "manager", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			r, err := x.load("cases", c.ID("id"))
			if err != nil {
				return err
			}
			if r.S("status") == "ended" {
				return userErr("The case has ended already.")
			}
			if r.S("status") == "out" {
				return userErr("A step is on its way outside. Wait a moment until its result is written down.")
			}
			why := flow.Line(c.F("why"), 200)
			if why == "" {
				return userErr("Say why.")
			}
			d, err := x.open(r)
			if err != nil {
				return err
			}
			d.st.Stop, d.st.At = "Stopped by a person: "+why, ""
			if err := x.Run("UPDATE asks SET status='void' WHERE case_id=? AND status='open'", r.I("id")); err != nil {
				return err
			}
			if err := x.mark(d, "", "stop", d.st.Stop, nil, 0); err != nil {
				return err
			}
			x.audit("Case stopped", r.S("title"))
			for _, k := range d.terms.Conditions { // nobody is asked any more, what is not known stays unknown
				if k.Rule == "" && x.Int("SELECT COUNT(*) FROM asks WHERE case_id=? AND kind='judge' AND step=?", r.I("id"), k.Key) == 0 {
					if _, err := x.Insert("asks", Row{"workspace_id": x.ws, "case_id": r.I("id"), "kind": "judge", "step": k.Key, "question": k.Text, "who": "manager", "due_at": s.now(), "status": "void", "created_at": s.now()}); err != nil {
						return err
					}
				}
			}
			return x.finish(d)
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/cases/%d", c.ID("id")), "Stopped. The conditions were judged with what was known.")
	})
	a.Member("POST /app/cases/{id}/delete", "manager", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			r, err := x.load("cases", c.ID("id"))
			if err != nil {
				return err
			}
			x.audit("Case deleted", fmt.Sprintf("number %d", r.I("id")))
			return x.Run("DELETE FROM cases WHERE id=?", r.I("id")) // what it cost stays counted
		}); err != nil {
			return err
		}
		return c.Go("/app/cases", "The case is deleted with its facts and its record. What it cost stays counted.")
	})
}

// proof is everything that shows why a case ended as it did.
func (s *service) proof(ws, id int64, all bool) (Row, error) {
	r, err := s.a.DB.One("SELECT c.*,w.n version,w.steps,o.name outcome,"+costSQL+" cost FROM cases c JOIN outcomes o ON o.id=c.outcome_id JOIN ways w ON w.id=c.way_id WHERE c.id=? AND c.workspace_id=?", id, ws)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t, w, st := termsOf(r), wayOf(r), from[flow.State](r.S("state"))
	vs := from[[]flow.Verdict](r.S("verdicts"))
	facts, trail := map[string]string{}, []Row{}
	for _, f := range factsOf(t, w, st.Facts, all) {
		facts[f.Name] = f.Value
	}
	ms, _ := s.a.DB.All("SELECT * FROM marks WHERE case_id=? ORDER BY id", id)
	for _, m := range markViews(ms, t, w, s.names(ws), all) {
		sets := map[string]string{}
		for _, f := range m.Sets {
			sets[f.Name] = f.Value
		}
		trail = append(trail, Row{"at": stamp(m.I("created_at")), "step": m.Step, "kind": m.S("kind"), "says": m.S("say"), "sets": sets, "by": m.Name, "cost": plain(m.I("cost"))})
	}
	return Row{"case": id, "title": r.S("title"), "reference": r.S("ref"), "outcome": r.S("outcome"), "outcome_id": r.I("outcome_id"), "state": stateWord(r), "result": r.S("result"), "version": r.I("version"), "edition": r.I("terms_n"), "way": w.Hash(), "began": stamp(r.I("created_at")), "ended": stamp(r.I("ended_at")), "cost": plain(r.I("cost")), "conditions": vs, "facts": facts, "trail": trail}, nil
}

func stamp(n int64) string {
	if n == 0 {
		return ""
	}
	return time.Unix(n, 0).UTC().Format(time.RFC3339)
}

// ---- questions ----

// mayAnswer tells whether a person may answer: whoever is asked, after the time limit also the deputy, and owners always.
func mayAnswer(q Row, rl string, uid int64) bool {
	is := func(who string) bool {
		if id := person(who); id > 0 {
			return id == uid && atLeast(rl, "editor")
		}
		return who != "" && atLeast(rl, who)
	}
	return rl == "owner" || is(q.S("who")) || q.I("passed_at") > 0 && is(q.S("deputy"))
}

// asks lists open questions, all of them or those the reader may answer. With a case, only its own.
func (s *service) asks(c *ctx, mine bool, of ...int64) ([]Row, error) {
	where, args := "q.workspace_id=? AND q.status='open'", []any{c.WSID()}
	if len(of) > 0 {
		where, args = where+" AND q.case_id=?", append(args, of[0])
	}
	rs, err := s.a.DB.All("SELECT q.*,c.title,c.terms,c.state,c.way_id,o.name outcome,(SELECT kind FROM outs WHERE id=q.out_id) outkind FROM asks q JOIN cases c ON c.id=q.case_id JOIN outcomes o ON o.id=c.outcome_id WHERE "+where+" ORDER BY q.due_at,q.id LIMIT 300", args...)
	if err != nil {
		return nil, err
	}
	names, out := s.names(c.WSID()), []Row{}
	for _, q := range rs {
		q["may"] = mayAnswer(q, c.Role, c.UID())
		if mine && q["may"] != true {
			continue
		}
		q["asked"], q["late"] = whoName(names, q.S("who")), q.I("due_at") < s.now()
		if q.I("passed_at") > 0 && q.S("deputy") != "" {
			q["asked"] = q.S("asked") + " and " + whoName(names, q.S("deputy"))
		}
		if q.S("kind") == "step" {
			w, _ := s.a.DB.One("SELECT steps FROM ways WHERE id=?", q.I("way_id"))
			st, _ := wayOf(w).Find(q.S("step"))
			t, way := termsOf(q), wayOf(w)
			q["fields"], q["facts"], q["name"] = st.Answers, factsOf(t, way, from[flow.State](q.S("state")).Facts, c.Can("manager")), st.Name
		}
		out = append(out, q)
	}
	return out, nil
}

func (s *service) askRoutes() {
	a := s.a
	a.Member("GET /app/asks", "viewer", func(c *ctx) error {
		all := c.F("all") != ""
		rs, err := s.asks(c, !all)
		if err != nil {
			return err
		}
		return c.Render("asks", Row{"Title": "Questions", "Rows": rs, "All": all, "Total": a.DB.Int("SELECT COUNT(*) FROM asks WHERE workspace_id=? AND status='open'", c.WSID())})
	})
	a.Member("POST /app/asks/{id}", "editor", func(c *ctx) error {
		var q Row
		if err := s.do(c, func(x *act) (err error) {
			if q, err = x.load("asks", c.ID("id")); err != nil {
				return err
			}
			in := map[string]string{}
			_ = c.F("a")
			for k := range c.R.Form {
				if n, ok := strings.CutPrefix(k, "a_"); ok {
					in[n] = c.F(k)
				}
			}
			return x.answer(q, c.Role, in, c.F("choice"), flow.Line(c.F("note"), 500))
		}); err != nil {
			return err
		}
		if c.F("back") == "asks" {
			return c.Go("/app/asks", "Your answer is written down.")
		}
		return c.Go(fmt.Sprintf("/app/cases/%d", q.I("case_id")), "Your answer is written down.")
	})
}

func (x *act) answer(q Row, rl string, in map[string]string, choice, note string) error {
	if q.S("status") != "open" {
		return userErr("This question has been answered already.")
	}
	if !mayAnswer(q, rl, x.uid) {
		return userErr("This question is meant for somebody else.")
	}
	c, err := x.load("cases", q.I("case_id"))
	if err != nil {
		return err
	}
	d, err := x.open(c)
	if err != nil {
		return err
	}
	if err := x.Run("UPDATE asks SET status='done',user_id=?,done_at=?,note=? WHERE id=?", x.uid, x.s.now(), note, q.I("id")); err != nil {
		return err
	}
	next := x.s.ready
	x.later(x.s.nudge)
	if note != "" {
		note = " Note: " + note
	}
	st, _ := d.way.Find(q.S("step"))
	switch q.S("kind") {
	case "judge":
		say := "Nobody can say."
		switch choice {
		case "yes", "no":
			d.st.Judged[q.S("step")] = rule.YesNo(choice == "yes")
			say = upper(choice) + "."
		case "unknown":
		default:
			return userErr("Choose yes, no or cannot be said.")
		}
		if err := x.mark(d, q.S("step"), "answer", say+note, nil, d.terms.AnswerCost); err != nil {
			return err
		}
	case "step":
		for _, f := range st.Answers {
			v, err := f.Read(in[f.Name])
			if err != nil {
				return told(err)
			}
			if f.Need && !v.Known() {
				return userErr("%s is needed.", f.Title())
			}
			in[f.Name] = v.String()
			if !v.Known() {
				in[f.Name] = ""
			}
		}
		set, _ := d.st.Fill(st, in)
		d.kept.Answers[st.Key] = append(d.kept.Answers[st.Key], only(st.Answers, in))
		if err := x.mark(d, st.Key, "answer", strings.TrimSpace(note), set, d.terms.AnswerCost); err != nil {
			return err
		}
	case "settle":
		o, err := x.load("outs", q.I("out_id"))
		if err != nil {
			return err
		}
		model := o.S("kind") == "model"
		say := map[string]string{"arrived": "It has arrived.", "again": "Sent again with the same delivery number.", "end": "It stays unknown whether it arrived.", "without": "A person answers instead."}[choice]
		if model && choice == "again" {
			say = "The model is asked again. This can cost a second time."
		}
		if say == "" || model && choice == "arrived" || !model && choice == "without" {
			return userErr("Choose how to go on.")
		}
		if err := x.mark(d, st.Key, "answer", say+note, nil, d.terms.AnswerCost); err != nil {
			return err
		}
		x.audit("Uncertain step settled", fmt.Sprintf("case %d: %s", c.I("id"), choice))
		switch choice {
		case "arrived":
			return x.arrivedAt(d, st, o.I("id"), "A person has confirmed that it arrived.")
		case "end":
			d.st.Stop, d.st.At = "Nobody knows whether “"+st.Name+"” took effect.", ""
		case "without":
			st.Over = "person"
			return x.without(d, st, "The first request stays unanswered.")
		case "again":
			var job func()
			if model {
				job, err = x.askModel(d, st)
			} else {
				if k, why, bad := flow.Forbidden(d.terms, d.way, &d.st, x.s.today(d.terms)); bad {
					return userErr("It must not be sent now. “%s”: %s.", k.Text, why)
				}
				job, err = x.deliver(d, st, o.S("token"))
			}
			if err == nil && job != nil {
				x.later(func() { go job() })
			}
			return err
		}
	}
	return x.save(d, next)
}

// ---- interface for programs ----

func bodyJSON(c *ctx, v any) error {
	dec := json.NewDecoder(c.R.Body)
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return userErr("Send a JSON object as described in the documentation.")
	}
	return nil
}

type handed struct {
	Outcome   int64          `json:"outcome"`
	Reference string         `json:"reference"`
	Fields    map[string]any `json:"fields"`
}

func (h handed) texts() (map[string]string, error) {
	out := map[string]string{}
	for k, v := range h.Fields {
		switch v := v.(type) {
		case string:
			out[k] = v
		case json.Number:
			out[k] = v.String()
		case bool:
			out[k] = rule.YesNo(v).String()
		case nil:
		default:
			return nil, userErr("“%s” has to be a text, a number or true and false.", flow.Line(k, 40))
		}
	}
	return out, nil
}

func (s *service) apiRoutes() {
	a := s.a
	a.API("GET /api/v1/outcomes", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT * FROM outcomes WHERE workspace_id=? ORDER BY id", c.WSID())
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			t, m := termsOf(r), s.tally("outcome_id=? AND ended_at>=?", r.I("id"), s.now()-30*86400)
			out = append(out, Row{"id": r.I("id"), "name": r.S("name"), "status": r.S("status"), "edition": r.I("terms_n"), "fields": t.Fields, "conditions": t.Conditions, "last_30_days": Row{"ended": m.I("n"), "reached": m.I("hit"), "missed": m.I("missed"), "unknown": m.I("unknown")}})
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("POST /api/v1/outcomes", "editor", func(*ctx) error {
		return userErr("Outcomes are described and changed by a manager in the panel.")
	})
	a.API("GET /api/v1/cases", "viewer", func(c *ctx) error {
		where, args := "c.workspace_id=?", []any{c.WSID()}
		if v := c.F("outcome"); v != "" {
			where, args = where+" AND c.outcome_id=?", append(args, v)
		}
		if v := c.F("reference"); v != "" {
			where, args = where+" AND c.ref=?", append(args, v)
		}
		if v := c.F("result"); v != "" {
			where, args = where+" AND c.result=?", append(args, v)
		}
		pg, _ := strconv.ParseInt(c.F("page"), 10, 64)
		rs, err := a.DB.All("SELECT c.id,c.outcome_id,c.ref reference,c.title,c.status,c.result,c.created_at,c.ended_at FROM cases c WHERE "+where+" ORDER BY c.id DESC LIMIT 50 OFFSET ?", append(args, (min(max(pg, 1), 100000)-1)*50)...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["state"], r["began"], r["ended"] = stateWord(r), stamp(r.I("created_at")), stamp(r.I("ended_at"))
			delete(r, "status")
			delete(r, "created_at")
			delete(r, "ended_at")
		}
		if rs == nil {
			rs = []Row{}
		}
		return c.JSON(200, Row{"data": rs})
	})
	a.API("GET /api/v1/cases/{id}", "viewer", func(c *ctx) error {
		d, err := s.proof(c.WSID(), c.ID("id"), false)
		if err != nil {
			return err
		}
		return c.JSON(200, d)
	})
	a.API("POST /api/v1/cases", "editor", func(c *ctx) error {
		var h handed
		if err := bodyJSON(c, &h); err != nil {
			return err
		}
		return s.hand(c, h, c.WSID(), c.UID(), "api")
	})
}

func (s *service) hand(c *ctx, h handed, ws, uid int64, origin string) error {
	in, err := h.texts()
	if err != nil {
		return err
	}
	var id int64
	var had bool
	if err := s.change(ws, uid, func(x *act) error {
		o, err := x.load("outcomes", h.Outcome)
		if err != nil {
			return err
		}
		id, had, err = x.begin(o, in, h.Reference, origin)
		return err
	}); err != nil {
		return err
	}
	if had {
		return c.JSON(200, Row{"id": id, "duplicate": true})
	}
	return c.JSON(201, Row{"id": id})
}
