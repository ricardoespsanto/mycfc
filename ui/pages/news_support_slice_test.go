package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/internal/validation"
)

func renderNewsSupport(t *testing.T, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestNewsCollectionDateStatusEmptyAndConfirmation(t *testing.T) {
	p := NewsPage{Form: NewsForm{CSRFField: templ.Raw("")}, Items: []NewsItem{{ID: "draft-1", Title: "Notícia A", PublishedAt: "20/12/2026 10:00"}, {ID: "live-2", Title: "Notícia B", PublishedAt: "01/11/2026 10:00", Published: true}}, NextURL: "/admin/noticias?page=2"}
	body := renderNewsSupport(t, newsContent(p))
	for _, want := range []string{`Criar notícia`, `Publicação definida para 20/12/2026 10:00`, `Rascunho`, `Publicação definida para 01/11/2026 10:00`, `Publicada`, `/admin/noticias/draft-1/publicar`, `/admin/noticias/live-2/expirar`, `Paginação de notícias`} {
		if !strings.Contains(body, want) {
			t.Errorf("news missing %q", want)
		}
	}
	if strings.Count(body, `data-task-open="criar-noticia"`) != 1 {
		t.Error("news primary creation missing or duplicated")
	}
	p.Items = nil
	p.PreviousURL = "/admin/noticias?page=1"
	body = renderNewsSupport(t, newsContent(p))
	if !strings.Contains(body, "Sem notícias nesta página") || strings.Contains(body, "Ainda sem notícias") {
		t.Error("late empty news claims first page absent")
	}
	p.PreviousURL = ""
	body = renderNewsSupport(t, newsContent(p))
	if !strings.Contains(body, "Ainda sem notícias") {
		t.Error("first empty news missing")
	}
	status := renderNewsSupport(t, newsStatusContent(NewsStatusPage{Item: NewsItem{ID: "draft-1", Title: "Notícia A"}, Action: "publish", ReturnURL: "/admin/noticias?page=2", CSRFField: templ.Raw("")}))
	for _, want := range []string{"Notícia A", "data de publicação definida", "/admin/noticias?page=2", "/admin/noticias/draft-1/publicar"} {
		if !strings.Contains(status, want) {
			t.Errorf("publish review missing %q", want)
		}
	}
}

func TestAlbumDiscoveryKeepsPrivateAudienceAndStaffOnlyArchive(t *testing.T) {
	item := PhotoAlbumItem{ID: "album-1", Title: "Treino privado", Audience: "Programa X", Status: "OPEN", CreatedAt: "20/11/2026"}
	member := PhotoAlbumsPage{Items: []PhotoAlbumItem{item}}
	body := renderNewsSupport(t, photoAlbumsContent(member))
	for _, want := range []string{`href="/albuns/album-1"`, `Programa X`, `Criado em 20/11/2026`, `Aberto`} {
		if !strings.Contains(body, want) {
			t.Errorf("member album missing %q", want)
		}
	}
	if strings.Contains(body, `href="/admin/albuns/album-1"`) || strings.Contains(body, "Novo álbum") {
		t.Error("member gained management entry")
	}
	detail := renderNewsSupport(t, photoAlbumDetailContent(PhotoAlbumDetailPage{Album: item}))
	for _, want := range []string{`href="/albuns"`, `Aberto · Criado em 20/11/2026`, `Nenhuma fotografia publicada`, `não aceita fotografias`} {
		if !strings.Contains(detail, want) {
			t.Errorf("album detail missing %q", want)
		}
	}
	if strings.Contains(detail, "Arquivar álbum") {
		t.Error("member gained archive")
	}
	staff := renderNewsSupport(t, photoAlbumDetailContent(PhotoAlbumDetailPage{Album: item, Management: true, CanManage: true}))
	if !strings.Contains(staff, `/admin/albuns/album-1/arquivar`) || !strings.Contains(staff, "Histórico") {
		t.Error("staff lost existing confirmation/audit paths")
	}
}

func TestSuggestionsMemberStatusAndStaffNativeTriage(t *testing.T) {
	item := SuggestionItem{ID: "idea-1", Subject: "Mais formação", Description: "Gostaria de mais formação.", Category: "TRAINING", Status: "UNDER_REVIEW", CreatedAt: "20/11/2026", RequesterName: "Pessoa A", UpdatedAt: "2026-11-20T12:00:00Z"}
	p := SuggestionsPage{Form: SuggestionForm{CSRFField: templ.Raw("")}, Items: []SuggestionItem{item}}
	body := renderNewsSupport(t, suggestionsContent(p))
	for _, want := range []string{`Nova sugestão`, `Treinos · 20/11/2026 · Em análise`, `Gostaria de mais formação.`, `visível apenas para si`, `data-task-open="nova-sugestao"`} {
		if !strings.Contains(body, want) {
			t.Errorf("member suggestion missing %q", want)
		}
	}
	if strings.Contains(body, "Enviada por:") || strings.Contains(body, "Rever triagem") {
		t.Error("member gained staff context")
	}
	p.Items = nil
	p.PreviousURL = "/sugestoes?page=1"
	body = renderNewsSupport(t, suggestionsContent(p))
	if !strings.Contains(body, "Sem sugestões nesta página") || strings.Contains(body, "Envie a primeira ideia") {
		t.Error("late empty member suggestions overstated")
	}
	p.Management = true
	p.CanTriage = true
	p.Items = []SuggestionItem{item}
	p.PreviousURL = ""
	p.Form.CSRFField = templ.Raw("")
	body = renderNewsSupport(t, suggestionsContent(p))
	for _, want := range []string{`Enviada por:`, `Rever triagem: Mais formação`, `/admin/sugestoes/idea-1`, `name="updated_at"`, `name="staff_response"`, `Obrigatória para concluir ou não avançar`} {
		if !strings.Contains(body, want) {
			t.Errorf("staff suggestion missing %q", want)
		}
	}
	if strings.Contains(body, `<details class="disclosure suggestion-triage" open`) {
		t.Error("staff triage unexpectedly open")
	}
	p.TriageErrors = validation.FieldErrors{"staff_response": "Reveja a resposta."}
	body = renderNewsSupport(t, suggestionsContent(p))
	if !strings.Contains(body, `class="disclosure suggestion-triage" open`) || !strings.Contains(body, "Reveja a resposta.") {
		t.Error("triage error hidden in closed disclosure")
	}
}
