package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/ui/components"
)

func TestMemberTrainingResponsePhasesAndNativeErrors(t *testing.T) {
	sessions := []AthleteSelfReportSession{
		{ID: "00000000-0000-4000-8000-000000000001", Title: "Próximo", On: "15/11/2026", CanIntend: true, Intention: "GOING", IntentionVersion: 2},
		{ID: "00000000-0000-4000-8000-000000000002", Title: "Concluído", On: "14/11/2026", CanReport: true, ActualVersion: 3},
		{ID: "00000000-0000-4000-8000-000000000003", Title: "Cancelado", On: "13/11/2026"},
	}
	body := renderScheduleComponent(t, athleteSelfReportsContent(AthleteSelfReportsPage{Sessions: sessions, CSRFField: templ.Raw(`<input type="hidden" name="_csrf" value="synthetic">`), Error: "Reveja os valores atuais"}))
	for _, want := range []string{`id="self-reports-before"`, `id="self-reports-after"`, `Sessões sem resposta disponível`, `<details class="self-report-secondary" open`, `Intenção: <strong>Vou</strong>`, `Presença comunicada por si: <strong>Sem resposta</strong>`, `name="version" value="2"`, `name="version" value="3"`, `name="_csrf"`, `value=""`, `href="/today"`, `role="alert"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(body, "<form") != 2 || strings.Count(body, `class="action action--primary" type="submit"`) != 2 {
		t.Fatal("each eligible session needs one optional native task", body)
	}
	if strings.Index(body, "Próximo") > strings.Index(body, "Concluído") || strings.Index(body, "Concluído") > strings.Index(body, "Cancelado") {
		t.Fatal("phase grouping changed order")
	}
	empty := renderScheduleComponent(t, athleteSelfReportsContent(AthleteSelfReportsPage{}))
	if !strings.Contains(empty, "Não há sessões publicadas elegíveis") || strings.Contains(empty, "<form") {
		t.Fatal("empty response state wrong")
	}
}

func TestPublishedSubjectAndGuardianDiscoveryNoWriteDelegation(t *testing.T) {
	selfID, childID := "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"
	subjects := []StructuredTrainingSubjectChoice{{ID: selfID, Name: "Membro", Self: true}, {ID: childID, Name: "Criança", Selected: true}}
	body := renderScheduleComponent(t, structuredTrainingContent(StructuredTrainingPage{Subjects: subjects, SelfReportLink: true}))
	for _, want := range []string{`Planeamento de:`, `Criança`, `Ver pessoas do planeamento`, `<details class="training-action-menu"`, `subject_user_id=` + selfID, `subject_user_id=` + childID, `Responder aos meus treinos (opcional)`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing published view element %q", want)
		}
	}
	guardianOnly := renderScheduleComponent(t, structuredTrainingContent(StructuredTrainingPage{Subjects: subjects, AllSubjectsSelected: true}))
	if strings.Contains(guardianOnly, `Responder aos meus treinos (opcional)`) || !strings.Contains(guardianOnly, `Todas as pessoas`) {
		t.Fatal("guardian-only view inherited write task or lost subject context")
	}
	family := renderScheduleComponent(t, GuardianContent(GuardianPage{Meta: components.PageMeta{CSRFField: templ.Raw(``)}, Dependents: []GuardianDependent{{ID: childID, Name: "Criança"}}, Requests: []GuardianAuthorityRequest{{Reference: "pending", Status: "Pendente"}}}))
	if !strings.Contains(family, `href="/treinos/estruturados"`) || !strings.Contains(family, `/perfil/dependentes/`+childID) || strings.Contains(family, `subject_user_id=`) || strings.Contains(family, `/treinos/presencas`) {
		t.Fatal("verified dependent discovery or pending isolation wrong")
	}
	emptyFamily := renderScheduleComponent(t, GuardianContent(GuardianPage{Meta: components.PageMeta{CSRFField: templ.Raw(``)}, Requests: []GuardianAuthorityRequest{{Reference: "pending", Status: "Pendente"}}}))
	if strings.Contains(emptyFamily, `href="/treinos/estruturados"`) {
		t.Fatal("pending-only family exposed dependent training entry")
	}
}

func TestPublishedPrescriptionChoiceCardsAndEmpty(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000004"
	body := renderScheduleComponent(t, trainingPrescriptionChoicesContent(TrainingPrescriptionChoicesPage{Choices: []TrainingPrescriptionChoice{{ID: id, Athlete: "Criança", Revision: 2, PublishedAt: "14/11/2026"}}}))
	for _, want := range []string{`/treinos/prescricoes/` + id, `Revisão 2`, `Ver prescrição de Criança`, `/treinos/estruturados`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing prescription choice %q", want)
		}
	}
	empty := renderScheduleComponent(t, trainingPrescriptionChoicesContent(TrainingPrescriptionChoicesPage{}))
	if !strings.Contains(empty, `Sem prescrições disponíveis`) || strings.Contains(empty, `/treinos/prescricoes/000`) {
		t.Fatal("empty prescription choice wrong")
	}
}
