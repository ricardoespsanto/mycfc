package handlers

import (
	"context"

	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cfcoimbra/mycfc/ui/pages"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type CoachNoteFake struct {
	note                                             CoachNote
	readErr, saveErr                                 error
	readActor, writeActor, readSession, writeSession uuid.UUID
	saves                                            int
	text                                             string
	version                                          int64
}

func (f *CoachNoteFake) Read(_ context.Context, actor, session uuid.UUID) (CoachNote, error) {
	f.readActor = actor
	f.readSession = session
	return f.note, f.readErr
}
func (f *CoachNoteFake) Save(_ context.Context, actor, session uuid.UUID, text string, version int64) error {
	f.saves++
	f.writeActor = actor
	f.writeSession = session
	f.text = text
	f.version = version
	return f.saveErr
}

func TestCoachNoteNativeDetailAndPostScopeAndStale(t *testing.T) {
	dashboard, store, user, _, _, _ := coachTodayFixture()
	h := *dashboard.CoachPlanning
	id := *store.overviewRows[0].SessionID
	note := &CoachNoteFake{note: CoachNote{Text: "Nota privada <não publicar>", Version: 2}}
	h.Notes = note
	response := coachSessionResponse(h, user, id, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Nota privada &lt;não publicar&gt;") || !strings.Contains(response.Body.String(), "name=\"version\" value=\"2\"") {
		t.Fatalf("scoped native form: status=%d private=%t version=%t", response.Code, strings.Contains(response.Body.String(), "Nota privada &lt;não publicar&gt;"), strings.Contains(response.Body.String(), "name=\"version\" value=\"2\""))
	}
	if note.readActor != user.ID || note.readSession != id {
		t.Fatal("wrong actor read")
	}
	if !strings.Contains(response.Body.String(), "Realizado · tempo decorrido") {
		t.Fatal("detail lost elapsed projection")
	}
	note.readErr = errCoachNoteScope
	response = coachSessionResponse(h, user, id, "")
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "Nota privada &lt;não publicar&gt;") || strings.Contains(response.Body.String(), "coach-session-note") {
		t.Fatal("noncoach detail leaked notes")
	}
	note.readErr = nil
	send := func(values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/admin/treinos/estruturados/sessoes/"+id.String()+"/nota", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("id", id.String())
		w := httptest.NewRecorder()
		h.SaveCoachNote(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
		return w
	}
	values := url.Values{"note": {"alterada"}, "version": {"2"}, "return_to": {"https://evil.example/"}}
	response = send(values)
	if response.Code != http.StatusSeeOther || strings.Contains(response.Header().Get("Location"), "evil.example") || note.saves != 1 || note.writeActor != user.ID || note.writeSession != id || note.text != "alterada" || note.version != 2 {
		t.Fatalf("native post: %d %s %+v", response.Code, response.Header().Get("Location"), note)
	}
	note.saveErr = errCoachNoteStale
	response = send(values)
	if response.Code != http.StatusSeeOther || !strings.Contains(response.Header().Get("Location"), "coach_note_error=stale") {
		t.Fatalf("stale redirect: %d %s", response.Code, response.Header().Get("Location"))
	}
	note.saveErr = errCoachNoteScope
	if response = send(values); response.Code != http.StatusNotFound {
		t.Fatalf("revoked scope post: %d", response.Code)
	}
	note.saveErr = errCoachNoteInvalid
	values.Set("note", strings.Repeat("x", 2001))
	if response = send(values); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("oversize: %d", response.Code)
	}
}

func TestCoachDoneProjectionTodayAndWeek(t *testing.T) {
	h, store, user, now, _, _ := coachTodayFixture()
	row := store.overviewRows[0]
	row.EndsAt = pgtype.Timestamptz{Time: now.Add(time.Hour), Valid: true}
	store.overviewRows[0] = row
	h.Now = func() time.Time { return now.Add(2 * time.Hour) }
	body := coachTodayResponse(h, user)
	if !strings.Contains(body, "Realizado · tempo decorrido") {
		t.Fatal("Hoje did not project elapsed session")
	}
	h.Now = func() time.Time { return now }
	body = coachTodayResponse(h, user)
	if strings.Contains(body, "Realizado · tempo decorrido") {
		t.Fatal("Hoje projected session before end")
	}
	audience, group, week := workspaceFixture()
	session := &audience.Weeks[0].Sessions[0]
	session.Schedule = pages.TrainingScheduleView{Known: true, Precision: "INTERVAL"}
	session.StartInstant = now
	session.EndInstant = now.Add(time.Hour)
	build := func(clock time.Time) pages.StructuredWeekWorkspace {
		return buildStructuredWeekWorkspace([]pages.StructuredTrainingAudience{audience}, []pages.StructuredPublicationState{{PlanID: week}}, false, nil, CurrentUser{Name: "Coach"}, group, week, "", "2026-11-09", clock)
	}
	before := build(now)
	after := build(now.Add(2 * time.Hour))
	if before.Days[0].Afternoon[1].Done || !after.Days[0].Afternoon[1].Done {
		t.Fatal("week projection did not follow the same actual end boundary")
	}
}

var _ CoachNoteStore = (*CoachNoteFake)(nil)
