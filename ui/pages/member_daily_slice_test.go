package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/internal/validation"
	"github.com/cfcoimbra/mycfc/ui/components"
)

func renderMemberDaily(t *testing.T, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestProgrammeDashboardKeepsAgendaAheadOfSecondaryRecords(t *testing.T) {
	p := DashboardPage{Heading: "Lazer", ShowAgenda: true, Agenda: []CalendarItem{{Title: "Remada sintética", Detail: "20/11/2026", URL: "/events/one", Kind: "Evento"}}, Sections: []DashboardSection{{Heading: "Notícias", Items: []DashboardItem{{Title: "Notícia", Detail: "Resumo", URL: "https://example.test/noticia"}}}, {Heading: "Grupos WhatsApp", Empty: "Ainda sem canais."}}, Actions: []components.PageAction{{Label: "Ver eventos", Href: "/events", Variant: "primary"}}}
	body := renderMemberDaily(t, dashboardContent(p))
	for _, want := range []string{`Ver eventos`, `Agenda`, `Remada sintética`, `/events/one`, `Notícia`, `https://example.test/noticia`, `Ainda sem canais.`} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
	if strings.Index(body, "Remada sintética") > strings.Index(body, "Notícia") {
		t.Error("current agenda appears after secondary sections")
	}
	if strings.Contains(body, "Métricas recentes para acompanhar a sua evolução") {
		t.Error("dashboard infers progress from recorded measurements")
	}
	p.ShowAgenda = false
	p.Agenda = nil
	p.Sections = nil
	p.EmptyText = "Sem inscrição ativa."
	body = renderMemberDaily(t, dashboardContent(p))
	if !strings.Contains(body, "Sem inscrição ativa.") || strings.Contains(body, "Agenda sem itens") {
		t.Error("unavailable sections invented empty agenda")
	}
}

func TestLegacyTrainingListsCurrentTaskBeforeCalendarWithoutInferringOutcome(t *testing.T) {
	p := TrainingPage{CSRFField: templ.Raw(""), Calendar: BasicCalendarMonth{Label: "Novembro 2026"}, Sessions: []TrainingSession{{ID: "s1", Plan: "Plano A", Title: "Treino previsto", When: "20/11/2026", Detail: "Orientação publicada", PrescriptionAvailable: true}, {ID: "s2", Plan: "Plano B", Title: "Treino cancelado", When: "21/11/2026", Cancelled: true, CancellationReason: "Condições indisponíveis"}}}
	body := renderMemberDaily(t, trainingContent(p))
	for _, want := range []string{`Plano A: Treino previsto`, `/treinos/prescricoes/sessoes/s1`, `Marcar concluída`, `Não realizada`, `Sessão cancelada`, `Condições indisponíveis`, `Calendário de treinos`} {
		if !strings.Contains(body, want) {
			t.Errorf("training missing %q", want)
		}
	}
	if strings.Index(body, "Plano A: Treino previsto") > strings.Index(body, "Calendário de treinos") {
		t.Error("calendar displaces session task")
	}
	if strings.Contains(body, "Duração real:") || strings.Contains(body, "Distância real:") {
		t.Error("planned session shown as actual")
	}
	p.Sessions = nil
	p.Error = "Leitura indisponível"
	body = renderMemberDaily(t, trainingContent(p))
	if strings.Contains(body, "Sem sessões disponíveis") || !strings.Contains(body, "Leitura indisponível") {
		t.Error("read error rendered as empty")
	}
	p.Management = true
	p.Error = ""
	p.ManagedPlansPreviousURL = "/admin/treinos?managed_page=1"
	body = renderMemberDaily(t, trainingContent(p))
	if !strings.Contains(body, "Sem planos nesta página") || strings.Contains(body, "Sem planos no seu âmbito") {
		t.Error("later managed page claims no scoped plans")
	}
}

func TestOfficialResultsFormRetainsProposalAndRecovery(t *testing.T) {
	p := EventResultsPage{ID: "event-one", Title: "Prova sintética", URL: "https://fpcanoagem.pt/resultados/prova.pdf", Version: "4", CSRFField: templ.Raw(""), Conflict: "A ligação foi alterada.", Errors: validation.FieldErrors{"results_url": "Ligação inválida."}}
	body := renderMemberDaily(t, eventResultsContent(p))
	for _, want := range []string{`Prova sintética`, `/admin/eventos/event-one`, `/admin/eventos/event-one/resultados`, `/admin/events/event-one/results`, `name="expected_version" value="4"`, `value="https://fpcanoagem.pt/resultados/prova.pdf"`, `aria-invalid="true"`, `href="#event-results-url"`, `Guarde uma cópia da sua proposta`, `deixar o campo vazio`, `não são copiados`, `abre o site da FPC`} {
		if !strings.Contains(body, want) {
			t.Errorf("official result review missing %q", want)
		}
	}
	if strings.Count(body, `type="submit"`) != 1 || strings.Contains(body, `href="https://fpcanoagem.pt/resultados/prova.pdf"`) {
		t.Error("form inserted extra submit or fetched external result")
	}
}
