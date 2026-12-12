package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
)

type coachAnnouncementFake struct {
	audience            CoachAnnouncementAudience
	readErr, sendErr    error
	sends               int
	actor, session, id  uuid.UUID
	title, body, digest string
}

func (f *coachAnnouncementFake) Audience(_ context.Context, actor, session uuid.UUID) (CoachAnnouncementAudience, error) {
	f.actor = actor
	f.session = session
	return f.audience, f.readErr
}
func (f *coachAnnouncementFake) Send(_ context.Context, actor, session, id uuid.UUID, digest, title, body string) (uuid.UUID, error) {
	f.sends++
	f.actor = actor
	f.session = session
	f.id = id
	f.digest = digest
	f.title = title
	f.body = body
	return id, f.sendErr
}
func TestCoachAnnouncementNativeComposeReviewExplicitSend(t *testing.T) {
	actor, session, group, recipient, membership := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f := &coachAnnouncementFake{audience: CoachAnnouncementAudience{SessionID: session, GroupID: group, SessionTitle: "Treino", GroupName: "Grupo", SessionOn: "2026-11-12", SessionVersion: time.Now(), Recipients: []CoachAnnouncementRecipient{{UserID: recipient, MembershipID: membership, Name: "Atleta"}}}}
	manager := scs.New()
	h := StructuredTraining{Announcements: f, Sessions: manager}
	path := "/admin/treinos/estruturados/sessoes/" + session.String() + "/aviso"
	base := "/admin/treinos/estruturados/sessoes/{id}/aviso"
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+base, h.CoachAnnouncementCompose)
	mux.HandleFunc("POST "+base+"/rever", h.CoachAnnouncementReview)
	mux.HandleFunc("POST "+base+"/enviar", h.CoachAnnouncementSend)
	handler := manager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, CurrentUser{ID: actor, Name: "Coach"})))
	}))
	var cookie *http.Cookie
	request := func(method, url string, values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var body *strings.Reader
		if values == nil {
			body = strings.NewReader("")
		} else {
			body = strings.NewReader(values.Encode())
		}
		r := httptest.NewRequest(method, url, body)
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		for _, next := range w.Result().Cookies() {
			cookie = next
		}
		return w
	}
	got := request("GET", path, nil)
	if got.Code != 200 || !strings.Contains(got.Body.String(), "Rever audiência") || f.sends != 0 {
		t.Fatalf("compose GET sent or missed scope: %d/%d", got.Code, f.sends)
	}
	got = request("POST", path+"/rever", url.Values{"title": {"Treino hoje"}, "body": {"Mensagem privada de grupo"}})
	token := regexp.MustCompile(`name="review_id" value="([0-9a-f-]+)"`).FindStringSubmatch(got.Body.String())
	if got.Code != 200 || len(token) != 2 || !strings.Contains(got.Body.String(), "Atleta") || f.sends != 0 {
		t.Fatalf("review did not show exact audience: %d token=%v sends=%d", got.Code, token, f.sends)
	}
	if got = request("POST", path+"/enviar", url.Values{"review_id": {uuid.NewString()}}); got.Code != http.StatusConflict || f.sends != 0 {
		t.Fatalf("forged review=%d sends=%d", got.Code, f.sends)
	}
	got = request("POST", path+"/enviar", url.Values{"review_id": {token[1]}})
	if got.Code != http.StatusSeeOther || got.Header().Get("Location") != "/admin/avisos" || f.sends != 1 || f.actor != actor || f.session != session || f.title != "Treino hoje" || f.body != "Mensagem privada de grupo" || f.digest != f.audience.digest() {
		t.Fatalf("explicit send wrong: %d %s %+v", got.Code, got.Header().Get("Location"), f)
	}
}

var _ CoachAnnouncementStore = (*coachAnnouncementFake)(nil)
