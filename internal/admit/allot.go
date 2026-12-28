package admit

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Offer is one seat offered in a round.
type Offer struct {
	App       string `json:"app"`
	Name      string `json:"name"`
	Programme string `json:"programme"`
	Pool      string `json:"pool"`      // "" open seat, else the category ID
	Converted string `json:"converted"` // a set-aside seat of this category given on open merit
	Rank      int    `json:"rank"`
	Score     string `json:"score"`
	Pref      int    `json:"pref"` // which preference it is, 1 = first choice
}

// SeatLine is one pool of one programme after the round.
type SeatLine struct {
	Programme string `json:"programme"`
	Pool      string `json:"pool"`
	Seats     int    `json:"seats"`     // as set up
	Held      int    `json:"held"`      // already taken by offers from earlier rounds
	Offered   int    `json:"offered"`   // offered in this round
	Converted int    `json:"converted"` // of the set-aside seats, how many went to open merit
	Vacant    int    `json:"vacant"`
	Note      string `json:"note"`
}

// WaitEntry is one applicant waiting for a programme.
type WaitEntry struct {
	Position int      `json:"position"`
	App      string   `json:"app"`
	Name     string   `json:"name"`
	Rank     int      `json:"rank"`
	Pools    []string `json:"pools"`
}

// Waitlist is everyone still waiting for one programme, in merit order.
type Waitlist struct {
	Programme string      `json:"programme"`
	Entries   []WaitEntry `json:"entries"`
}

// Round is one allotment round. When run, the whole thing — the configuration
// it used and the merit list as it stood — is written into the log, so a later
// change to weights, seats or marks cannot rewrite who was offered what or why.
type Round struct {
	N         int        `json:"n"`
	RunOn     Date       `json:"runOn"`
	RunAt     string     `json:"runAt"`
	RespondBy Date       `json:"respondBy"`
	Config    Config     `json:"config"`
	Merit     []MeritRow `json:"merit"`
	Offers    []Offer    `json:"offers"`
	Seats     []SeatLine `json:"seats"`
	Waitlists []Waitlist `json:"waitlists"`
	Warnings  []string   `json:"warnings"`
	Blocking  []string   `json:"blocking"` // in a preview: why it cannot be run yet; empty once run
}

type pool struct{ prog, cat string }

// PlanRound works out the next round without recording it.
//
// The rule, in full: offers already issued stand; nobody holding an offer is
// moved. Everyone else complete and active is taken in merit order; for each
// preference in turn the applicant takes an open seat if one is left, otherwise
// a seat set aside for the category counted for them. So a category applicant
// high enough on merit takes an open seat and leaves the set-aside seat for the
// next one. Where a programme says so, set-aside seats that no applicant of the
// category is left to want are then offered on open merit, and the round is
// worked again.
func PlanRound(s *State, respondBy Date, today Date) Round {
	c := s.Config.Clone()
	merit := BuildMerit(s)
	r := Round{N: len(s.Rounds) + 1, RunOn: today, RespondBy: respondBy, Config: c, Merit: merit.Rows,
		Offers: []Offer{}, Seats: []SeatLine{}, Waitlists: []Waitlist{}, Warnings: []string{}, Blocking: []string{}}
	block := func(format string, args ...any) { r.Blocking = append(r.Blocking, fmt.Sprintf(format, args...)) }

	r.Blocking = append(r.Blocking, merit.Problems...)
	if err := c.Validate(); err != nil {
		block("the set-up has problems: %v", err)
	}
	if respondBy == "" {
		block("give a respond-by date for the offers")
	} else if respondBy < today {
		block("the respond-by date %s has already passed", respondBy)
	}
	for _, d := range PossibleDuplicates(s) {
		block("%s and %s may be the same person (%s): withdraw one, or confirm they are different people", d.A, d.B, d.Why)
	}

	// Seats already taken by offers that still stand.
	held := map[pool]int{}
	for _, a := range s.Applicants {
		if a.Withdrawn || !a.Offer.Live() {
			continue
		}
		held[holdPool(a.Offer)]++
	}

	nameOf := func(id string) string { return s.programmeName(id) }
	var candidates []*MeritRow
	for i := range merit.Rows {
		if merit.Rows[i].a.Offer == nil {
			candidates = append(candidates, &merit.Rows[i])
		}
	}

	converted := map[pool]int{}
	var offers []Offer
	var left map[pool]int
	// Each pass that changes anything converts at least one more seat, and no more
	// seats can be converted than are set aside, so this many passes always ends on
	// a pass that changes nothing. (A category applicant who moves to a converted
	// seat frees their own set-aside seat one at a time, so a bound per pool is too small.)
	setAside := 0
	for _, p := range c.Programmes {
		for _, n := range p.CategorySeats {
			setAside += n
		}
	}
	for pass := 0; pass <= setAside+1; pass++ {
		offers, left = assign(c, candidates, held, converted)
		changed := false
		for _, p := range c.Programmes {
			if !p.UnfilledToOpen {
				continue
			}
			for _, k := range c.Categories {
				key := pool{p.ID, k.ID}
				if left[key] > 0 {
					converted[key] += left[key]
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	r.Offers = offers
	if r.Offers == nil {
		r.Offers = []Offer{}
	}

	// Seat lines.
	offeredIn := map[pool]int{}
	for _, o := range r.Offers {
		offeredIn[pool{o.Programme, o.Pool}]++
	}
	for _, p := range c.Programmes {
		pools := []pool{{p.ID, ""}}
		for _, k := range c.Categories {
			if p.CategorySeats[k.ID] > 0 {
				pools = append(pools, pool{p.ID, k.ID})
			}
		}
		for _, key := range pools {
			seats := p.OpenSeats
			if key.cat != "" {
				seats = p.CategorySeats[key.cat]
			}
			line := SeatLine{Programme: p.ID, Pool: key.cat, Seats: seats, Held: held[key], Offered: offeredIn[key], Converted: converted[key]}
			line.Vacant = seats - line.Held - line.Offered - line.Converted
			if key.cat == "" {
				// seats converted from categories were offered as open seats
				conv := 0
				for _, k := range c.Categories {
					conv += converted[pool{p.ID, k.ID}]
				}
				line.Vacant += conv
			}
			switch {
			case line.Vacant < 0:
				line.Note = fmt.Sprintf("over-allotted by %d: offers from earlier rounds exceed the seats now set up", -line.Vacant)
				r.Warnings = append(r.Warnings, fmt.Sprintf("%s %s: %s", p.Name, poolName(c, key.cat), line.Note))
			case line.Vacant > 0 && key.cat != "":
				line.Note = "vacant: no applicant counted in this category is left who wants it"
				if !p.UnfilledToOpen {
					line.Note += " (this programme keeps unfilled set-aside seats vacant)"
				}
			case line.Vacant > 0:
				line.Note = "vacant: nobody complete and waiting wants it"
			}
			r.Seats = append(r.Seats, line)
		}
	}

	// Waitlists: everyone complete, active and without an offer, per programme.
	got := map[string]bool{}
	for _, o := range r.Offers {
		got[o.App] = true
	}
	for _, p := range c.Programmes {
		wl := Waitlist{Programme: p.ID, Entries: []WaitEntry{}}
		for _, row := range candidates {
			if got[row.App] || !contains(row.Preferences, p.ID) {
				continue
			}
			pools := []string{"open"}
			if row.Counted != "" && p.CategorySeats[row.Counted] > 0 {
				pools = append(pools, poolName(c, row.Counted))
			}
			wl.Entries = append(wl.Entries, WaitEntry{Position: len(wl.Entries) + 1, App: row.App, Name: row.Name, Rank: row.Rank, Pools: pools})
		}
		r.Waitlists = append(r.Waitlists, wl)
	}

	r.Warnings = append(r.Warnings, holderWarnings(s, &merit, candidates, r.Offers, nameOf)...)
	r.Warnings = append(r.Warnings, tieWarnings(&merit, got, r.Offers)...)
	return r
}

func holdPool(h *Holding) pool {
	if h.Converted != "" {
		return pool{h.Programme, h.Converted}
	}
	return pool{h.Programme, h.Pool}
}

func poolName(c Config, cat string) string {
	if cat == "" {
		return "open"
	}
	if k, ok := c.Category(cat); ok {
		return k.Name
	}
	return cat
}

// assign is one merit-order pass over the seats left.
func assign(c Config, candidates []*MeritRow, held, converted map[pool]int) ([]Offer, map[pool]int) {
	left := map[pool]int{}
	conv := map[pool]int{}
	for _, p := range c.Programmes {
		left[pool{p.ID, ""}] = p.OpenSeats - held[pool{p.ID, ""}]
		for _, k := range c.Categories {
			key := pool{p.ID, k.ID}
			left[key] = p.CategorySeats[k.ID] - held[key] - converted[key]
			conv[key] = converted[key]
		}
	}
	var offers []Offer
	for _, row := range candidates {
		for i, prog := range row.Preferences {
			o := Offer{App: row.App, Name: row.Name, Programme: prog, Rank: row.Rank, Score: row.Score, Pref: i + 1}
			if left[pool{prog, ""}] > 0 {
				left[pool{prog, ""}]--
			} else if from := takeConverted(c, prog, conv); from != "" {
				o.Converted = from
			} else if row.Counted != "" && left[pool{prog, row.Counted}] > 0 {
				left[pool{prog, row.Counted}]--
				o.Pool = row.Counted
			} else {
				continue
			}
			offers = append(offers, o)
			break
		}
	}
	return offers, left
}

func takeConverted(c Config, prog string, conv map[pool]int) string {
	for _, k := range c.Categories {
		if key := (pool{prog, k.ID}); conv[key] > 0 {
			conv[key]--
			return k.ID
		}
	}
	return ""
}

// holderWarnings compares every offer that stands with the merit list as it is
// now: a mark corrected, a document rejected or a late application can put
// somebody waiting above somebody already offered. The tool does not take an
// issued offer back; it says so, so a person decides.
func holderWarnings(s *State, merit *Merit, candidates []*MeritRow, offers []Offer, nameOf func(string) string) []string {
	var out []string
	gotPref := map[string]int{}
	for _, o := range offers {
		gotPref[o.App] = o.Pref
	}
	pos := map[string]int{}
	for i, row := range merit.Rows {
		pos[row.App] = i
	}
	notRanked := map[string][]string{}
	for _, n := range merit.NotRanked {
		notRanked[n.App] = n.Reasons
	}
	for _, a := range s.Applicants {
		if a.Withdrawn || !a.Offer.Live() {
			continue
		}
		h := a.Offer
		where := nameOf(h.Programme) + " (" + poolName(s.Config, holdPool(h).cat) + ")"
		i, ranked := pos[a.App]
		if !ranked {
			out = append(out, fmt.Sprintf("%s holds an offer for %s from round %d but is no longer complete: %s", a.App, where, h.Round, strings.Join(notRanked[a.App], "; ")))
			continue
		}
		if now := merit.Rows[i].Score; now != h.Score {
			out = append(out, fmt.Sprintf("%s was offered %s on a score of %s; the score is now %s", a.App, where, h.Score, now))
		}
		if h.Pool != "" && merit.Rows[i].Counted != h.Pool {
			out = append(out, fmt.Sprintf("%s holds %s from round %d, a seat set aside for that category, but the claim is no longer counted (%s). Issued offers are never taken back by this tool: decide this by hand", a.App, where, h.Round, merit.Rows[i].CategoryNote))
		}
		var above []string
		for _, x := range candidates {
			if pos[x.App] >= i || !contains(x.Preferences, h.Programme) {
				continue
			}
			if p, ok := gotPref[x.App]; ok && p <= indexOf(x.Preferences, h.Programme)+1 {
				continue // this round gives them that programme or one they put higher
			}
			// an open seat (or a set-aside seat given on open merit) is anyone's on merit;
			// a set-aside seat is only for applicants counted in that category
			if h.Pool == "" || x.Counted == h.Pool {
				above = append(above, x.App)
			}
		}
		if len(above) > 0 {
			out = append(out, fmt.Sprintf("%s now rank above %s, who holds %s from round %d. Issued offers are never taken back by this tool: decide this by hand", strings.Join(above, ", "), a.App, where, h.Round))
		}
	}
	return out
}

// tieWarnings flags a tie your rules did not settle where it decided who got a seat.
func tieWarnings(merit *Merit, got map[string]bool, offers []Offer) []string {
	var out []string
	progOf := map[string]string{}
	for _, o := range offers {
		progOf[o.App] = o.Programme
	}
	for i := 1; i < len(merit.Rows); i++ {
		a, b := &merit.Rows[i-1], &merit.Rows[i]
		if !a.Unbroken || !b.Unbroken || a.exact.Cmp(b.exact) != 0 {
			continue
		}
		if got[a.App] && !got[b.App] && contains(b.Preferences, progOf[a.App]) {
			out = append(out, fmt.Sprintf("%s got a seat %s also wanted only because of the application number: the two are tied and none of your tie-breakers settles it", a.App, b.App))
		}
	}
	return out
}

// RunRound plans the next round and, if nothing blocks it, writes it to the log.
func (l *Ledger) RunRound(respondBy Date, now time.Time) (Round, error) {
	s := l.Replay()
	r := PlanRound(s, respondBy, DateOf(now))
	if len(r.Blocking) > 0 {
		return Round{}, errors.New(strings.Join(r.Blocking, "; "))
	}
	if len(r.Offers) == 0 {
		return Round{}, errors.New("this round would offer no seats: nothing to record")
	}
	r.RunAt = now.Format(time.RFC3339)
	r.Blocking = []string{}
	l.Events = append(l.Events, Event{Seq: s.lastSeq + 1, Kind: KindRound, RecordedAt: r.RunAt, Round: &r})
	return r, nil
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}
