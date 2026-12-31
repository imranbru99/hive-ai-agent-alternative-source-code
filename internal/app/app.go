// Package app contains the product: outcomes, ways, cases, questions, examples and comparisons.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/flow"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func userErr(f string, a ...any) error { return platform.UserError(fmt.Sprintf(f, a...)) }

// told turns an error of the pure packages into one that people may read.
func told(err error) error {
	if err == nil {
		return nil
	}
	return platform.UserError(upper(err.Error()) + ".")
}

func upper(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

const schema = `
CREATE TABLE IF NOT EXISTS outcomes(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, name TEXT NOT NULL, unit TEXT NOT NULL, purpose TEXT NOT NULL DEFAULT '', terms TEXT NOT NULL, terms_n INTEGER NOT NULL DEFAULT 1, live_id INTEGER NOT NULL DEFAULT 0, trial_id INTEGER NOT NULL DEFAULT 0, share INTEGER NOT NULL DEFAULT 0, trial_at INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','closed')), user_id INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_outcomes ON outcomes(workspace_id);
CREATE TABLE IF NOT EXISTS terms_log(id INTEGER PRIMARY KEY AUTOINCREMENT, outcome_id INTEGER NOT NULL REFERENCES outcomes(id) ON DELETE CASCADE, n INTEGER NOT NULL, terms TEXT NOT NULL, user_id INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS ways(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, outcome_id INTEGER NOT NULL REFERENCES outcomes(id) ON DELETE CASCADE, n INTEGER NOT NULL, steps TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','waiting','trial','live','old','refused')), note TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL DEFAULT 'person', from_id INTEGER NOT NULL DEFAULT 0, was_live INTEGER NOT NULL DEFAULT 0, why TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL, touched TEXT NOT NULL DEFAULT '', decided_by INTEGER NOT NULL DEFAULT 0, decided_at INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, UNIQUE(outcome_id,n));
CREATE TABLE IF NOT EXISTS cases(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, outcome_id INTEGER NOT NULL REFERENCES outcomes(id) ON DELETE CASCADE, way_id INTEGER NOT NULL, terms TEXT NOT NULL, terms_n INTEGER NOT NULL, ref TEXT NOT NULL DEFAULT '', title TEXT NOT NULL, input TEXT NOT NULL, state TEXT NOT NULL, kept TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL, result TEXT NOT NULL DEFAULT '', verdicts TEXT NOT NULL DEFAULT '[]', broke TEXT NOT NULL DEFAULT '', broke_at TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL DEFAULT 'person', user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_cases ON cases(workspace_id,outcome_id,id);
CREATE INDEX IF NOT EXISTS ix_cases_status ON cases(status);
CREATE UNIQUE INDEX IF NOT EXISTS ux_cases_ref ON cases(outcome_id,ref) WHERE ref<>'';
CREATE TABLE IF NOT EXISTS marks(id INTEGER PRIMARY KEY AUTOINCREMENT, case_id INTEGER NOT NULL REFERENCES cases(id) ON DELETE CASCADE, step TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, say TEXT NOT NULL DEFAULT '', sets TEXT NOT NULL DEFAULT '{}', user_id INTEGER NOT NULL DEFAULT 0, cost INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_marks ON marks(case_id,id);
CREATE TABLE IF NOT EXISTS asks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, case_id INTEGER NOT NULL REFERENCES cases(id) ON DELETE CASCADE, kind TEXT NOT NULL CHECK(kind IN ('step','judge','settle')), step TEXT NOT NULL, question TEXT NOT NULL, who TEXT NOT NULL, deputy TEXT NOT NULL DEFAULT '', hours INTEGER NOT NULL DEFAULT 24, due_at INTEGER NOT NULL, passed_at INTEGER NOT NULL DEFAULT 0, late_at INTEGER NOT NULL DEFAULT 0, out_id INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','done','void')), note TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, done_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_asks ON asks(workspace_id,status);
CREATE INDEX IF NOT EXISTS ix_asks_case ON asks(case_id);
CREATE TABLE IF NOT EXISTS outs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, outcome_id INTEGER NOT NULL, case_id INTEGER NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('model','send')), step TEXT NOT NULL, status TEXT NOT NULL CHECK(status IN ('sent','done','failed','unknown')), target INTEGER NOT NULL DEFAULT 0, token TEXT NOT NULL, cost INTEGER NOT NULL DEFAULT 0, say TEXT NOT NULL DEFAULT '', month TEXT NOT NULL, created_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_outs ON outs(outcome_id,month);
CREATE INDEX IF NOT EXISTS ix_outs_case ON outs(case_id);
CREATE TABLE IF NOT EXISTS examples(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, outcome_id INTEGER NOT NULL REFERENCES outcomes(id) ON DELETE CASCADE, name TEXT NOT NULL, data TEXT NOT NULL, case_id INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'on' CHECK(status IN ('on','off')), user_id INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_examples ON examples(outcome_id);
CREATE TABLE IF NOT EXISTS registers(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, name TEXT NOT NULL, keycol TEXT NOT NULL, columns TEXT NOT NULL, user_id INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS register_rows(id INTEGER PRIMARY KEY AUTOINCREMENT, register_id INTEGER NOT NULL REFERENCES registers(id) ON DELETE CASCADE, k TEXT NOT NULL, cells TEXT NOT NULL, UNIQUE(register_id,k));
CREATE TABLE IF NOT EXISTS doors(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, outcome_id INTEGER NOT NULL REFERENCES outcomes(id) ON DELETE CASCADE, name TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, secret TEXT NOT NULL, user_id INTEGER NOT NULL, uses INTEGER NOT NULL DEFAULT 0, used_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS alarms(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, outcome_id INTEGER NOT NULL REFERENCES outcomes(id) ON DELETE CASCADE, kind TEXT NOT NULL, ref TEXT NOT NULL, say TEXT NOT NULL, href TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','seen')), user_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, seen_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_alarms ON alarms(outcome_id,kind,ref) WHERE status='open';
`

type service struct {
	a    *platform.App
	bg   context.Context
	wake chan struct{}
	now  func() int64
	// ready is the state of cases this service works on. The demo writes its past with another one, so that the
	// running workers leave it alone.
	ready string
	every time.Duration
}

func newService(bg context.Context, a *platform.App) *service {
	return &service{a: a, bg: bg, wake: make(chan struct{}, 1), now: platform.Now, ready: "ready", every: 2 * time.Second}
}

func (s *service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// today is the present day where the outcome lives.
func (s *service) today(t flow.Terms) time.Time {
	z, err := time.LoadLocation(t.Zone)
	if err != nil {
		z = time.UTC
	}
	return time.Unix(s.now(), 0).In(z)
}

// store offers the helpers of the database inside a transaction.
type store struct{ tx *sql.Tx }

func (s store) All(q string, args ...any) ([]Row, error) {
	rows, err := s.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				r[c] = string(b)
			} else {
				r[c] = vals[i]
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s store) One(q string, args ...any) (Row, error) {
	rs, err := s.All(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (s store) Int(q string, args ...any) int64 {
	var n sql.NullInt64
	if s.tx.QueryRow(q, args...).Scan(&n) != nil {
		return 0
	}
	return n.Int64
}

func (s store) Run(q string, args ...any) error { _, err := s.tx.Exec(q, args...); return err }

func (s store) Changed(q string, args ...any) (int64, error) {
	r, err := s.tx.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (s store) Insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := s.tx.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// act is one change: everything in it happens or nothing.
type act struct {
	store
	s     *service
	ws    int64
	uid   int64
	after []func()
}

func (x *act) later(fn func()) { x.after = append(x.after, fn) }

// change is the only way to alter the data of the product.
func (s *service) change(ws, uid int64, fn func(*act) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	x := &act{store: store{t}, s: s, ws: ws, uid: uid}
	if err := fn(x); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return err
	}
	for _, f := range x.after {
		f()
	}
	return nil
}

func (s *service) do(c *ctx, fn func(*act) error) error { return s.change(c.WSID(), c.UID(), fn) }

func (x *act) load(table string, id int64) (Row, error) {
	r, err := x.One("SELECT * FROM "+table+" WHERE id=? AND workspace_id=?", id, x.ws)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

// spend counts against the plan inside of the change, so that a burst cannot pass the limit and a failed change costs nothing.
func (x *act) spend(metric string) error {
	w, err := x.One("SELECT * FROM workspaces WHERE id=?", x.ws)
	if err != nil {
		return err
	}
	if w.S("status") != "active" {
		return userErr("This workspace is suspended.")
	}
	month := time.Now().UTC().Format("2006-01")
	if lim, ok := x.s.a.PlanOf(w).Limits[metric]; ok && lim >= 0 && x.Int("SELECT n FROM usage WHERE workspace_id=? AND metric=? AND month=?", x.ws, metric, month) >= lim {
		return userErr("Your plan includes %s %s per month and they are used up.", platform.Big(lim), x.s.a.Brand.Metrics[metric])
	}
	return x.Run("INSERT INTO usage(workspace_id,metric,month,n) VALUES(?,?,?,1) ON CONFLICT(workspace_id,metric,month) DO UPDATE SET n=n+1", x.ws, metric, month)
}

func (x *act) room(table, limit string) error {
	w, err := x.One("SELECT * FROM workspaces WHERE id=?", x.ws)
	if err != nil {
		return err
	}
	if lim, ok := x.s.a.PlanOf(w).Limits[limit]; ok && lim >= 0 && x.Int("SELECT COUNT(*) FROM "+table+" WHERE workspace_id=?", x.ws) >= lim {
		return userErr("Your plan includes %d %s. Upgrade to add more.", lim, limit)
	}
	return nil
}

// tell notifies the people a question or an approval is meant for: a role and everybody above it, or one person.
func (x *act) tell(who, title, href string) {
	x.later(func() {
		if x.s.ready != "ready" {
			return // the demo writes its past without ringing bells
		}
		if id := person(who); id > 0 {
			if id != x.uid && role(x.s.a.DB, x.ws, id) != "" {
				x.s.a.Notify(id, title, href)
			}
			return
		}
		rs, _ := x.s.a.DB.All("SELECT user_id,role FROM members WHERE workspace_id=?", x.ws)
		for _, r := range rs {
			if r.I("user_id") != x.uid && atLeast(r.S("role"), who) {
				x.s.a.Notify(r.I("user_id"), title, href)
			}
		}
	})
}

func (x *act) live(id int64) {
	x.later(func() { x.s.a.Hub.Publish(fmt.Sprintf("ws:%d", x.ws), "case", Row{"id": id}) })
}

func (x *act) audit(action, detail string) {
	_, _ = x.Insert("audit", Row{"workspace_id": x.ws, "user_id": x.uid, "action": action, "detail": detail, "created_at": platform.Now()})
}

func atLeast(have, want string) bool {
	return have != "" && slices.Index(platform.Roles, have) >= slices.Index(platform.Roles, want)
}

// person reads the number of a person from “u12”.
func person(who string) int64 {
	if !strings.HasPrefix(who, "u") {
		return 0
	}
	n, _ := strconv.ParseInt(who[1:], 10, 64)
	return n
}

// role is the role of a person in a workspace, or empty.
func role(db reader, ws, uid int64) string {
	r, _ := db.One("SELECT m.role FROM members m JOIN users u ON u.id=m.user_id AND u.status='active' WHERE m.workspace_id=? AND m.user_id=?", ws, uid)
	return r.S("role")
}

// reader is a database or a transaction.
type reader interface {
	All(q string, args ...any) ([]Row, error)
	One(q string, args ...any) (Row, error)
	Int(q string, args ...any) int64
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func from[T any](s string) T { var v T; _ = json.Unmarshal([]byte(s), &v); return v }

func termsOf(r Row) flow.Terms { return from[flow.Terms](r.S("terms")) }
func wayOf(r Row) flow.Way     { return from[flow.Way](r.S("steps")) }

// people of the workspace, by number, also those who have left but stand in its records.
func (s *service) names(ws int64) map[int64]string {
	out := map[int64]string{0: "The program"}
	rs, _ := s.a.DB.All("SELECT id,name FROM users WHERE id IN (SELECT user_id FROM members WHERE workspace_id=?1 UNION SELECT user_id FROM ways WHERE workspace_id=?1 UNION SELECT decided_by FROM ways WHERE workspace_id=?1 UNION SELECT user_id FROM asks WHERE workspace_id=?1 UNION SELECT user_id FROM cases WHERE workspace_id=?1 UNION SELECT user_id FROM examples WHERE workspace_id=?1)", ws)
	for _, r := range rs {
		out[r.I("id")] = r.S("name")
	}
	return out
}

func whoName(names map[int64]string, who string) string {
	if id := person(who); id > 0 {
		if n := names[id]; n != "" {
			return n
		}
		return "somebody who has left"
	}
	if who == "" {
		return "nobody"
	}
	return map[string]string{"editor": "editors", "manager": "managers", "owner": "the owner"}[who]
}

func (s *service) people(ws int64) []Row {
	rs, _ := s.a.DB.All("SELECT u.id,u.name,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND u.status='active' AND m.role<>'viewer' ORDER BY u.name", ws)
	return rs
}

func answerTokens(e Row) int64 { return min(max(e.I("most_tokens"), 100), 8000) }

// Setup adds the product to the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(bg, a)
	if err := s.prepare(); err != nil {
		return err
	}
	s.start()
	return nil
}

func (s *service) prepare() error {
	if err := s.modules(); err != nil {
		return err
	}
	if _, err := s.a.DB.Exec(schema); err != nil {
		return err
	}
	s.outcomeRoutes()
	s.wayRoutes()
	s.caseRoutes()
	s.askRoutes()
	s.exampleRoutes()
	s.registerRoutes()
	s.doorRoutes()
	s.apiRoutes()
	s.a.Dashboard = s.board
	return s.recover()
}

func (s *service) start() {
	s.a.Every(s.bg, 20*time.Second, func(context.Context) { s.tick() })
	for range 4 {
		go s.work()
	}
}

func (s *service) work() {
	for s.bg.Err() == nil {
		if s.one() {
			continue
		}
		select {
		case <-s.bg.Done():
		case <-s.wake:
		case <-time.After(s.every):
		}
	}
}

func (s *service) modules() error {
	names := func(r Row, ks ...string) error {
		for _, k := range ks {
			r[k] = flow.Line(r.S(k), 120)
		}
		if r.S("name") == "" {
			return userErr("Enter a name.")
		}
		return nil
	}
	if err := s.a.AddResource(&platform.Resource{Key: "receivers", Title: "Receivers", Singular: "receiver", Icon: "share", Write: "manager", Order: "name",
		Desc: "Addresses of your own programs that a step may send facts to. Every delivery has a number, so that the receiver can recognise a repeated one, and a signature if you enter a secret. Private addresses are refused unless whoever runs the server allows them.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "url", Label: "Address", Type: "url", Required: true, List: true, Min: "manager"},
			{Name: "secret", Label: "Secret for the signature", Type: "secret"},
		},
		Check: func(_ *ctx, r Row) error { return names(r, "name") }}); err != nil {
		return err
	}
	return s.a.AddResource(&platform.Resource{Key: "engines", Title: "Language models", Singular: "language model", Icon: "brain", Write: "manager", Order: "name",
		Desc: "Models a step may use, with their price. They run over the connection in the settings. The price is needed to set money aside before each request.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "model", Label: "Name of the model at the service", Type: "text", Required: true, List: true},
			{Name: "price", Label: "Price of a million tokens", Type: "money", Required: true, List: true, Help: "Take the higher one if reading and writing have different prices. The API takes cents."},
			{Name: "most_tokens", Label: "Longest answer in tokens", Type: "number", Default: "800", List: true, Help: "100 to 8,000"},
		},
		Check: func(_ *ctx, r Row) error {
			if n := r.I("most_tokens"); n < 100 || n > 8000 {
				return userErr("The longest answer can have 100 to 8,000 tokens.")
			}
			return names(r, "name", "model")
		}})
}

var errGone = errors.New("already dealt with")
