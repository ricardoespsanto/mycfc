package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestAthleteSelfReportNativeFormsSeparateOptionalAndUnknown(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	for _, c := range []struct {
		row           AthleteSelfReportSession
		kind, visible string
	}{{AthleteSelfReportSession{ID: id, Title: "Treino", On: "14/11/2026", CanIntend: true}, "INTENTION", "Vou"}, {AthleteSelfReportSession{ID: id, Title: "Treino", On: "14/11/2026", CanReport: true}, "ACTUAL", "Estive presente"}} {
		p := AthleteSelfReportsPage{CSRFField: templ.Raw(`<input type="hidden" name="_csrf" value="synthetic">`), Sessions: []AthleteSelfReportSession{c.row}}
		body := renderScheduleComponent(t, athleteSelfReportsContent(p))
		if strings.Count(body, "<form") != 1 || !strings.Contains(body, `name="_csrf"`) || !strings.Contains(body, `name="kind" value="`+c.kind+`"`) || !strings.Contains(body, `value="" selected`) || !strings.Contains(body, c.visible) || strings.Contains(body, "<main") {
			t.Fatalf("optional %s form wrong: %s", c.kind, body)
		}
	}
	if body := renderScheduleComponent(t, athleteSelfReportsContent(AthleteSelfReportsPage{Sessions: []AthleteSelfReportSession{{ID: id, Title: "Cancelado"}}})); strings.Contains(body, "<form") || !strings.Contains(body, "Não há resposta disponível") {
		t.Fatal("unavailable phase offered a form")
	}
	for _, link := range []bool{false, true} {
		body := renderScheduleComponent(t, structuredTrainingContent(StructuredTrainingPage{SelfReportLink: link}))
		if strings.Contains(body, "Responder aos meus treinos (opcional)") != link {
			t.Fatal("guardian-only viewer inherited own-write link")
		}
	}
}
