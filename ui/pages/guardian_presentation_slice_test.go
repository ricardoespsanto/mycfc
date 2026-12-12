package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/internal/validation"
	"github.com/cfcoimbra/mycfc/ui/components"
)

func TestGuardianAuthorityReviewKeepsConflictBeforePrivateSummaryAndDecisionsScoped(t *testing.T) {
	p := GuardianAuthorityDetailPage{Reference: "synthetic-ref", GuardianName: "Adulto", SubjectName: "Jovem", SubjectLabel: "Pessoa representada", DateOfBirth: "01/01/2011", Status: "Em revisão pelo clube", SelfConflict: true, ReadOnlyMessage: "Pedido indisponível", CanDecide: false}
	body := renderMemberDaily(t, guardianAuthorityDetailContent(p))
	if strings.Index(body, "Não pode decidir") < 0 || strings.Index(body, "Não pode decidir") > strings.Index(body, "Pessoa e estado do pedido") {
		t.Fatal("conflict warning must precede private summary")
	}
	for _, want := range []string{"synthetic-ref", "Adulto", "Jovem", "01/01/2011", "Pedido indisponível", "/admin/representacoes"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, `name="action"`) {
		t.Error("read-only conflict shows decision form")
	}
	p.SelfConflict = false
	p.ReadOnlyMessage = ""
	p.CanDecide = true
	p.CanApprove = true
	p.Action = "APPROVE"
	p.EvidenceCategory = "CLUB_REGISTRATION_RECORD"
	p.ReasonCode = "RELATIONSHIP_CONFIRMED"
	p.Version = 3
	p.Meta.CSRFField = templ.Raw("")
	p.RequirePassword = true
	body = renderMemberDaily(t, guardianAuthorityDetailContent(p))
	for _, want := range []string{`name="version" value="3"`, `name="action" value="APPROVE"`, `name="attested"`, `name="password"`, `name="evidence_category"`, `name="reason_code"`, `<details open`, `/admin/representacoes/synthetic-ref`} {
		if !strings.Contains(body, want) {
			t.Errorf("decision missing %s", want)
		}
	}
	if strings.Contains(body, `name="action" value="END"`) {
		t.Error("unauthorized end action shown")
	}
}

func TestGuardianHandoffStatusTaskAndCompletedBoundary(t *testing.T) {
	p := GuardianAgeHandoffPage{Status: "EMAIL_PENDING", Birthday: "01/01/2027", ProposedEmail: "own@example.test", Version: 2, Meta: components.PageMeta{CSRFField: templ.Raw("")}, Errors: validation.FieldErrors{"email": "Corrija o email"}, Notices: []GuardianAgeHandoffNoticeItem{{Kind: "Aviso", Message: "Prazo próximo"}}}
	body := renderMemberDaily(t, guardianAgeHandoffContent(p))
	for _, want := range []string{`01/01/2027`, `Email por confirmar`, `own@example.test`, `name="version" value="2"`, `Corrija o email`, `Enviaremos um link válido durante 24 horas`, `Prazo próximo`, `acesso fica bloqueado`} {
		if !strings.Contains(body, want) {
			t.Errorf("handoff missing %s", want)
		}
	}
	if strings.Index(body, "Confirmar email pessoal") > strings.Index(body, "Etapas e acesso") {
		t.Error("current email task appears after secondary process")
	}
	p.Status = "COMPLETED"
	p.Errors = nil
	body = renderMemberDaily(t, guardianAgeHandoffContent(p))
	if strings.Contains(body, `action="/transicao-18/email"`) || !strings.Contains(body, "histórico permitido mantém-se") || !strings.Contains(body, "Prazo próximo") {
		t.Error("completed handoff offers email mutation or loses status/notices")
	}
}

func TestGuardianQueueKeepsDatedScopedReferences(t *testing.T) {
	q := GuardianAuthorityQueuePage{Items: []GuardianAuthorityQueueItem{{Reference: "opaque-ref", SubmittedLabel: "Pedido recebido", Status: "A aguardar verificação", ReceivedAt: "01/11/2026 12:00", URL: "/admin/representacoes/opaque-ref"}}}
	body := renderMemberDaily(t, guardianAuthorityQueueContent(q))
	for _, want := range []string{"opaque-ref", "Pedido recebido", "A aguardar verificação", "01/11/2026 12:00"} {
		if !strings.Contains(body, want) {
			t.Errorf("queue missing %s", want)
		}
	}
	if strings.Contains(body, "Gerir convites") {
		t.Error("invitation action shown without permission")
	}
	q.Items = nil
	if !strings.Contains(renderMemberDaily(t, guardianAuthorityQueueContent(q)), "quando a política estiver ativa") {
		t.Error("closed intake appears open")
	}
	h := GuardianAgeHandoffQueuePage{Items: []GuardianAgeHandoffQueueItem{{Reference: "ref", SubjectName: "Jovem", Status: "A preparar", Birthday: "01/01/2027", URL: "/admin/transicoes-18/ref"}}}
	body = renderMemberDaily(t, guardianAgeHandoffQueueContent(h))
	if !strings.Contains(body, "Jovem") || !strings.Contains(body, "01/01/2027") || !strings.Contains(body, "/admin/transicoes-18/ref") {
		t.Error("admin handoff queue lacks scoped date/action")
	}
}
