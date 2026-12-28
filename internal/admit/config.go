// Package admit is the pure logic of the admission intake tool: the intake's
// configuration, the append-only log of everything that happens to an
// application, the merit list built from it, and the seat allotment rounds.
// Nothing here touches the disk or the network.
package admit

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Config is how one intake is set up: what is offered, which documents are
// asked for, how merit is worked out and how seats are split. It is the
// institution's own policy. No quota, cut-off or document list here comes from
// any law; the operator types every one of them.
type Config struct {
	Institution string       `json:"institution"`
	Intake      string       `json:"intake"`
	Programmes  []Programme  `json:"programmes"`
	Categories  []Category   `json:"categories"`
	Documents   []Document   `json:"documents"`
	Criteria    []Criterion  `json:"criteria"`
	TieBreakers []TieBreaker `json:"tieBreakers"`
	ExtraFields []string     `json:"extraFields"`
	LetterNote  string       `json:"letterNote"`
}

// Programme is a class, stream, course or batch with seats to fill.
type Programme struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	OpenSeats int    `json:"openSeats"`
	// CategorySeats holds the seats set aside for each category, by category ID.
	CategorySeats map[string]int `json:"categorySeats"`
	// UnfilledToOpen: once no applicant of a category is left who wants a set-aside
	// seat, the seat is offered on open merit. Off, it stays vacant and is reported.
	UnfilledToOpen bool `json:"unfilledToOpen"`
}

// Category is a group with seats set aside for it (a quota, a reservation, a
// sibling or staff-ward seat — whatever the institution's policy names).
type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// CertificateDoc, when set, is the document that must be verified before a
	// claim to this category is counted. Without it the applicant competes on open merit.
	CertificateDoc string `json:"certificateDoc"`
}

// Document is one line of the checklist.
type Document struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

// Criterion is one component of merit, worth Weight points at full marks.
type Criterion struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Weight int    `json:"weight"`
}

// Tie-breaker kinds, applied in the order listed when two scores are exactly equal.
const (
	TieCriterion = "criterion" // higher share of full marks in one criterion first
	TieOlder     = "older"     // earlier date of birth first
	TieYounger   = "younger"   // later date of birth first
	TieEarlier   = "earlier"   // earlier date the application was received first
)

// TieBreaker is one rule for ordering equal scores.
type TieBreaker struct {
	Kind      string `json:"kind"`
	Criterion string `json:"criterion,omitempty"`
}

// MaxSeats keeps a typing slip (60000 for 60) from looking like a real intake.
const MaxSeats = 5000

// Key folds a name to what it means: case, spaces and punctuation removed, so
// "Room 1", "room1" and "ROOM-1" are one key.
func Key(name string) string {
	return strings.Join(words(name), "")
}

// WordKey is Key with word order ignored too, so "Rao, Asha" and "Asha Rao" match.
func WordKey(name string) string {
	w := words(name)
	sort.Strings(w)
	return strings.Join(w, "")
}

// Same is true when two names are one name typed two ways.
func Same(a, b string) bool {
	return Key(a) == Key(b) || WordKey(a) == WordKey(b)
}

func words(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		// vowel signs (Devanagari, Tamil, ...) are marks, not letters: dropping them made "कमल" and "कमला" one name
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
}

// Programme looks a programme up by ID.
func (c *Config) Programme(id string) (Programme, bool) {
	for _, p := range c.Programmes {
		if p.ID == id {
			return p, true
		}
	}
	return Programme{}, false
}

// Category looks a category up by ID.
func (c *Config) Category(id string) (Category, bool) {
	for _, k := range c.Categories {
		if k.ID == id {
			return k, true
		}
	}
	return Category{}, false
}

// Document looks a document up by ID.
func (c *Config) Document(id string) (Document, bool) {
	for _, d := range c.Documents {
		if d.ID == id {
			return d, true
		}
	}
	return Document{}, false
}

// Criterion looks a criterion up by ID.
func (c *Config) Criterion(id string) (Criterion, bool) {
	for _, k := range c.Criteria {
		if k.ID == id {
			return k, true
		}
	}
	return Criterion{}, false
}

// Clone is a deep copy, so a state read from the log can never write back into it.
func (c Config) Clone() Config {
	out := c
	out.Programmes = append([]Programme(nil), c.Programmes...)
	for i := range out.Programmes {
		seats := map[string]int{}
		for k, v := range c.Programmes[i].CategorySeats {
			seats[k] = v
		}
		out.Programmes[i].CategorySeats = seats
	}
	out.Categories = append([]Category(nil), c.Categories...)
	out.Documents = append([]Document(nil), c.Documents...)
	out.Criteria = append([]Criterion(nil), c.Criteria...)
	out.TieBreakers = append([]TieBreaker(nil), c.TieBreakers...)
	out.ExtraFields = append([]string(nil), c.ExtraFields...)
	return out
}

// TotalWeight is what a perfect score is out of.
func (c *Config) TotalWeight() int {
	total := 0
	for _, k := range c.Criteria {
		total += k.Weight
	}
	return total
}

// Clean trims every name and drops empty extra-field labels.
func (c *Config) Clean() {
	c.Institution = strings.TrimSpace(c.Institution)
	c.Intake = strings.TrimSpace(c.Intake)
	c.LetterNote = strings.TrimSpace(c.LetterNote)
	for i := range c.Programmes {
		c.Programmes[i].Name = strings.TrimSpace(c.Programmes[i].Name)
		if c.Programmes[i].CategorySeats == nil {
			c.Programmes[i].CategorySeats = map[string]int{}
		}
		for id, n := range c.Programmes[i].CategorySeats {
			if n == 0 {
				delete(c.Programmes[i].CategorySeats, id)
			}
		}
	}
	for i := range c.Categories {
		c.Categories[i].Name = strings.TrimSpace(c.Categories[i].Name)
	}
	for i := range c.Documents {
		c.Documents[i].Name = strings.TrimSpace(c.Documents[i].Name)
	}
	for i := range c.Criteria {
		c.Criteria[i].Name = strings.TrimSpace(c.Criteria[i].Name)
	}
	extra := []string{}
	for _, f := range c.ExtraFields {
		if f = strings.TrimSpace(f); f != "" {
			extra = append(extra, f)
		}
	}
	c.ExtraFields = extra
	if c.Programmes == nil {
		c.Programmes = []Programme{}
	}
	if c.Categories == nil {
		c.Categories = []Category{}
	}
	if c.Documents == nil {
		c.Documents = []Document{}
	}
	if c.Criteria == nil {
		c.Criteria = []Criterion{}
	}
	if c.TieBreakers == nil {
		c.TieBreakers = []TieBreaker{}
	}
}

// AssignIDs gives every new item (empty ID) an ID that has never been used in
// this intake, so a new programme can never inherit the offers or the seats of
// a removed one. used holds every ID any earlier configuration carried.
func (c *Config) AssignIDs(used map[string]bool) {
	next := func(prefix string) string {
		for n := 1; ; n++ {
			id := prefix + strconv.Itoa(n)
			if !used[id] {
				used[id] = true
				return id
			}
		}
	}
	for _, id := range c.ids() {
		used[id] = true
	}
	for i := range c.Programmes {
		if c.Programmes[i].ID == "" {
			c.Programmes[i].ID = next("p")
		}
	}
	for i := range c.Categories {
		if c.Categories[i].ID == "" {
			c.Categories[i].ID = next("c")
		}
	}
	for i := range c.Documents {
		if c.Documents[i].ID == "" {
			c.Documents[i].ID = next("d")
		}
	}
	for i := range c.Criteria {
		if c.Criteria[i].ID == "" {
			c.Criteria[i].ID = next("k")
		}
	}
}

func (c *Config) ids() []string {
	var out []string
	for _, p := range c.Programmes {
		out = append(out, p.ID)
	}
	for _, k := range c.Categories {
		out = append(out, k.ID)
	}
	for _, d := range c.Documents {
		out = append(out, d.ID)
	}
	for _, k := range c.Criteria {
		out = append(out, k.ID)
	}
	return out
}

// Validate refuses a configuration that cannot mean what its operator thinks:
// a name used twice (even typed two ways), a seat count below zero, seats set
// aside for a category that does not exist, a tie-breaker on a missing criterion.
func (c *Config) Validate() error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	unique := func(what string, names []string) {
		var seen []string
		for _, n := range names {
			if n == "" {
				add("a %s has no name", what)
				continue
			}
			if Key(n) == "" {
				add("the %s %q has no letters or digits in its name", what, n)
				continue
			}
			for _, prev := range seen {
				if Same(prev, n) {
					add("the %s %q and %q are the same name typed two ways: use one", what, prev, n)
				}
			}
			seen = append(seen, n)
		}
	}
	var names []string
	for _, p := range c.Programmes {
		names = append(names, p.Name)
	}
	unique("programme", names)
	names = nil
	for _, k := range c.Categories {
		names = append(names, k.Name)
		if Key(k.Name) == "open" || Key(k.Name) == "general" {
			add("the category %q would be confused with open merit: open seats are already separate", k.Name)
		}
	}
	unique("category", names)
	names = nil
	for _, d := range c.Documents {
		names = append(names, d.Name)
	}
	unique("document", names)
	names = nil
	for _, k := range c.Criteria {
		names = append(names, k.Name)
		if k.Weight <= 0 || k.Weight > 1000 {
			add("the criterion %q needs a weight from 1 to 1000 points", k.Name)
		}
	}
	unique("criterion", names)
	unique("extra field", c.ExtraFields)
	seenID := map[string]bool{}
	for _, id := range c.ids() {
		if id != "" && seenID[id] {
			add("the ID %q is used twice: each programme, category, document and criterion needs its own", id)
		}
		seenID[id] = true
	}

	for _, p := range c.Programmes {
		if p.OpenSeats < 0 || p.OpenSeats > MaxSeats {
			add("%s: open seats must be from 0 to %d", p.Name, MaxSeats)
		}
		total := p.OpenSeats
		for id, n := range p.CategorySeats {
			k, ok := c.Category(id)
			if !ok {
				add("%s: seats are set aside for a category that does not exist (%s)", p.Name, id)
				continue
			}
			if n < 0 || n > MaxSeats {
				add("%s: seats for %s must be from 0 to %d", p.Name, k.Name, MaxSeats)
			}
			total += n
		}
		if total == 0 {
			add("%s has no seats at all", p.Name)
		}
	}
	for _, k := range c.Categories {
		if k.CertificateDoc == "" {
			continue
		}
		if _, ok := c.Document(k.CertificateDoc); !ok {
			add("the category %q names a certificate that is not on the checklist", k.Name)
		}
	}
	seenTie := map[string]bool{}
	for _, t := range c.TieBreakers {
		key := t.Kind + "/" + t.Criterion
		if seenTie[key] {
			add("a tie-breaker is listed twice")
		}
		seenTie[key] = true
		switch t.Kind {
		case TieCriterion:
			if _, ok := c.Criterion(t.Criterion); !ok {
				add("a tie-breaker names a criterion that does not exist")
			}
		case TieOlder, TieYounger, TieEarlier:
			if t.Criterion != "" {
				add("the %s tie-breaker takes no criterion", t.Kind)
			}
		default:
			add("%q is not a tie-breaker this tool knows", t.Kind)
		}
	}
	if seenTie[TieOlder+"/"] && seenTie[TieYounger+"/"] {
		add("older-first and younger-first cannot both be tie-breakers")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// TieBreakerLabel says a tie-breaker in words.
func (c *Config) TieBreakerLabel(t TieBreaker) string {
	switch t.Kind {
	case TieCriterion:
		if k, ok := c.Criterion(t.Criterion); ok {
			return "higher " + k.Name
		}
		return "higher (removed criterion)"
	case TieOlder:
		return "older applicant first"
	case TieYounger:
		return "younger applicant first"
	case TieEarlier:
		return "application received earlier"
	}
	return t.Kind
}
