package app

import "github.com/imranbru99/hive-ai-agent-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Plumbline", Tagline: "Say what must be true at the end. See whether it is",
	Description: "Plumbline is a self-hosted workspace for business processes that are judged by their outcome. You write down what must be true at the end. Every case runs through steps, ends as reached, not reached or unknown, and keeps its proof. Failures become examples, and improvements have to pass them first.",
	Repo:        "https://github.com/imranbru99/hive-ai-agent-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "check", Title: "An outcome with conditions", Text: "Each condition is a rule on real facts, an exact calculation or a question to a person. Others say what must never happen, and they are checked before anything is sent."},
		{Icon: "help", Title: "Unknown is an answer", Text: "If a fact is missing or two values cannot be compared, the condition is unknown. It never counts as true, and the case says which fact was missing."},
		{Icon: "layers", Title: "The way as a small graph", Text: "Look up, calculate, check, ask a person, read with a model, send. The program draws a first way from the conditions, and people change and approve it."},
		{Icon: "file", Title: "A proof for every case", Text: "Every condition is shown with the values that decided it, next to the full record of steps, answers and costs. You can take it along as JSON."},
		{Icon: "chart", Title: "Failures, grouped where they began", Text: "Failed cases are sorted by the condition that broke and by the step that set the wrong fact or did not deliver the missing one."},
		{Icon: "folder", Title: "Kept examples", Text: "Keep a case as an example. Secret values get stand-ins of the same form. A new version has to end every example as you expect before it can be used."},
		{Icon: "bolt", Title: "Improvements as proposals", Text: "The program writes a changed version as a draft and says in plain words what is different. It never changes itself. Another person approves."},
		{Icon: "share", Title: "Trial with a share of the cases", Text: "A new version first gets a part of the new cases. The comparison names the number of cases and the uncertainty, and no winner below 20 on each side."},
		{Icon: "users", Title: "People with deadlines and deputies", Text: "A question goes to a role or a person. When time runs out, the deputy can answer as well. Nothing is decided because nobody answered."},
		{Icon: "card", Title: "Budgets that hold", Text: "The highest price of a model request is set aside before it leaves. You choose beforehand what happens when the money ends: a cheaper model, a person or a stop."},
		{Icon: "shield", Title: "No second request by accident", Text: "If the server stops while a request is out, nobody repeats it blindly. A manager sees that its result is unknown and decides."},
		{Icon: "plug", Title: "Signed webhooks and an API", Text: "Cases come in from your own programs. The same reference never makes a second case, and forged or old messages are refused."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need a language model?", A: "No. Conditions, registers, calculations, checks, questions to people, examples, trials and comparisons are plain rules on your server. A connected model can read texts in a step you allow it for, and it can propose one additional step as a draft."},
		{Q: "Does it improve itself?", A: "No, and that is on purpose. It shows where cases fail and can write a changed version as a draft. A person who has not worked on it has to approve it, and only after it has passed the kept examples. If a workspace has only one manager or owner, that person may approve their own version."},
		{Q: "When is an outcome reached?", A: "When every condition is true. One false condition is enough for “not reached”. If nothing is false but something could not be found out, the case ends as “unknown”."},
		{Q: "How does the comparison of two versions work?", A: "Both get cases from the same time and under the same conditions. The program shows the difference between the two rates with its 95 percent range (Newcombe's method). Below 20 ended cases on either side it says that there are too few. If the range includes zero, it says that chance could explain the difference. Looking every day and stopping at the first good moment makes chance findings more likely, so decide beforehand how many cases you want to wait for."},
		{Q: "Can a model be talked into something by the text of a case?", A: "A model can fill in the answers of its step wrongly. It cannot change steps, conditions, limits or rights, and it cannot send anything. Its answers are read as typed values, and what must never happen is checked by a rule before each delivery. Let a person look at answers that decide about money."},
		{Q: "Who sees secret fields?", A: "Managers and owners. Editors and viewers see that there is a value, not which one. Secret fields are never given to a model. Whoever runs the server can read the database, as with any software."},
		{Q: "What happens to a running case when I change something?", A: "It keeps the version and the conditions it began with. Only new cases follow the change."},
		{Q: "Is it connected to Hive or Aden?", A: "No. Plumbline is independent software for a similar need: processes that are described by their goal and improved after failures. It is not made or endorsed by Aden, contains none of its code and does not write or run program code."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Line", Blurb: "For a first process.", Limits: map[string]int64{"outcomes": 2, "cases": 100, "requests": 50, "seats": 3}, Perks: []string{"2 outcomes", "100 cases a month", "50 model requests a month", "3 seats"}},
		{Key: "team", Name: "Wall", Blurb: "For a team with several processes.", Price: 3400, Limits: map[string]int64{"outcomes": 25, "cases": 5000, "requests": 3000, "seats": 15}, Perks: []string{"25 outcomes", "5,000 cases a month", "3,000 model requests a month", "15 seats"}},
		{Key: "large", Name: "House", Blurb: "For organisations.", Price: 11900, Limits: map[string]int64{"outcomes": -1, "cases": -1, "requests": -1, "seats": -1}, Perks: []string{"Unlimited outcomes", "Unlimited cases", "Unlimited model requests", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/cases", Label: "Cases", Icon: "list", Min: "viewer"}, {Href: "/app/asks", Label: "Questions", Icon: "chat", Min: "viewer"}, {Href: "/app/outcomes", Label: "Outcomes", Icon: "check", Min: "viewer"}, {Href: "/app/failures", Label: "Failures", Icon: "chart", Min: "viewer"}, {Href: "/app/alarms", Label: "Alarms", Icon: "bell", Min: "viewer"}, {Href: "/app/registers", Label: "Registers", Icon: "book", Min: "viewer"}, {Href: "/app/receivers", Label: "Receivers", Icon: "share", Min: "viewer"}, {Href: "/app/engines", Label: "Language models", Icon: "brain", Min: "viewer"},
	},
	Metrics: map[string]string{"cases": "new cases", "requests": "model requests"},
	About: []string{
		"A plumb line is a weight on a string. It does not build the wall and has no opinion about bricks. It shows whether the wall is straight, and everybody on the site believes it.",
		"Office work rarely has such a thing. A process is described by its steps, and when all steps are done, everybody assumes that it went well. Plumbline turns that around. First you write down what must be true at the end: the amount fits the order, the goods have arrived, the guest has a safe meal. Then every single case is held against it.",
		"Where a case misses, the record shows which condition broke and at which step. Changes are proposed, tested on the cases that failed before, tried on a part of the new ones and put in force by a person.",
	},
	DocsIntro: "Begin cases from your own programs, ask how they ended and take the proof along.",
	Post: platform.Post{
		Title:   "Describe the end before you describe the steps",
		Summary: "Most process descriptions list steps. A short list of things that must be true at the end finds more mistakes and is easier to agree on.",
		Body: `Ask how supplier invoices are handled and you will hear a list of steps. Somebody opens the mail, somebody looks up the order, somebody signs. Ask whether last month's invoices were handled correctly and it becomes quiet. The steps were done. Whether the result was right is another question, and the list does not answer it.

Try it the other way round. Take one process and finish this sentence: at the end, it is true that. For an invoice that could be: the amount fits the order or the invoice went back, the goods have arrived, it was decided within ten days, and no money went to an account that is not on the order. Four sentences. Nobody needs a diagram for them, and accounting and the kitchen can agree on them in a quarter of an hour.

Good sentences have something in common. A stranger could check them. “Handled carefully” is not such a sentence. “Decided within ten days” is. If only a person can judge it, write down who.

Then allow a third answer. Between true and false there is “we cannot tell”, for example because the order number was missing. Many lists hide those cases among the good ones. Count them separately, and you will often find that the largest problem is not wrong decisions but missing facts.

Look at the failures next, but not one by one. Sort them by the sentence that broke, and by the step where the wrong fact came in. Ten failures usually have two causes. For the most frequent one, change one step. Not three, or you will never know which of them helped.

Before the change becomes the rule, let it work on the old failures. If it does not get those right, it is not an improvement. Then give it a part of the new cases and wait. After five cases you know nothing, however good it looks. After fifty you may know something, and it is worth writing down how sure you are.

The steps will change again and again. The four sentences will hardly change at all. That is why they deserve to be written first.`,
	},
}
