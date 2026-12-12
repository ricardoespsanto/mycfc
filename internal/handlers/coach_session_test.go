package handlers

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dbgen "github.com/cfcoimbra/mycfc/internal/db/generated"
	"github.com/google/uuid"
)

func coachSessionResponse(h StructuredTraining, user CurrentUser, id uuid.UUID, returnTo string) *httptest.ResponseRecorder {
	path := coachSessionURL(id.String(), returnTo)
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.SetPathValue("id", id.String())
	w := httptest.NewRecorder()
	h.CoachSession(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
	return w
}

func TestCoachSessionScopedCanonicalDraftAndReturn(t *testing.T) {
	dashboard, store, user, _, group, plan := coachTodayFixture()
	sessionID := *store.overviewRows[0].SessionID
	returnTo := structuredPlannerURL(group.String(), plan.String(), sessionID.String(), store.overviewRows[0].SessionOn.Time.Format("2006-01-02"))
	response := coachSessionResponse(*dashboard.CoachPlanning, user, sessionID, returnTo)
	body := response.Body.String()
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, body)
	}
	for _, text := range []string{"Conteúdo base da sessão", "Publicação da semana", "Rascunho nunca publicado", "data-task-open-on-load", "data-task-route-return", "data-task-close", "Atualizar", "Abrir semana e rever a publicação"} {
		if !strings.Contains(body, text) {
			t.Errorf("missing %q", text)
		}
	}
	if !strings.Contains(body, "return_to=") || !strings.Contains(body, "group_id%3D"+group.String()) || strings.Contains(body, "Prescrições e respostas dos atletas") || strings.Contains(body, "Confirmar presença") {
		t.Fatal("return context or private/unsupported actions wrong")
	}
	if store.overviewParams.UserID != user.ID || store.overviewParams.IsAdmin || store.actor != user.ID || store.readCalls != 1 {
		t.Fatal("actor not scoped through canonical reads")
	}
}

func TestCoachSessionRevokedWrongScopeAndUnavailableAreNotSuccess(t *testing.T) {
	dashboard, store, user, _, _, _ := coachTodayFixture()
	id := *store.overviewRows[0].SessionID
	h := *dashboard.CoachPlanning
	store.overviewRows = nil
	if r := coachSessionResponse(h, user, id, ""); r.Code != http.StatusNotFound || strings.Contains(r.Body.String(), "Conteúdo base da sessão") {
		t.Fatal("foreign session exposed")
	}
	store.overviewRows = store.source.Overview
	store.publicationStates = nil
	if r := coachSessionResponse(h, user, id, ""); r.Code != http.StatusNotFound || strings.Contains(r.Body.String(), "Conteúdo base da sessão") {
		t.Fatal("revoked second scope read exposed stale overview")
	}
	store.publicationStates = []dbgen.ListManagedTrainingPublicationStatesRow{{ID: store.source.Header.PlanID}}
	store.readErr = errors.New("canonical unavailable")
	r := coachSessionResponse(h, user, id, "")
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Não foi possível confirmar o estado de publicação") || strings.Contains(r.Body.String(), "Rascunho nunca publicado") {
		t.Fatal("unavailable canonical read claimed publication truth")
	}
	store.overviewErr = errors.New("database unavailable")
	if r := coachSessionResponse(h, user, id, ""); r.Code != http.StatusInternalServerError || strings.Contains(r.Body.String(), "Conteúdo base da sessão") {
		t.Fatal("failed scoped overview exposed session")
	}
}

func TestCoachSessionReturnContextCannotCrossScope(t *testing.T) {
	dashboard, store, user, _, group, plan := coachTodayFixture()
	id := *store.overviewRows[0].SessionID
	for _, raw := range []string{"https://example.invalid/other", structuredPlannerURL(uuid.NewString(), plan.String(), id.String()), structuredPlannerURL(group.String(), uuid.NewString(), id.String()), structuredPlannerURL(group.String(), plan.String(), uuid.NewString())} {
		r := coachSessionResponse(*dashboard.CoachPlanning, user, id, raw)
		expected := structuredPlannerURL(group.String(), plan.String(), id.String(), store.overviewRows[0].SessionOn.Time.Format("2006-01-02"))
		if r.Code != http.StatusOK || strings.Contains(r.Body.String(), "example.invalid") || !strings.Contains(r.Body.String(), html.EscapeString(expected)) {
			t.Fatal("foreign return context retained or scoped fallback missing")
		}
	}
}

func TestCoachSessionPublishedRevisionKeepsPendingDraftPrivate(t *testing.T) {
	dashboard, store, user, _, _, plan := coachTodayFixture()
	source := store.source
	material, err := materializePublicationSource(source, dashboard.CoachPlanning.location())
	if err != nil {
		t.Fatal(err)
	}
	p := material.Prescriptions[0]
	source.Header.LatestRevision = 1
	source.Header.LatestPublicationID = testUUIDPtr(uuid.New())
	source.LatestPrescriptions = []publicationHashTuple{{PlacementID: &p.PlacementID, SessionID: p.SessionID, MembershipID: p.MembershipID, AthleteUserID: &p.AthleteUserID, SnapshotSHA256: strings.Repeat("a", 64)}}
	store.sources = map[uuid.UUID]publicationSourceEnvelope{plan: source}
	store.publicationStates = []dbgen.ListManagedTrainingPublicationStatesRow{{ID: plan, PublishedRevision: 1}}
	r := coachSessionResponse(*dashboard.CoachPlanning, user, *store.overviewRows[0].SessionID, "")
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Rascunho alterado desde a última publicação") || !strings.Contains(r.Body.String(), "Última revisão publicada: 1") || strings.Contains(r.Body.String(), "Publicado · sem alterações pendentes") {
		t.Fatalf("pending draft: code=%d changed=%v revision=%v current=%v unavailable=%v", r.Code, strings.Contains(r.Body.String(), "Rascunho alterado desde a última publicação"), strings.Contains(r.Body.String(), "Última revisão publicada: 1"), strings.Contains(r.Body.String(), "Publicado · sem alterações pendentes"), strings.Contains(r.Body.String(), "Não foi possível confirmar o estado de publicação"))
	}
}

func TestCoachSessionCancelledHasNoInvalidAction(t *testing.T) {
	dashboard, store, user, _, _, _ := coachTodayFixture()
	id := *store.overviewRows[0].SessionID
	status := "CANCELLED"
	store.overviewRows[0].SessionStatus = &status
	r := coachSessionResponse(*dashboard.CoachPlanning, user, id, "")
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Sessão cancelada") || strings.Contains(r.Body.String(), "Alterar rascunho") || strings.Contains(r.Body.String(), "Marcar presença") {
		t.Fatal("cancelled session offered invalid mutation")
	}
}
