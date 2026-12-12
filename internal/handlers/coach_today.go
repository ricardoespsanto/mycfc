package handlers

import (
	"context"
	"net/url"
	"sort"
	"time"

	dbgen "github.com/cfcoimbra/mycfc/internal/db/generated"
	"github.com/cfcoimbra/mycfc/ui/pages"
	"github.com/google/uuid"
)

// coachToday reads the same actor-scoped overview and canonical publication
// evidence as the planner. It never infers attendance or publication from a
// scheduled session. A failed read is an unavailable state, not an empty day.
func (h Dashboard) coachToday(ctx context.Context, user CurrentUser, now time.Time) pages.CoachToday {
	page := pages.CoachToday{Enabled: true}
	if h.CoachPlanning == nil || h.CoachPlanning.Store == nil {
		page.Failed = true
		return page
	}
	planning := h.CoachPlanning
	publicationStore := planning.Publications
	if publicationStore == nil {
		publicationStore, _ = planning.Store.(recipientPublicationStore)
	}
	if publicationStore == nil {
		page.Failed = true
		return page
	}
	rows, err := planning.Store.ListStructuredTrainingOverviewForManager(ctx, dbgen.ListStructuredTrainingOverviewForManagerParams{IsAdmin: user.IsAdmin, UserID: user.ID})
	if err != nil {
		page.Failed = true
		return page
	}
	states, err := planning.Store.ListManagedTrainingPublicationStates(ctx, dbgen.ListManagedTrainingPublicationStatesParams{IsAdmin: user.IsAdmin, UserID: user.ID})
	if err != nil {
		page.Failed = true
		return page
	}
	byPlan := make(map[uuid.UUID]dbgen.ListManagedTrainingPublicationStatesRow, len(states))
	for _, state := range states {
		byPlan[state.ID] = state
	}
	status := map[uuid.UUID]string{}
	// The overview is ordered newest first. Prefer the actual current week to
	// a future draft while retaining the newest week when none is current.
	preferred := map[uuid.UUID]uuid.UUID{}
	currentWeek := map[uuid.UUID]bool{}
	for _, row := range rows {
		if row.PlanID == nil {
			continue
		}
		if _, found := preferred[row.GroupID]; !found {
			preferred[row.GroupID] = *row.PlanID
		}
		if row.WeekStart.Valid && !now.Before(row.WeekStart.Time) && now.Before(row.WeekStart.Time.AddDate(0, 0, 7)) && !currentWeek[row.GroupID] {
			preferred[row.GroupID] = *row.PlanID
			currentWeek[row.GroupID] = true
		}
	}
	groups := map[uuid.UUID]int{}
	sessions := map[uuid.UUID]bool{}
	for _, row := range rows {
		if _, found := groups[row.GroupID]; !found {
			groups[row.GroupID] = len(page.Groups)
			page.Groups = append(page.Groups, pages.CoachTodayGroup{Name: row.GroupName, URL: structuredPlannerURL(row.GroupID.String(), "", "")})
		}
		group := &page.Groups[groups[row.GroupID]]
		if row.PlanID == nil {
			continue
		}
		planID := *row.PlanID
		weekURL := structuredPlannerURL(row.GroupID.String(), planID.String(), "")
		selected := preferred[row.GroupID] == planID && group.NewURL == ""
		if selected {
			group.URL = weekURL
			newDay := ""
			if row.WeekStart.Valid && !now.Before(row.WeekStart.Time) && now.Before(row.WeekStart.Time.AddDate(0, 0, 7)) {
				newDay = now.Format("2006-01-02")
			}
			group.NewURL = coachTodayNewURL(planID, newDay)
			group.ReuseURL = coachTodayReuseURL(planID)
			if row.WeekStart.Valid {
				for i := 0; i < 7; i++ {
					day := row.WeekStart.Time.AddDate(0, 0, i)
					group.Days = append(group.Days, pages.CoachTodayDay{Label: []string{"Seg", "Ter", "Qua", "Qui", "Sex", "Sáb", "Dom"}[i], Date: day.Format("2006-01-02"), URL: structuredPlannerURL(row.GroupID.String(), planID.String(), "", day.Format("2006-01-02")), Today: sameCoachDay(day, now)})
				}
			}
		}
		// Publication attention is independent of the selected week. A future
		// draft still needs review while the primary actions remain on today.
		if _, found := status[planID]; !found {
			state, ok := byPlan[planID]
			if !ok {
				page.Failed = true
				return pages.CoachToday{Enabled: true, Failed: true}
			}
			canonical, e := planning.publicationCanonicalStatus(ctx, publicationStore, state)
			if e != nil {
				page.Failed = true
				return pages.CoachToday{Enabled: true, Failed: true}
			}
			status[planID] = canonical.Status
			if !canonical.Current {
				page.Attention = append(page.Attention, pages.CoachTodayCard{Title: stringValue(row.PlanTitle), Group: row.GroupName, State: canonical.Status, URL: weekURL, Detail: "Rever destinatários antes de publicar na semana."})
			}
		}
		if row.SessionID == nil || sessions[*row.SessionID] || !row.SessionOn.Valid && !row.ScheduledOn.Valid && !row.StartsAt.Valid {
			continue
		}
		day := row.SessionOn
		if !day.Valid {
			day = row.ScheduledOn
		}
		if !day.Valid && row.StartsAt.Valid {
			day.Time = row.StartsAt.Time.In(h.location())
			day.Valid = true
		}
		if !day.Valid || !sameCoachDay(day.Time, now) {
			continue
		}
		sessions[*row.SessionID] = true
		card := pages.CoachTodayCard{Title: stringValue(row.SessionTitle), Group: row.GroupName, State: status[planID], URL: coachSessionURL(row.SessionID.String(), structuredPlannerURL(row.GroupID.String(), planID.String(), row.SessionID.String(), day.Time.Format("2006-01-02")))}
		if schedule, scheduleErr := trainingScheduleFromRecord(stringValue(row.SchedulePrecision), row.ScheduledOn, row.StartsAt, row.EndsAt, row.DayBand); scheduleErr == nil {
			card.Done = coachSessionDone(string(schedule.Precision), schedule.Date, stringValue(row.SessionStatus), schedule.StartsAt, schedule.EndsAt, now)
		}
		if row.SessionStatus != nil && *row.SessionStatus == "CANCELLED" {
			card.State = "Cancelada"
		}
		if row.StartsAt.Valid {
			card.When = row.StartsAt.Time.In(h.location()).Format("15:04")
		} else {
			card.When = "Hora por definir"
		}
		page.Sessions = append(page.Sessions, card)
	}
	sort.Slice(page.Groups, func(i, j int) bool { return page.Groups[i].Name < page.Groups[j].Name })
	return page
}

func sameCoachDay(day, now time.Time) bool {
	return day.Format("2006-01-02") == now.Format("2006-01-02")
}
func coachTodayNewURL(plan uuid.UUID, day string) string {
	path := "/admin/treinos/estruturados/semanas/" + plan.String() + "/treinos/criar"
	if day != "" {
		path += "?" + url.Values{"day": {day}}.Encode()
	}
	return path
}
func coachTodayReuseURL(plan uuid.UUID) string {
	return "/admin/treinos/estruturados/reutilizar?" + url.Values{"source_kind": {"WEEK"}, "source_plan_id": {plan.String()}}.Encode()
}
