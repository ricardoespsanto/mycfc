package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type attendanceFake struct {
	rows                   []TrainingAttendanceRow
	err                    error
	actor, session, member uuid.UUID
	desired                string
	version                int64
	calls                  int
}

func (f *attendanceFake) List(_ context.Context, _, _ uuid.UUID) ([]TrainingAttendanceRow, error) {
	return f.rows, f.err
}
func (f *attendanceFake) Set(_ context.Context, actor, session, member uuid.UUID, desired string, version int64) error {
	f.calls++
	f.actor, f.session, f.member, f.desired, f.version = actor, session, member, desired, version
	return f.err
}

func TestCoachAttendanceNativeRowCountsAndStaleState(t *testing.T) {
	dashboard, store, user, _, _, _ := coachTodayFixture()
	h := *dashboard.CoachPlanning
	id := *store.overviewRows[0].SessionID
	member := uuid.New()
	fake := &attendanceFake{rows: []TrainingAttendanceRow{{MembershipID: member, Name: "Atleta Exemplo", State: "UNMARKED", Version: 0}, {MembershipID: uuid.New(), Name: "Atleta Dois", State: "PRESENT", Version: 3}}}
	h.Attendance = fake
	detail := coachSessionResponse(h, user, id, "")
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), "/presencas") || strings.Contains(detail.Body.String(), `name="membership_id"`) {
		t.Fatal("planning detail must link to separate attendance, without roster forms")
	}
	get := httptest.NewRequest(http.MethodGet, coachAttendanceURL(id.String(), ""), nil)
	get.SetPathValue("id", id.String())
	r := httptest.NewRecorder()
	h.CoachSession(r, get.WithContext(context.WithValue(get.Context(), currentUserKey{}, user)))
	if r.Code != http.StatusOK { t.Fatal(r.Code) }
	for _, text := range []string{"Elegíveis: 2", "Presentes: 1", "Ausentes: 0", "Por marcar: 1", "Por marcar não significa ausência", "name=\"membership_id\"", "name=\"version\"", "Presente", "Ausente", "Guardar presença de Atleta Exemplo"} {
		if !strings.Contains(r.Body.String(), text) {
			t.Errorf("missing %q", text)
		}
	}
	fake.err = errAttendanceStale
	form := url.Values{"membership_id": {member.String()}, "version": {"0"}, "state": {"ABSENT"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/treinos/estruturados/sessoes/"+id.String()+"/presencas", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", id.String())
	w := httptest.NewRecorder()
	h.SaveCoachAttendance(w, req.WithContext(context.WithValue(req.Context(), currentUserKey{}, user)))
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "attendance_error=stale") || fake.calls != 1 || fake.actor != user.ID || fake.session != id || fake.member != member || fake.desired != "ABSENT" || fake.version != 0 {
		t.Fatalf("stale request code=%d location=%s calls=%d", w.Code, w.Header().Get("Location"), fake.calls)
	}
	req = httptest.NewRequest(http.MethodGet, strings.Split(w.Header().Get("Location"), "#")[0], nil)
	if req.URL.Query().Get("attendance_error") != "stale" {
		t.Fatalf("stale redirect URL = %s", req.URL.String())
	}
	req.SetPathValue("id", id.String())
	w = httptest.NewRecorder()
	fake.err = nil
	h.CoachSession(w, req.WithContext(context.WithValue(req.Context(), currentUserKey{}, user)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "estado abaixo está atualizado") || !strings.Contains(w.Body.String(), "Presentes: 1") {
		t.Fatalf("stale response did not retain committed state: code=%d body=%s", w.Code, w.Body.String())
	}
	fake.err = errors.New("database unavailable")
	req = httptest.NewRequest(http.MethodPost, "/admin/treinos/estruturados/sessoes/"+id.String()+"/presencas", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", id.String())
	w = httptest.NewRecorder()
	h.SaveCoachAttendance(w, req.WithContext(context.WithValue(req.Context(), currentUserKey{}, user)))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Header().Get("Location"), "presencas") {
		t.Fatal("persistence failure claimed success")
	}
}

func TestCoachAttendanceRejectsMalformedStateBeforeStore(t *testing.T) {
	dashboard, store, user, _, _, _ := coachTodayFixture()
	h := *dashboard.CoachPlanning
	id := *store.overviewRows[0].SessionID
	fake := &attendanceFake{}
	h.Attendance = fake
	for _, value := range []string{"present", "", "CONFIRMED"} {
		form := url.Values{"membership_id": {uuid.NewString()}, "version": {"0"}, "state": {value}}
		req := httptest.NewRequest(http.MethodPost, "/admin/treinos/estruturados/sessoes/"+id.String()+"/presencas", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", id.String())
		w := httptest.NewRecorder()
		h.SaveCoachAttendance(w, req.WithContext(context.WithValue(req.Context(), currentUserKey{}, user)))
		if w.Code != http.StatusBadRequest || fake.calls != 0 {
			t.Fatalf("%q code=%d calls=%d", value, w.Code, fake.calls)
		}
	}
}

func TestCoachAttendanceSeparateReadRequiresCurrentScope(t *testing.T) {
	dashboard, store, user, _, _, _ := coachTodayFixture()
	h := *dashboard.CoachPlanning
	id := *store.overviewRows[0].SessionID
	fake := &attendanceFake{err: errAttendanceScope}
	h.Attendance = fake
	request := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, coachAttendanceURL(id.String(), ""), nil)
		r.SetPathValue("id", id.String())
		w := httptest.NewRecorder()
		h.CoachSession(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
		return w
	}
	if w := request(); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Atleta") {
		t.Fatal("revoked attendance grant exposed roster")
	}
	fake.err = nil
	store.overviewRows = nil
	if w := request(); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Presenças") {
		t.Fatal("off-scope session exposed attendance screen")
	}
}
