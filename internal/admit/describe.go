package admit

import "fmt"

// LogLine is one log entry in words, for the register's audit trail.
type LogLine struct {
	Seq        int    `json:"seq"`
	RecordedAt string `json:"recordedAt"`
	App        string `json:"app"`
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	Supersedes int    `json:"supersedes,omitempty"`
}

// Describe writes every entry of the log in words, naming things as they were
// named when the entry was written.
func (l *Ledger) Describe() []LogLine {
	out := []LogLine{}
	s := &State{byApp: map[string]*Applicant{}, NotDup: map[string]string{}, UsedIDs: map[string]bool{}}
	s.Config.Clean()
	for i := range l.Events {
		e := &l.Events[i]
		line := LogLine{Seq: e.Seq, RecordedAt: e.RecordedAt, App: e.App, Kind: e.Kind, Supersedes: e.Supersedes}
		note := ""
		if e.Note != "" {
			note = " — " + e.Note
		}
		switch e.Kind {
		case KindConfig:
			line.Text = fmt.Sprintf("Set-up saved: %d programmes, %d categories, %d documents, %d criteria", len(e.Config.Programmes), len(e.Config.Categories), len(e.Config.Documents), len(e.Config.Criteria))
		case KindRegister:
			line.Text = fmt.Sprintf("Application taken in for %s, received %s by %s", e.Details.Name, e.Details.ReceivedOn, e.Details.Via)
		case KindCorrect:
			line.Text = "Details corrected" + note
		case KindMarks:
			name := e.Criterion
			if k, ok := s.Config.Criterion(e.Criterion); ok {
				name = k.Name
			}
			verb := "recorded"
			if a, ok := s.byApp[e.App]; ok {
				if prev, had := a.Marks[e.Criterion]; had {
					verb = "corrected"
					line.Supersedes = prev.Seq
				}
			}
			line.Text = fmt.Sprintf("Mark %s for %s: %s out of %s%s", verb, name, e.Obtained, e.OutOf, note)
		case KindDocument:
			name := e.Doc
			if d, ok := s.Config.Document(e.Doc); ok {
				name = d.Name
			}
			line.Text = fmt.Sprintf("%s: %s%s", name, e.Status, note)
		case KindWithdraw:
			line.Text = "Withdrawn" + note
		case KindNotDup:
			line.Text = fmt.Sprintf("Confirmed not the same person as %s%s", e.Other, note)
		case KindRound:
			line.Text = fmt.Sprintf("Allotment round %d run: %s, respond by %s", e.Round.N, plural(len(e.Round.Offers), "offer"), e.Round.RespondBy)
		case KindResponse:
			line.Text = fmt.Sprintf("Offer %s, answer received %s%s", e.Response, e.On, note)
		}
		s.apply(e)
		out = append(out, line)
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
