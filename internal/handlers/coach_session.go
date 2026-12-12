package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	csrf "filippo.io/csrf/gorilla"
	"github.com/a-h/templ"
	dbgen "github.com/cfcoimbra/mycfc/internal/db/generated"
	"github.com/cfcoimbra/mycfc/ui/components"
	"github.com/cfcoimbra/mycfc/ui/pages"
	"github.com/google/uuid"
)

// A detail link carries only an already-scoped planner return context.
func coachSessionURL(sessionID, returnURL string) string {
	path := "/admin/treinos/estruturados/sessoes/" + sessionID
	if returnURL == "" {
		return path
	}
	return path + "?" + url.Values{"return_to": {returnURL}}.Encode()
}

func coachAttendanceURL(sessionID, returnURL string) string {
	path := "/admin/treinos/estruturados/sessoes/" + sessionID + "/presencas"
	if returnURL == "" { return path }
	return path + "?" + url.Values{"return_to": {returnURL}}.Encode()
}

// CoachSession is a read-only destination. The actor-scoped manager overview
// supplies base instructions; recipient-specific snapshots are never loaded.
func (h StructuredTraining) CoachSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	if !ok || h.Store == nil {
		h.System.NotFound(w, r)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id.String() != r.PathValue("id") {
		h.System.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), trainingQueryTimeout)
	defer cancel()
	rows, err := h.Store.ListStructuredTrainingOverviewForManager(ctx, dbgen.ListStructuredTrainingOverviewForManagerParams{IsAdmin: user.IsAdmin, UserID: user.ID})
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	var audience *pages.StructuredTrainingAudience
	var week *pages.StructuredTrainingWeek
	var session *pages.StructuredTrainingSession
	for _, a := range assembleStructuredTraining(managerStructuredRows(rows), h.location()) {
		for _, candidate := range a.Weeks {
			for _, item := range candidate.Sessions {
				if item.ID == id.String() {
					copyA, copyW, copyS := a, candidate, item
					audience, week, session = &copyA, &copyW, &copyS
					break
				}
			}
		}
	}
	if session == nil {
		h.System.NotFound(w, r)
		return
	}
	returnURL := structuredPlannerURL(audience.GroupID, week.ID, session.ID, session.StartsOn)
	if requested := structuredPlannerReturn(r.URL.Query().Get("return_to")); requested != "" {
		groupID, weekID, sessionID := structuredPlannerContextFromReturn(requested)
		if groupID == audience.GroupID && weekID == week.ID && (sessionID == "" || sessionID == session.ID) {
			returnURL = requested
		}
	}
	page := pages.CoachSessionPage{Meta: h.meta(r, user, true), Group: audience.GroupName, Week: week.Title, Season: week.Season, Session: *session, ReturnURL: returnURL, RefreshURL: coachSessionURL(session.ID, returnURL), AttendanceURL: coachAttendanceURL(session.ID, returnURL), WeekURL: structuredPlannerURL(audience.GroupID, week.ID, session.ID, session.StartsOn), PublicationUnavailable: true, CSRFField: templ.Raw(string(csrf.TemplateField(r)))}
	if h.Attendance == nil { page.AttendanceURL = "" }
	page.Done = coachSessionDoneView(*session, time.Now())
	page.Meta.PageLabel = "Detalhe da sessão"
	if r.URL.Query().Get("attendance_error") == "stale" {
		page.AttendanceError = "A presença foi alterada por outro treinador. O estado abaixo está atualizado; reveja antes de voltar a guardar."
	}
	page.Meta.Breadcrumbs = []components.NavigationItem{{Label: "Planeamento semanal", Path: page.WeekURL}}
	if strings.HasSuffix(r.URL.Path, "/presencas") {
		if h.Attendance == nil { h.System.NotFound(w, r); return }
		roster, readErr := h.Attendance.List(ctx, user.ID, id)
		if errors.Is(readErr, errAttendanceScope) { h.System.NotFound(w, r); return }
		if readErr != nil { h.System.InternalError(w, r); return }
		for _, member := range roster {
			page.Attendance = append(page.Attendance, pages.CoachAttendance{ID: member.MembershipID.String(), Name: member.Name, State: member.State, Version: member.Version})
			switch member.State {
			case "PRESENT": page.AttendancePresent++
			case "ABSENT": page.AttendanceAbsent++
			default: page.AttendanceUnmarked++
			}
		}
		page.Meta.PageLabel = "Presenças"
		page.Meta.Breadcrumbs = append(page.Meta.Breadcrumbs, components.NavigationItem{Label: "Sessão", Path: page.RefreshURL})
		if r.URL.Query().Get("attendance_error") == "stale" { page.AttendanceError = "A presença foi alterada por outro treinador. O estado abaixo está atualizado; reveja antes de voltar a guardar." }
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = pages.CoachAttendanceScreen(page).Render(r.Context(), w)
		return
	}
	// Only this scoped row's plan can be compared. A missing/failed canonical
	// read is unavailable, never an assertion that the draft was published.
	states, err := h.Store.ListManagedTrainingPublicationStates(ctx, dbgen.ListManagedTrainingPublicationStatesParams{IsAdmin: user.IsAdmin, UserID: user.ID})
	if err != nil {
		h.System.InternalError(w, r)
		return
	}
	var state *dbgen.ListManagedTrainingPublicationStatesRow
	for i := range states {
		if states[i].ID.String() == week.ID {
			state = &states[i]
			break
		}
	}
	if state == nil { // A revoked grant cannot expose a stale overview.
		h.System.NotFound(w, r)
		return
	}
	publicationStore := h.Publications
	if publicationStore == nil {
		publicationStore, _ = h.Store.(recipientPublicationStore)
	}
	if publicationStore != nil {
		canonical, readErr := h.publicationCanonicalStatus(ctx, publicationStore, *state)
		if publicationScopeDenied(readErr) {
			h.System.NotFound(w, r)
			return
		}
		if readErr == nil {
			page.Publication = canonical.Status
			page.Revision = canonical.Revision
			page.PublicationUnavailable = false
		}
	}
	if page.Publication == "" {
		page.Publication = "Não foi possível confirmar o estado de publicação"
		page.PublicationUnavailable = true
	}

	if h.Notes != nil {
		note, readErr := h.Notes.Read(ctx, user.ID, id)
		switch {
		case errors.Is(readErr, errCoachNoteScope): // Admin without a COACH grant sees detail, not private notes.
		case readErr != nil:
			h.System.InternalError(w, r)
			return
		default:
			page.NotesEnabled = true
			if h.Announcements != nil && session.Status == "ACTIVE" {
				page.ComposeURL = "/admin/treinos/estruturados/sessoes/" + id.String() + "/aviso"
			}
			page.Note = note.Text
			page.NoteVersion = note.Version
			if r.URL.Query().Get("coach_note_error") == "stale" {
				page.NoteError = "A nota foi alterada por outro treinador. Reveja o conteúdo atualizado antes de voltar a guardar."
			}
		}
	}
	if session.Status != "CANCELLED" && !session.WriteUnsupported && h.Workouts != nil && h.Workouts.editStore() != nil {
		for _, row := range rows {
			if row.SessionID != nil && *row.SessionID == id && focusedEditEligible(dbgen.GetFocusedWorkoutSessionRow{Status: stringValue(row.SessionStatus), SchedulePrecision: stringValue(row.SchedulePrecision), ScheduledOn: row.ScheduledOn, StartsAt: row.StartsAt, EndsAt: row.EndsAt, DayBand: row.DayBand}, time.Now()) {
				page.EditURL = focusedWorkoutEditURL(week.ID, session.ID)
				break
			}
		}
	}
	// An unavailable schedule is a read-only fact, not a fabricated clock.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = pages.CoachSession(page).Render(r.Context(), w)
}
