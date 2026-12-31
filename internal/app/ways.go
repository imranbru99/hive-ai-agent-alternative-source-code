package app

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/agent"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/flow"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

func (x *act) registers() []flow.Register {
	rs, _ := x.All("SELECT * FROM registers WHERE workspace_id=? ORDER BY name", x.ws)
	out := []flow.Register{}
	for _, r := range rs {
		out = append(out, flow.Register{ID: r.I("id"), Name: r.S("name"), Key: r.S("keycol"), Columns: from[[]flow.Column](r.S("columns"))})
	}
	return out
}

// draft adds a version nobody has approved.
func (x *act) draft(outcome, of int64, w flow.Way, note, origin string) (int64, error) {
	n := x.Int("SELECT COALESCE(MAX(n),0)+1 FROM ways WHERE outcome_id=?", outcome)
	if n > 500 {
		return 0, userErr("An outcome can have 500 versions.")
	}
	touched := []int64{}
	if origin == "person" {
		touched = append(touched, x.uid)
	}
	return x.Insert("ways", Row{"workspace_id": x.ws, "outcome_id": outcome, "n": n, "steps": jsonOf(w), "note": flow.Line(note, 300), "origin": origin, "from_id": of, "user_id": x.uid, "touched": jsonOf(touched), "created_at": x.s.now()})
}

func (s *service) way(c *ctx) (Row, Row, error) {
	w, err := s.a.DB.One("SELECT * FROM ways WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
	if err == nil && w == nil {
		err = platform.ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	o, err := s.a.DB.One("SELECT * FROM outcomes WHERE id=?", w.I("outcome_id"))
	return w, o, err
}

// label names what steps point at.
func (s *service) label(ws int64) func(string, int64) string {
	names := s.names(ws)
	return func(kind string, id int64) string {
		if k, who, ok := strings.Cut(kind, ":"); ok && k == flow.Person {
			return whoName(names, who)
		}
		table := map[string]string{flow.Lookup: "registers", flow.Model: "engines", flow.Send: "receivers"}[kind]
		if table == "" {
			return ""
		}
		if r, _ := s.a.DB.One("SELECT name FROM "+table+" WHERE id=? AND workspace_id=?", id, ws); r != nil {
			return "“" + r.S("name") + "”"
		}
		return "something that is gone"
	}
}

// sound checks a version as a whole: its form, and that everything it points at exists in this workspace.
func (x *act) sound(w flow.Way, t flow.Terms) error {
	if err := w.Tidy(t); err != nil {
		return told(err)
	}
	for _, s := range w {
		table, ids := "", []int64{}
		switch s.Kind {
		case flow.Lookup:
			table, ids = "registers", []int64{s.Register}
		case flow.Model:
			table, ids = "engines", []int64{s.Engine}
			if s.Over == "cheaper" {
				ids = append(ids, s.Cheaper)
			}
		case flow.Send:
			table, ids = "receivers", []int64{s.Receiver}
		case flow.Person:
			for _, p := range []string{s.Who, s.Deputy} {
				if id := person(p); id > 0 && !atLeast(role(x, x.ws, id), "editor") {
					return userErr("Step “%s” asks somebody who cannot answer. Choose another person.", s.Name)
				}
			}
		}
		for _, id := range ids {
			if x.Int("SELECT COUNT(*) FROM "+table+" WHERE id=? AND workspace_id=?", id, x.ws) == 0 {
				return userErr("Step “%s” uses something that is no longer there.", s.Name)
			}
		}
	}
	return nil
}

// rehearse plays all kept examples on a version.
func rehearse(db reader, ws, outcome int64, t flow.Terms, w flow.Way) ([]Row, int) {
	rs, _ := db.All("SELECT * FROM examples WHERE outcome_id=? AND status='on' ORDER BY id", outcome)
	bad := 0
	for _, r := range rs {
		p := flow.Play(t, w, from[flow.Example](r.S("data")), func(s flow.Step, key string) map[string]string {
			g, _ := db.One("SELECT cells FROM register_rows WHERE k=? AND register_id=(SELECT id FROM registers WHERE id=? AND workspace_id=?)", norm(key), s.Register, ws)
			if g == nil {
				return nil
			}
			return taken(s, from[map[string]string](g.S("cells")))
		})
		r["pass"], r["say"], r["result"] = p.Pass, p.Say, p.Result
		if !p.Pass {
			bad++
		}
	}
	return rs, bad
}

// approve tells whether this person may decide about a version: a manager who has not worked on it. If there is only
// one manager or owner, nobody else could, and that person may.
func (x *act) approve(w Row) error {
	if !slices.Contains(from[[]int64](w.S("touched")), x.uid) {
		return nil
	}
	if n := x.Int("SELECT COUNT(*) FROM members m JOIN users u ON u.id=m.user_id AND u.status='active' WHERE m.workspace_id=? AND m.role IN ('manager','owner')", x.ws); n > 1 {
		return userErr("You have worked on this version yourself. Another manager or an owner has to approve it.")
	}
	return nil
}

func (x *act) version(c *ctx, states ...string) (Row, Row, error) {
	w, err := x.load("ways", c.ID("id"))
	if err != nil {
		return nil, nil, err
	}
	if !slices.Contains(states, w.S("status")) {
		return nil, nil, userErr("This version is in another state now. Open the page again.")
	}
	o, err := x.load("outcomes", w.I("outcome_id"))
	return w, o, err
}

func (x *act) tested(o, w Row) (string, error) {
	if err := x.approve(w); err != nil {
		return "", err
	}
	t := termsOf(o)
	if err := x.sound(wayOf(w), t); err != nil {
		return "", err
	}
	all, bad := rehearse(x, x.ws, o.I("id"), t, wayOf(w))
	if bad > 0 {
		return "", userErr("%d of %d kept examples do not end as they should on this version. It cannot be used yet.", bad, len(all))
	}
	return plural(int64(len(all)), "example"), nil
}

func (s *service) wayRoutes() {
	a := s.a
	at := func(w Row) string { return fmt.Sprintf("/app/ways/%d", w.I("id")) }
	a.Member("POST /app/outcomes/{id}/ways", "editor", func(c *ctx) error {
		var id int64
		if err := s.do(c, func(x *act) error {
			o, err := x.load("outcomes", c.ID("id"))
			if err != nil {
				return err
			}
			of, _ := strconv.ParseInt(c.F("from"), 10, 64)
			if of == 0 { // drawn anew from the conditions
				id, err = x.draft(o.I("id"), 0, flow.Draw(termsOf(o), x.registers()), "Drawn by the program from the conditions", "program")
				return err
			}
			w, err := x.load("ways", of)
			if err != nil || w.I("outcome_id") != o.I("id") {
				return errors.Join(err, platform.ErrNotFound)
			}
			id, err = x.draft(o.I("id"), of, wayOf(w), "Changed from version "+w.S("n"), "person")
			return err
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/ways/%d", id), "This is a draft. Nothing runs on it until somebody has approved it.")
	})
	a.Member("POST /app/outcomes/{id}/suggest", "editor", func(c *ctx) error {
		var id int64
		if err := s.do(c, func(x *act) error {
			o, err := x.load("outcomes", c.ID("id"))
			if err != nil {
				return err
			}
			if o.I("live_id") == 0 {
				return userErr("There is no way in force that could be improved.")
			}
			w, err := x.load("ways", o.I("live_id"))
			if err != nil {
				return err
			}
			nw, note, err := flow.Propose(termsOf(o), wayOf(w), c.F("cond"))
			if err != nil {
				return told(err)
			}
			id, err = x.draft(o.I("id"), w.I("id"), nw, note, "program")
			return err
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/ways/%d", id), "The program has written a proposal as a draft. Test it with the kept examples before anybody approves it.")
	})
	a.Member("POST /app/outcomes/{id}/ask-model", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error { return x.askProposal(c.ID("id"), c.F("engine"), c.F("cond")) }); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", c.ID("id")), "The model is asked. Its proposal appears here as a draft, if it can be used.")
	})
	a.Member("GET /app/ways/{id}", "viewer", func(c *ctx) error {
		w, o, err := s.way(c)
		if err != nil {
			return err
		}
		t, way, name := termsOf(o), wayOf(w), s.label(c.WSID())
		problem := ""
		if w.S("status") != "old" && w.S("status") != "refused" {
			if err := s.change(c.WSID(), c.UID(), func(x *act) error { return x.sound(slices.Clone(way), t) }); err != nil {
				problem = err.Error()
			}
		}
		base, _ := a.DB.One("SELECT id,n,steps FROM ways WHERE id=? AND outcome_id=?", w.I("from_id"), o.I("id"))
		if base == nil && o.I("live_id") > 0 && o.I("live_id") != w.I("id") {
			base, _ = a.DB.One("SELECT id,n,steps FROM ways WHERE id=?", o.I("live_id"))
		}
		diff := []string{}
		if base != nil {
			diff = flow.Differences(wayOf(base), way, name)
		}
		exs, bad := rehearse(a.DB, c.WSID(), o.I("id"), t, way)
		mayDecide := false
		_ = s.change(c.WSID(), c.UID(), func(x *act) error { mayDecide = c.Can("manager") && x.approve(w) == nil; return nil })
		return c.Render("way", Row{"Title": fmt.Sprintf("Version %d of “%s”", w.I("n"), o.S("name")), "W": w, "O": o, "Steps": s.steps(way, name), "Draw": Picture(way), "Problem": problem, "Base": base, "Diff": diff, "Examples": exs, "Bad": bad,
			"MayDecide": mayDecide, "Names": s.names(c.WSID()), "T": s.tally("way_id=?", w.I("id")), "Kinds": flow.Kinds, "Trial": s.trial(o)})
	})
	a.Member("GET /app/ways/{id}/steps/{key}", "editor", func(c *ctx) error { return s.stepForm(c) })
	a.Member("POST /app/ways/{id}/steps/{key}", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			w, o, err := x.version(c, "draft")
			if err != nil {
				return err
			}
			if c.F("rev") != w.S("rev") {
				return userErr("Somebody has changed this draft in the meantime. Open the step again.")
			}
			way, st := wayOf(w), readStep(c)
			if st.Name == "" {
				return userErr("Name the step.")
			}
			key := c.R.PathValue("key")
			if key == "new" {
				if !slices.ContainsFunc(flow.Kinds, func(k [2]string) bool { return k[0] == st.Kind }) {
					return userErr("Choose the kind of the step.")
				}
				for n := len(way) + 1; ; n++ {
					st.Key = fmt.Sprintf("%s_%d", st.Kind, n)
					if _, ok := way.Find(st.Key); !ok {
						break
					}
				}
				if way, err = flow.Insert(way, c.F("after"), st); err != nil {
					return told(err)
				}
			} else {
				i := slices.IndexFunc(way, func(y flow.Step) bool { return y.Key == key })
				if i < 0 {
					return platform.ErrNotFound
				}
				st.Key, st.Kind = way[i].Key, way[i].Kind
				way[i] = st
			}
			for _, y := range way { // every single step has to be readable, also in a draft
				if _, err := rule.Parse(y.Rule); y.Rule != "" && err != nil {
					return told(fmt.Errorf("%s: %w", y.Name, err))
				}
			}
			return x.edit(w, o, way)
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/ways/%d", c.ID("id")), "The step is saved.")
	})
	a.Member("POST /app/ways/{id}/steps/{key}/delete", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			w, o, err := x.version(c, "draft")
			if err != nil {
				return err
			}
			way, err := flow.Remove(wayOf(w), c.R.PathValue("key"))
			if err != nil {
				return told(err)
			}
			return x.edit(w, o, way)
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/ways/%d", c.ID("id")), "The step is taken out.")
	})
	a.Member("POST /app/ways/{id}/note", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			w, _, err := x.version(c, "draft")
			if err != nil {
				return err
			}
			return x.Run("UPDATE ways SET note=? WHERE id=?", flow.Line(c.F("note"), 300), w.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/ways/%d", c.ID("id")), "Saved.")
	})
	a.Member("POST /app/ways/{id}/delete", "editor", func(c *ctx) error {
		var o Row
		if err := s.do(c, func(x *act) error {
			w, out, err := x.version(c, "draft", "refused")
			if err != nil {
				return err
			}
			o = out
			return x.Run("DELETE FROM ways WHERE id=?", w.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", o.I("id")), "The draft is deleted.")
	})
	decide := func(pattern, min string, fn func(*ctx, *act) (string, error)) {
		a.Member("POST /app/ways/{id}/"+pattern, min, func(c *ctx) error {
			msg := ""
			if err := s.do(c, func(x *act) (err error) { msg, err = fn(c, x); return err }); err != nil {
				return err
			}
			return c.Go(fmt.Sprintf("/app/ways/%d", c.ID("id")), msg)
		})
	}
	decide("submit", "editor", func(c *ctx, x *act) (string, error) {
		w, o, err := x.version(c, "draft")
		if err != nil {
			return "", err
		}
		way := wayOf(w)
		if err := x.sound(way, termsOf(o)); err != nil {
			return "", err
		}
		x.tell("manager", fmt.Sprintf("Version %d of “%s” waits for approval", w.I("n"), platform.Trunc(60, o.S("name"))), at(w))
		x.audit("Version submitted", fmt.Sprintf("%s, version %d", o.S("name"), w.I("n")))
		return "It waits for a manager.", x.Run("UPDATE ways SET status='waiting',steps=? WHERE id=?", jsonOf(way), w.I("id"))
	})
	decide("reopen", "editor", func(c *ctx, x *act) (string, error) {
		w, _, err := x.version(c, "waiting")
		if err != nil {
			return "", err
		}
		return "It is a draft again.", x.Run("UPDATE ways SET status='draft' WHERE id=?", w.I("id"))
	})
	decide("refuse", "manager", func(c *ctx, x *act) (string, error) {
		w, o, err := x.version(c, "waiting")
		if err != nil {
			return "", err
		}
		why := flow.Line(c.F("why"), 300)
		if why == "" {
			return "", userErr("Say why.")
		}
		x.audit("Version refused", fmt.Sprintf("%s, version %d: %s", o.S("name"), w.I("n"), why))
		return "Refused. The reason is kept.", x.Run("UPDATE ways SET status='refused',why=?,decided_by=?,decided_at=? WHERE id=?", why, x.uid, x.s.now(), w.I("id"))
	})
	share := func(c *ctx) (int64, error) {
		n, err := strconv.ParseInt(c.F("share"), 10, 64)
		if err != nil || n < 1 || n > 90 {
			return 0, userErr("The trial can get 1 to 90 percent of the new cases.")
		}
		return n, nil
	}
	decide("try", "manager", func(c *ctx, x *act) (string, error) {
		n, err := share(c)
		if err != nil {
			return "", err
		}
		w, o, err := x.version(c, "waiting")
		if err != nil {
			return "", err
		}
		if o.I("live_id") == 0 {
			return "", userErr("There is no version in force to compare with. Put this one in force.")
		}
		if o.I("trial_id") > 0 {
			return "", userErr("Another version is on trial. End that trial first, or nobody could compare.")
		}
		say, err := x.tested(o, w)
		if err != nil {
			return "", err
		}
		x.audit("Trial started", fmt.Sprintf("%s, version %d with %d percent", o.S("name"), w.I("n"), n))
		if err := x.Run("UPDATE outcomes SET trial_id=?,share=?,trial_at=? WHERE id=?", w.I("id"), n, x.s.now(), o.I("id")); err != nil {
			return "", err
		}
		return fmt.Sprintf("On trial after passing %s. About %d of 100 new cases go this way.", say, n), x.Run("UPDATE ways SET status='trial',decided_by=?,decided_at=? WHERE id=?", x.uid, x.s.now(), w.I("id"))
	})
	decide("share", "manager", func(c *ctx, x *act) (string, error) {
		n, err := share(c)
		if err != nil {
			return "", err
		}
		w, o, err := x.version(c, "trial")
		if err != nil {
			return "", err
		}
		x.audit("Trial share changed", fmt.Sprintf("%s, version %d: %d to %d percent", o.S("name"), w.I("n"), o.I("share"), n))
		return fmt.Sprintf("From now on, about %d of 100 new cases go this way. Cases that have begun stay where they are.", n), x.Run("UPDATE outcomes SET share=? WHERE id=?", n, o.I("id"))
	})
	decide("end", "manager", func(c *ctx, x *act) (string, error) {
		w, o, err := x.version(c, "trial")
		if err != nil {
			return "", err
		}
		x.audit("Trial ended", fmt.Sprintf("%s, version %d", o.S("name"), w.I("n")))
		if err := x.Run("UPDATE outcomes SET trial_id=0,share=0 WHERE id=?", o.I("id")); err != nil {
			return "", err
		}
		return "The trial has ended. Its running cases go on to their end on this version.", x.Run("UPDATE ways SET status='waiting' WHERE id=?", w.I("id"))
	})
	decide("force", "manager", func(c *ctx, x *act) (string, error) {
		w, o, err := x.version(c, "waiting", "trial")
		if err != nil {
			return "", err
		}
		if t := o.I("trial_id"); t > 0 && t != w.I("id") {
			return "", userErr("Another version is on trial. End that trial first.")
		}
		say, err := x.tested(o, w)
		if err != nil {
			return "", err
		}
		x.audit("Version in force", fmt.Sprintf("%s, version %d", o.S("name"), w.I("n")))
		return fmt.Sprintf("In force after passing %s. New cases go this way.", say), x.force(o, w)
	})
	decide("back", "manager", func(c *ctx, x *act) (string, error) {
		w, o, err := x.version(c, "old")
		if err != nil {
			return "", err
		}
		if !w.B("was_live") {
			return "", userErr("Only a version that was in force can be put back.")
		}
		if o.I("trial_id") > 0 {
			return "", userErr("Another version is on trial. End that trial first.")
		}
		all, bad := rehearse(x, x.ws, o.I("id"), termsOf(o), wayOf(w))
		x.audit("Version put back", fmt.Sprintf("%s, version %d", o.S("name"), w.I("n")))
		msg := "Put back. New cases go this way again."
		if bad > 0 {
			msg += fmt.Sprintf(" Note that %d of %d kept examples do not end as they should on it.", bad, len(all))
		}
		return msg, x.force(o, w)
	})
}

func (x *act) force(o, w Row) error {
	now := x.s.now()
	if err := x.Run("UPDATE ways SET status='old' WHERE outcome_id=? AND status='live'", o.I("id")); err != nil {
		return err
	}
	if err := x.Run("UPDATE ways SET status='live',was_live=1,decided_by=?,decided_at=? WHERE id=?", x.uid, now, w.I("id")); err != nil {
		return err
	}
	return x.Run("UPDATE outcomes SET live_id=?,trial_id=0,share=0 WHERE id=?", w.I("id"), o.I("id"))
}

func (x *act) edit(w, o Row, way flow.Way) error {
	touched := from[[]int64](w.S("touched"))
	if !slices.Contains(touched, x.uid) {
		touched = append(touched, x.uid)
	}
	b := jsonOf(way)
	if len(b) > 200000 {
		return userErr("This version is too large.")
	}
	return x.Run("UPDATE ways SET steps=?,touched=?,rev=rev+1 WHERE id=?", b, jsonOf(touched), w.I("id"))
}

func readStep(c *ctx) flow.Step {
	num := func(k string) int64 { n, _ := strconv.ParseInt(c.F(k), 10, 64); return n }
	st := flow.Step{Name: flow.Line(c.F("name"), 60), Kind: c.F("kind"), Next: c.F("next"), Most: int(num("most"))}
	switch st.Kind {
	case flow.Calc:
		st.Rule, st.Set = c.F("rule"), c.F("set")
	case flow.Check:
		st.Rule, st.Else, st.Unsure = c.F("rule"), c.F("else"), c.F("unsure")
	case flow.Lookup:
		st.Register, st.By = num("register"), c.F("by")
		for _, v := range c.R.Form["take"] { // column|kind|secret
			p := strings.Split(v, "|")
			if len(p) == 3 {
				fact := strings.TrimSpace(c.R.FormValue("fact_" + p[0]))
				if fact == "" {
					fact = p[0]
				}
				st.Take = append(st.Take, flow.Pair{Column: p[0], Fact: fact, Kind: rule.Kind(p[1]), Secret: p[2] == "true"})
			}
		}
	case flow.Person:
		st.Ask, st.Who, st.Deputy, st.Hours, st.Answers = c.F("ask"), c.F("who"), c.F("deputy"), num("hours"), readFields(c, "a")
	case flow.Model:
		st.Ask, st.Engine, st.Over, st.Give, st.Answers = c.F("ask"), num("engine"), c.F("over"), slices.Clone(c.R.Form["give"]), readFields(c, "a")
		if st.Over == "cheaper" {
			st.Cheaper = num("cheaper")
		}
	case flow.Send:
		st.Receiver, st.Give = num("receiver"), slices.Clone(c.R.Form["give"])
	}
	return st
}

func (s *service) stepForm(c *ctx) error {
	w, o, err := s.way(c)
	if err != nil {
		return err
	}
	if w.S("status") != "draft" {
		return userErr("Only a draft can be changed. Make a new version from this one.")
	}
	way, t := wayOf(w), termsOf(o)
	st := flow.Step{Kind: c.F("kind"), Hours: 24, Who: "editor", Deputy: "manager", Over: "person"}
	key, title := c.R.PathValue("key"), "New step"
	if key != "new" {
		ok := false
		if st, ok = way.Find(key); !ok {
			return platform.ErrNotFound
		}
		title = "Step “" + st.Name + "”"
	} else if !slices.ContainsFunc(flow.Kinds, func(k [2]string) bool { return k[0] == st.Kind }) {
		st.Kind = flow.Person
	}
	for range 2 {
		st.Answers = append(slices.Clone(st.Answers), flow.Field{Kind: rule.Text})
	}
	ws := c.WSID()
	regs, _ := s.a.DB.All("SELECT * FROM registers WHERE workspace_id=? ORDER BY name", ws)
	for _, r := range regs {
		cols := []Row{}
		for _, k := range from[[]flow.Column](r.S("columns")) {
			y := Row{"name": k.Name, "kind": string(k.Kind), "secret": k.Secret, "on": false, "fact": k.Name}
			for _, p := range st.Take {
				if p.Column == k.Name && st.Register == r.I("id") {
					y["on"], y["fact"] = true, p.Fact
				}
			}
			cols = append(cols, y)
		}
		r["cols"] = cols
	}
	engines, _ := s.a.DB.All("SELECT id,name FROM engines WHERE workspace_id=? ORDER BY name", ws)
	recv, _ := s.a.DB.All("SELECT id,name FROM receivers WHERE workspace_id=? ORDER BY name", ws)
	known, hide := flow.Known(t, way), flow.Hidden(t, way)
	return c.Render("step", Row{"Title": title, "W": w, "O": o, "X": st, "Key": key, "Way": way, "Known": known, "Hidden": hide, "Registers": regs, "Engines": engines, "Receivers": recv, "People": s.people(ws), "KindName": kindName(st.Kind), "FieldKinds": kinds, "Functions": strings.Join(rule.Functions(), ", ")})
}

func kindName(k string) string {
	for _, x := range flow.Kinds {
		if x[0] == k {
			return x[1]
		}
	}
	return k
}

// steps describes each step in words.
func (s *service) steps(w flow.Way, name func(string, int64) string) []Row {
	to := func(k string) string {
		if st, ok := w.Find(k); ok {
			return "“" + st.Name + "”"
		}
		return "the end"
	}
	out := []Row{}
	for i, x := range w {
		say := ""
		switch x.Kind {
		case flow.Calc:
			say = x.Set + " = " + x.Rule
		case flow.Check:
			say = x.Rule
		case flow.Lookup:
			say = "Looks up " + x.By + " in " + name(flow.Lookup, x.Register)
		case flow.Person:
			say = "Asks " + name(flow.Person+":"+x.Who, 0) + fmt.Sprintf(", %d hours. ", x.Hours)
			if x.Deputy != "" {
				say += "After that also " + name(flow.Person+":"+x.Deputy, 0) + ". "
			}
			say += "“" + x.Ask + "”"
		case flow.Model:
			say = name(flow.Model, x.Engine) + " reads " + strings.Join(x.Give, ", ") + ". If the money does not suffice: " + map[string]string{"cheaper": "the cheaper " + name(flow.Model, x.Cheaper) + ", then a person", "person": "a person answers", "stop": "the way ends"}[x.Over] + "."
		case flow.Send:
			say = "Sends " + strings.Join(x.Give, ", ") + " to " + name(flow.Send, x.Receiver) + ", after checking what must never happen"
		}
		gives := []string{}
		for _, f := range x.Makes() {
			gives = append(gives, f.Name)
		}
		exits := []Row{}
		for _, e := range x.Exits() {
			exits = append(exits, Row{"when": e[0], "to": to(e[1])})
		}
		out = append(out, Row{"n": i + 1, "x": x, "kind": kindName(x.Kind), "say": say, "gives": strings.Join(gives, ", "), "exits": exits, "most": x.Limit()})
	}
	return out
}

// Picture draws the way as a column of steps with the plumb line through it.
func Picture(w flow.Way) template.HTML {
	var b, over strings.Builder
	const bw, bh, gap, left = 250, 46, 34, 20
	index := map[string]int{}
	for i, s := range w {
		index[s.Key] = i
	}
	end := len(w)
	y := func(i int) int { return 14 + i*(bh+gap) }
	place := func(k string) int {
		if i, ok := index[k]; ok {
			return i
		}
		return end
	}
	arcs := 0
	for i, s := range w {
		fmt.Fprintf(&b, `<g class="k-%s"><rect x="%d" y="%d" width="%d" height="%d" rx="4"/><text x="%d" y="%d">%s</text><text class="sm" x="%d" y="%d">%s</text></g>`, template.HTMLEscapeString(s.Kind), left, y(i), bw, bh, left+14, y(i)+20, template.HTMLEscapeString(platform.Trunc(30, s.Name)), left+14, y(i)+37, template.HTMLEscapeString(kindName(s.Kind)))
		seen := map[int][]string{}
		order := []int{}
		for _, e := range s.Exits() {
			p := place(e[1])
			if _, ok := seen[p]; !ok {
				order = append(order, p)
			}
			seen[p] = append(seen[p], e[0])
		}
		for _, p := range order {
			word := template.HTMLEscapeString(strings.Trim(strings.Join(seen[p], ", "), ", "))
			if p == i+1 {
				fmt.Fprintf(&over, `<path d="M%d %dV%d" marker-end="url(#ar)"/><text class="sm" x="%d" y="%d">%s</text>`, left+bw/2, y(i)+bh, y(p)-3, left+bw/2+8, y(i)+bh+20, word)
				continue
			}
			x := left + bw + 26 + arcs%5*24
			arcs++
			fmt.Fprintf(&over, `<path class="arc" d="M%d %dH%dV%dH%d" marker-end="url(#ar)"/><text class="sm" x="%d" y="%d">%s</text>`, left+bw, y(i)+bh/2+arcs%3*6-6, x, y(p)+bh/2+4, left+bw+3, x+5, y(i)+bh/2+arcs%3*6-9, word)
		}
	}
	h := y(end) + bh + 14
	return template.HTML(fmt.Sprintf(`<svg class="way" viewBox="0 0 470 %d" role="img" aria-label="Drawing of the steps"><defs><marker id="ar" viewBox="0 0 8 8" refX="6" refY="4" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path class="tip" d="M0 0L8 4L0 8z"/></marker></defs>%s%s<g class="k-end"><rect x="%d" y="%d" width="%d" height="%d" rx="23"/><text x="%d" y="%d">The end: is it true?</text></g></svg>`, h, over.String(), b.String(), left, y(end), bw, bh, left+56, y(end)+28))
}

const proposalRules = `You help to improve a business process. You get its conditions, its steps and the condition that broke most often. Propose exactly one additional step.
Answer with one JSON object and nothing else: {"after": key of the step it comes behind or "" for the beginning, "kind": "calc", "check" or "person", "name": short name, "why": one sentence, "rule": for calc and check, "set": name of the result for calc, "ask": the question for person, "answers": names of the answers for person, separated by commas}.
Rules use names of facts, numbers, "texts", yes, no, and, or, not, =, !=, <, >, +, -, *, / and round(x, 2). Names have small letters, digits and _.`

// askProposal asks a model for one step. It gets the conditions and steps, and no data of any case.
func (x *act) askProposal(outcome int64, engine, cond string) error {
	o, err := x.load("outcomes", outcome)
	if err != nil {
		return err
	}
	if o.I("live_id") == 0 {
		return userErr("There is no way in force that could be improved.")
	}
	id, _ := strconv.ParseInt(engine, 10, 64)
	if id == 0 {
		id = x.Int("SELECT MIN(id) FROM engines WHERE workspace_id=?", x.ws)
	}
	e, _ := x.One("SELECT * FROM engines WHERE id=? AND workspace_id=?", id, x.ws)
	m := x.model(e)
	if e == nil || !m.Ready() {
		return userErr("Connect a language model in the settings and add it to the list of models first.")
	}
	if x.Int("SELECT COUNT(*) FROM outs WHERE outcome_id=? AND case_id=0 AND status='sent'", outcome) > 0 {
		return userErr("A model is already working on a proposal.")
	}
	w, err := x.load("ways", o.I("live_id"))
	if err != nil {
		return err
	}
	t, way := termsOf(o), wayOf(w)
	type brief struct {
		Key, Name, Kind, Rule, Question string
		Gives                           []string
	}
	steps := []brief{}
	for _, s := range way {
		b := brief{Key: s.Key, Name: s.Name, Kind: s.Kind, Rule: s.Rule, Question: s.Ask}
		for _, f := range s.Makes() {
			b.Gives = append(b.Gives, f.Name)
		}
		steps = append(steps, b)
	}
	fields := []string{}
	for _, f := range t.Fields {
		fields = append(fields, f.Name)
	}
	task := jsonOf(Row{"outcome": o.S("name"), "input": fields, "conditions": t.Conditions, "steps": steps, "broken": cond})
	most, no := x.afford(t, outcome, 0, e, len(task)+len(proposalRules))
	if no != "" {
		return userErr("%s.", upper(no))
	}
	if err := x.spend("requests"); err != nil {
		return err
	}
	out, err := x.Insert("outs", Row{"workspace_id": x.ws, "outcome_id": outcome, "case_id": 0, "kind": "model", "step": "", "status": "sent", "target": e.I("id"), "token": platform.Token(8), "cost": most, "month": x.s.month(), "created_at": x.s.now()})
	if err != nil {
		return err
	}
	s, ws, uid := x.s, x.ws, x.uid
	x.later(func() { go s.proposal(ws, uid, outcome, w.I("id"), out, m, e, task) })
	return nil
}

func (s *service) proposal(ws, uid, outcome, of, out int64, m agent.Model, e Row, task string) {
	cx, cancel := context.WithTimeout(s.bg, 2*time.Minute)
	defer cancel()
	ans, tokens, err := m.Chat(cx, []agent.Message{{Role: "system", Content: proposalRules}, {Role: "user", Content: task}}, nil)
	err2 := s.change(ws, uid, func(x *act) error {
		o, err0 := x.One("SELECT * FROM outs WHERE id=? AND status='sent'", out)
		if err0 != nil || o == nil {
			return err0
		}
		cost, status, say, href := costOf(tokens, e.I("price")), "done", "The proposal of the model is ready as a draft.", ""
		if tokens <= 0 {
			cost = o.I("cost")
		}
		if err != nil {
			status, say = "failed", upper(err.Error())+". There is no proposal."
			if !arrived(err) {
				cost = 0
			}
		} else {
			r, err := x.load("outcomes", outcome)
			if err != nil {
				return err
			}
			w, err := x.load("ways", of)
			if err != nil {
				return err
			}
			way, note, err := readProposal(ans.Content, wayOf(w))
			if err == nil {
				err = x.sound(way, termsOf(r))
			}
			if err != nil {
				status, say = "failed", "The proposal of the model cannot be used: "+err.Error()
			} else if id, err := x.draft(outcome, of, way, note, "model"); err != nil {
				return err
			} else {
				href = fmt.Sprintf("/app/ways/%d", id)
			}
		}
		if href == "" {
			href = fmt.Sprintf("/app/outcomes/%d", outcome)
		}
		x.later(func() { s.a.Notify(uid, say, href) })
		return x.Run("UPDATE outs SET status=?,cost=?,say=?,ended_at=? WHERE id=?", status, cost, platform.Trunc(300, say), s.now(), out)
	})
	if err2 != nil {
		slog.Error("proposal", "outcome", outcome, "err", err2)
	}
}

// readProposal accepts one step of three harmless kinds. A model can never propose to send something, to ask another
// model, to use another register or to change a condition.
func readProposal(s string, w flow.Way) (flow.Way, string, error) {
	p, ok := reply(s)
	if !ok {
		return nil, "", userErr("the answer is not in the asked form.")
	}
	st := flow.Step{Name: flow.Line(p["name"], 60), Kind: p["kind"], Rule: p["rule"], Next: ""}
	switch st.Kind {
	case flow.Calc:
		st.Set = p["set"]
	case flow.Check:
		// the ways out are joined below: a check changes nothing until a person gives it another way out
	case flow.Person:
		st.Rule, st.Ask, st.Who, st.Deputy, st.Hours = "", flow.Line(p["ask"], 1000), "editor", "manager", 24
		for _, n := range strings.Split(p["answers"], ",") {
			if n = strings.TrimSpace(n); n != "" {
				f := flow.Field{Name: n, Kind: rule.Text}
				for _, o := range w {
					for _, y := range o.Makes() {
						if y.Name == n && y.Kind != "" {
							f = y
						}
					}
				}
				st.Answers = append(st.Answers, f)
			}
		}
	default:
		return nil, "", userErr("only a calculation, a check or a question to a person can be proposed.")
	}
	for n := 1; ; n++ {
		st.Key = fmt.Sprintf("model_%d", n)
		if _, ok := w.Find(st.Key); !ok {
			break
		}
	}
	out, err := flow.Insert(w, p["after"], st)
	if err != nil {
		return nil, "", told(err)
	}
	if st.Kind == flow.Check {
		for i := range out {
			if out[i].Key == st.Key {
				out[i].Else, out[i].Unsure = out[i].Next, out[i].Next
			}
		}
	}
	return out, "Proposed by a model: " + flow.Line(p["why"], 220), nil
}
