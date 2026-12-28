package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/admission-intake-document-checklist/internal/admit"
)

type harness struct {
	t    *testing.T
	srv  *Server
	path string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "intake-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	srv := NewServer(store, ui)
	srv.now = func() time.Time { return time.Date(2027, 4, 1, 9, 30, 0, 0, time.Local) }
	return &harness{t: t, srv: srv, path: path}
}

func (h *harness) do(method, path string, body any, want int) map[string]any {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	h.srv.ServeHTTP(rec, req)
	if rec.Code != want {
		h.t.Fatalf("%s %s: status %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	out := map[string]any{}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return out
}

func (h *harness) text(path string) string {
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec.Body.String()
}

var setup = map[string]any{"config": map[string]any{
	"institution": "Test College", "intake": "2027-28 Class 11",
	"programmes": []any{map[string]any{"name": "Science", "openSeats": 1, "categorySeats": map[string]int{}}},
	"categories": []any{}, "tieBreakers": []any{}, "extraFields": []any{"Previous school"},
	"documents": []any{map[string]any{"name": "Marksheet", "required": true}},
	"criteria":  []any{map[string]any{"name": "Board marks", "weight": 100}},
}}

func TestWholeSeasonThroughTheAPI(t *testing.T) {
	h := newHarness(t)
	h.do("PUT", "/api/config", setup, 200)

	reg := func(name, obtained, outOf string) string {
		e := h.do("POST", "/api/event", map[string]any{"kind": "register", "details": map[string]any{
			"name": name, "preferences": []string{"p1"}, "extra": map[string]string{"Previous school": "St. Mary's"}}}, 200)
		app := e["app"].(string)
		h.do("POST", "/api/event", map[string]any{"kind": "document", "app": app, "doc": "d1", "status": "verified"}, 200)
		h.do("POST", "/api/event", map[string]any{"kind": "marks", "app": app, "criterion": "k1", "obtained": obtained, "outOf": outOf}, 200)
		return app
	}
	a := reg("Meera N", "456", "500")        // 91.2
	b := reg("Juan dela Cruz", "540", "600") // 90

	merit := h.do("GET", "/api/merit", nil, 200)
	rows := merit["rows"].([]any)
	if rows[0].(map[string]any)["app"] != a || rows[0].(map[string]any)["score"] != "91.200" {
		t.Fatalf("merit: %v", rows)
	}

	// marks typed with three decimals are refused, not rounded
	h.do("POST", "/api/event", map[string]any{"kind": "marks", "app": b, "criterion": "k1", "obtained": "540.125", "outOf": "600", "note": "x"}, 400)
	// rounds cannot be posted as raw events
	h.do("POST", "/api/event", map[string]any{"kind": "round"}, 400)
	// unknown fields are refused
	h.do("POST", "/api/event", map[string]any{"kind": "withdraw", "app": a, "note": "x", "sneaky": 1}, 400)

	prev := h.do("GET", "/api/round/preview?respondBy=2027-04-08", nil, 200)
	if len(prev["offers"].([]any)) != 1 || len(prev["blocking"].([]any)) != 0 {
		t.Fatalf("preview: %v", prev)
	}
	h.do("POST", "/api/rounds", map[string]any{"respondBy": "2027-04-08"}, 200)

	letter := h.do("GET", "/api/letter?app="+a+"&kind=offer", nil, 200)
	if !strings.Contains(letter["paragraphs"].([]any)[1].(string), "rank 1 with a score of 91.200 out of 100") {
		t.Fatalf("letter: %v", letter)
	}
	h.do("GET", "/api/letter?app="+a+"&kind=confirmation", nil, 400)
	h.do("POST", "/api/event", map[string]any{"kind": "response", "app": a, "response": "accepted", "on": "2027-04-01"}, 200)
	h.do("GET", "/api/letter?app="+a+"&kind=confirmation", nil, 200)

	// a set-up change that moves people answers 409 with the list, saves nothing until confirmed
	changed := map[string]any{"config": map[string]any{
		"institution": "Test College", "intake": "2027-28 Class 11",
		"programmes": []any{map[string]any{"id": "p1", "name": "Science", "openSeats": 1}},
		"documents":  []any{map[string]any{"id": "d1", "name": "Marksheet", "required": true}, map[string]any{"name": "Transfer certificate", "required": true}},
		"criteria":   []any{map[string]any{"id": "k1", "name": "Board marks", "weight": 100}},
	}}
	res := h.do("PUT", "/api/config", changed, 409)
	effects := res["impact"].(map[string]any)["effects"].([]any)
	if len(effects) < 2 || !strings.Contains(effects[0].(string), "becomes incomplete") {
		t.Fatalf("impact: %v", res)
	}
	changed["confirm"] = true
	h.do("PUT", "/api/config", changed, 200)

	csv := h.text("/api/register.csv")
	if !strings.Contains(csv, "Meera N") || !strings.Contains(csv, "accepted") || !strings.HasPrefix(csv, "Application,Name") {
		t.Fatalf("register csv:\n%s", csv)
	}
	log := h.text("/api/log")
	if !strings.Contains(log, "Allotment round 1 run: 1 offer,") {
		t.Fatalf("log: %s", log)
	}

	// everything survives a restart
	store, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	store.Read(func(l *admit.Ledger) { n = len(l.Replay().Rounds) })
	if n != 1 {
		t.Fatal("the round was not saved")
	}
	info, _ := os.Stat(h.path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v, want 0600", info.Mode().Perm())
	}
}

func TestDamagedFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"empty.json":   "",
		"cut.json":     `{"events":[{"seq":1,"kind":"config"`,
		"foreign.json": `{"permits":[]}`,
		"gap.json":     `{"events":[{"seq":1,"kind":"withdraw"},{"seq":3,"kind":"withdraw"}]}`,
		"zero.json":    `{"events":[{"seq":1,"kind":"marks","app":"A-0001","criterion":"k1","obtained":0,"outOf":0}]}`,
	} {
		path := filepath.Join(dir, name)
		_ = os.WriteFile(path, []byte(body), 0o600)
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s opened as if it were a good file", name)
		}
	}
}

func TestRefusedWriteChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.do("PUT", "/api/config", setup, 200)
	before, _ := os.ReadFile(h.path)
	h.do("POST", "/api/event", map[string]any{"kind": "register", "details": map[string]any{"name": "", "preferences": []string{"p1"}}}, 400)
	after, _ := os.ReadFile(h.path)
	if !bytes.Equal(before, after) {
		t.Fatal("a refused entry changed the data file")
	}
	st := h.do("GET", "/api/state", nil, 200)
	if len(st["applicants"].([]any)) != 0 {
		t.Fatal("a refused entry is in memory")
	}
}

func TestPageIsServed(t *testing.T) {
	h := newHarness(t)
	if !strings.Contains(h.text("/"), "Open MSME") {
		t.Fatal("the interface is not served")
	}
}

// Review: another site open in the same browser could post a text/plain body
// here (no preflight) and withdraw applicants or run a round.
func TestCrossSiteFormPostIsRefused(t *testing.T) {
	h := newHarness(t)
	h.do("PUT", "/api/config", setup, 200)
	before, _ := os.ReadFile(h.path)
	for _, path := range []string{"/api/event", "/api/rounds"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"kind":"register","details":{"name":"X","preferences":["p1"]}}`))
		req.Header.Set("Content-Type", "text/plain")
		h.srv.ServeHTTP(rec, req)
		if rec.Code != 415 {
			t.Fatalf("%s: a text/plain post got %d", path, rec.Code)
		}
	}
	if after, _ := os.ReadFile(h.path); !bytes.Equal(before, after) {
		t.Fatal("a cross-site post changed the data file")
	}
}
