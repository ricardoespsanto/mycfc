package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/ui/components"
)

func TestMemberTodayKeepsDirectOwnTaskAndQuietSecondaryAreas(t *testing.T) {
	page := TodayPage{Name: "Rita", OwnTrainingResponses: true, ShowShortcuts: true, Shortcuts: []TodayShortcut{{Label: "Eventos", Path: "/events"}}, Leaderboard: TodayLeaderboard{Period: "week"}, Meta: components.PageMeta{CSRFField: templ.Raw(`<input name="_csrf" value="synthetic">`)}}
	body := renderScheduleComponent(t, todayContent(page))
	for _, want := range []string{`class="action action--primary" href="/treinos/presencas"`, `href="/perfil">O meu perfil`, `<details id="leaderboard"`, `<summary>Outras áreas do MyCFCoimbra</summary>`, `href="/events"`, `href="/today?leaderboard_period=week#leaderboard"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing member route/disclosure %q", want)
		}
	}
	if strings.Count(body, `class="action action--primary"`) != 1 || strings.Contains(body, `<details id="leaderboard" class="today-module today-module--leaderboard" open`) {
		t.Fatal("member Today has competing primaries or opened leaderboard")
	}
	page.OwnTrainingResponses = false
	body = renderScheduleComponent(t, todayContent(page))
	if strings.Contains(body, `href="/treinos/presencas"`) || !strings.Contains(body, `href="/perfil">O meu perfil`) {
		t.Fatal("guardian-only Today inherited own-response CTA or lost profile")
	}
	page.LeaderboardOpen = true
	if body = renderScheduleComponent(t, todayContent(page)); !strings.Contains(body, `class="today-module today-module--leaderboard" open`) {
		t.Fatal("selected leaderboard period did not open native details")
	}
}

func TestProfilePrimaryFormAndSecondaryDisclosurePreserveConsent(t *testing.T) {
	p := ProfilePage{Self: true, Editable: true, Name: "Rita", ActionPath: "/perfil", Complete: true, ImageConsentURL: "/legal/imagem", HealthConsentURL: "/legal/privacidade", Meta: components.PageMeta{CSRFField: templ.Raw(`<input name="_csrf" value="synthetic">`)}}
	body := renderScheduleComponent(t, profileContent(p))
	for _, want := range []string{`action="/perfil"`, `name="_csrf"`, `Guardar perfil`, `<summary>Mais opções do perfil</summary>`, `href="/legal/direitos"`, `href="/perfil/integracoes/polar"`, `name="accept_health_data"`, `name="accept_image_use"`} {
		if !strings.Contains(body, want) {
			t.Errorf("lost profile capability %q", want)
		}
	}
	if strings.Index(body, `Guardar perfil`) > strings.Index(body, `<summary>Mais opções do perfil</summary>`) {
		t.Fatal("secondary routes precede primary profile task")
	}
	p.Self = false
	p.Dependent = true
	p.Editable = false
	body = renderScheduleComponent(t, profileContent(p))
	if strings.Contains(body, `href="/perfil/integracoes/polar"`) || strings.Contains(body, `name="accept_health_data"`) || !strings.Contains(body, `Este perfil é apenas de leitura`) {
		t.Fatal("dependent profile acquired self-only actions")
	}
}
