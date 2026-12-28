package admit

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Event kinds. The log is append-only: there is no edit and no delete. A
// correction is a new event that names the one it supersedes, and every answer
// the tool gives is worked out again by replaying the log from the start.
const (
	KindConfig   = "config"   // the intake set up or changed (full snapshot)
	KindRegister = "register" // an application taken in
	KindCorrect  = "correct"  // an application's details corrected
	KindMarks    = "marks"    // a mark recorded, or corrected
	KindDocument = "document" // a checklist document's status recorded
	KindWithdraw = "withdraw" // the applicant withdrew, or was withdrawn
	KindNotDup   = "not-dup"  // two look-alike applications confirmed as different people
	KindRound    = "round"    // an allotment round run and its offers issued
	KindResponse = "response" // the applicant's answer to an offer
)

// Document statuses. Only Verified counts towards a complete application.
const (
	DocReceived = "received" // a copy came in; nobody has checked it yet
	DocVerified = "verified" // checked against the original
	DocRejected = "rejected" // checked and not accepted; a new one is needed
	DocPending  = ""         // nothing recorded
)

// Offer responses.
const (
	Accepted = "accepted"
	Declined = "declined"
	Lapsed   = "lapsed" // no answer by the respond-by date, recorded by the operator
)

// Details are what the applicant or a parent fills in on the form.
type Details struct {
	Name        string            `json:"name"`
	DOB         Date              `json:"dob"`
	Guardian    string            `json:"guardian"`
	Phone       string            `json:"phone"`
	Email       string            `json:"email"`
	Category    string            `json:"category"`    // a category ID, or "" for none claimed
	Preferences []string          `json:"preferences"` // programme IDs, first choice first
	ReceivedOn  Date              `json:"receivedOn"`  // the date the form came in, as the operator says
	Via         string            `json:"via"`         // paper, WhatsApp, email, in person, other
	Extra       map[string]string `json:"extra"`
}

func (d *Details) clone() Details {
	out := *d
	out.Preferences = append([]string(nil), d.Preferences...)
	out.Extra = map[string]string{}
	for k, v := range d.Extra {
		out.Extra[k] = v
	}
	return out
}

// Via values accepted on the form.
var ViaValues = []string{"paper", "whatsapp", "email", "in-person", "other"}

// Event is one entry in the log. Only the fields its kind uses are set.
type Event struct {
	Seq        int        `json:"seq"`
	Kind       string     `json:"kind"`
	RecordedAt string     `json:"recordedAt"` // set by the tool when the entry is written, never typed
	App        string     `json:"app,omitempty"`
	Details    *Details   `json:"details,omitempty"`
	Doc        string     `json:"doc,omitempty"`
	Status     string     `json:"status,omitempty"`
	Criterion  string     `json:"criterion,omitempty"`
	Obtained   Hundredths `json:"obtained,omitempty"`
	OutOf      Hundredths `json:"outOf,omitempty"`
	Response   string     `json:"response,omitempty"`
	On         Date       `json:"on,omitempty"` // a date the operator asserts (a response came in on...)
	Other      string     `json:"other,omitempty"`
	Supersedes int        `json:"supersedes,omitempty"`
	Note       string     `json:"note,omitempty"`
	Config     *Config    `json:"config,omitempty"`
	Round      *Round     `json:"round,omitempty"`
}

// Ledger is the whole data file: the log and nothing else.
type Ledger struct {
	Events []Event `json:"events"`
}

// Mark is the latest recorded mark for one criterion.
type Mark struct {
	Obtained Hundredths `json:"obtained"`
	OutOf    Hundredths `json:"outOf"`
	Seq      int        `json:"seq"`
	Revised  bool       `json:"revised"` // an earlier mark for this criterion was superseded
}

// DocState is the latest recorded status of one document.
type DocState struct {
	Status string `json:"status"`
	Note   string `json:"note"`
	At     string `json:"at"`
	Seq    int    `json:"seq"`
}

// Holding is the one offer an applicant can hold. This tool does not upgrade:
// an offer once issued stands until the applicant answers it, and is never
// moved to a higher preference or given to someone else by a later round.
type Holding struct {
	Round       int    `json:"round"`
	Programme   string `json:"programme"`
	Pool        string `json:"pool"`      // "" for open seats, else the category ID
	Converted   string `json:"converted"` // a set-aside seat of this category given on open merit
	Rank        int    `json:"rank"`
	Score       string `json:"score"`
	RespondBy   Date   `json:"respondBy"`
	Response    string `json:"response"` // "", accepted, declined, lapsed
	RespondedOn Date   `json:"respondedOn"`
	ResponseSeq int    `json:"responseSeq"`
}

// Live is true while the offer still takes up its seat.
func (h *Holding) Live() bool { return h != nil && (h.Response == "" || h.Response == Accepted) }

// Applicant is what the log says about one application now.
type Applicant struct {
	App          string              `json:"app"`
	Details      Details             `json:"details"`
	Marks        map[string]Mark     `json:"marks"`
	Docs         map[string]DocState `json:"docs"`
	Withdrawn    bool                `json:"withdrawn"`
	WithdrawNote string              `json:"withdrawNote"`
	Corrections  int                 `json:"corrections"`
	Offer        *Holding            `json:"offer"`
	RegisteredAt string              `json:"registeredAt"`
}

// State is the log replayed.
type State struct {
	Config     Config
	Applicants []*Applicant
	byApp      map[string]*Applicant
	NotDup     map[string]string // pair key -> reason
	Rounds     []Round
	UsedIDs    map[string]bool
	lastSeq    int
}

// Find looks an application up.
func (s *State) Find(app string) (*Applicant, bool) {
	a, ok := s.byApp[app]
	return a, ok
}

// PairKey names a pair of applications regardless of order.
func PairKey(a, b string) string {
	if b < a {
		a, b = b, a
	}
	return a + "|" + b
}

// Replay rebuilds the state from the log, in recording order. Entries are
// never sorted by a date somebody typed, so a correction recorded late lands
// exactly where a correction recorded early would.
func (l *Ledger) Replay() *State {
	s := &State{byApp: map[string]*Applicant{}, NotDup: map[string]string{}, UsedIDs: map[string]bool{}}
	s.Config.Clean()
	for i := range l.Events {
		s.apply(&l.Events[i])
	}
	return s
}

func (s *State) apply(e *Event) {
	s.lastSeq = e.Seq
	switch e.Kind {
	case KindConfig:
		if e.Config != nil {
			s.Config = e.Config.Clone()
			s.Config.Clean()
			for _, id := range s.Config.ids() {
				s.UsedIDs[id] = true
			}
		}
	case KindRegister:
		if e.Details == nil {
			return
		}
		a := &Applicant{App: e.App, Details: e.Details.clone(), Marks: map[string]Mark{}, Docs: map[string]DocState{}, RegisteredAt: e.RecordedAt}
		s.Applicants = append(s.Applicants, a)
		s.byApp[e.App] = a
	case KindCorrect:
		if a, ok := s.byApp[e.App]; ok && e.Details != nil {
			a.Details = e.Details.clone()
			a.Corrections++
		}
	case KindMarks:
		if a, ok := s.byApp[e.App]; ok {
			_, had := a.Marks[e.Criterion]
			prev := a.Marks[e.Criterion]
			a.Marks[e.Criterion] = Mark{Obtained: e.Obtained, OutOf: e.OutOf, Seq: e.Seq, Revised: had || prev.Revised}
		}
	case KindDocument:
		if a, ok := s.byApp[e.App]; ok {
			a.Docs[e.Doc] = DocState{Status: e.Status, Note: e.Note, At: e.RecordedAt, Seq: e.Seq}
		}
	case KindWithdraw:
		if a, ok := s.byApp[e.App]; ok {
			a.Withdrawn = true
			a.WithdrawNote = e.Note
		}
	case KindNotDup:
		s.NotDup[PairKey(e.App, e.Other)] = e.Note
	case KindRound:
		if e.Round == nil {
			return
		}
		s.Rounds = append(s.Rounds, *e.Round)
		for _, o := range e.Round.Offers {
			if a, ok := s.byApp[o.App]; ok {
				a.Offer = &Holding{Round: e.Round.N, Programme: o.Programme, Pool: o.Pool, Converted: o.Converted, Rank: o.Rank, Score: o.Score, RespondBy: e.Round.RespondBy}
			}
		}
	case KindResponse:
		if a, ok := s.byApp[e.App]; ok && a.Offer != nil {
			a.Offer.Response = e.Response
			a.Offer.RespondedOn = e.On
			a.Offer.ResponseSeq = e.Seq
		}
	}
}

// Append checks an entry against everything recorded so far and, if it holds,
// adds it to the log with the next sequence number and the time it was written.
// It returns the entry as stored.
func (l *Ledger) Append(e Event, now time.Time) (Event, error) {
	s := l.Replay()
	if err := s.check(&e, DateOf(now)); err != nil {
		return Event{}, err
	}
	e.Seq = s.lastSeq + 1
	e.RecordedAt = now.Format(time.RFC3339)
	l.Events = append(l.Events, e)
	return e, nil
}

// NextApp is the application number the next registration will get.
func (s *State) NextApp() string {
	return fmt.Sprintf("A-%04d", len(s.Applicants)+1)
}

func (s *State) check(e *Event, today Date) error {
	e.Note = strings.TrimSpace(e.Note)
	needApp := func() (*Applicant, error) {
		a, ok := s.byApp[e.App]
		if !ok {
			return nil, fmt.Errorf("there is no application %q", e.App)
		}
		return a, nil
	}
	switch e.Kind {
	case KindConfig:
		if e.Config == nil {
			return errors.New("no configuration given")
		}
		e.Config.Clean()
		e.Config.AssignIDs(copyUsed(s.UsedIDs))
		return e.Config.Validate()

	case KindRegister:
		if e.Details == nil {
			return errors.New("no application details given")
		}
		if err := s.cleanDetails(e.Details, today); err != nil {
			return err
		}
		e.App = s.NextApp()
		return nil

	case KindCorrect:
		a, err := needApp()
		if err != nil {
			return err
		}
		if e.Details == nil {
			return errors.New("no corrected details given")
		}
		if e.Note == "" {
			return errors.New("say why the details are being corrected: the reason is kept in the register")
		}
		if err := s.cleanDetails(e.Details, today); err != nil {
			return err
		}
		if a.Offer.Live() && !contains(e.Details.Preferences, a.Offer.Programme) {
			return fmt.Errorf("%s holds an offer for %s: that preference cannot be removed while the offer stands", a.App, s.programmeName(a.Offer.Programme))
		}
		if a.Offer.Live() && a.Offer.Pool != "" && e.Details.Category != a.Offer.Pool {
			return fmt.Errorf("%s holds a seat set aside for their category: the category cannot be changed while the offer stands", a.App)
		}
		return nil

	case KindMarks:
		a, err := needApp()
		if err != nil {
			return err
		}
		if _, ok := s.Config.Criterion(e.Criterion); !ok {
			return errors.New("that criterion is not part of this intake")
		}
		if e.OutOf <= 0 {
			return errors.New("give what the mark is out of (the maximum marks), above zero")
		}
		if e.Obtained < 0 || e.Obtained > e.OutOf {
			return fmt.Errorf("%s out of %s: a mark cannot be more than the maximum", e.Obtained, e.OutOf)
		}
		if _, had := a.Marks[e.Criterion]; had && e.Note == "" {
			return errors.New("a mark is already recorded for this criterion: say why it is being corrected")
		}
		return nil

	case KindDocument:
		_, err := needApp()
		if err != nil {
			return err
		}
		if _, ok := s.Config.Document(e.Doc); !ok {
			return errors.New("that document is not on this intake's checklist")
		}
		switch e.Status {
		case DocReceived, DocVerified, DocRejected:
		default:
			return fmt.Errorf("%q is not a document status: use received, verified or rejected", e.Status)
		}
		if e.Status == DocRejected && e.Note == "" {
			return errors.New("say why the document was not accepted: the applicant will need to know")
		}
		return nil

	case KindWithdraw:
		a, err := needApp()
		if err != nil {
			return err
		}
		if a.Withdrawn {
			return fmt.Errorf("%s is already withdrawn", a.App)
		}
		if e.Note == "" {
			return errors.New("say why the application is withdrawn")
		}
		return nil

	case KindNotDup:
		if _, err := needApp(); err != nil {
			return err
		}
		if _, ok := s.byApp[e.Other]; !ok || e.Other == e.App {
			return errors.New("name the other application of the pair")
		}
		if e.Note == "" {
			return errors.New("say how you know these are different people (for example: twins, checked birth certificates)")
		}
		return nil

	case KindRound:
		return errors.New("rounds are run through PlanRound, never posted directly")

	case KindResponse:
		a, err := needApp()
		if err != nil {
			return err
		}
		if a.Offer == nil {
			return fmt.Errorf("%s has not been offered a seat", a.App)
		}
		switch e.Response {
		case Accepted, Declined, Lapsed:
		default:
			return fmt.Errorf("%q is not a response: use accepted, declined or lapsed", e.Response)
		}
		on, err := ParseDate(string(e.On))
		if err != nil {
			return err
		}
		if on == "" {
			on = today // taken when the answer is recorded, never when the page was opened
		}
		if on > today {
			return fmt.Errorf("%s is in the future: record an answer on or after the day it comes in", on)
		}
		offeredOn := s.roundDate(a.Offer.Round)
		if on < offeredOn {
			return fmt.Errorf("the offer was made on %s; an answer cannot come before it", offeredOn)
		}
		if e.Response == Lapsed && on <= a.Offer.RespondBy {
			return fmt.Errorf("the offer is open until %s: it can only lapse after that day", a.Offer.RespondBy)
		}
		e.On = on
		if a.Withdrawn {
			return fmt.Errorf("%s is withdrawn", a.App)
		}
		if a.Offer.Response != "" {
			if e.Note == "" {
				return fmt.Errorf("an answer (%s) is already recorded: say why it is being corrected", a.Offer.Response)
			}
			if !a.Offer.Live() && len(s.Rounds) > a.Offer.Round {
				return fmt.Errorf("the seat %s %s was put back in round %d: the earlier answer can no longer be reversed", a.App, a.Offer.Response, len(s.Rounds))
			}
			e.Supersedes = a.Offer.ResponseSeq
		}
		return nil
	}
	return fmt.Errorf("%q is not something this log records", e.Kind)
}

func (s *State) roundDate(n int) Date {
	for _, r := range s.Rounds {
		if r.N == n {
			return r.RunOn
		}
	}
	return ""
}

func (s *State) programmeName(id string) string {
	if p, ok := s.Config.Programme(id); ok {
		return p.Name
	}
	return id
}

func (s *State) cleanDetails(d *Details, today Date) error {
	d.Name = strings.Join(strings.Fields(d.Name), " ")
	d.Guardian = strings.TrimSpace(d.Guardian)
	d.Phone = strings.TrimSpace(d.Phone)
	d.Email = strings.TrimSpace(d.Email)
	d.Via = strings.TrimSpace(d.Via)
	if d.Name == "" {
		return errors.New("the applicant's name is needed")
	}
	dob, err := ParseDate(string(d.DOB))
	if err != nil {
		return fmt.Errorf("date of birth: %w", err)
	}
	if dob != "" && dob >= today {
		return errors.New("the date of birth must be before today")
	}
	d.DOB = dob
	received, err := ParseDate(string(d.ReceivedOn))
	if err != nil {
		return fmt.Errorf("received on: %w", err)
	}
	if received == "" {
		received = today
	}
	if received > today {
		return errors.New("an application cannot be received on a future date")
	}
	d.ReceivedOn = received
	if d.Via == "" {
		d.Via = "paper"
	}
	if !contains(ViaValues, d.Via) {
		return fmt.Errorf("%q is not a way an application comes in", d.Via)
	}
	if d.Category != "" {
		if _, ok := s.Config.Category(d.Category); !ok {
			return errors.New("that category is not set up for this intake")
		}
	}
	seen := map[string]bool{}
	var prefs []string
	for _, p := range d.Preferences {
		if p == "" {
			continue
		}
		if _, ok := s.Config.Programme(p); !ok {
			return errors.New("a preference names a programme that is not set up for this intake")
		}
		if seen[p] {
			return errors.New("a programme is listed twice in the preferences")
		}
		seen[p] = true
		prefs = append(prefs, p)
	}
	if len(prefs) == 0 {
		return errors.New("list at least one programme the applicant is applying for")
	}
	d.Preferences = prefs
	extra := map[string]string{}
	for k, v := range d.Extra {
		if !contains(s.Config.ExtraFields, k) {
			return fmt.Errorf("%q is not a field on this intake's form", k)
		}
		if v = strings.TrimSpace(v); v != "" {
			extra[k] = v
		}
	}
	d.Extra = extra
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func copyUsed(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// SortApps orders application numbers A-0002 before A-0010.
func SortApps(apps []string) {
	sort.Slice(apps, func(i, j int) bool { return appNum(apps[i]) < appNum(apps[j]) })
}

func appNum(app string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(app, "A-"))
	return n
}
