package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/ui/components"
)

func TestOptionalPolarPresentationKeepsAuthorizedTasksAndAccountContext(t *testing.T) {
	p := PolarIntegrationPage{Meta: components.PageMeta{CSRFField: templ.Raw("<input name=\"csrf_token\" value=\"synthetic\"/>")}, Available: false, Error: "Leitura indisponível"}
	body := renderMemberDaily(t, polarIntegrationContent(p))
	for _, want := range []string{"Indisponível.", "Leitura indisponível", "/perfil"} {
		if !strings.Contains(body, want) {
			t.Errorf("unavailable page missing %s", want)
		}
	}
	if strings.Contains(body, `action="/perfil/integracoes/polar/ligar"`) || strings.Contains(body, `action="/perfil/integracoes/polar/sincronizar"`) {
		t.Error("unavailable integration offers provider action")
	}
	p.Available = true
	p.Error = ""
	body = renderMemberDaily(t, polarIntegrationContent(p))
	for _, want := range []string{"Não ligada.", `action="/perfil/integracoes/polar/ligar"`, `action--primary`, `name="csrf_token"`, `ler as suas atividades`} {
		if !strings.Contains(body, want) {
			t.Errorf("unconnected page missing %s", want)
		}
	}
	if strings.Contains(body, `action="/perfil/integracoes/polar/desligar"`) {
		t.Error("unconnected integration offers disconnect")
	}
	p.Connected = true
	body = renderMemberDaily(t, polarIntegrationContent(p))
	for _, want := range []string{"Ligada.", `action="/perfil/integracoes/polar/sincronizar"`, `action="/perfil/integracoes/polar/desligar"`, `não apaga automaticamente atividades`} {
		if !strings.Contains(body, want) {
			t.Errorf("connected page missing %s", want)
		}
	}
	if strings.Contains(body, "Voltar a autorizar") {
		t.Error("current connection requests reauthorization")
	}
	p.NeedsReauthorization = true
	body = renderMemberDaily(t, polarIntegrationContent(p))
	for _, want := range []string{"nova autorização", "Voltar a autorizar", "Sincronizar agora", "Desligar Polar Flow"} {
		if !strings.Contains(body, want) {
			t.Errorf("reauthorization missing %s", want)
		}
	}
	if strings.Count(body, "action--primary") != 1 {
		t.Error("reauthorization has more than one primary task")
	}
}

func TestSystemVersionComparisonSeparatedFromConsequentialFeatureForms(t *testing.T) {
	p := ReleasesPage{Meta: components.PageMeta{CSRFField: templ.Raw("<input name=\"csrf_token\" value=\"synthetic\"/>")}, Release: ReleaseStatus{CurrentLabel: "Versão local", LatestLabel: "v2", CheckedAt: "20/11/2026", Status: "available"}, Features: []FeatureFlag{{Key: "synthetic", Label: "Função", Description: "Disponibilidade própria", Mode: "ADMIN_ONLY", UpdatedAt: "2026-11-20T00:00:00Z", UpdatedLabel: "20/11/2026", UpdatedBy: "Pessoa administradora"}}, FeatureEvents: []FeatureFlagEvent{{Label: "Função", PreviousMode: "DISABLED", NewMode: "ADMIN_ONLY", ActorName: "Admin", OccurredAt: "20/11/2026"}}, Conflict: "A configuração foi alterada."}
	body := renderMemberDaily(t, releasesContent(p))
	for _, want := range []string{"A configuração foi alterada.", "Estado da versão", "Versão local", "v2", "20/11/2026", "não instala nem publica", "Configuração de funcionalidades", "Só administradores", "Ativa mantém as permissões normais", "Disponibilidade própria", `action="/admin/sistema/funcionalidades/synthetic"`, `name="expected_updated_at" value="2026-11-20T00:00:00Z"`, `name="mode" value="DISABLED"`, `name="mode" value="ADMIN_ONLY"`, `name="mode" value="ENABLED"`, `name="csrf_token"`, "Pessoa administradora", "Alterações recentes", "Admin"} {
		if !strings.Contains(body, want) {
			t.Errorf("system missing %s", want)
		}
	}
	if strings.Index(body, "Estado da versão") > strings.Index(body, "Configuração de funcionalidades") {
		t.Error("version and operational configuration order lost")
	}
	p.Release = ReleaseStatus{CheckUnavailable: true}
	body = renderMemberDaily(t, releasesContent(p))
	if !strings.Contains(body, "Comparação indisponível") || strings.Contains(body, "A versão instalada coincide") || strings.Contains(body, "Atualizada") {
		t.Error("failed comparison misreported as current")
	}
}
