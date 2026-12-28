package admit

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2027, 4, 1, 10, 0, 0, 0, time.Local)

// fixture: one programme "Science" (p1), category "Sports quota" (c1) whose
// certificate is d2, documents d1 (required) and d2 (optional), one criterion k1
// weighted 100.
func fixture(t *testing.T, open, cat int, toOpen bool) *Ledger {
	t.Helper()
	l := &Ledger{}
	cfg := Config{
		Institution: "Test School", Intake: "2027-28",
		Programmes: []Programme{{Name: "Science", OpenSeats: open, CategorySeats: map[string]int{"c1": cat}, UnfilledToOpen: toOpen}},
		Categories: []Category{{ID: "c1", Name: "Sports quota", CertificateDoc: "d2"}},
		Documents:  []Document{{ID: "d1", Name: "Birth certificate", Required: true}, {ID: "d2", Name: "Sports certificate"}},
		Criteria:   []Criterion{{ID: "k1", Name: "Class 10", Weight: 100}},
	}
	must(t, l, Event{Kind: KindConfig, Config: &cfg})
	return l
}

func must(t *testing.T, l *Ledger, e Event) Event {
	t.Helper()
	out, err := l.Append(e, t0)
	if err != nil {
		t.Fatalf("append %s: %v", e.Kind, err)
	}
	return out
}

// apply registers a complete applicant with mark obtained/outOf (hundredths) on k1.
func apply(t *testing.T, l *Ledger, name, cat string, obtained, outOf Hundredths, prefs ...string) string {
	t.Helper()
	if len(prefs) == 0 {
		prefs = []string{"p1"}
	}
	e := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: name, Category: cat, Preferences: prefs, ReceivedOn: "2027-03-01"}})
	must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocVerified})
	if cat != "" {
		must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d2", Status: DocVerified})
	}
	must(t, l, Event{Kind: KindMarks, App: e.App, Criterion: "k1", Obtained: obtained, OutOf: outOf})
	return e.App
}

func order(m Merit) string {
	var s []string
	for _, r := range m.Rows {
		s = append(s, r.App)
	}
	return strings.Join(s, ",")
}

// Mislead 1: a document that was only received, or a blank mark, must not rank.
func TestReceivedIsNotVerifiedAndBlankIsNotZero(t *testing.T) {
	l := fixture(t, 5, 0, false)
	e := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: "Ravi K", Preferences: []string{"p1"}}})
	must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocReceived})
	m := BuildMerit(l.Replay())
	if len(m.Rows) != 0 || len(m.NotRanked) != 1 {
		t.Fatalf("an unverified, unmarked applicant was ranked: %+v", m)
	}
	why := strings.Join(m.NotRanked[0].Reasons, "|")
	if !strings.Contains(why, "received, not yet verified") || !strings.Contains(why, "no mark recorded for Class 10") {
		t.Fatalf("reasons do not say what is missing: %s", why)
	}
	if _, err := ParseMark(""); err == nil {
		t.Fatal("a blank mark parsed")
	}
	if _, err := l.Append(Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocRejected}, t0); err == nil {
		t.Fatal("a rejection with no reason was accepted")
	}
	must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocRejected, Note: "photocopy unreadable"})
	must(t, l, Event{Kind: KindMarks, App: e.App, Criterion: "k1", Obtained: 9000, OutOf: 10000})
	m = BuildMerit(l.Replay())
	if len(m.Rows) != 0 || !strings.Contains(m.NotRanked[0].Reasons[0], "not accepted (photocopy unreadable)") {
		t.Fatalf("a rejected document still ranked: %+v", m)
	}
}

// Mislead 2: raw marks from boards with different maximums.
func TestMarksAreComparedAsShareOfTheirOwnMaximum(t *testing.T) {
	l := fixture(t, 5, 0, false)
	a := apply(t, l, "Out of 500", "", 45000, 50000) // 450/500 = 90%
	b := apply(t, l, "Out of 600", "", 52000, 60000) // 520/600 = 86.667%
	m := BuildMerit(l.Replay())
	if order(m) != a+","+b {
		t.Fatalf("raw 520 was ranked above 450/500: %s", order(m))
	}
	if m.Rows[0].Score != "90.000" || m.Rows[1].Score != "86.667" {
		t.Fatalf("scores %s %s, want 90.000 86.667", m.Rows[0].Score, m.Rows[1].Score)
	}
	if _, err := l.Append(Event{Kind: KindMarks, App: a, Criterion: "k1", Obtained: 60000, OutOf: 50000, Note: "fix"}, t0); err == nil {
		t.Fatal("a mark above its maximum was accepted")
	}
	if _, err := l.Append(Event{Kind: KindMarks, App: a, Criterion: "k1", Obtained: 100, OutOf: 50000}, t0); err == nil {
		t.Fatal("a second mark with no reason silently replaced the first")
	}
}

func TestParseMarkIsExact(t *testing.T) {
	for in, want := range map[string]Hundredths{"87.5": 8750, "90": 9000, ".25": 25, "0.1": 10, "600": 60000} {
		got, err := ParseMark(in)
		if err != nil || got != want {
			t.Errorf("ParseMark(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"87.555", "-1", "8,5", "abc", "1.", "1e3"} {
		if _, err := ParseMark(bad); err == nil {
			t.Errorf("ParseMark(%q) was accepted", bad)
		}
	}
	if Hundredths(8750).String() != "87.5" || Hundredths(6667).String() != "66.67" {
		t.Fatal("marks are not written back the way they were typed")
	}
}

// Mislead 3: a difference that rounding hides, and ties settled silently.
func TestExactRankingAndVisibleTies(t *testing.T) {
	l := fixture(t, 5, 0, false)
	// 200/300 = 66.6666… and 666.67/1000 = 66.667 both display as 66.667.
	a := apply(t, l, "A", "", 20000, 30000)  // 200/300 = 66.6666…
	b := apply(t, l, "B", "", 66667, 100000) // 666.67/1000 = 66.667 exactly
	m := BuildMerit(l.Replay())
	if order(m) != b+","+a {
		t.Fatalf("exact order lost: %s", order(m))
	}
	if m.Rows[0].Score != m.Rows[1].Score {
		t.Fatalf("test premise: both should display the same, got %s and %s", m.Rows[0].Score, m.Rows[1].Score)
	}
	if len(m.Rows[0].TiedWith) != 0 {
		t.Fatal("a difference hidden by rounding was reported as a tie")
	}

	// An exact tie with no tie-breaker is placed by application number, and says so.
	c := apply(t, l, "C", "", 20000, 30000)
	m = BuildMerit(l.Replay())
	var rowA, rowC MeritRow
	for _, r := range m.Rows {
		if r.App == a {
			rowA = r
		}
		if r.App == c {
			rowC = r
		}
	}
	if !rowA.Unbroken || !rowC.Unbroken || rowA.Rank > rowC.Rank {
		t.Fatalf("an unsettled tie was not flagged, or not placed by application number: %+v %+v", rowA, rowC)
	}
	if !strings.Contains(strings.Join(rowC.Notes, " "), "none of your tie-breakers settled it") {
		t.Fatalf("the note does not say the tie was unsettled: %v", rowC.Notes)
	}
}

func TestTieBreakersInOrder(t *testing.T) {
	l := fixture(t, 5, 0, false)
	cfg := l.Replay().Config
	cfg.Criteria = append(cfg.Criteria, Criterion{ID: "k2", Name: "Interview", Weight: 50})
	cfg.TieBreakers = []TieBreaker{{Kind: TieCriterion, Criterion: "k2"}, {Kind: TieOlder}}
	must(t, l, Event{Kind: KindConfig, Config: &cfg})
	reg := func(name string, dob Date, k1, k2 Hundredths) string {
		e := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: name, DOB: dob, Preferences: []string{"p1"}}})
		must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocVerified})
		must(t, l, Event{Kind: KindMarks, App: e.App, Criterion: "k1", Obtained: k1, OutOf: 10000})
		must(t, l, Event{Kind: KindMarks, App: e.App, Criterion: "k2", Obtained: k2, OutOf: 10000})
		return e.App
	}
	// all score 100*k1 + 50*k2 = equal; x and y also tie on k2, y is older
	x := reg("X", "2011-06-01", 8000, 6000) // 80 + 30 = 110
	y := reg("Y", "2010-06-01", 8000, 6000) // 110, older
	z := reg("Z", "2011-01-01", 9000, 4000) // 90 + 20 = 110, lower interview
	m := BuildMerit(l.Replay())
	if order(m) != y+","+x+","+z {
		t.Fatalf("tie-breakers not applied in order: %s", order(m))
	}
	if m.Rows[0].Unbroken || !strings.Contains(m.Rows[1].Notes[0], "older applicant first") {
		t.Fatalf("notes do not name the deciding tie-breaker: %+v", m.Rows[1].Notes)
	}
}

// Mislead 4: category claims and set-aside seats.
func TestCategoryClaimNeedsVerifiedCertificate(t *testing.T) {
	l := fixture(t, 1, 1, false)
	e := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: "Q", Category: "c1", Preferences: []string{"p1"}}})
	must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocVerified})
	must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d2", Status: DocReceived})
	must(t, l, Event{Kind: KindMarks, App: e.App, Criterion: "k1", Obtained: 5000, OutOf: 10000})
	m := BuildMerit(l.Replay())
	if m.Rows[0].Counted != "" || !strings.Contains(m.Rows[0].CategoryNote, "not counted") {
		t.Fatalf("an unverified category claim was counted: %+v", m.Rows[0])
	}
	if _, err := l.Append(Event{Kind: KindRegister, Details: &Details{Name: "W", Category: "sports quota", Preferences: []string{"p1"}}}, t0); err == nil {
		t.Fatal("a category typed as free text was accepted")
	}
}

func TestOpenSeatsFirstThenSetAside(t *testing.T) {
	l := fixture(t, 1, 1, false)
	topCat := apply(t, l, "Top sports", "c1", 9500, 10000)
	gen := apply(t, l, "General", "", 9000, 10000)
	lowCat := apply(t, l, "Low sports", "c1", 6000, 10000)
	r := PlanRound(l.Replay(), "2027-04-10", "2027-04-01")
	if len(r.Blocking) > 0 {
		t.Fatal(r.Blocking)
	}
	got := map[string]Offer{}
	for _, o := range r.Offers {
		got[o.App] = o
	}
	if got[topCat].Pool != "" || got[lowCat].Pool != "c1" {
		t.Fatalf("the top category applicant should take the open seat and leave the set-aside one: %+v", r.Offers)
	}
	if _, ok := got[gen]; ok {
		t.Fatal("a general applicant was given a set-aside seat")
	}
	if len(r.Waitlists[0].Entries) != 1 || r.Waitlists[0].Entries[0].App != gen {
		t.Fatalf("waitlist wrong: %+v", r.Waitlists)
	}
}

func TestVacantSetAsideIsReportedOrConverted(t *testing.T) {
	for _, toOpen := range []bool{false, true} {
		l := fixture(t, 1, 1, toOpen)
		a := apply(t, l, "G1", "", 9000, 10000)
		b := apply(t, l, "G2", "", 8000, 10000)
		r := PlanRound(l.Replay(), "2027-04-10", "2027-04-01")
		var catLine SeatLine
		for _, s := range r.Seats {
			if s.Pool == "c1" {
				catLine = s
			}
		}
		if !toOpen {
			if len(r.Offers) != 1 || r.Offers[0].App != a || catLine.Vacant != 1 || !strings.Contains(catLine.Note, "vacant") {
				t.Fatalf("vacant set-aside seat not reported: %+v %+v", r.Offers, catLine)
			}
			continue
		}
		if len(r.Offers) != 2 || r.Offers[1].App != b || r.Offers[1].Converted != "c1" || catLine.Vacant != 0 || catLine.Converted != 1 {
			t.Fatalf("unfilled set-aside seat not offered on open merit: %+v %+v", r.Offers, catLine)
		}
	}
}

// Mislead 5: one person, two applications.
func TestPossibleDuplicatesBlockTheRound(t *testing.T) {
	l := fixture(t, 5, 0, false)
	a := apply(t, l, "Asha Rao", "", 9000, 10000)
	b := apply(t, l, "rao,  ASHA", "", 9000, 10000)
	sib1 := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: "Sib One", Phone: "+91 98450 12345", Preferences: []string{"p1"}}}).App
	sib2 := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: "Sib Two", Phone: "9845012345", Preferences: []string{"p1"}}}).App
	d := PossibleDuplicates(l.Replay())
	if len(d) != 1 || PairKey(d[0].A, d[0].B) != PairKey(a, b) {
		t.Fatalf("want only the Asha Rao pair (siblings share a phone), got %+v (%s %s)", d, sib1, sib2)
	}
	if _, err := l.RunRound("2027-04-10", t0); err == nil || !strings.Contains(err.Error(), "same person") {
		t.Fatalf("a round ran with an unresolved duplicate: %v", err)
	}
	if _, err := l.Append(Event{Kind: KindNotDup, App: a, Other: b}, t0); err == nil {
		t.Fatal("a duplicate was dismissed with no reason")
	}
	must(t, l, Event{Kind: KindWithdraw, App: b, Note: "same child, applied again on WhatsApp"})
	if len(PossibleDuplicates(l.Replay())) != 0 {
		t.Fatal("a withdrawn copy is still flagged")
	}
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
}

// Mislead 6: a later round, a correction or a set-up change must not rewrite an issued offer.
func TestIssuedOffersStandAndLaterChangesAreFlagged(t *testing.T) {
	l := fixture(t, 1, 0, false)
	first := apply(t, l, "First", "", 8000, 10000)
	second := apply(t, l, "Second", "", 7000, 10000)
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
	// a late applicant with a higher mark, and a correction that lifts Second above First
	late := apply(t, l, "Late", "", 9900, 10000)
	must(t, l, Event{Kind: KindMarks, App: second, Criterion: "k1", Obtained: 9500, OutOf: 10000, Note: "re-totalled"})
	r := PlanRound(l.Replay(), "2027-04-20", "2027-04-05")
	if len(r.Offers) != 0 {
		t.Fatalf("a round with no free seat made offers: %+v", r.Offers)
	}
	w := strings.Join(r.Warnings, "\n")
	if !strings.Contains(w, late+", "+second+" now rank above "+first) || !strings.Contains(w, "never taken back") {
		t.Fatalf("inversion against an issued offer not flagged:\n%s", w)
	}
	// the offer letter still says what round 1 decided, after the weight is changed
	cfg := l.Replay().Config
	cfg.Criteria[0].Weight = 50
	cfg.Institution = "Renamed School"
	imp := ConfigImpact(l.Replay(), cfg)
	if len(imp.Effects) == 0 || !strings.Contains(strings.Join(imp.Effects, "\n"), "keep the set-up") {
		t.Fatalf("set-up change impact not reported: %+v", imp)
	}
	must(t, l, Event{Kind: KindConfig, Config: &cfg})
	letter, err := BuildLetter(l.Replay(), first, "offer", "2027-04-05")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Join(letter.Paragraphs, " ")
	if letter.Institution != "Test School" || !strings.Contains(body, "score of 80.000 out of 100") || letter.Dated != "2027-04-01" {
		t.Fatalf("the letter was rewritten by a later change: %+v", letter)
	}
	// declining frees the seat for the best waiting applicant in round 2
	must(t, l, Event{Kind: KindResponse, App: first, Response: Declined, On: "2027-04-01"})
	r2, err := l.RunRound("2027-04-20", t0)
	if err != nil || len(r2.Offers) != 1 || r2.Offers[0].App != late {
		t.Fatalf("round 2: %+v %v", r2.Offers, err)
	}
	if _, err := l.Append(Event{Kind: KindResponse, App: first, Response: Accepted, On: "2027-04-01", Note: "mistake"}, t0); err == nil {
		t.Fatal("a decline was reversed after its seat was offered again")
	}
}

func TestRemovingAProgrammeWithAnOfferIsBlocked(t *testing.T) {
	l := fixture(t, 1, 0, false)
	apply(t, l, "First", "", 8000, 10000)
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
	cfg := l.Replay().Config
	cfg.Programmes = []Programme{{Name: "Commerce", OpenSeats: 3}}
	cfg.AssignIDs(copyUsed(l.Replay().UsedIDs))
	if cfg.Programmes[0].ID == "p1" {
		t.Fatal("a new programme reused a removed programme's ID")
	}
	imp := ConfigImpact(l.Replay(), cfg)
	if len(imp.Blocking) == 0 {
		t.Fatal("removing a programme with an issued offer was not blocked")
	}
}

func TestResponseDates(t *testing.T) {
	l := fixture(t, 1, 0, false)
	a := apply(t, l, "First", "", 8000, 10000)
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(Event{Kind: KindResponse, App: a, Response: Lapsed, On: "2027-04-01"}, t0); err == nil {
		t.Fatal("an offer lapsed before its respond-by date")
	}
	if _, err := l.Append(Event{Kind: KindResponse, App: a, Response: Accepted, On: "2027-04-02"}, t0); err == nil {
		t.Fatal("an answer dated in the future was accepted")
	}
	must(t, l, Event{Kind: KindResponse, App: a, Response: Accepted, On: "2027-04-01"})
	if _, err := BuildLetter(l.Replay(), a, "confirmation", "2027-04-01"); err != nil {
		t.Fatal(err)
	}
}

// Replay order: corrections are applied in recording order, and a log written
// out and read back answers exactly as before.
func TestReplayIsDeterministicAcrossSaveAndLoad(t *testing.T) {
	l := fixture(t, 2, 1, true)
	apply(t, l, "One", "c1", 9000, 10000)
	b := apply(t, l, "Two", "", 8000, 10000)
	apply(t, l, "Three", "", 7000, 10000)
	must(t, l, Event{Kind: KindMarks, App: b, Criterion: "k1", Obtained: 9500, OutOf: 10000, Note: "first correction"})
	must(t, l, Event{Kind: KindMarks, App: b, Criterion: "k1", Obtained: 6000, OutOf: 10000, Note: "second correction"})
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(l)
	var back Ledger
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	m1, m2 := BuildMerit(l.Replay()), BuildMerit(back.Replay())
	if order(m1) != order(m2) {
		t.Fatalf("merit differs after reload: %s vs %s", order(m1), order(m2))
	}
	s := back.Replay()
	a, _ := s.Find(b)
	if a.Marks["k1"].Obtained != 6000 || !a.Marks["k1"].Revised {
		t.Fatalf("the later correction did not win: %+v", a.Marks["k1"])
	}
	if a.Offer == nil {
		t.Fatal("the round's offers were lost on reload")
	}
}

func TestConfigRefusesNamesTypedTwoWays(t *testing.T) {
	c := Config{Programmes: []Programme{{ID: "p1", Name: "Class 11 Science", OpenSeats: 1}, {ID: "p2", Name: "class11 science", OpenSeats: 1}}}
	c.Clean()
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "typed two ways") {
		t.Fatalf("look-alike programme names accepted: %v", err)
	}
	c = Config{Categories: []Category{{ID: "c1", Name: "General"}}}
	if err := c.Validate(); err == nil {
		t.Fatal("a category named General was accepted")
	}
}

func TestFutureAndBlankInputsAreRefused(t *testing.T) {
	l := fixture(t, 1, 0, false)
	if _, err := l.Append(Event{Kind: KindRegister, Details: &Details{Name: "F", ReceivedOn: "2027-05-01", Preferences: []string{"p1"}}}, t0); err == nil {
		t.Fatal("an application received in the future was accepted")
	}
	if _, err := l.Append(Event{Kind: KindRegister, Details: &Details{Name: "F"}}, t0); err == nil {
		t.Fatal("an application with no preference was accepted")
	}
	e := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: "F", Preferences: []string{"p1"}}})
	if s := l.Replay(); s.Applicants[0].Details.ReceivedOn != "2027-04-01" {
		t.Fatalf("received-on did not default to the day of entry: %s", s.Applicants[0].Details.ReceivedOn)
	}
	if _, err := l.Append(Event{Kind: KindCorrect, App: e.App, Details: &Details{Name: "G", Preferences: []string{"p1"}}}, t0); err == nil {
		t.Fatal("a correction with no reason was accepted")
	}
	if _, err := l.RunRound("2027-03-01", t0); err == nil {
		t.Fatal("a round ran with a respond-by date in the past")
	}
}

func TestRegisterAndCSVSafety(t *testing.T) {
	l := fixture(t, 1, 0, false)
	apply(t, l, "=HYPERLINK(x)", "", 8000, 10000)
	rows := Register(l.Replay())
	if len(rows) != 1 || len(rows[0]) != len(RegisterHeader) {
		t.Fatalf("register row has %d columns, header %d", len(rows[0]), len(RegisterHeader))
	}
	if CSVSafe(rows[0][1]) != "'=HYPERLINK(x)" || CSVSafe("Asha") != "Asha" {
		t.Fatal("a formula in a name is not neutralised")
	}
}

func TestNoInversionWarningForWhoeverGetsTheFreedSeat(t *testing.T) {
	l := fixture(t, 2, 0, false)
	a := apply(t, l, "A", "", 9000, 10000)
	b := apply(t, l, "B", "", 8000, 10000)
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
	must(t, l, Event{Kind: KindResponse, App: a, Response: Declined, On: "2027-04-01"})
	late := apply(t, l, "Late", "", 8500, 10000) // ranks above B, who holds an offer
	r := PlanRound(l.Replay(), "2027-04-20", "2027-04-01")
	if len(r.Offers) != 1 || r.Offers[0].App != late {
		t.Fatalf("freed seat: %+v", r.Offers)
	}
	for _, w := range r.Warnings {
		if strings.Contains(w, "rank above "+b) {
			t.Fatalf("spurious warning for an applicant who gets the seat now: %s", w)
		}
	}
}

func TestUnsettledTieThatDecidesASeatIsWarned(t *testing.T) {
	l := fixture(t, 1, 0, false)
	a := apply(t, l, "A", "", 8000, 10000)
	b := apply(t, l, "B", "", 8000, 10000)
	r := PlanRound(l.Replay(), "2027-04-10", "2027-04-01")
	if len(r.Offers) != 1 || r.Offers[0].App != a {
		t.Fatalf("offers %+v", r.Offers)
	}
	if !strings.Contains(strings.Join(r.Warnings, " "), a+" got a seat "+b+" also wanted only because of the application number") {
		t.Fatalf("no warning for a seat decided by application number: %v", r.Warnings)
	}
}

func TestConvertedSeatStaysCountedAgainstItsCategoryInLaterRounds(t *testing.T) {
	l := fixture(t, 1, 1, true)
	g1 := apply(t, l, "G1", "", 9000, 10000)
	g2 := apply(t, l, "G2", "", 8000, 10000)
	r1, err := l.RunRound("2027-04-10", t0)
	if err != nil || len(r1.Offers) != 2 || r1.Offers[1].Converted != "c1" {
		t.Fatalf("round 1: %+v %v", r1.Offers, err)
	}
	must(t, l, Event{Kind: KindResponse, App: g1, Response: Accepted, On: "2027-04-01"})
	late := apply(t, l, "Late sports", "c1", 5000, 10000)
	r2 := PlanRound(l.Replay(), "2027-04-10", "2027-04-01")
	if len(r2.Offers) != 0 {
		t.Fatalf("2 seats, 2 held, yet round 2 offered: %+v", r2.Offers)
	}
	for _, s := range r2.Seats {
		if s.Vacant != 0 {
			t.Fatalf("seat line wrong: %+v", r2.Seats)
		}
	}
	must(t, l, Event{Kind: KindResponse, App: g2, Response: Declined, On: "2027-04-01"})
	r3, err := l.RunRound("2027-04-10", t0)
	if err != nil || len(r3.Offers) != 1 || r3.Offers[0].App != late || r3.Offers[0].Pool != "c1" {
		t.Fatalf("round 3 should give the freed set-aside seat to the category applicant: %+v %v", r3.Offers, err)
	}
}

// Review: a category applicant who moves to a converted seat frees their own
// set-aside seat one at a time, so the conversion has to run until nothing
// changes. With a bound of one pass per pool it stopped early and left a seat
// vacant ("nobody wants it") while an open-merit applicant waited for it.
func TestConvertingSeatsRunsUntilNothingChanges(t *testing.T) {
	l := &Ledger{}
	cfg := Config{Institution: "T", Intake: "I",
		Programmes: []Programme{{Name: "Science", OpenSeats: 1, CategorySeats: map[string]int{"c1": 2, "c2": 2}, UnfilledToOpen: true}},
		Categories: []Category{{ID: "c1", Name: "Sports quota"}, {ID: "c2", Name: "Staff ward"}},
		Documents:  []Document{{ID: "d1", Name: "Birth certificate", Required: true}},
		Criteria:   []Criterion{{ID: "k1", Name: "Class 10", Weight: 100}}}
	must(t, l, Event{Kind: KindConfig, Config: &cfg})
	var apps []string
	for i, cat := range []string{"c2", "c2", "c1", "c1", "", ""} {
		e := must(t, l, Event{Kind: KindRegister, Details: &Details{Name: fmt.Sprintf("Applicant %c", 'A'+i), Category: cat, Preferences: []string{"p1"}, ReceivedOn: "2027-03-01"}})
		must(t, l, Event{Kind: KindDocument, App: e.App, Doc: "d1", Status: DocVerified})
		must(t, l, Event{Kind: KindMarks, App: e.App, Criterion: "k1", Obtained: Hundredths(9000 - i*1000), OutOf: 10000})
		apps = append(apps, e.App)
	}
	r := PlanRound(l.Replay(), "2027-04-10", "2027-04-01")
	got := map[string]bool{}
	for _, o := range r.Offers {
		got[o.App] = true
	}
	if len(r.Offers) != 5 || !got[apps[4]] || got[apps[5]] {
		t.Fatalf("5 seats and 6 applicants: the top 5 should be offered, got %+v", r.Offers)
	}
	for _, s := range r.Seats {
		if s.Vacant != 0 {
			t.Fatalf("a seat is left vacant while %s waits for it: %+v", apps[5], s)
		}
	}
}

// Review: a set-aside seat stays with its holder when the certificate behind
// the claim is later rejected, but the round must say so.
func TestCategorySeatHolderWhoseClaimLapsesIsWarned(t *testing.T) {
	l := fixture(t, 1, 1, false)
	apply(t, l, "Open One", "", 9000, 10000)
	s := apply(t, l, "Sporty", "c1", 5000, 10000)
	if _, err := l.RunRound("2027-04-10", t0); err != nil {
		t.Fatal(err)
	}
	must(t, l, Event{Kind: KindDocument, App: s, Doc: "d2", Status: DocRejected, Note: "certificate not genuine"})
	r := PlanRound(l.Replay(), "2027-04-12", "2027-04-02")
	if !strings.Contains(strings.Join(r.Warnings, "|"), s+" holds Science (Sports quota) from round 1, a seat set aside for that category, but the claim is no longer counted") {
		t.Fatalf("no warning for a set-aside seat held on a claim no longer counted: %v", r.Warnings)
	}
}

// Review: two programmes posted with one ID shared their seats (a crafted API call).
func TestConfigRefusesRepeatedIDs(t *testing.T) {
	c := Config{Programmes: []Programme{{ID: "p1", Name: "Science", OpenSeats: 2}, {ID: "p1", Name: "Commerce", OpenSeats: 40}}}
	c.Clean()
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "used twice") {
		t.Fatalf("two programmes with one ID accepted: %v", err)
	}
}

// Review: vowel signs in Indian scripts are marks, not letters; dropping them
// made different names (कमल, कमला) look like one name typed two ways.
func TestNamesInIndianScriptsKeepTheirVowelSigns(t *testing.T) {
	for _, pair := range [][2]string{{"कमल", "कमला"}, {"राम", "रम"}, {"கமல", "கமலா"}} {
		if Same(pair[0], pair[1]) {
			t.Errorf("%s and %s are different names, matched as one", pair[0], pair[1])
		}
	}
	if !Same("कमला  राव", "राव, कमला") {
		t.Error("the same Devanagari name typed in another order is not matched")
	}
}
