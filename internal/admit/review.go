package admit

import (
	"fmt"
	"sort"
	"strings"
)

// DupPair is two applications that may be one person, applied twice — on
// paper and again on WhatsApp, say.
type DupPair struct {
	A   string `json:"a"`
	B   string `json:"b"`
	Why string `json:"why"`
}

// phoneKey keeps the last ten digits, so +91 98450 12345 and 9845012345 match.
func phoneKey(p string) string {
	var d []rune
	for _, r := range p {
		if r >= '0' && r <= '9' {
			d = append(d, r)
		}
	}
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	return string(d)
}

// PossibleDuplicates lists active pairs with the same name however typed, or
// the same date of birth and phone number, that nobody has yet confirmed as
// different people. Siblings share a phone, so a phone alone is never a match.
func PossibleDuplicates(s *State) []DupPair {
	var out []DupPair
	var active []*Applicant
	for _, a := range s.Applicants {
		if !a.Withdrawn {
			active = append(active, a)
		}
	}
	for i := 0; i < len(active); i++ {
		for j := i + 1; j < len(active); j++ {
			a, b := active[i], active[j]
			if _, ok := s.NotDup[PairKey(a.App, b.App)]; ok {
				continue
			}
			var why []string
			if Same(a.Details.Name, b.Details.Name) {
				why = append(why, "same name")
			}
			if a.Details.DOB != "" && a.Details.DOB == b.Details.DOB && phoneKey(a.Details.Phone) != "" && phoneKey(a.Details.Phone) == phoneKey(b.Details.Phone) {
				why = append(why, "same date of birth and phone")
			}
			if len(why) > 0 {
				out = append(out, DupPair{A: a.App, B: b.App, Why: strings.Join(why, ", ")})
			}
		}
	}
	return out
}

// Impact says, before a set-up change is saved, which applicants it moves:
// who becomes incomplete or complete, whose rank changes, whose preference or
// category claim drops away. Blocking lists changes that would strand an
// offer already issued.
type Impact struct {
	Blocking []string `json:"blocking"`
	Effects  []string `json:"effects"`
}

// ConfigImpact compares the merit list and checklist under the current set-up
// with the one proposed. next must already have its IDs assigned.
func ConfigImpact(s *State, next Config) Impact {
	out := Impact{Blocking: []string{}, Effects: []string{}}
	before := *s
	after := *s
	after.Config = next
	cur, nxt := &before.Config, &after.Config

	for _, a := range s.Applicants {
		if a.Withdrawn {
			continue
		}
		if h := a.Offer; h.Live() {
			if _, ok := nxt.Programme(h.Programme); !ok {
				out.Blocking = append(out.Blocking, fmt.Sprintf("%s holds an offer for %s, which this change removes", a.App, s.programmeName(h.Programme)))
			}
			if cat := holdPool(h).cat; cat != "" {
				if _, ok := nxt.Category(cat); !ok {
					out.Blocking = append(out.Blocking, fmt.Sprintf("%s holds a seat set aside for %s, which this change removes", a.App, poolName(*cur, cat)))
				}
			}
		}
		was, now := len(cur.Missing(a)) == 0, len(nxt.Missing(a)) == 0
		switch {
		case was && !now:
			out.Effects = append(out.Effects, fmt.Sprintf("%s %s becomes incomplete: %s", a.App, a.Details.Name, strings.Join(nxt.Missing(a), "; ")))
		case !was && now:
			out.Effects = append(out.Effects, fmt.Sprintf("%s %s becomes complete", a.App, a.Details.Name))
		}
		for _, p := range a.Details.Preferences {
			if _, ok := cur.Programme(p); ok {
				if _, ok := nxt.Programme(p); !ok {
					out.Effects = append(out.Effects, fmt.Sprintf("%s loses the preference %s, which is removed", a.App, s.programmeName(p)))
				}
			}
		}
		c1, _ := cur.CountedCategory(a)
		c2, note := nxt.CountedCategory(a)
		if c1 != c2 && c1 != "" {
			out.Effects = append(out.Effects, fmt.Sprintf("%s: %s", a.App, note))
		}
	}
	m1, m2 := BuildMerit(&before), BuildMerit(&after)
	rank, score := map[string]int{}, map[string]string{}
	for _, r := range m1.Rows {
		rank[r.App], score[r.App] = r.Rank, r.Score
	}
	rescored := 0
	for _, r := range m2.Rows {
		if old, ok := rank[r.App]; ok && old != r.Rank {
			out.Effects = append(out.Effects, fmt.Sprintf("%s moves from rank %d to rank %d", r.App, old, r.Rank))
		}
		if old, ok := score[r.App]; ok && old != r.Score {
			rescored++
		}
	}
	if rescored > 0 {
		out.Effects = append(out.Effects, fmt.Sprintf("%d ranked applicants get a different score (out of %d instead of %d)", rescored, nxt.TotalWeight(), cur.TotalWeight()))
	}
	held := map[pool]int{}
	for _, a := range s.Applicants {
		if !a.Withdrawn && a.Offer.Live() {
			held[holdPool(a.Offer)]++
		}
	}
	for _, p := range nxt.Programmes {
		if n := held[pool{p.ID, ""}]; n > p.OpenSeats {
			out.Effects = append(out.Effects, fmt.Sprintf("%s: %d open seats are already offered but only %d would be set up", p.Name, n, p.OpenSeats))
		}
		for _, k := range nxt.Categories {
			if n := held[pool{p.ID, k.ID}]; n > p.CategorySeats[k.ID] {
				out.Effects = append(out.Effects, fmt.Sprintf("%s: %d %s seats are already offered but only %d would be set up", p.Name, n, k.Name, p.CategorySeats[k.ID]))
			}
		}
	}
	if len(s.Rounds) > 0 && len(out.Effects) > 0 {
		out.Effects = append(out.Effects, "rounds already run keep the set-up and merit list they were run on; their offers and letters do not change")
	}
	return out
}

// Letter is an offer or confirmation letter, worked out from the round's own
// record, so it says what was decided then even if the set-up has changed since.
type Letter struct {
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Institution string   `json:"institution"`
	Intake      string   `json:"intake"`
	Dated       Date     `json:"dated"`
	App         string   `json:"app"`
	To          string   `json:"to"`
	Paragraphs  []string `json:"paragraphs"`
	Note        string   `json:"note"`
}

var ordinals = []string{"", "first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth"}

// BuildLetter prepares the letter of the given kind for one application.
func BuildLetter(s *State, app, kind string, today Date) (Letter, error) {
	a, ok := s.Find(app)
	if !ok {
		return Letter{}, fmt.Errorf("there is no application %q", app)
	}
	if a.Offer == nil {
		return Letter{}, fmt.Errorf("%s has not been offered a seat", app)
	}
	if a.Withdrawn {
		return Letter{}, fmt.Errorf("%s is withdrawn", app)
	}
	h := a.Offer
	var round *Round
	for i := range s.Rounds {
		if s.Rounds[i].N == h.Round {
			round = &s.Rounds[i]
		}
	}
	if round == nil {
		return Letter{}, fmt.Errorf("the round of %s's offer is missing from the log", app)
	}
	c := round.Config
	prog := h.Programme
	if p, ok := c.Programme(h.Programme); ok {
		prog = p.Name
	}
	var under string
	switch {
	case h.Converted != "":
		under = "in a seat set aside for " + poolName(c, h.Converted) + ", offered on open merit because no applicant of that category was waiting for it"
	case h.Pool != "":
		under = "in a seat set aside for " + poolName(c, h.Pool)
	default:
		under = "on open merit"
	}
	pref := 0
	for _, o := range round.Offers {
		if o.App == app {
			pref = o.Pref
		}
	}
	prefWord := fmt.Sprint(pref)
	if pref > 0 && pref < len(ordinals) {
		prefWord = ordinals[pref]
	}
	to := a.Details.Name
	if a.Details.Guardian != "" {
		to = a.Details.Guardian + ", for " + a.Details.Name
	}
	l := Letter{Kind: kind, Institution: c.Institution, Intake: c.Intake, App: app, To: to, Dated: today, Note: c.LetterNote}
	switch kind {
	case "offer":
		if h.Response == Declined || h.Response == Lapsed {
			return Letter{}, fmt.Errorf("%s's offer is recorded as %s: there is no offer to send", app, h.Response)
		}
		l.Title = "Offer of admission"
		l.Dated = round.RunOn
		l.Paragraphs = []string{
			fmt.Sprintf("%s (application %s) is offered a place in %s, %s, %s. This was the applicant's %s preference.", a.Details.Name, app, prog, c.Intake, under, prefWord),
			fmt.Sprintf("The offer is made in allotment round %d, run on %s, at merit rank %d with a score of %s out of %d.", h.Round, round.RunOn, h.Rank, h.Score, c.TotalWeight()),
			fmt.Sprintf("Please tell us by %s whether you accept it. If we have not heard from you by the end of that day, the place may be offered to the next applicant waiting.", h.RespondBy),
		}
	case "confirmation":
		if h.Response != Accepted {
			return Letter{}, fmt.Errorf("%s has not accepted an offer, so there is nothing to confirm", app)
		}
		l.Title = "Confirmation of admission"
		l.Paragraphs = []string{
			fmt.Sprintf("We confirm that %s (application %s) has accepted a place in %s, %s, %s.", a.Details.Name, app, prog, c.Intake, under),
			fmt.Sprintf("The place was offered in allotment round %d on %s, and its acceptance was recorded as received on %s.", h.Round, round.RunOn, h.RespondedOn),
		}
	default:
		return Letter{}, fmt.Errorf("%q is not a letter this tool writes: use offer or confirmation", kind)
	}
	return l, nil
}

// RegisterRow is one line of the admissions register export.
type RegisterRow []string

// RegisterHeader names the columns of the register export. It is this tool's
// own working layout, not a prescribed form.
var RegisterHeader = []string{"Application", "Name", "Date of birth", "Parent or guardian", "Phone", "Email",
	"Category claimed", "Category counted", "Preferences", "Received on", "Received via", "Documents",
	"Complete", "Merit rank now", "Score now", "Offer round", "Offered programme", "Seat", "Respond by",
	"Response", "Response on", "Withdrawn", "Corrections"}

// Register lists every application, withdrawn ones included, with where it stands now.
func Register(s *State) []RegisterRow {
	c := &s.Config
	merit := BuildMerit(s)
	rows := map[string]*MeritRow{}
	for i := range merit.Rows {
		rows[merit.Rows[i].App] = &merit.Rows[i]
	}
	var out []RegisterRow
	for _, a := range s.Applicants {
		d := a.Details
		var prefs, docs []string
		for _, p := range d.Preferences {
			prefs = append(prefs, s.programmeName(p))
		}
		ids := make([]string, 0, len(a.Docs))
		for id := range a.Docs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			name := id
			if doc, ok := c.Document(id); ok {
				name = doc.Name
			}
			docs = append(docs, name+": "+a.Docs[id].Status)
		}
		counted, _ := c.CountedCategory(a)
		complete := "no: " + strings.Join(c.Missing(a), "; ")
		if len(c.Missing(a)) == 0 {
			complete = "yes"
		}
		rank, score := "", ""
		if r, ok := rows[a.App]; ok {
			rank, score = fmt.Sprint(r.Rank), r.Score
		}
		row := RegisterRow{a.App, d.Name, string(d.DOB), d.Guardian, d.Phone, d.Email, poolNameOrBlank(*c, d.Category), poolNameOrBlank(*c, counted),
			strings.Join(prefs, " > "), string(d.ReceivedOn), d.Via, strings.Join(docs, "; "), complete, rank, score}
		if h := a.Offer; h != nil {
			seat := poolName(*c, h.Pool)
			if h.Converted != "" {
				seat = "open (set aside for " + poolName(*c, h.Converted) + ")"
			}
			row = append(row, fmt.Sprint(h.Round), s.programmeName(h.Programme), seat, string(h.RespondBy), h.Response, string(h.RespondedOn))
		} else {
			row = append(row, "", "", "", "", "", "")
		}
		withdrawn := ""
		if a.Withdrawn {
			withdrawn = "yes: " + a.WithdrawNote
		}
		row = append(row, withdrawn, fmt.Sprint(a.Corrections))
		out = append(out, row)
	}
	return out
}

func poolNameOrBlank(c Config, cat string) string {
	if cat == "" {
		return ""
	}
	return poolName(c, cat)
}

// CSVSafe stops a spreadsheet from running a typed name as a formula.
func CSVSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
