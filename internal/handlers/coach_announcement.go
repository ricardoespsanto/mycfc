package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"strings"
	"time"
	"unicode/utf8"

	csrf "filippo.io/csrf/gorilla"
	"github.com/a-h/templ"
	"github.com/cfcoimbra/mycfc/ui/pages"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errCoachAnnouncementScope = errors.New("session announcement scope unavailable")
var errCoachAnnouncementChanged = errors.New("session audience changed since review")
var errCoachAnnouncementEmpty = errors.New("no eligible session audience")

type CoachAnnouncementRecipient struct {
	UserID, MembershipID uuid.UUID
	Name                 string
}
type CoachAnnouncementAudience struct {
	SessionID, GroupID                 uuid.UUID
	SessionTitle, GroupName, SessionOn string
	SessionVersion                     time.Time
	Recipients                         []CoachAnnouncementRecipient
}

func (a CoachAnnouncementAudience) digest() string {
	b, _ := json.Marshal(a)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type CoachAnnouncementStore interface {
	Audience(context.Context, uuid.UUID, uuid.UUID) (CoachAnnouncementAudience, error)
	Send(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string) (uuid.UUID, error)
}
type PostgresCoachAnnouncementStore struct{ Pool *pgxpool.Pool }
type coachAnnouncementReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func readCoachAnnouncementAudience(ctx context.Context, db coachAnnouncementReader, actor, sessionID uuid.UUID) (CoachAnnouncementAudience, error) {
	var a CoachAnnouncementAudience
	var on time.Time
	err := db.QueryRow(ctx, `SELECT session.id,grp.id,session.title,grp.name,public.training_session_local_date(session.scheduled_on,session.starts_at),session.updated_at
 FROM public.training_sessions session JOIN public.training_plans plan ON plan.id=session.plan_id
 JOIN public.training_groups grp ON grp.id=plan.training_group_id
 WHERE session.id=$1 AND session.status='ACTIVE' AND public.training_placement_actor_scope($2,grp.id)
 AND EXISTS(SELECT 1 FROM public.staff_grants grant_row WHERE grant_row.user_id=$2 AND grant_row.capability='COACH' AND grant_row.revoked_at IS NULL
 AND ((grp.programme_id IS NOT NULL AND grant_row.programme_id=grp.programme_id) OR (grp.team_id IS NOT NULL AND grant_row.team_id=grp.team_id)))`, sessionID, actor).Scan(&a.SessionID, &a.GroupID, &a.SessionTitle, &a.GroupName, &on, &a.SessionVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errCoachAnnouncementScope
	}
	if err != nil {
		return a, err
	}
	a.SessionOn = on.Format("2006-01-02")
	rows, err := db.Query(ctx, `SELECT DISTINCT ON(subject.id) subject.id,membership.id,subject.name
 FROM public.training_sessions session JOIN public.training_plans plan ON plan.id=session.plan_id
 JOIN public.training_group_placements placement ON placement.group_id=plan.training_group_id
 JOIN public.users subject ON subject.id=placement.subject_user_id AND subject.is_active AND subject.erased_at IS NULL
 CROSS JOIN LATERAL public.training_placement_resolve(subject.id,plan.training_group_id,plan.season_id,public.training_session_local_date(session.scheduled_on,session.starts_at)) resolved
 JOIN public.user_memberships membership ON membership.id=resolved.membership_id AND resolved.placement_id=placement.id
 WHERE session.id=$1 AND (NOT subject.is_dependent OR EXISTS(SELECT 1 FROM public.guardian_authority_relationships rel WHERE rel.subject_user_id=subject.id AND public.guardian_authority_current(rel.guardian_user_id,subject.id)))
 ORDER BY subject.id,membership.id`, sessionID)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var item CoachAnnouncementRecipient
		if err = rows.Scan(&item.UserID, &item.MembershipID, &item.Name); err != nil {
			return a, err
		}
		a.Recipients = append(a.Recipients, item)
	}
	return a, rows.Err()
}
func (s PostgresCoachAnnouncementStore) Audience(ctx context.Context, actor, session uuid.UUID) (CoachAnnouncementAudience, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return CoachAnnouncementAudience{}, err
	}
	defer tx.Rollback(ctx)
	audience, err := readCoachAnnouncementAudience(ctx, tx, actor, session)
	if err != nil {
		return audience, err
	}
	return audience, tx.Commit(ctx)
}

// The reviewed ID is the announcement ID. One transaction persists a mandatory
// SESSION target, exact recipients, context and published status. A replay is a
// read of that same ID, never another global or duplicate announcement.
func (s PostgresCoachAnnouncementStore) Send(ctx context.Context, actor, session, reviewID uuid.UUID, reviewHash, title, body string) (uuid.UUID, error) {
	if reviewID == uuid.Nil || reviewHash == "" {
		return uuid.Nil, errCoachAnnouncementChanged
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	var group uuid.UUID
	err = tx.QueryRow(ctx, `SELECT plan.training_group_id FROM public.training_sessions session JOIN public.training_plans plan ON plan.id=session.plan_id WHERE session.id=$1 AND plan.training_group_id IS NOT NULL FOR UPDATE OF session`, session).Scan(&group)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, errCoachAnnouncementScope
	}
	if err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `SELECT id FROM public.users WHERE id=$1 FOR SHARE`, actor); err != nil {
		return uuid.Nil, err
	}
	for _, query := range []string{`SELECT role_id FROM public.user_platform_roles WHERE user_id=$1 ORDER BY role_id FOR SHARE`, `SELECT id FROM public.staff_grants WHERE user_id=$1 ORDER BY id FOR SHARE`} {
		rows, e := tx.Query(ctx, query, actor)
		if e != nil {
			return uuid.Nil, e
		}
		for rows.Next() {
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return uuid.Nil, e
		}
	}
	audience, err := readCoachAnnouncementAudience(ctx, tx, actor, session)
	if err != nil {
		return uuid.Nil, err
	}
	if audience.GroupID != group || audience.digest() != reviewHash {
		return uuid.Nil, errCoachAnnouncementChanged
	}
	if len(audience.Recipients) == 0 {
		return uuid.Nil, errCoachAnnouncementEmpty
	}
	var oldActor, oldSession uuid.UUID
	var oldTitle, oldBody, oldStatus, oldHash string
	err = tx.QueryRow(ctx, `SELECT a.author_id,c.session_id,a.title,a.body,a.status,c.reviewed_audience_sha256 FROM public.announcements a JOIN public.announcement_session_context c ON c.announcement_id=a.id WHERE a.id=$1`, reviewID).Scan(&oldActor, &oldSession, &oldTitle, &oldBody, &oldStatus, &oldHash)
	if err == nil {
		if oldActor != actor || oldSession != session || oldTitle != title || oldBody != body || oldHash != reviewHash || oldStatus != "PUBLISHED" {
			return uuid.Nil, errCoachAnnouncementChanged
		}
		return reviewID, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.announcements(id,title,body,author_id) VALUES($1,$2,$3,$4)`, reviewID, title, body, actor); err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.announcement_session_context(announcement_id,session_id,group_id,session_on,reviewed_audience_sha256) VALUES($1,$2,$3,$4::date,$5)`, reviewID, session, group, audience.SessionOn, reviewHash); err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.announcement_targets(announcement_id,target_type,target_id) VALUES($1,'SESSION',$2)`, reviewID, session); err != nil {
		return uuid.Nil, err
	}
	for _, recipient := range audience.Recipients {
		if _, err = tx.Exec(ctx, `INSERT INTO public.announcement_session_recipients(announcement_id,subject_user_id,membership_id) VALUES($1,$2,$3)`, reviewID, recipient.UserID, recipient.MembershipID); err != nil {
			return uuid.Nil, err
		}
	}
	var changed int64
	if tag, e := tx.Exec(ctx, `UPDATE public.announcements SET status='PUBLISHED',published_at=clock_timestamp(),published_by_id=$2,updated_at=clock_timestamp() WHERE id=$1 AND status='DRAFT'`, reviewID, actor); e != nil {
		return uuid.Nil, e
	} else {
		changed = tag.RowsAffected()
	}
	if changed != 1 {
		return uuid.Nil, errCoachAnnouncementChanged
	}
	return reviewID, tx.Commit(ctx)
}

type coachAnnouncementReview struct {
	ID, Actor, Session  string
	Title, Body, Digest string
	IssuedAt            time.Time
}

const coachAnnouncementReviewKey = "coach_session_announcement_review"

func (h StructuredTraining) coachAnnouncementStore() CoachAnnouncementStore {
	if h.Announcements != nil {
		return h.Announcements
	}
	return nil
}
func (r coachAnnouncementReview) valid(actor, session uuid.UUID, now time.Time) bool {
	a, e := uuid.Parse(r.Actor)
	if e != nil || a != actor {
		return false
	}
	s, e := uuid.Parse(r.Session)
	if e != nil || s != session {
		return false
	}
	_, e = uuid.Parse(r.ID)
	return e == nil && r.IssuedAt.Before(now.Add(time.Second)) && now.Before(r.IssuedAt.Add(15*time.Minute)) && len(r.Digest) == 64
}
func (h StructuredTraining) CoachAnnouncementCompose(w http.ResponseWriter, r *http.Request) {
	h.coachAnnouncementPage(w, r, false)
}
func (h StructuredTraining) CoachAnnouncementReview(w http.ResponseWriter, r *http.Request) {
	h.coachAnnouncementPage(w, r, true)
}
func (h StructuredTraining) coachAnnouncementPage(w http.ResponseWriter, r *http.Request, review bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	id, e := uuid.Parse(r.PathValue("id"))
	if !ok || e != nil || id.String() != r.PathValue("id") || h.coachAnnouncementStore() == nil || h.Sessions == nil {
		h.System.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), announcementQueryTimeout)
	defer cancel()
	audience, e := h.Announcements.Audience(ctx, user.ID, id)
	if errors.Is(e, errCoachAnnouncementScope) {
		h.System.NotFound(w, r)
		return
	}
	if e != nil {
		h.System.InternalError(w, r)
		return
	}
	p := pages.CoachAnnouncementPage{Meta: h.meta(r, user, true), SessionID: id.String(), SessionTitle: audience.SessionTitle, GroupName: audience.GroupName, SessionOn: audience.SessionOn, CSRFField: templ.Raw(string(csrf.TemplateField(r))), ReturnURL: coachSessionURL(id.String(), "")}
	p.Meta.CurrentPath = r.URL.Path
	p.Meta.PageLabel = "Aviso da sessão"
	p.Meta.Title = "Aviso da sessão | MyCFCoimbra"
	for _, recipient := range audience.Recipients {
		p.Recipients = append(p.Recipients, recipient.Name)
	}
	if len(p.Recipients) == 0 {
		p.Error = "Não há atletas elegíveis neste grupo e nesta data. Nenhum aviso foi enviado."
	}
	if r.URL.Query().Get("stale") == "1" {
		p.Error = "A audiência ou a sessão mudou. Reveja os destinatários antes de voltar a enviar."
	}
	if review {
		if e = r.ParseForm(); e != nil {
			http.Error(w, "Pedido inválido", http.StatusBadRequest)
			return
		}
		p.Title = strings.TrimSpace(r.PostForm.Get("title"))
		p.Body = strings.TrimSpace(r.PostForm.Get("body"))
		if n := utf8.RuneCountInString(p.Title); n < 2 || n > 180 {
			p.Error = "O título deve ter entre 2 e 180 caracteres."
		}
		if n := utf8.RuneCountInString(p.Body); n < 2 || n > 4000 {
			p.Error = "A mensagem deve ter entre 2 e 4000 caracteres."
		}
		if p.Error == "" {
			reviewState := coachAnnouncementReview{ID: uuid.NewString(), Actor: user.ID.String(), Session: id.String(), Title: p.Title, Body: p.Body, Digest: audience.digest(), IssuedAt: time.Now()}
			raw, _ := json.Marshal(reviewState)
			h.Sessions.Put(r.Context(), coachAnnouncementReviewKey, string(raw))
			p.ReviewID = reviewState.ID
		}
	} else if raw := h.Sessions.GetString(r.Context(), coachAnnouncementReviewKey); raw != "" {
		var saved coachAnnouncementReview
		if json.Unmarshal([]byte(raw), &saved) == nil && saved.valid(user.ID, id, time.Now()) {
			p.Title, p.Body = saved.Title, saved.Body
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if p.Error != "" && review {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	_ = pages.CoachAnnouncement(p).Render(r.Context(), w)
}
func (h StructuredTraining) CoachAnnouncementSend(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	user, ok := CurrentUserFromContext(r.Context())
	session, e := uuid.Parse(r.PathValue("id"))
	if !ok || e != nil || session.String() != r.PathValue("id") || h.coachAnnouncementStore() == nil || h.Sessions == nil {
		h.System.NotFound(w, r)
		return
	}
	if e = r.ParseForm(); e != nil {
		http.Error(w, "Pedido inválido", http.StatusBadRequest)
		return
	}
	var review coachAnnouncementReview
	raw := h.Sessions.GetString(r.Context(), coachAnnouncementReviewKey)
	if json.Unmarshal([]byte(raw), &review) != nil || !review.valid(user.ID, session, time.Now()) || review.ID != r.PostForm.Get("review_id") {
		http.Error(w, "Revisão expirada ou inválida. Volte à sessão e reveja a audiência.", http.StatusConflict)
		return
	}
	reviewID, _ := uuid.Parse(review.ID)
	ctx, cancel := context.WithTimeout(r.Context(), announcementQueryTimeout)
	defer cancel()
	sent, e := h.Announcements.Send(ctx, user.ID, session, reviewID, review.Digest, review.Title, review.Body)
	switch {
	case errors.Is(e, errCoachAnnouncementScope):
		h.System.NotFound(w, r)
	case errors.Is(e, errCoachAnnouncementChanged), errors.Is(e, errCoachAnnouncementEmpty):
		// Retain the coach's draft in the server session; a new review must show
		// the current authoritative audience before a second send attempt.
		http.Redirect(w, r, "/admin/treinos/estruturados/sessoes/"+session.String()+"/aviso?stale=1", http.StatusSeeOther)
	case e != nil:
		var pgErr *pgconn.PgError
		if errors.As(e, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "23505") {
			http.Redirect(w, r, "/admin/treinos/estruturados/sessoes/"+session.String()+"/aviso?stale=1", http.StatusSeeOther)
			return
		}
		h.System.InternalError(w, r)
	default:
		_ = sent
		h.Sessions.Put(r.Context(), "announcements_flash", "Aviso da sessão publicado para a audiência revista.")
		http.Redirect(w, r, "/admin/avisos", http.StatusSeeOther)
	}
}
