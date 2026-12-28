package admit

import (
	"fmt"
	"math/big"
	"sort"
)

// Part is one criterion's share of a score.
type Part struct {
	Criterion string `json:"criterion"`
	Name      string `json:"name"`
	Obtained  string `json:"obtained"`
	OutOf     string `json:"outOf"`
	Points    string `json:"points"` // weight × obtained ÷ out of, to 3 decimals
	Weight    int    `json:"weight"`
}

// MeritRow is one ranked applicant.
type MeritRow struct {
	Rank         int      `json:"rank"`
	App          string   `json:"app"`
	Name         string   `json:"name"`
	Claimed      string   `json:"claimed"` // category claimed on the form
	Counted      string   `json:"counted"` // category counted for set-aside seats; "" = open merit only
	CategoryNote string   `json:"categoryNote"`
	Score        string   `json:"score"` // to 3 decimals; ranking used the exact value
	Parts        []Part   `json:"parts"`
	Preferences  []string `json:"preferences"`
	TiedWith     []string `json:"tiedWith"` // exactly the same score
	Notes        []string `json:"notes"`    // how a tie was settled
	Unbroken     bool     `json:"unbroken"` // a tie your rules did not settle; placed by application number

	exact *big.Rat
	a     *Applicant
}

// NotRanked is an applicant left off the merit list, with every reason.
type NotRanked struct {
	App     string   `json:"app"`
	Name    string   `json:"name"`
	Reasons []string `json:"reasons"`
}

// Merit is the merit list as the log stands now.
type Merit struct {
	Rows      []MeritRow  `json:"rows"`
	NotRanked []NotRanked `json:"notRanked"`
	Withdrawn int         `json:"withdrawn"`
	OutOf     int         `json:"outOf"`
	Problems  []string    `json:"problems"`
}

// Missing lists why an application is not complete, against the current
// checklist and criteria. Only a verified document counts: a copy that was
// received but not checked is not complete, and a blank mark is missing, not zero.
func (c *Config) Missing(a *Applicant) []string {
	var out []string
	for _, d := range c.Documents {
		if !d.Required {
			continue
		}
		st := a.Docs[d.ID]
		switch st.Status {
		case DocVerified:
		case DocReceived:
			out = append(out, d.Name+": received, not yet verified")
		case DocRejected:
			out = append(out, d.Name+": not accepted ("+st.Note+")")
		default:
			out = append(out, d.Name+": not received")
		}
	}
	for _, k := range c.Criteria {
		if _, ok := a.Marks[k.ID]; !ok {
			out = append(out, "no mark recorded for "+k.Name)
		}
	}
	if len(c.livePrefs(a)) == 0 {
		out = append(out, "none of the programmes applied for is offered any longer")
	}
	return out
}

func (c *Config) livePrefs(a *Applicant) []string {
	var out []string
	for _, p := range a.Details.Preferences {
		if _, ok := c.Programme(p); ok {
			out = append(out, p)
		}
	}
	return out
}

// CountedCategory is the category whose set-aside seats the applicant may
// take, and if a claim is not counted, why. A claim needs its certificate
// verified when the category asks for one.
func (c *Config) CountedCategory(a *Applicant) (string, string) {
	id := a.Details.Category
	if id == "" {
		return "", ""
	}
	k, ok := c.Category(id)
	if !ok {
		return "", "claimed a category this intake no longer has: open merit only"
	}
	if k.CertificateDoc == "" {
		return id, ""
	}
	d, _ := c.Document(k.CertificateDoc)
	if a.Docs[d.ID].Status != DocVerified {
		return "", fmt.Sprintf("claim to %s not counted: %s not verified, so open merit only", k.Name, d.Name)
	}
	return id, ""
}

// Score is the exact weighted score: Σ weight × obtained ÷ out of. Marks from
// different boards are compared as a share of their own maximum, never raw.
func (c *Config) Score(a *Applicant) (*big.Rat, []Part) {
	total := new(big.Rat)
	var parts []Part
	for _, k := range c.Criteria {
		m := a.Marks[k.ID]
		pts := big.NewRat(int64(k.Weight)*int64(m.Obtained), int64(m.OutOf))
		total.Add(total, pts)
		parts = append(parts, Part{Criterion: k.ID, Name: k.Name, Obtained: m.Obtained.String(), OutOf: m.OutOf.String(), Points: Decimal(pts, 3), Weight: k.Weight})
	}
	return total, parts
}

// BuildMerit ranks every complete, active applicant. Scores are compared
// exactly; equal scores go through the tie-breakers in order, and a tie none of
// them settles is placed by application number and marked as such.
func BuildMerit(s *State) Merit {
	c := &s.Config
	m := Merit{Rows: []MeritRow{}, NotRanked: []NotRanked{}, Problems: []string{}, OutOf: c.TotalWeight()}
	if len(c.Criteria) == 0 {
		m.Problems = append(m.Problems, "no merit criteria are set up, so nobody can be ranked")
	}
	if len(c.Programmes) == 0 {
		m.Problems = append(m.Problems, "no programmes are set up")
	}
	for _, a := range s.Applicants {
		if a.Withdrawn {
			m.Withdrawn++
			continue
		}
		if len(c.Criteria) == 0 {
			m.NotRanked = append(m.NotRanked, NotRanked{App: a.App, Name: a.Details.Name, Reasons: []string{"no merit criteria are set up"}})
			continue
		}
		if why := c.Missing(a); len(why) > 0 {
			m.NotRanked = append(m.NotRanked, NotRanked{App: a.App, Name: a.Details.Name, Reasons: why})
			continue
		}
		exact, parts := c.Score(a)
		counted, note := c.CountedCategory(a)
		m.Rows = append(m.Rows, MeritRow{
			App: a.App, Name: a.Details.Name, Claimed: a.Details.Category, Counted: counted, CategoryNote: note,
			Score: Decimal(exact, 3), Parts: parts, Preferences: c.livePrefs(a), TiedWith: []string{}, Notes: []string{},
			exact: exact, a: a,
		})
	}
	sort.SliceStable(m.Rows, func(i, j int) bool {
		cmp, _ := c.compare(&m.Rows[i], &m.Rows[j])
		return cmp < 0
	})
	byScore := map[string][]string{}
	for _, r := range m.Rows {
		k := r.exact.RatString()
		byScore[k] = append(byScore[k], r.App)
	}
	for i := range m.Rows {
		r := &m.Rows[i]
		r.Rank = i + 1
		for _, other := range byScore[r.exact.RatString()] {
			if other != r.App {
				r.TiedWith = append(r.TiedWith, other)
			}
		}
		if i == 0 || m.Rows[i-1].exact.Cmp(r.exact) != 0 {
			continue
		}
		above := &m.Rows[i-1]
		_, level := c.compare(above, r)
		why := c.levelLabel(level)
		above.Notes = append(above.Notes, fmt.Sprintf("same score as %s, placed above on %s", r.App, why))
		r.Notes = append(r.Notes, fmt.Sprintf("same score as %s, placed below on %s", above.App, why))
		if level > len(c.TieBreakers) {
			above.Unbroken, r.Unbroken = true, true
		}
		for i, t := range c.TieBreakers {
			if i+1 < level && (t.Kind == TieOlder || t.Kind == TieYounger) && (above.a.Details.DOB == "" || r.a.Details.DOB == "") {
				r.Notes = append(r.Notes, "date of birth missing for one of the pair, so the age tie-breaker could not decide")
			}
		}
	}
	return m
}

// compare orders two rows: a negative result puts a first. level is the key
// that decided: 0 the score, 1..n a tie-breaker, n+1 the application number.
func (c *Config) compare(a, b *MeritRow) (int, int) {
	if d := b.exact.Cmp(a.exact); d != 0 {
		return d, 0
	}
	for i, t := range c.TieBreakers {
		if d := c.tieCompare(t, a.a, b.a); d != 0 {
			return d, i + 1
		}
	}
	if appNum(a.App) < appNum(b.App) {
		return -1, len(c.TieBreakers) + 1
	}
	return 1, len(c.TieBreakers) + 1
}

func (c *Config) tieCompare(t TieBreaker, a, b *Applicant) int {
	switch t.Kind {
	case TieCriterion:
		ma, oka := a.Marks[t.Criterion]
		mb, okb := b.Marks[t.Criterion]
		if !oka || !okb {
			return 0
		}
		ra := big.NewRat(int64(ma.Obtained), int64(ma.OutOf))
		rb := big.NewRat(int64(mb.Obtained), int64(mb.OutOf))
		return rb.Cmp(ra)
	case TieOlder, TieYounger:
		da, db := a.Details.DOB, b.Details.DOB
		if da == "" || db == "" || da == db {
			return 0
		}
		d := -1
		if da > db {
			d = 1
		}
		if t.Kind == TieYounger {
			d = -d
		}
		return d
	case TieEarlier:
		da, db := a.Details.ReceivedOn, b.Details.ReceivedOn
		if da == db {
			return 0
		}
		if da < db {
			return -1
		}
		return 1
	}
	return 0
}

func (c *Config) levelLabel(level int) string {
	if level >= 1 && level <= len(c.TieBreakers) {
		return "tie-breaker " + fmt.Sprint(level) + ", " + c.TieBreakerLabel(c.TieBreakers[level-1])
	}
	return "application number only — none of your tie-breakers settled it"
}
