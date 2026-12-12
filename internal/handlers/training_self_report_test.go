package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type selfReportFake struct {
	rows           []TrainingSelfReportRow
	err            error
	actor, session uuid.UUID
	kind, state    string
	version        int64
	calls          int
}

func (f *selfReportFake) List(_ context.Context, _ uuid.UUID) ([]TrainingSelfReportRow, error) {
	return f.rows, f.err
}
func (f *selfReportFake) Set(_ context.Context, a, s uuid.UUID, k, state string, v int64) error {
	f.calls++
	f.actor, f.session, f.kind, f.state, f.version = a, s, k, state, v
	return f.err
}
func TestSelfReportPhaseLisbonPrecisionAndDistinctFacts(t *testing.T) {
	lisbon := lisbonLocation()
	day := time.Date(2026, 10, 25, 0, 0, 0, 0, lisbon) // DST transition day
	start := time.Date(2026, 10, 25, 9, 0, 0, 0, lisbon)
	end := start.Add(time.Hour)
	row := TrainingSelfReportRow{Status: "ACTIVE", Precision: "INTERVAL", On: day, Start: &start, End: &end}
	for _, tc := range []struct {
		at             time.Time
		intend, actual bool
	}{{start.Add(-time.Second), true, false}, {start.Add(time.Minute), false, false}, {end.Add(time.Second), false, true}} {
		i, a := selfReportPhase(row, tc.at)
		if i != tc.intend || a != tc.actual {
			t.Fatalf("interval at %s: %t/%t", tc.at, i, a)
		}
	}
	row.Precision = "START_ONLY"
	row.End = nil
	if i, a := selfReportPhase(row, start.Add(time.Second)); i || !a {
		t.Fatal("start-only actual after start")
	}
	row.Precision = "DAY"
	row.Start = nil
	for _, tc := range []struct {
		at             time.Time
		intend, actual bool
	}{{day.Add(-time.Second), true, false}, {day.Add(time.Hour), false, false}, {day.AddDate(0, 0, 1), false, true}} {
		i, a := selfReportPhase(row, tc.at)
		if i != tc.intend || a != tc.actual {
			t.Fatalf("civil day at %s: %t/%t", tc.at, i, a)
		}
	}
	row.Status = "CANCELLED"
	if i, a := selfReportPhase(row, start); i || a {
		t.Fatal("cancelled has no writes")
	}
}
func TestSelfReportOwnNativeOptionalAndSafePost(t *testing.T) {
	dashboard, _, user, _, _, _ := coachTodayFixture()
	h := *dashboard.CoachPlanning
	id := uuid.New()
	start := time.Now().Add(24 * time.Hour)
	end := start.Add(time.Hour)
	fake := &selfReportFake{rows: []TrainingSelfReportRow{{SessionID: id, Title: "Treino sintético", On: start, Status: "ACTIVE", Precision: "INTERVAL", Start: &start, End: &end}}}
	h.SelfReports = fake
	get := httptest.NewRequest(http.MethodGet, selfReportURL(), nil)
	w := httptest.NewRecorder()
	h.SelfReportsPage(w, get.WithContext(context.WithValue(get.Context(), currentUserKey{}, user)))
	body := w.Body.String()
	for _, want := range []string{"Treino sintético", "Vou", "Não vou", "Sem resposta", `name="kind" value="INTENTION"`, `name="version" value="0"`, `aria-label="Localização atual"`, `class="app-shell"`, `aria-label="Conta atual"`, `href="/legal/privacidade"`, `href="/treinos/estruturados"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if w.Code != http.StatusOK || strings.Contains(body, "Estive presente</option>") {
		t.Fatal("future intention must not expose actual form")
	}
	post := func(state, kind, version string) *httptest.ResponseRecorder {
		data := url.Values{"kind": {kind}, "state": {state}, "version": {version}, "athlete_user_id": {uuid.NewString()}}
		req := httptest.NewRequest(http.MethodPost, "/treinos/presencas/"+id.String(), strings.NewReader(data.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", id.String())
		response := httptest.NewRecorder()
		h.SaveSelfReport(response, req.WithContext(context.WithValue(req.Context(), currentUserKey{}, user)))
		return response
	}
	if r := post("NOT_GOING", "INTENTION", "0"); r.Code != http.StatusSeeOther || fake.actor != user.ID || fake.session != id || fake.kind != "INTENTION" || fake.state != "NOT_GOING" {
		t.Fatal("own identity not derived or redirect missing")
	}
	if r := post("", "INTENTION", "1"); r.Code != http.StatusSeeOther || fake.state != "" {
		t.Fatal("clear not preserved")
	}
	fake.err = errSelfReportStale
	if r := post("GOING", "INTENTION", "0"); r.Code != http.StatusSeeOther || !strings.Contains(r.Header().Get("Location"), "error=stale") {
		t.Fatal("stale not recoverable")
	}
	fake.err = errSelfReportScope
	if r := post("GOING", "INTENTION", "0"); r.Code != http.StatusNotFound {
		t.Fatal("foreign scope exposed")
	}
	fake.err = errors.New("db down")
	if r := post("GOING", "INTENTION", "0"); r.Code != http.StatusInternalServerError {
		t.Fatal("failed write claimed success")
	}
	before := fake.calls
	if r := post("MAYBE", "ACTUAL", "0"); r.Code != http.StatusBadRequest || fake.calls != before {
		t.Fatal("invalid state reached store")
	}
}
