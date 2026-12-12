package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type attendancePeriodFake struct {
	period       TrainingAttendancePeriod
	actor, group uuid.UUID
	start, end   time.Time
	err          error
}

func (f *attendancePeriodFake) List(_ context.Context, actor, group uuid.UUID, start, end time.Time) (TrainingAttendancePeriod, error) {
	f.actor, f.group, f.start, f.end = actor, group, start, end
	return f.period, f.err
}
func TestCoachPeriodSeparateSourcesUnknownAndOrder(t *testing.T) {
	dashboard, _, user, _, group, _ := coachTodayFixture()
	h := *dashboard.CoachPlanning
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	session := uuid.New()
	f := &attendancePeriodFake{period: TrainingAttendancePeriod{Group: "Grupo", Rows: []TrainingAttendancePeriodRow{{AthleteID: a, Athlete: "Ana", SessionID: session, Session: "Treino A", CoachState: "PRESENT", SelfState: "NOT_ATTENDED"}, {AthleteID: a, Athlete: "Ana", SessionID: uuid.New(), Session: "Treino B", CoachState: "UNMARKED", SelfState: ""}, {AthleteID: b, Athlete: "Bruno", SessionID: uuid.New(), Session: "Treino C", CoachState: "ABSENT", SelfState: "ATTENDED"}, {AthleteID: c, Athlete: "Carla", SessionID: uuid.New(), Session: "Treino D", CoachState: "PRESENT", SelfState: ""}, {AthleteID: d, Athlete: "Dina", SessionID: uuid.New(), Session: "Treino E", CoachState: "UNMARKED", SelfState: "ATTENDED"}, {AthleteID: d, Athlete: "Dina", SessionID: uuid.New(), Session: "Treino F", CoachState: "UNMARKED", SelfState: "ATTENDED"}}}}
	h.AttendancePeriod = f
	get := func(order string) *httptest.ResponseRecorder {
		url := attendancePeriodURL(group.String(), "2026-11", order)
		r := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		h.CoachAttendancePeriod(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
		return w
	}
	w := get("most")
	body := w.Body.String()
	for _, v := range []string{"Presenças · Grupo", "Ordenar por relatos «Estive presente» do atleta", "não presenças confirmadas pelo treinador", "sem qualquer relato ficam no fim", "Oportunidades elegíveis: 2", "1 presente(s)", "1 por marcar", "1 «Não estive presente»", "1 sem resposta", "Treinador: Presente · Atleta: Não estive presente"} {
		if !strings.Contains(body, v) {
			t.Errorf("missing %s", v)
		}
	}
	ordered := func(body string, names ...string) bool {
		last := -1
		for _, name := range names {
			at := strings.Index(body, "<h2>"+name+"</h2>")
			if at <= last {
				return false
			}
			last = at
		}
		return true
	}
	if w.Code != http.StatusOK || !ordered(body, "Dina", "Bruno", "Ana", "Carla") {
		t.Fatal("most self-reported presence ordering or unanswered-last incorrect")
	}
	body = get("least").Body.String()
	if !ordered(body, "Ana", "Bruno", "Dina", "Carla") {
		t.Fatal("least self-reported presence ordering or unanswered-last incorrect")
	}
	if f.actor != user.ID || f.group != group || f.start.Format("2006-01-02") != "2026-11-01" || f.end.Format("2006-01-02") != "2026-12-01" {
		t.Fatal("scope or selected period not passed")
	}
	if w = get("bad"); w.Code != http.StatusOK {
		t.Fatal("unknown order must use default")
	}
	r := httptest.NewRequest(http.MethodGet, attendancePeriodURL(group.String(), "2026-13", ""), nil)
	w = httptest.NewRecorder()
	h.CoachAttendancePeriod(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
	if w.Code != http.StatusBadRequest {
		t.Fatal("invalid month accepted")
	}
	f.err = errAttendanceScope
	if w = get("most"); w.Code != http.StatusNotFound {
		t.Fatal("revoked coach exposed report")
	}
	// Member-driven view: no coach has marked attendance, so neither order may
	// call unanswered athletes the least attended or borrow coach confirmation.
	f.err = nil
	f.period.Rows = []TrainingAttendancePeriodRow{
		{AthleteID: a, Athlete: "Ana", SessionID: uuid.New(), CoachState: "UNMARKED", SelfState: "ATTENDED"},
		{AthleteID: b, Athlete: "Bruno", SessionID: uuid.New(), CoachState: "UNMARKED", SelfState: "ATTENDED"},
		{AthleteID: b, Athlete: "Bruno", SessionID: uuid.New(), CoachState: "UNMARKED", SelfState: "ATTENDED"},
		{AthleteID: c, Athlete: "Carla", SessionID: uuid.New(), CoachState: "UNMARKED", SelfState: "NOT_ATTENDED"},
		{AthleteID: d, Athlete: "Dina", SessionID: uuid.New(), CoachState: "UNMARKED"},
	}
	if body = get("most").Body.String(); !ordered(body, "Bruno", "Ana", "Carla", "Dina") || !strings.Contains(body, "2 por marcar") {
		t.Fatal("self-report-only most order or separate coach unknown count incorrect")
	}
	if body = get("least").Body.String(); !ordered(body, "Carla", "Ana", "Bruno", "Dina") {
		t.Fatal("self-report-only least order put unknown ahead of answered athletes")
	}
}
