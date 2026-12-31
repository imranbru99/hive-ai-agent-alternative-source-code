# Plumbline: Hive AI agent alternative in Go, with source code

**Say what must be true at the end. See whether it is.** Plumbline is a self-hosted alternative to Hive, the open-source agent framework by Aden. You describe a business process by its outcome, every single case is held against it, and failures lead to proposed improvements that have to prove themselves. It is one Go binary with SQLite and works completely without a language model.

![Home page of Plumbline, an open source Hive AI agent alternative, with conditions hanging on a plumb line](docs/screenshots/home.jpg)

## What it does

An invoice, a guest with an allergy, a job application: each one is a case. You write down what must be true when it is done, and what must never happen. The case runs through a small graph of steps and ends as **reached**, **not reached** or **unknown**.

![Overview with a line of dots for each outcome, reached on the line and missed beside it](docs/screenshots/desk.jpg)

### Every case keeps its proof

Each condition shows the values that decided it. Next to it stands the record: every step, answer, person, time and cost. For a case that failed you see which condition broke and at which step the wrong fact came in. The proof can be downloaded as JSON.

![A supplier invoice that did not reach its outcome, with the proof and the step where it began](docs/screenshots/case.jpg)

If a fact is missing, or two values cannot be compared, the condition is unknown. Unknown never counts as true.

### Conditions, limits and what must never happen

A condition is a rule on facts, an exact calculation or a question to a person. Numbers are exact decimals, and days are counted in the time zone of the outcome. What must never happen is checked before anything is sent: if it is true, or cannot be ruled out, nothing leaves.

![Form with the conditions, fields and limits of an outcome](docs/screenshots/terms.jpg)

### The way as a small graph

The program draws a first way from your conditions. You change it with forms. Steps look something up in a register, calculate, check and branch, ask a person, read with a language model, or send facts to your own program. Each step has a limit for how often a case may come back to it.

![A draft version as a graph with its steps in words](docs/screenshots/version.jpg)

### Failures, grouped where they began

![Failures by the condition that broke and the step where it began](docs/screenshots/failures.jpg)

Keep a typical failure as an example. Secret fields, mail addresses and long numbers are replaced by stand-ins, and equal values keep equal stand-ins. Names in ordinary text fields stay, so mark such fields as secret. Every later version is played through all kept examples.

![A kept example that fails on the version in force and passes on the new ones](docs/screenshots/example.jpg)

### Improvements are proposals

The program or a connected model can write a changed version as a draft, with a list of what is different. Nothing changes itself. A version can be used only when

1. it ends every kept example the way you expect, and
2. a manager or owner approves it who has not worked on it. A workspace with a single manager or owner is the exception.

A new version can first take a share of the new cases, from 1 to 90 percent. Both versions are compared with the number of cases and a 95 percent range. Below 20 ended cases on either side no winner is named. A person widens it, ends the trial or puts an earlier version back. Putting back works even if examples fail on it, and the program says so. Running cases always keep the version and the conditions they began with.

![An outcome with a version on trial, both rates and the range of the difference](docs/screenshots/outcome.jpg)

### People with deadlines and deputies

A question goes to a role or a person. When its time runs out, the deputy can answer as well. Nothing is decided because nobody answered, and "I do not know" is a valid answer.

![Open questions with the facts of each case](docs/screenshots/questions.jpg)

### Everything else

- **Budgets** for models, per case and per month. The highest possible price is set aside before a request leaves. You choose beforehand what happens without money: a cheaper model, a person or a stop.
- **What an outcome costs**, with the price you give to a person's answer, per case and per reached case.
- **Alarms** when too few cases reach their outcome.
- **Registers** from CSV for orders, customers or prices, with secret columns.
- **Secret fields** visible to managers and owners only, and never in the API.
- **Signed webhooks** in and out. Forged or old messages are refused, and a repeated one never begins a second case.
- **Stops and restarts**: if the server stops while a model request or a delivery is out, it is not repeated blindly. A manager decides.
- **Exports**: cases and outcomes as CSV, proofs and outcome descriptions as JSON.

<img src="docs/screenshots/phone.jpg" alt="The proof of a case on a phone" width="300">

## The language of a rule

```
decision = "send back" or abs(amount - ordered) <= 0.01
days(invoice_date, decided_on) <= 10
not missing(answered_on) and channel in ("mail", "letter")
```

Functions: `abs`, `round`, `min`, `max`, `percent`, `days`, `adddays`, `date`, `weekday`, `contains`, `starts`, `length`, `missing`. Rules can only read facts. They cannot loop or run programs.

## API example

Create a key under **API keys**. In the demo, outcome 1 is about supplier invoices:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/cases \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"outcome": 1, "reference": "INV-90010", "fields": {"supplier": "Harbour Greens", "order_no": "TT-3100", "amount": "412.50", "invoice_date": "2027-03-01"}}'
```

A second request with the same `reference` begins no second case. `GET /api/v1/cases/{id}` returns the result, the conditions with their proof and the record of steps. No request can answer a question, approve a version or change a condition. The page `/docs` has all requests and an example for signed webhooks.

## Plans, team and administration

![Billing page with the plans Line, Wall and House](docs/screenshots/billing.jpg)

![Administration of the whole installation](docs/screenshots/admin.jpg)

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search and filters, exports as CSV and JSON |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments, answering any question and deleting an outcome |
| Manager | Team, API keys, model connection, activity log, outcomes, conditions, limits, registers, receivers, webhook addresses, secret fields; approves versions of others |
| Editor | Begin cases, answer questions, keep examples, write and submit versions |
| Viewer | Read and export everything except secret fields |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/hive-ai-agent-alternative-source-code.git
cd hive-ai-agent-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

None is needed. Rules, registers, calculations, people, examples and trials work without one. If you connect a model, it can do two things: read a text in a step and fill in the facts you ask for, and write a draft of an improvement. Any server with an OpenAI-compatible chat endpoint works.

A step sends only the fields you chose, and a version that would send a secret field cannot be submitted. A request for an improvement holds the conditions and steps, and no data of a case. Answers in another form than asked are left out. Whatever a text or an answer says, it cannot change steps, conditions, limits or rights.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         outcomes, cases, versions, trials, webhooks, demo
internal/rule        the language of the rules, with three answers
internal/flow        steps, judging, examples and proposals
internal/odds        rates, ranges and the comparison
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- It does not write agents or program code, and it does not control a browser or connect to other services by itself. Cases come in by form, API or webhook, and results go out to addresses of your own programs.
- It judges by the facts it is given. A person who enters something wrong, or a register that is out of date, leads to a wrong verdict.
- The program's own proposals follow a few fixed patterns, such as asking a person before the step where it went wrong. They are a start for a person, not a finished repair.
- The comparison treats cases as independent and does not correct for looking at it often. With few or unusual cases, wait longer.
- Stand-ins in kept examples cover secret fields, mail addresses and long numbers, not names in ordinary fields.
- Whoever runs the server can read the database, secret fields included.
- The connection to a language model was tested with a stand-in server, not with a commercial provider. Mail delivery and card payment were not tested against real services, and there was no load test.
- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Relation to Hive

Plumbline is independent software and is not affiliated with or endorsed by Aden. Hive is an open-source agent framework by Aden, published under the Apache 2.0 license, in which goals are described in plain language and agents are generated and improved from failures. Several other products carry the same name. Names belong to their owners. No code, text or design of the original was used.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
