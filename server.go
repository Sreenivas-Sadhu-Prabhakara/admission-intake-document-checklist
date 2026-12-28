package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/admission-intake-document-checklist/internal/admit"
)

const maxBodyBytes = 1 << 20 // 1 MiB: the interface never sends more than one form

// Server wires the local interface and the JSON API over one Store. Every
// answer is worked out in the admit package; the page only draws it.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time // the clock, swapped in tests
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/merit", s.handleMerit)
	s.mux.HandleFunc("GET /api/round/preview", s.handlePreview)
	s.mux.HandleFunc("GET /api/rounds", s.handleRounds)
	s.mux.HandleFunc("GET /api/letter", s.handleLetter)
	s.mux.HandleFunc("GET /api/log", s.handleLog)
	s.mux.HandleFunc("GET /api/register.csv", s.handleRegisterCSV)
	s.mux.HandleFunc("PUT /api/config", s.handleConfig)
	s.mux.HandleFunc("POST /api/event", s.handleEvent)
	s.mux.HandleFunc("POST /api/rounds", s.handleRunRound)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// Another site open in the same browser can post a text/plain form to this
	// address without asking; a JSON content type makes the browser ask first, and this server never says yes.
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("send changes as application/json from this tool's own page"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() admit.Date { return admit.DateOf(s.now()) }

func (s *Server) state() *admit.State {
	var st *admit.State
	s.store.Read(func(l *admit.Ledger) { st = l.Replay() })
	return st
}

// ---------- reads ----------

type applicantView struct {
	*admit.Applicant
	Missing      []string `json:"missing"`
	Counted      string   `json:"counted"`
	CategoryNote string   `json:"categoryNote"`
	Overdue      bool     `json:"overdue"` // an open offer past its respond-by date
}

type roundSummary struct {
	N         int        `json:"n"`
	RunOn     admit.Date `json:"runOn"`
	RespondBy admit.Date `json:"respondBy"`
	Offers    int        `json:"offers"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	st := s.state()
	today := s.today()
	out := struct {
		Today      admit.Date      `json:"today"`
		DataFile   string          `json:"dataFile"`
		Config     admit.Config    `json:"config"`
		NextApp    string          `json:"nextApp"`
		Via        []string        `json:"via"`
		Applicants []applicantView `json:"applicants"`
		Duplicates []admit.DupPair `json:"duplicates"`
		Rounds     []roundSummary  `json:"rounds"`
		Configured bool            `json:"configured"`
	}{Today: today, DataFile: s.store.Path(), Config: st.Config, NextApp: st.NextApp(), Via: admit.ViaValues,
		Applicants: []applicantView{}, Duplicates: admit.PossibleDuplicates(st), Rounds: []roundSummary{},
		Configured: len(st.Config.Programmes) > 0}
	if out.Duplicates == nil {
		out.Duplicates = []admit.DupPair{}
	}
	for _, a := range st.Applicants {
		v := applicantView{Applicant: a, Missing: st.Config.Missing(a)}
		if v.Missing == nil {
			v.Missing = []string{}
		}
		v.Counted, v.CategoryNote = st.Config.CountedCategory(a)
		v.Overdue = !a.Withdrawn && a.Offer != nil && a.Offer.Response == "" && a.Offer.RespondBy < today
		out.Applicants = append(out.Applicants, v)
	}
	for _, rd := range st.Rounds {
		out.Rounds = append(out.Rounds, roundSummary{N: rd.N, RunOn: rd.RunOn, RespondBy: rd.RespondBy, Offers: len(rd.Offers)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMerit(w http.ResponseWriter, r *http.Request) {
	st := s.state()
	writeJSON(w, http.StatusOK, admit.BuildMerit(st))
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	respondBy, err := admit.ParseDate(r.URL.Query().Get("respondBy"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, admit.PlanRound(s.state(), respondBy, s.today()))
}

func (s *Server) handleRounds(w http.ResponseWriter, r *http.Request) {
	st := s.state()
	rounds := st.Rounds
	if rounds == nil {
		rounds = []admit.Round{}
	}
	writeJSON(w, http.StatusOK, rounds)
}

func (s *Server) handleLetter(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	letter, err := admit.BuildLetter(s.state(), q.Get("app"), q.Get("kind"), s.today())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, letter)
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	var lines []admit.LogLine
	s.store.Read(func(l *admit.Ledger) { lines = l.Describe() })
	writeJSON(w, http.StatusOK, lines)
}

func (s *Server) handleRegisterCSV(w http.ResponseWriter, r *http.Request) {
	st := s.state()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// no applicant's name or number in the file name
	w.Header().Set("Content-Disposition", `attachment; filename="admissions-register.csv"`)
	out := csv.NewWriter(w)
	_ = out.Write(admit.RegisterHeader)
	for _, row := range admit.Register(st) {
		safe := make([]string, len(row))
		for i, v := range row {
			safe[i] = admit.CSVSafe(v)
		}
		_ = out.Write(safe)
	}
	out.Flush()
}

// ---------- writes ----------

type configRequest struct {
	Config  admit.Config `json:"config"`
	Confirm bool         `json:"confirm"`
}

// handleConfig saves the set-up. If the change moves any applicant — someone
// becomes incomplete, a rank changes, a preference drops away — it answers 409
// with the list and saves nothing until the operator confirms having read it.
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	var req configRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var impact admit.Impact
	err := s.store.Write(func(l *admit.Ledger) error {
		st := l.Replay()
		next := req.Config
		next.Clean()
		next.AssignIDs(st.UsedIDs)
		if err := next.Validate(); err != nil {
			return badRequest{err}
		}
		impact = admit.ConfigImpact(st, next)
		if len(impact.Blocking) > 0 {
			return conflict{errors.New("this change would strand offers already issued")}
		}
		if len(impact.Effects) > 0 && !req.Confirm {
			return conflict{errors.New("this change affects applicants: read the list and confirm")}
		}
		if _, err := l.Append(admit.Event{Kind: admit.KindConfig, Config: &next}, s.now()); err != nil {
			return badRequest{err}
		}
		return nil
	})
	if err != nil {
		status := statusOf(err)
		writeJSON(w, status, map[string]any{"error": err.Error(), "impact": impact})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "impact": impact})
}

// eventRequest is what the page posts for every change to an application.
// Marks arrive as the digits typed, never as a number the browser rounded.
type eventRequest struct {
	Kind      string         `json:"kind"`
	App       string         `json:"app"`
	Details   *admit.Details `json:"details"`
	Doc       string         `json:"doc"`
	Status    string         `json:"status"`
	Criterion string         `json:"criterion"`
	Obtained  string         `json:"obtained"`
	OutOf     string         `json:"outOf"`
	Response  string         `json:"response"`
	On        admit.Date     `json:"on"`
	Other     string         `json:"other"`
	Note      string         `json:"note"`
}

var postable = map[string]bool{admit.KindRegister: true, admit.KindCorrect: true, admit.KindMarks: true,
	admit.KindDocument: true, admit.KindWithdraw: true, admit.KindNotDup: true, admit.KindResponse: true}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	var req eventRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !postable[req.Kind] {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q cannot be posted here", req.Kind))
		return
	}
	e := admit.Event{Kind: req.Kind, App: req.App, Details: req.Details, Doc: req.Doc, Status: req.Status,
		Criterion: req.Criterion, Response: req.Response, On: req.On, Other: req.Other, Note: req.Note}
	if req.Kind == admit.KindMarks {
		var err error
		if e.Obtained, err = admit.ParseMark(req.Obtained); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("marks obtained: %w", err))
			return
		}
		if e.OutOf, err = admit.ParseMark(req.OutOf); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("out of: %w", err))
			return
		}
	}
	var stored admit.Event
	err := s.store.Write(func(l *admit.Ledger) error {
		var err error
		stored, err = l.Append(e, s.now())
		if err != nil {
			return badRequest{err}
		}
		return nil
	})
	if err != nil {
		writeError(w, statusOf(err), err)
		return
	}
	writeJSON(w, http.StatusOK, stored)
}

func (s *Server) handleRunRound(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RespondBy admit.Date `json:"respondBy"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	respondBy, err := admit.ParseDate(string(req.RespondBy))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var round admit.Round
	err = s.store.Write(func(l *admit.Ledger) error {
		var err error
		round, err = l.RunRound(respondBy, s.now())
		if err != nil {
			return conflict{err}
		}
		return nil
	})
	if err != nil {
		writeError(w, statusOf(err), err)
		return
	}
	writeJSON(w, http.StatusOK, round)
}

// ---------- plumbing ----------

type badRequest struct{ error }
type conflict struct{ error }

func statusOf(err error) int {
	var b badRequest
	var c conflict
	switch {
	case errors.As(err, &b):
		return http.StatusBadRequest
	case errors.As(err, &c):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
