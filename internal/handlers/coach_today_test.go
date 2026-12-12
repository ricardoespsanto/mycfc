package handlers

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dbgen "github.com/cfcoimbra/mycfc/internal/db/generated"
	"github.com/cfcoimbra/mycfc/internal/featureflags"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestTodayCoachUnavailableIsNotEmptyAndKeepsSharedResponsibilities(t *testing.T) {
	h := Dashboard{Store: &dashboardStoreFake{}, Location: time.UTC}
	r := httptest.NewRequest(http.MethodGet, "/today", nil)
	user := CurrentUser{ID: uuid.New(), Name: "Rita Treinadora", IsAdmin: true}
	w := httptest.NewRecorder()
	h.Today(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
	body := w.Body.String()
	for _, want := range []string{"O seu dia de treinador", "Planeamento temporariamente indisponível", "Agenda de hoje", "Classificação do clube", "Conta com responsabilidades cumulativas"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "Não tem sessões de treino para hoje") {
		t.Error("unavailable read claimed empty work")
	}
}

type coachTodayStoreFake struct {
	*structuredTrainingStoreStub
	*publicationHTTPStoreFake
	overviewParams dbgen.ListStructuredTrainingOverviewForManagerParams
	sources        map[uuid.UUID]publicationSourceEnvelope
}

func (s *coachTodayStoreFake) ReadPublicationSource(ctx context.Context, actor, plan uuid.UUID) (publicationSourceEnvelope, error) {
	s.actor = actor
	if source, ok := s.sources[plan]; ok {
		s.readCalls++
		return source, s.readErr
	}
	return s.publicationHTTPStoreFake.ReadPublicationSource(ctx, actor, plan)
}

func (s *coachTodayStoreFake) ListStructuredTrainingOverviewForManager(_ context.Context, p dbgen.ListStructuredTrainingOverviewForManagerParams) ([]dbgen.ListStructuredTrainingOverviewForManagerRow, error) {
	s.overviewParams = p
	return s.overviewRows, s.overviewErr
}

func coachTodayFixture() (Dashboard, *coachTodayStoreFake, CurrentUser, time.Time, uuid.UUID, uuid.UUID) {
	source := publicationSourceFixture()
	now := source.Overview[0].StartsAt.Time
	group := source.Overview[0].GroupID
	plan := source.Header.PlanID
	source.Overview[0].WeekStart = pgtype.Date{Time: now.AddDate(0, 0, -int((now.Weekday()+6)%7)), Valid: true}
	store := &coachTodayStoreFake{structuredTrainingStoreStub: &structuredTrainingStoreStub{overviewRows: source.Overview, publicationStates: []dbgen.ListManagedTrainingPublicationStatesRow{{ID: plan}}}, publicationHTTPStoreFake: &publicationHTTPStoreFake{source: source}}
	h := Dashboard{Store: &dashboardStoreFake{}, CoachPlanning: &StructuredTraining{Store: store, Location: time.UTC}, Location: time.UTC, Now: func() time.Time { return now }}
	user := CurrentUser{ID: uuid.New(), Name: "Coach", CanManageEvents: true, FeatureModes: map[featureflags.Key]featureflags.Mode{featureflags.StructuredTrainingPlanning: featureflags.Enabled}}
	return h, store, user, now, group, plan
}
func coachTodayResponse(h Dashboard, user CurrentUser) string {
	r := httptest.NewRequest(http.MethodGet, "/today", nil)
	w := httptest.NewRecorder()
	h.Today(w, r.WithContext(context.WithValue(r.Context(), currentUserKey{}, user)))
	return w.Body.String()
}
func TestTodayCoachScopedDraftLinksToExactWeekCreateAndReuse(t *testing.T) {
	h, store, user, now, group, plan := coachTodayFixture()
	body := coachTodayResponse(h, user)
	for _, want := range []string{"Treinos de hoje", "Rascunho nunca publicado", "group_id=" + group.String(), "week_id=" + plan.String(), "/semanas/" + plan.String() + "/treinos/criar?day=" + now.Format("2006-01-02"), "source_kind=WEEK", "source_plan_id=" + plan.String(), "Reutilizar", "Novo treino", "aria-current=\"date\"", "Agenda de hoje"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if store.overviewParams.UserID != user.ID || store.overviewParams.IsAdmin || store.readCalls != 1 || store.actor != user.ID {
		t.Fatalf("wrong actor or noncanonical publication read: %+v calls=%d actor=%s", store.overviewParams, store.readCalls, store.actor)
	}
	if strings.Contains(body, "Planeamento temporariamente indisponível") {
		t.Error("successful read shown as failed")
	}
}
func TestTodayCoachNoPlanAndNoGroupAreDistinctFromReadFailure(t *testing.T) {
	h, store, user, _, group, _ := coachTodayFixture()
	store.overviewRows = []dbgen.ListStructuredTrainingOverviewForManagerRow{{GroupID: group, GroupName: "Competição"}}
	store.publicationStates = nil
	body := coachTodayResponse(h, user)
	if !strings.Contains(body, "Criar semana") || strings.Contains(body, "Novo treino") || strings.Contains(body, "temporariamente indisponível") {
		t.Fatal("group without week misrepresented")
	}
	store.overviewRows = nil
	body = coachTodayResponse(h, user)
	if !strings.Contains(body, "Ainda não existem grupos") || strings.Contains(body, "temporariamente indisponível") {
		t.Fatal("empty scoped result misrepresented")
	}
}
func TestTodayCoachReadFailureDoesNotDisclosePartialDraft(t *testing.T) {
	h, store, user, _, _, _ := coachTodayFixture()
	store.readErr = errors.New("source unavailable")
	body := coachTodayResponse(h, user)
	if !strings.Contains(body, "Planeamento temporariamente indisponível") || strings.Contains(body, "Novo treino") || strings.Contains(body, "Rascunho nunca publicado") {
		t.Fatal("failed canonical read shown as partial coach data")
	}
}
func TestTodayCoachPublishedCurrentWeekStillShowsFutureDraftAttention(t *testing.T) {
	h, store, user, now, group, plan := coachTodayFixture()
	current := store.source
	material, err := materializePublicationSource(current, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	p := material.Prescriptions[0]
	current.Header.LatestRevision = 1
	current.Header.LatestPublicationID = testUUIDPtr(uuid.New())
	current.LatestPrescriptions = []publicationHashTuple{{PlacementID: &p.PlacementID, SessionID: p.SessionID, MembershipID: p.MembershipID, AthleteUserID: &p.AthleteUserID, SnapshotSHA256: p.SnapshotSHA256}}
	future := publicationSourceFixture()
	future.Header.GroupID = group
	future.Header.WeekStart.Time = future.Header.WeekStart.Time.AddDate(0, 0, 7)
	future.Overview[0].GroupID = group
	future.Overview[0].WeekStart = future.Header.WeekStart
	future.Overview[0].StartsAt.Time = future.Overview[0].StartsAt.Time.AddDate(0, 0, 7)
	future.Overview[0].EndsAt.Time = future.Overview[0].EndsAt.Time.AddDate(0, 0, 7)
	future.Overview[0].SessionOn = future.Header.WeekStart
	future.Candidates[0].StartsOn = future.Header.WeekStart
	future.Candidates[0].SessionOn = future.Header.WeekStart
	future.EligibleRecipients[0].StartsOn = future.Header.WeekStart
	store.overviewRows = append(future.Overview, current.Overview...)
	store.publicationStates = []dbgen.ListManagedTrainingPublicationStatesRow{{ID: plan, PublishedRevision: 1}, {ID: future.Header.PlanID}}
	store.sources = map[uuid.UUID]publicationSourceEnvelope{plan: current, future.Header.PlanID: future}
	body := coachTodayResponse(h, user)
	futureURL := structuredPlannerURL(group.String(), future.Header.PlanID.String(), "")
	if !strings.Contains(body, "source_plan_id="+plan.String()) || !strings.Contains(body, "day="+now.Format("2006-01-02")) || strings.Contains(body, "source_plan_id="+future.Header.PlanID.String()) {
		t.Fatal("primary actions did not stay on current week")
	}
	if !strings.Contains(body, "A rever antes de publicar") || !strings.Contains(body, "Rascunho nunca publicado") || !strings.Contains(body, html.EscapeString(futureURL)) || strings.Contains(body, "Planeamento temporariamente indisponível") {
		t.Fatalf("future attention: label=%v draft=%v week=%v unavailable=%v", strings.Contains(body, "A rever antes de publicar"), strings.Contains(body, "Rascunho nunca publicado"), strings.Contains(body, html.EscapeString(futureURL)), strings.Contains(body, "Planeamento temporariamente indisponível"))
	}
	if store.readCalls != 2 {
		t.Fatalf("expected one canonical read per scoped plan, got %d", store.readCalls)
	}
}

func TestTodayCoachRevokedBetweenOverviewAndPublicationReadFailsClosed(t *testing.T) {
	h, store, user, _, _, _ := coachTodayFixture()
	store.publicationStates = nil // second actor-scoped query no longer sees the plan
	body := coachTodayResponse(h, user)
	if !strings.Contains(body, "Planeamento temporariamente indisponível") || strings.Contains(body, "Novo treino") || store.readCalls != 0 {
		t.Fatal("stale overview disclosed a plan after publication scope was revoked")
	}
}
func TestTodayCoachWrongGroupIsNeverRenderedWhenScopedOverviewExcludesIt(t *testing.T) {
	h, store, user, _, _, _ := coachTodayFixture()
	store.overviewRows = nil // revoked/wrong-group result from the actor-scoped query
	body := coachTodayResponse(h, user)
	if strings.Contains(body, "Cadetes") || strings.Contains(body, "Novo treino") || store.readCalls != 0 {
		t.Fatal("foreign group leaked despite empty scoped overview")
	}
}

func TestTodayCoachFlagAndRoleGate(t *testing.T) {
	h, store, user, _, _, _ := coachTodayFixture()
	user.CanManageEvents = false
	if strings.Contains(coachTodayResponse(h, user), "O seu dia de treinador") {
		t.Fatal("member saw coach shell")
	}
	user.CanManageEvents = true
	user.FeatureModes[featureflags.StructuredTrainingPlanning] = featureflags.Disabled
	if strings.Contains(coachTodayResponse(h, user), "O seu dia de treinador") {
		t.Fatal("flag-disabled coach saw planning")
	}
	if store.readCalls != 0 {
		t.Fatal("gated viewer performed coach publication read")
	}
}
