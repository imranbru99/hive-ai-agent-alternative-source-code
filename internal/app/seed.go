package app

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/flow"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"
	"github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/rule"
)

// play performs the demo as a small play. Every case goes through the same engine as real work, on a clock that starts
// 60 days ago, so results, records and comparisons are the real thing. Only the company is invented.
type play struct {
	s     *service
	ws    int64
	clock int64
	who   map[string]int64
	dice  *rand.Rand
	err   error
}

func (p *play) do(who string, fn func(*act) error) {
	if p.err != nil {
		return
	}
	if p.err = p.s.change(p.ws, p.who[who], fn); p.err != nil {
		p.err = fmt.Errorf("demo, %s: %w", who, p.err)
	}
}

func (p *play) run() {
	for p.err == nil && p.s.one() {
	}
}

// answer replies to the open questions of a case.
func (p *play) answer(id int64, who string, in map[string]string, choice, note string) {
	q, err := p.s.a.DB.One("SELECT * FROM asks WHERE case_id=? AND status='open' ORDER BY id LIMIT 1", id)
	if err != nil || q == nil {
		if p.err == nil {
			p.err = fmt.Errorf("demo: case %d asks nothing (%w)", id, err)
		}
		return
	}
	p.do(who, func(x *act) error {
		return x.answer(q, map[string]string{"owner": "owner", "manager": "manager", "editor": "editor"}[who], in, choice, note)
	})
	p.run()
}

func (p *play) begin(outcome int64, in map[string]string, ref string) (id int64) {
	p.do("editor", func(x *act) error {
		o, err := x.load("outcomes", outcome)
		if err != nil {
			return err
		}
		id, _, err = x.begin(o, in, ref, "person")
		return err
	})
	p.run()
	return id
}

func (p *play) outcome(name, unit, purpose string, t flow.Terms) (id int64) {
	if err := t.Tidy(); err != nil {
		p.err = err
		return 0
	}
	p.do("manager", func(x *act) (err error) {
		if id, err = x.Insert("outcomes", Row{"workspace_id": x.ws, "name": name, "unit": unit, "purpose": purpose, "terms": jsonOf(t), "user_id": x.uid, "created_at": p.clock}); err != nil {
			return err
		}
		_, err = x.Insert("terms_log", Row{"outcome_id": id, "n": 1, "terms": jsonOf(t), "user_id": x.uid, "created_at": p.clock})
		return err
	})
	return id
}

// version writes a draft of the editor and puts it where it belongs.
func (p *play) version(outcome, of int64, note, status string, w flow.Way) (id int64) {
	p.do("editor", func(x *act) error {
		o, err := x.load("outcomes", outcome)
		if err != nil {
			return err
		}
		if err := x.sound(w, termsOf(o)); err != nil {
			return err
		}
		id, err = x.draft(outcome, of, w, note, "person")
		if err != nil || status == "draft" {
			return err
		}
		return x.Run("UPDATE ways SET status='waiting' WHERE id=?", id)
	})
	if status != "live" {
		return id
	}
	p.do("manager", func(x *act) error {
		w, err := x.load("ways", id)
		if err != nil {
			return err
		}
		o, err := x.load("outcomes", outcome)
		if err != nil {
			return err
		}
		if _, err := x.tested(o, w); err != nil {
			return err
		}
		return x.force(o, w)
	})
	return id
}

const day = 86400

// Seed fills the demo workspace with the invented catering company Tern & Tide.
func Seed(a *platform.App, ws, owner int64) error { return seedAt(a, ws, owner, platform.Now()) }

func seedAt(a *platform.App, ws, owner, now int64) error {
	s := newService(nil, a)
	s.ready = "past"
	p := &play{s: s, ws: ws, who: map[string]int64{"owner": owner}, dice: rand.New(rand.NewPCG(7, 11))}
	for _, r := range []string{"manager", "editor"} {
		p.who[r] = a.DB.Int("SELECT user_id FROM members WHERE workspace_id=? AND role=?", ws, r)
	}
	s.now = func() int64 { return p.clock }
	p.clock = now - 61*day

	suppliers := []string{"Harbour Greens", "Miller & Daughter", "Blue Crate Fish", "Oven Lane Bakery", "Copper Kettle Rentals", "Orchard Row", "Salt Marsh Dairy", "Linen House"}
	type order struct {
		no, supplier, iban string
		cents              int64
		arrived            bool
	}
	orders := []order{}
	for i := range 190 {
		n := p.dice.IntN(len(suppliers))
		orders = append(orders, order{fmt.Sprintf("TT-%d", 3100+i), suppliers[n], fmt.Sprintf("XX%02d 0000 0000 00%02d", 10+n, 17*n%100), int64(4000 + p.dice.IntN(180000)), p.dice.IntN(12) > 0})
	}
	amount := func(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }
	csv := "order_no,supplier,ordered,goods_received,order_iban\n"
	for _, o := range orders {
		csv += fmt.Sprintf("%s,%s,%s,%s,%s\n", o.no, o.supplier, amount(o.cents), rule.YesNo(o.arrived), o.iban)
	}
	var reg int64
	p.do("manager", func(x *act) error {
		cols, rows, key, err := readRegister(csv, "order_no", "order_iban")
		if err != nil {
			return err
		}
		if reg, err = x.Insert("registers", Row{"workspace_id": ws, "name": "Orders", "keycol": key, "columns": jsonOf(cols), "user_id": x.uid, "created_at": p.clock, "updated_at": p.clock}); err != nil {
			return err
		}
		return x.fillRegister(reg, rows, key)
	})

	invoice := p.outcome("Every supplier invoice is paid right or sent back", "invoice", "Money leaves only for goods that were ordered and have arrived, and suppliers do not wait.", flow.Terms{
		Fields: []flow.Field{{Name: "supplier", Label: "Supplier", Kind: rule.Text, Need: true}, {Name: "order_no", Label: "Order number", Kind: rule.Text, Need: true}, {Name: "amount", Label: "Amount in EUR", Kind: rule.Number, Need: true}, {Name: "invoice_date", Label: "Date of the invoice", Kind: rule.Date, Need: true}, {Name: "iban", Label: "Account to pay to", Kind: rule.Text, Secret: true}},
		Conditions: []flow.Condition{
			{Key: "amount", Text: "The amount fits the order, or the invoice went back", Rule: `decision = "send back" or abs(amount - ordered) <= 0.01`},
			{Key: "goods", Text: "The goods have arrived, or the invoice went back", Rule: `decision = "send back" or goods_received`},
			{Key: "time", Text: "It was decided within 10 days", Rule: `days(invoice_date, decided_on) <= 10`},
			{Key: "account", Text: "Money goes to an account that is not on the order", Rule: `decision = "pay" and iban != order_iban`, Never: true},
		},
		Judge: "manager", CaseCost: 50000, MonthCost: 20000000, AnswerCost: 1500000, Alarm: 60, Zone: "Europe/Berlin"})
	find := flow.Step{Key: "find", Name: "Find the order", Kind: flow.Lookup, Register: reg, By: "order_no", Next: "decide", Take: []flow.Pair{{Column: "ordered", Fact: "ordered", Kind: rule.Number}, {Column: "goods_received", Fact: "goods_received", Kind: rule.Bool}, {Column: "order_iban", Fact: "order_iban", Kind: rule.Text, Secret: true}}}
	decision := []flow.Field{{Name: "decision", Label: "What happens with it", Kind: rule.Text, Choices: []string{"pay", "send back"}}}
	decide := flow.Step{Key: "decide", Name: "Pay it or send it back", Kind: flow.Person, Ask: "Shall we pay this invoice or send it back?", Who: "editor", Deputy: "manager", Hours: 48, Answers: decision, Next: "today"}
	today := flow.Step{Key: "today", Name: "Note the day", Kind: flow.Calc, Rule: "today", Set: "decided_on"}
	first := p.version(invoice, 0, "The way we have always done it", "live", flow.Way{find, decide, today})

	kitchen := p.outcome("Every guest with an allergy gets a safe meal", "guest", "Nobody has to ask twice, and the kitchen knows in time.", flow.Terms{
		Fields: []flow.Field{{Name: "event", Label: "Event", Kind: rule.Text, Need: true}, {Name: "table_no", Label: "Table", Kind: rule.Number}, {Name: "guest", Label: "Guest", Kind: rule.Text, Need: true, Secret: true}, {Name: "allergy", Label: "Must not contain", Kind: rule.Text, Need: true}, {Name: "event_date", Label: "Date of the event", Kind: rule.Date, Need: true}},
		Conditions: []flow.Condition{
			{Key: "confirmed", Text: "The kitchen has confirmed the meal", Rule: "confirmed"},
			{Key: "early", Text: "The kitchen knew at least 2 days before", Rule: "days(confirmed_on, event_date) >= 2"},
			{Key: "served", Text: "The guest got the safe meal at the table"},
		},
		Judge: "editor", AnswerCost: 1500000, Zone: "Europe/Berlin"})
	p.version(kitchen, 0, "Drawn by the program from the conditions, then worded by the team", "live", flow.Way{
		{Key: "ask", Name: "Ask the kitchen", Kind: flow.Person, Ask: "Can the kitchen make a meal without this, and what will it be?", Who: "editor", Deputy: "manager", Hours: 24, Next: "noted", Answers: []flow.Field{{Name: "confirmed", Label: "Confirmed", Kind: rule.Bool}, {Name: "meal", Label: "The meal", Kind: rule.Text}}},
		{Key: "noted", Name: "Note the day", Kind: flow.Calc, Rule: "today", Set: "confirmed_on"}})

	applicants := p.outcome("Every application gets an answer within 14 days", "application", "Also a no is an answer.", flow.Terms{
		Fields:     []flow.Field{{Name: "role", Label: "Position", Kind: rule.Text, Need: true}, {Name: "applicant", Label: "Applicant", Kind: rule.Text, Need: true, Secret: true}, {Name: "received", Label: "Received on", Kind: rule.Date, Need: true}},
		Conditions: []flow.Condition{{Key: "answered", Text: "The answer went out within 14 days", Rule: "days(received, answered_on) <= 14"}, {Key: "kind", Text: "The answer gives a reason or a date", Rule: `not missing(reason) or not missing(interview_on)`}},
		Judge:      "manager", Zone: "Europe/Berlin"})
	p.do("manager", func(x *act) error {
		o, err := x.load("outcomes", applicants)
		if err == nil {
			_, err = x.draft(applicants, 0, flow.Draw(termsOf(o), x.registers()), "Drawn by the program from the conditions", "program")
		}
		return err
	})

	// the past weeks
	compare := flow.Step{Key: "compare", Name: "Does it fit the order?", Kind: flow.Check, Rule: `abs(amount - ordered) <= 0.01 and goods_received and iban = order_iban`, Next: "pay", Else: "look", Unsure: "look"}
	pay := flow.Step{Key: "pay", Name: "Everything fits: pay", Kind: flow.Calc, Rule: `"pay"`, Set: "decision", Next: "today"}
	look := flow.Step{Key: "look", Name: "Look at what does not fit", Kind: flow.Person, Ask: "The invoice does not fit the order. What is wrong, and shall we send it back?", Who: "editor", Deputy: "manager", Hours: 24, Next: "today", Answers: append(slices.Clone(decision), flow.Field{Name: "reason", Label: "What is wrong", Kind: rule.Text})}
	better := find
	better.Next = "compare"
	start := now - now%day - 60*day + 7*3600 // office hours
	var second int64
	kept := 0
	n := 0
	for d := int64(0); d <= 60 && p.err == nil; d++ {
		if d == 34 {
			p.clock = start + d*day
			second = p.version(invoice, first, "Compare with the order first. Only what does not fit goes to a person", "waiting", flow.Way{better, compare, pay, look, today})
			p.do("editor", func(x *act) error { // the examples get the answers a person would give at the new step
				es, err := x.All("SELECT * FROM examples WHERE outcome_id=?", invoice)
				for _, e := range es {
					ex := from[flow.Example](e.S("data"))
					ex.Answers["look"] = []map[string]string{{"decision": "send back", "reason": "Amount or goods do not fit the order"}}
					if err := x.Run("UPDATE examples SET data=? WHERE id=?", jsonOf(ex), e.I("id")); err != nil {
						return err
					}
				}
				return err
			})
			p.do("manager", func(x *act) error {
				w, err := x.load("ways", second)
				if err != nil {
					return err
				}
				o, err := x.load("outcomes", invoice)
				if err != nil {
					return err
				}
				if _, err := x.tested(o, w); err != nil {
					return err
				}
				if err := x.Run("UPDATE outcomes SET trial_id=?,share=40,trial_at=? WHERE id=?", second, p.clock, invoice); err != nil {
					return err
				}
				return x.Run("UPDATE ways SET status='trial',decided_by=?,decided_at=? WHERE id=?", x.uid, p.clock, second)
			})
		}
		for range 2 + d%2 {
			if n >= len(orders) || p.err != nil {
				break
			}
			o := orders[n]
			p.clock = start + d*day + int64(p.dice.IntN(20000))
			if p.clock > now-1200 {
				break
			}
			sum, no, iban := o.cents, o.no, o.iban
			trap := p.dice.IntN(16)
			switch trap {
			case 0, 1, 2:
				sum += int64(500 + p.dice.IntN(9000))
			case 3:
				no = "TT-" + o.no[4:] // a digit is missing, as on real paper
			case 4:
				iban = "XX99 0000 0000 9911"
			}
			in := map[string]string{"supplier": o.supplier, "order_no": no, "amount": amount(sum), "invoice_date": rule.DayOf(s.today(flow.Terms{Zone: "Europe/Berlin"}).AddDate(0, 0, -p.dice.IntN(4))).String(), "iban": iban}
			id := p.begin(invoice, in, fmt.Sprintf("INV-%d", 70112+n*3))
			n++
			if a.DB.Int("SELECT COUNT(*) FROM asks WHERE case_id=? AND status='open'", id) == 0 {
				continue
			}
			wait := int64(20000 + p.dice.IntN(200000))
			if p.dice.IntN(18) == 0 {
				wait += 9 * day
			}
			if h := (p.clock + wait) % day; h < 7*3600 {
				wait += 7 * 3600 // nobody answers at night
			} else if h > 17*3600 {
				wait -= 7 * 3600
			}
			if p.clock+max(wait, 900) > now-900 {
				continue // still open today
			}
			p.clock += max(wait, 900)
			who, reply := "editor", map[string]string{"decision": "pay"}
			if p.dice.IntN(5) == 0 {
				who = "manager"
			}
			if a.DB.Int("SELECT COUNT(*) FROM asks WHERE case_id=? AND step='look'", id) > 0 {
				reply = map[string]string{"decision": "send back", "reason": "The invoice does not fit the order."}
			} else if (trap < 5 || !o.arrived) && p.dice.IntN(5) < 2 { // without a comparison, people notice less than half
				reply["decision"] = "send back"
			}
			p.answer(id, who, reply, "", "")
			if kept < 3 && a.DB.Int("SELECT COUNT(*) FROM cases WHERE id=? AND result='missed' AND broke IN ('amount','goods')", id) > 0 {
				kept++
				p.do("editor", func(x *act) error {
					c, err := x.load("cases", id)
					if err == nil {
						_, _, err = x.keep(c, flow.Reached)
					}
					return err
				})
			}
		}
		if d%4 == 1 && p.err == nil {
			p.clock = start + d*day + 9000
			event := s.today(flow.Terms{Zone: "Europe/Berlin"}).AddDate(0, 0, 4)
			names := []string{"Ines Aldana", "Tomas Berg", "Yara Osei", "Paul Winther", "Mina Sato", "Leo Hartmann"}
			allergy := []string{"peanuts", "gluten", "shellfish", "milk", "sesame", "egg"}
			i := int(d/4) % 6
			id := p.begin(kitchen, map[string]string{"event": []string{"Lund wedding", "Harbour trust dinner", "Museum evening"}[int(d/4)%3], "table_no": fmt.Sprint(1 + p.dice.IntN(14)), "guest": names[i], "allergy": allergy[(i*5+1)%6], "event_date": rule.DayOf(event).String()}, "")
			if p.clock+5*day > now-3600 {
				continue
			}
			p.clock += 20000
			if d == 17 {
				p.clock += 3 * day // too late for the kitchen
			}
			p.answer(id, "editor", map[string]string{"confirmed": "yes", "meal": "Set aside and labelled"}, "", "")
			if a.DB.Int("SELECT COUNT(*) FROM asks WHERE case_id=? AND kind='judge' AND status='open'", id) > 0 {
				p.clock += 4 * day
				choice := "yes"
				if d == 29 {
					choice = "unknown"
				}
				p.answer(id, "editor", nil, choice, map[string]string{"unknown": "The waiter had left before we could ask."}[choice])
			}
		}
	}
	p.clock = now - 1800
	pay.Next, look.Next = "large", "large"
	p.version(invoice, second, "As on trial, but a manager looks at large invoices", "draft", flow.Way{better, compare, pay, look,
		{Key: "large", Name: "Is it a large one?", Kind: flow.Check, Rule: `decision = "pay" and amount > 1500`, Next: "manager", Else: "today", Unsure: "manager"},
		{Key: "manager", Name: "A manager looks as well", Kind: flow.Person, Ask: "This is a large invoice. Shall we pay it?", Who: "manager", Deputy: "owner", Hours: 24, Answers: decision, Next: "today"}, today})
	if p.err != nil {
		return p.err
	}
	p.do("manager", func(x *act) error {
		if _, err := x.Insert("engines", Row{"workspace_id": ws, "name": "Small reader", "model": "small-reader", "price": 60, "most_tokens": 600, "created_at": now, "updated_at": now}); err != nil {
			return err
		}
		_, err := x.Insert("receivers", Row{"workspace_id": ws, "name": "Accounting", "url": "https://accounting.example/hook", "created_at": now, "updated_at": now})
		return err
	})
	s.now = platform.Now
	s.tick()
	return p.err
}
