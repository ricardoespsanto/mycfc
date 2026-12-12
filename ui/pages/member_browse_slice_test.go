package pages

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestMemberBrowseEventsCalendarCardsAndReturnQuery(t *testing.T) {
	page := EventsPage{DetailQuery: "?view=past&page=2", PreviousURL: "/events?view=past&page=1", NextURL: "/events?view=past&page=3", Past: true, Events: []EventItem{{ID: "event-1", Title: "Regata", Type: "Competição", When: "16/11/2026", Status: "Terminado"}, {ID: "event-2", Title: "Cancelado", Type: "Geral", When: "17/11/2026", Status: "Cancelado", Cancelled: true, CancellationReason: "Adiamento do clube"}}}
	past := renderScheduleComponent(t, eventsContent(page))
	for _, want := range []string{`href="/events/event-1?view=past&amp;page=2"`, `href="/events?view=past&amp;page=1"`, `href="/events?view=past&amp;page=3"`, `Adiamento do clube`, `Sem eventos próximos`} {
		if want == `Sem eventos próximos` {
			if strings.Contains(past, want) {
				t.Error("past collection called upcoming")
			}
			continue
		}
		if !strings.Contains(past, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(past, `Ver calendário`) || strings.Count(past, `href="/events/event-1?view=past&amp;page=2"`) != 1 {
		t.Fatal("past card duplicated link or showed month")
	}
	page.Past = false
	page.DetailQuery = ""
	page.Calendar = BasicCalendarMonth{Label: "Novembro 2026", Days: []BasicCalendarDay{{Number: "16", Entries: []BasicCalendarEntry{{Title: "Regata", URL: "/events/event-1", Kind: "Evento"}}}}}
	upcoming := renderScheduleComponent(t, eventsContent(page))
	if !strings.Contains(upcoming, `<details class="event-calendar-disclosure"`) || !strings.Contains(upcoming, `Ver calendário · Novembro 2026`) || !strings.Contains(upcoming, `aria-label="Calendário de eventos - Novembro 2026"`) || strings.Count(upcoming, `href="/events/event-1"`) != 2 {
		t.Fatal("native month or single card entry unavailable", upcoming)
	}
	page.Management = true
	managed := renderScheduleComponent(t, eventsContent(page))
	if strings.Contains(managed, `event-calendar-disclosure`) || !strings.Contains(managed, `/admin/eventos/criar`) {
		t.Fatal("management entry changed")
	}
	empty := renderScheduleComponent(t, eventsContent(EventsPage{}))
	if !strings.Contains(empty, `Sem eventos próximos`) {
		t.Fatal("empty upcoming state missing")
	}
}

func TestMemberEventDetailSubjectReturnAndRSVPStates(t *testing.T) {
	base := EventDetailPage{ID: "event-1", Title: "Regata", Type: "Competição", Status: "Pendente", CollectionURL: "/events?view=past&page=2", CollectionPage: "2", SelectedSubject: EventSubjectChoice{ID: "child-1", Name: "Criança"}, Subjects: []EventSubjectChoice{{ID: "self-1", Name: "Pessoa", Self: true}, {ID: "child-1", Name: "Criança", Selected: true}}, CSRFField: templ.Raw(`<input name="_csrf" value="synthetic">`)}
	body := renderScheduleComponent(t, eventDetailContent(base))
	for _, want := range []string{`href="/events?view=past&amp;page=2"`, `<details class="event-subject-disclosure"`, `name="view" value="past"`, `name="page" value="2"`, `Criança`, `name="subject_user_id" value="child-1"`, `name="status" value="Going"`, `name="status" value="NotGoing"`, `name="_csrf"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	base.Past = true
	past := renderScheduleComponent(t, eventDetailContent(base))
	if strings.Contains(past, `name="status" value="Going"`) || !strings.Contains(past, `Este evento terminou`) {
		t.Fatal("past event offered RSVP")
	}
	base.Past = false
	base.Cancelled = true
	base.CancellationReason = "Cancelado pelo clube"
	cancelled := renderScheduleComponent(t, eventDetailContent(base))
	if strings.Contains(cancelled, `name="status" value="Going"`) || !strings.Contains(cancelled, `Cancelado pelo clube`) {
		t.Fatal("cancelled event offered RSVP")
	}
	base.Cancelled = false
	base.CanManageEvents = true
	management := renderScheduleComponent(t, eventDetailContent(base))
	if strings.Contains(management, `name="status" value="Going"`) {
		t.Fatal("staff detail inherited member RSVP")
	}
}

func TestMemberAnnouncementBrowseAndDetailKeepReadState(t *testing.T) {
	list := renderScheduleComponent(t, announcementsContent(AnnouncementsPage{Items: []AnnouncementItem{{ID: "one", Title: "Boletim", PublishedAt: "15/11/2026", Unread: true}, {ID: "two", Title: "Informação", PublishedAt: "14/11/2026"}}, VisibleNextURL: "/announcements?page=2"}))
	for _, want := range []string{`href="/announcements/one"`, `href="/announcements/two"`, `Não lido`, `Lido`, `href="/announcements?page=2"`} {
		if !strings.Contains(list, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(list, `href="/announcements/one"`) != 1 {
		t.Fatal("notice duplicated primary link")
	}
	empty := renderScheduleComponent(t, announcementsContent(AnnouncementsPage{}))
	if !strings.Contains(empty, `Sem avisos ativos`) || strings.Contains(empty, `/admin/announcements`) {
		t.Fatal("member empty state or authoring boundary wrong")
	}
	detail := renderScheduleComponent(t, announcementDetailContent(AnnouncementDetailPage{Title: "Boletim", Body: "Primeira linha\nSegunda linha", PublishedAt: "15/11/2026", DocumentURL: "https://example.org/documento.pdf", DocumentSource: "Clube", DocumentReviewedOn: "14/11/2026"}))
	for _, want := range []string{`Mensagem do aviso`, `Primeira linha`, `Segunda linha`, `href="/today"`, `https://example.org/documento.pdf`, `rel="noopener noreferrer"`} {
		if !strings.Contains(detail, want) {
			t.Errorf("missing %q", want)
		}
	}
	managed := renderScheduleComponent(t, announcementsContent(AnnouncementsPage{Management: true, CanManage: true, Form: AnnouncementForm{CSRFField: templ.Raw(``)}}))
	if !strings.Contains(managed, `/admin/announcements`) || !strings.Contains(managed, `Criar aviso`) {
		t.Fatal("staff authoring controls lost")
	}
}
