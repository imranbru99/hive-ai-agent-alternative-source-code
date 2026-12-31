package app

import (
	"crypto/hmac"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/flow"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

// ---- kept examples ----

// keep makes an example of an ended case. Secret and personal values get stand-ins that still compare the same.
func (x *act) keep(c Row, want string) (int64, string, error) {
	if c.S("status") != "ended" {
		return 0, "", userErr("Only an ended case can be kept as an example.")
	}
	if !slices.Contains([]string{flow.Reached, flow.Missed, flow.Unknown}, want) {
		return 0, "", userErr("Choose how such a case should end.")
	}
	if x.Int("SELECT COUNT(*) FROM examples WHERE case_id=?", c.I("id")) > 0 {
		return 0, "", userErr("This case is an example already.")
	}
	if x.Int("SELECT COUNT(*) FROM examples WHERE outcome_id=?", c.I("outcome_id")) >= 300 {
		return 0, "", userErr("An outcome can have 300 examples. Delete old ones first.")
	}
	d, err := x.open(c)
	if err != nil {
		return 0, "", err
	}
	cloak, hide := flow.NewCloak(), flow.Hidden(d.terms, d.way)
	ex := flow.Example{In: map[string]rule.Value{}, Day: d.st.Day, Until: x.s.day(d.terms, c.I("ended_at")), Answers: map[string][]map[string]string{}, Found: map[string][]map[string]string{}, Judged: d.st.Judged, Want: want}
	for k, v := range from[map[string]rule.Value](c.S("input")) {
		if w, ok := cloak.Value(v, hide[k]); ok {
			ex.In[k] = w
		}
	}
	kinds := map[string]rule.Kind{}
	for _, f := range flow.Known(d.terms, d.way) {
		kinds[f.Name] = f.Kind
	}
	cover := func(in map[string]string) map[string]string {
		if in == nil {
			return nil
		}
		out := map[string]string{}
		for k, v := range in {
			if kinds[k] == rule.Text {
				out[k] = cloak.Text(v, hide[k])
			} else if !hide[k] {
				out[k] = v
			}
		}
		return out
	}
	for k, l := range d.kept.Answers {
		for _, m := range l {
			ex.Answers[k] = append(ex.Answers[k], cover(m))
		}
	}
	for k, l := range d.kept.Found {
		for _, m := range l {
			ex.Found[k] = append(ex.Found[k], cover(m))
		}
	}
	say := "Kept."
	if p := flow.Play(d.terms, d.way, ex, func(flow.Step, string) map[string]string { return nil }); p.Result != c.S("result") {
		say = fmt.Sprintf("Kept, but played again it ends as %s and not as %s, because values without a harmless stand-in were left out or a step had failed. Look at it before you rely on it.", flow.Word(p.Result), flow.Word(c.S("result")))
	}
	now := x.s.now()
	x.audit("Example kept", fmt.Sprintf("from case %d", c.I("id")))
	id, err := x.Insert("examples", Row{"workspace_id": x.ws, "outcome_id": c.I("outcome_id"), "name": fmt.Sprintf("From case %d", c.I("id")), "data": jsonOf(ex), "case_id": c.I("id"), "user_id": x.uid, "created_at": now, "updated_at": now})
	return id, say, err
}

func (s *service) day(t flow.Terms, at int64) string {
	z, err := time.LoadLocation(t.Zone)
	if err != nil {
		z = time.UTC
	}
	return time.Unix(at, 0).In(z).Format(time.DateOnly)
}

func (s *service) exampleRoutes() {
	a := s.a
	a.Member("POST /app/cases/{id}/keep", "editor", func(c *ctx) error {
		var id int64
		var say string
		if err := s.do(c, func(x *act) error {
			r, err := x.load("cases", c.ID("id"))
			if err != nil {
				return err
			}
			id, say, err = x.keep(r, c.F("want"))
			return err
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/examples/%d", id), say)
	})
	a.Member("GET /app/examples/{id}", "viewer", func(c *ctx) error {
		e, err := a.DB.One("SELECT * FROM examples WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
		if err == nil && e == nil {
			err = platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		o, err := a.DB.One("SELECT * FROM outcomes WHERE id=?", e.I("outcome_id"))
		if err != nil {
			return err
		}
		t, ex := termsOf(o), from[flow.Example](e.S("data"))
		ws, err := a.DB.All("SELECT id,n,status,steps FROM ways WHERE outcome_id=? AND status IN ('draft','waiting','trial','live') ORDER BY n DESC LIMIT 12", o.I("id"))
		if err != nil {
			return err
		}
		missing := []Row{}
		for _, w := range ws {
			way := wayOf(w)
			p := flow.Play(t, way, ex, func(flow.Step, string) map[string]string { return nil })
			w["pass"], w["say"], w["result"], w["verdicts"] = p.Pass, p.Say, p.Result, p.Verdicts
			for _, tr := range p.State.Path {
				st, _ := way.Find(tr.Key)
				if (st.Kind == flow.Person || st.Kind == flow.Model) && len(ex.Answers[st.Key]) == 0 && !slices.ContainsFunc(missing, func(m Row) bool { return m.S("key") == st.Key }) {
					missing = append(missing, Row{"key": st.Key, "x": st, "way": w.I("id"), "n": w.I("n")})
				}
			}
		}
		in := []Fact{}
		for _, f := range t.Fields {
			if v, ok := ex.In[f.Name]; ok {
				in = append(in, Fact{Name: f.Name, Label: f.Title(), Value: v.String(), Hidden: f.Secret})
			}
		}
		ans := []Row{}
		for _, m := range []map[string][]map[string]string{ex.Found, ex.Answers} {
			keys := []string{}
			for k := range m {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				ans = append(ans, Row{"step": k, "list": m[k]})
			}
		}
		return c.Render("example", Row{"Title": e.S("name"), "E": e, "O": o, "Ex": ex, "In": in, "Ways": ws, "Missing": missing, "Answers": ans, "Word": flow.Word(ex.Want)})
	})
	a.Member("POST /app/examples/{id}", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			e, err := x.load("examples", c.ID("id"))
			if err != nil {
				return err
			}
			ex, name, st := from[flow.Example](e.S("data")), flow.Line(c.F("name"), 120), c.F("status")
			if !slices.Contains([]string{flow.Reached, flow.Missed, flow.Unknown}, c.F("want")) || name == "" || st != "on" && st != "off" {
				return userErr("Give the example a name, an ending and a state.")
			}
			ex.Want, ex.Must = c.F("want"), c.F("must")
			if ex.Must != "" {
				if _, err := rule.Parse(ex.Must); err != nil {
					return told(err)
				}
			}
			if st != e.S("status") {
				x.audit("Example "+st, name)
			}
			return x.Run("UPDATE examples SET name=?,status=?,data=?,updated_at=? WHERE id=?", name, st, jsonOf(ex), s.now(), e.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/examples/%d", c.ID("id")), "Saved.")
	})
	a.Member("POST /app/examples/{id}/answer", "editor", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			e, err := x.load("examples", c.ID("id"))
			if err != nil {
				return err
			}
			wid, _ := strconv.ParseInt(c.F("way"), 10, 64)
			w, err := x.load("ways", wid)
			if err != nil || w.I("outcome_id") != e.I("outcome_id") {
				return errors.Join(err, platform.ErrNotFound)
			}
			st, ok := wayOf(w).Find(c.F("step"))
			if !ok || st.Kind != flow.Person && st.Kind != flow.Model {
				return platform.ErrNotFound
			}
			ex, got := from[flow.Example](e.S("data")), map[string]string{}
			for _, f := range st.Answers {
				v, err := f.Read(c.F("a_" + f.Name))
				if err != nil {
					return told(err)
				}
				if v.Known() {
					got[f.Name] = v.String()
				}
			}
			if ex.Answers == nil {
				ex.Answers = map[string][]map[string]string{}
			}
			ex.Answers[st.Key] = []map[string]string{got}
			return x.Run("UPDATE examples SET data=?,updated_at=? WHERE id=?", jsonOf(ex), s.now(), e.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/examples/%d", c.ID("id")), "The example now has an answer for this step. It is your assumption, not something that happened.")
	})
	a.Member("POST /app/examples/{id}/delete", "manager", func(c *ctx) error {
		var o int64
		if err := s.do(c, func(x *act) error {
			e, err := x.load("examples", c.ID("id"))
			if err != nil {
				return err
			}
			o = e.I("outcome_id")
			x.audit("Example deleted", e.S("name"))
			return x.Run("DELETE FROM examples WHERE id=?", e.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", o), "The example is deleted.")
	})
}

// ---- registers ----

func columnName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	n := strings.Trim(b.String(), "_")
	if len(n) > 40 {
		n = strings.Trim(n[:40], "_")
	}
	return n
}

const mostRows = 20000

// readRegister reads a list in CSV. The kinds of the columns follow from their cells.
func readRegister(src, key, secret string) ([]flow.Column, []map[string]string, string, error) {
	first, _, _ := strings.Cut(src, "\n")
	r := csv.NewReader(strings.NewReader(src))
	r.FieldsPerRecord = -1
	if strings.Count(first, ";") > strings.Count(first, ",") {
		r.Comma = ';'
	}
	head, err := r.Read()
	if err != nil {
		return nil, nil, "", userErr("The list needs a first line with the names of the columns.")
	}
	if len(head) < 2 || len(head) > 30 {
		return nil, nil, "", userErr("A register needs 2 to 30 columns.")
	}
	cols, hidden := []flow.Column{}, []string{}
	for _, n := range strings.FieldsFunc(secret, func(r rune) bool { return r == ',' || r == ';' }) {
		hidden = append(hidden, columnName(n))
	}
	for _, h := range head {
		n := columnName(h)
		if !rule.GoodName(n) || slices.ContainsFunc(cols, func(c flow.Column) bool { return c.Name == n }) {
			return nil, nil, "", userErr("The column “%s” needs a name of its own that begins with a letter from a to z.", flow.Line(h, 40))
		}
		cols = append(cols, flow.Column{Name: n, Secret: slices.Contains(hidden, n)})
	}
	for _, h := range hidden {
		if h != "" && !slices.ContainsFunc(cols, func(c flow.Column) bool { return c.Name == h }) {
			return nil, nil, "", userErr("There is no column “%s” that could be secret.", h)
		}
	}
	if key = columnName(key); key == "" {
		key = cols[0].Name
	}
	at := slices.IndexFunc(cols, func(c flow.Column) bool { return c.Name == key })
	if at < 0 {
		return nil, nil, "", userErr("There is no column “%s” to look up with.", key)
	}
	rows, seen := []map[string]string{}, map[string]bool{}
	for line := 2; ; line++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, "", userErr("Line %d cannot be read. Look for a quotation mark that is not closed.", line)
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		if len(rec) != len(cols) {
			return nil, nil, "", userErr("Line %d has %d cells and not %d.", line, len(rec), len(cols))
		}
		k := norm(rec[at])
		if k == "" || seen[k] {
			return nil, nil, "", userErr("Line %d: every row needs a key of its own in the column “%s”.", line, key)
		}
		seen[k] = true
		m := map[string]string{}
		for i, v := range rec {
			m[cols[i].Name] = platform.Trunc(2000, strings.TrimSpace(strings.ToValidUTF8(v, " ")))
		}
		if rows = append(rows, m); len(rows) > mostRows {
			return nil, nil, "", userErr("A register can have %s rows.", platform.Big(mostRows))
		}
	}
	for i := range cols {
		cols[i].Kind = rule.Text
		if i == at {
			continue
		}
		for _, k := range []rule.Kind{rule.Number, rule.Date, rule.Bool} {
			any, all := false, true
			for _, m := range rows {
				v, err := rule.Read(k, m[cols[i].Name])
				if all = all && err == nil; !all {
					break
				}
				any = any || v.Known()
			}
			if any && all {
				cols[i].Kind = k
				break
			}
		}
	}
	return cols, rows, key, nil
}

func (x *act) fillRegister(id int64, rows []map[string]string, key string) error {
	if err := x.Run("DELETE FROM register_rows WHERE register_id=?", id); err != nil {
		return err
	}
	for _, m := range rows {
		if err := x.Run("INSERT INTO register_rows(register_id,k,cells) VALUES(?,?,?)", id, norm(m[key]), jsonOf(m)); err != nil {
			return err
		}
	}
	return nil
}

func upload(c *ctx) (string, error) {
	f, _, err := c.R.FormFile("file")
	if err == nil {
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 5<<20))
		if err != nil {
			return "", err
		}
		if len(b) > 0 {
			return string(b), nil
		}
	} else if !errors.Is(err, http.ErrMissingFile) && !errors.Is(err, http.ErrNotMultipart) {
		return "", userErr("The file could not be read.")
	}
	return c.F("csv"), nil
}

func (s *service) registerRoutes() {
	a := s.a
	a.Member("GET /app/registers", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT r.*,(SELECT COUNT(*) FROM register_rows WHERE register_id=r.id) n FROM registers r WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["cols"] = from[[]flow.Column](r.S("columns"))
		}
		return c.Render("registers", Row{"Title": "Registers", "Rows": rs})
	})
	a.Member("POST /app/registers", "manager", func(c *ctx) error {
		src, err := upload(c)
		if err != nil {
			return err
		}
		name := flow.Line(c.F("name"), 80)
		if name == "" {
			return userErr("Name the register.")
		}
		cols, rows, key, err := readRegister(src, c.F("key"), c.F("secret"))
		if err != nil {
			return err
		}
		var id int64
		if err := s.do(c, func(x *act) error {
			if x.Int("SELECT COUNT(*) FROM registers WHERE workspace_id=?", x.ws) >= 100 {
				return userErr("A workspace can have 100 registers.")
			}
			now := s.now()
			if id, err = x.Insert("registers", Row{"workspace_id": x.ws, "name": name, "keycol": key, "columns": jsonOf(cols), "user_id": x.uid, "created_at": now, "updated_at": now}); err != nil {
				return err
			}
			x.audit("Register added", name)
			return x.fillRegister(id, rows, key)
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/registers/%d", id), fmt.Sprintf("%s read.", upper(plural(int64(len(rows)), "row"))))
	})
	a.Member("GET /app/registers/{id}", "viewer", func(c *ctx) error {
		r, err := a.DB.One("SELECT * FROM registers WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
		if err == nil && r == nil {
			err = platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		cols, q := from[[]flow.Column](r.S("columns")), norm(c.F("q"))
		rs, err := a.DB.All("SELECT cells FROM register_rows WHERE register_id=? AND (?='' OR instr(k,?)>0) ORDER BY id LIMIT 100", r.I("id"), q, q)
		if err != nil {
			return err
		}
		lines, secret := [][]string{}, []string{}
		for _, k := range cols {
			if k.Secret {
				secret = append(secret, k.Name)
			}
		}
		for _, x := range rs {
			m, l := from[map[string]string](x.S("cells")), []string{}
			for _, k := range cols {
				v := m[k.Name]
				if k.Secret && !c.Can("manager") && v != "" {
					v = "hidden"
				}
				l = append(l, v)
			}
			lines = append(lines, l)
		}
		return c.Render("list", Row{"Title": r.S("name"), "R": r, "Cols": cols, "Rows": lines, "N": a.DB.Int("SELECT COUNT(*) FROM register_rows WHERE register_id=?", r.I("id")), "Q": c.F("q"), "Secret": strings.Join(secret, ", ")})
	})
	a.Member("POST /app/registers/{id}", "manager", func(c *ctx) error {
		src, err := upload(c)
		if err != nil {
			return err
		}
		n := 0
		if err := s.do(c, func(x *act) error {
			r, err := x.load("registers", c.ID("id"))
			if err != nil {
				return err
			}
			cols, rows, key, err := readRegister(src, r.S("keycol"), c.F("secret"))
			if err != nil {
				return err
			}
			for _, o := range from[[]flow.Column](r.S("columns")) { // steps rely on the columns they take
				i := slices.IndexFunc(cols, func(k flow.Column) bool { return k.Name == o.Name })
				if i < 0 {
					return userErr("The column “%s” is missing. Steps may rely on it.", o.Name)
				}
				if o.Secret {
					cols[i].Secret = true
				}
				if len(rows) == 0 {
					cols[i].Kind = o.Kind
				}
			}
			n = len(rows)
			x.audit("Register replaced", r.S("name"))
			if err := x.Run("UPDATE registers SET columns=?,updated_at=? WHERE id=?", jsonOf(cols), s.now(), r.I("id")); err != nil {
				return err
			}
			return x.fillRegister(r.I("id"), rows, key)
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/registers/%d", c.ID("id")), fmt.Sprintf("Replaced with %s. Cases that looked something up before keep what they found.", plural(int64(n), "row")))
	})
	a.Member("POST /app/registers/{id}/delete", "manager", func(c *ctx) error {
		if err := s.do(c, func(x *act) error {
			r, err := x.load("registers", c.ID("id"))
			if err != nil {
				return err
			}
			ws, _ := x.All("SELECT steps FROM ways WHERE workspace_id=? AND status IN ('live','trial')", x.ws)
			for _, w := range ws {
				if slices.ContainsFunc(wayOf(w), func(y flow.Step) bool { return y.Kind == flow.Lookup && y.Register == r.I("id") }) {
					return userErr("A version in force or on trial looks things up here. Put another one in force first.")
				}
			}
			x.audit("Register deleted", r.S("name"))
			return x.Run("DELETE FROM registers WHERE id=?", r.I("id"))
		}); err != nil {
			return err
		}
		return c.Go("/app/registers", "The register is deleted.")
	})
}

// ---- webhooks ----

func (s *service) doorRoutes() {
	a := s.a
	a.Member("POST /app/outcomes/{id}/doors", "manager", func(c *ctx) error {
		name, token, secret := flow.Line(c.F("name"), 80), platform.Token(24), platform.Token(32)
		if name == "" {
			return userErr("Name the program that will send cases.")
		}
		var o Row
		if err := s.do(c, func(x *act) (err error) {
			if o, err = x.load("outcomes", c.ID("id")); err != nil {
				return err
			}
			if x.Int("SELECT COUNT(*) FROM doors WHERE outcome_id=?", o.I("id")) >= 20 {
				return userErr("An outcome can have 20 addresses.")
			}
			x.audit("Webhook address made", o.S("name")+": "+name)
			_, err = x.Insert("doors", Row{"workspace_id": x.ws, "outcome_id": o.I("id"), "name": name, "hash": platform.Hash(token), "secret": a.Seal(secret), "user_id": x.uid, "created_at": s.now()})
			return err
		}); err != nil {
			return err
		}
		return c.Render("door", Row{"Title": "Address for “" + name + "”", "O": o, "URL": a.Cfg.BaseURL + "/webhooks/cases/" + token, "Secret": secret, "Fields": termsOf(o).Fields})
	})
	a.Member("POST /app/doors/{id}/delete", "manager", func(c *ctx) error {
		var o int64
		if err := s.do(c, func(x *act) error {
			d, err := x.load("doors", c.ID("id"))
			if err != nil {
				return err
			}
			o = d.I("outcome_id")
			x.audit("Webhook address closed", d.S("name"))
			return x.Run("DELETE FROM doors WHERE id=?", d.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/outcomes/%d", o), "The address is closed.")
	})
	a.Public("POST /webhooks/cases/{token}", func(c *ctx) error {
		fail := func(code int, say string) error { return c.JSON(code, Row{"error": say}) }
		if !a.Allow("door:"+c.IP(), 300, time.Minute) {
			return fail(429, "too many requests")
		}
		d, _ := a.DB.One("SELECT d.*,w.status wstatus FROM doors d JOIN workspaces w ON w.id=d.workspace_id WHERE hash=?", platform.Hash(c.R.PathValue("token")))
		if d == nil || d.S("wstatus") != "active" {
			return fail(404, "not found")
		}
		body, err := io.ReadAll(io.LimitReader(c.R.Body, 1<<20))
		if err != nil {
			return fail(400, "the request could not be read")
		}
		var at int64
		for _, p := range strings.Split(c.R.Header.Get("Plumbline-Signature"), ",") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(p), "t="); ok {
				at, _ = strconv.ParseInt(v, 10, 64)
			}
		}
		if diff := time.Now().Unix() - at; diff > 300 || diff < -300 || !hmac.Equal([]byte(Sign(a.Open(d.S("secret")), at, body)), []byte(strings.ReplaceAll(c.R.Header.Get("Plumbline-Signature"), " ", ""))) {
			return fail(401, "the signature is missing, wrong or older than five minutes")
		}
		var h handed
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.UseNumber()
		if dec.Decode(&h) != nil || strings.TrimSpace(h.Reference) == "" {
			return fail(422, "send a JSON object with reference and fields. The reference keeps a repeated message from becoming a second case")
		}
		h.Outcome = d.I("outcome_id")
		_, _ = a.DB.Run("UPDATE doors SET uses=uses+1,used_at=? WHERE id=?", s.now(), d.I("id"))
		err = s.hand(c, h, d.I("workspace_id"), 0, "webhook")
		var ue platform.UserError
		if errors.As(err, &ue) {
			return fail(422, ue.Error())
		}
		return err
	})
}
