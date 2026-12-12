-- Athlete-owned, optional answers; neither column is coach attendance or an outcome.
-- NULL means no answer, including after an explicit clear. A row retains versions.
CREATE TABLE public.training_session_self_reports (
 session_id uuid NOT NULL REFERENCES public.training_sessions(id) ON DELETE RESTRICT,
 athlete_user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL REFERENCES public.user_memberships(id) ON DELETE RESTRICT,
 intention text NULL CHECK (intention IN ('GOING','NOT_GOING')),
 actual text NULL CHECK (actual IN ('ATTENDED','NOT_ATTENDED')),
 intention_version bigint NOT NULL DEFAULT 0 CHECK (intention_version>=0),
 actual_version bigint NOT NULL DEFAULT 0 CHECK (actual_version>=0),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(session_id,athlete_user_id)
);
CREATE INDEX training_session_self_reports_athlete_idx ON public.training_session_self_reports(athlete_user_id,session_id);
CREATE TABLE public.training_session_self_report_events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 session_id uuid NOT NULL REFERENCES public.training_sessions(id) ON DELETE RESTRICT,
 athlete_user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL REFERENCES public.user_memberships(id) ON DELETE RESTRICT,
 kind text NOT NULL CHECK (kind IN ('INTENTION','ACTUAL')),
 from_state text NOT NULL,
 to_state text NOT NULL CHECK (to_state<>from_state),
 version bigint NOT NULL CHECK (version>0),
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(session_id,athlete_user_id,kind,version)
);
CREATE FUNCTION public.training_self_report_event_immutable() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='training_self_report_event_immutable';
END $$;
CREATE TRIGGER training_session_self_report_events_immutable BEFORE UPDATE OR DELETE ON public.training_session_self_report_events FOR EACH ROW EXECUTE FUNCTION public.training_self_report_event_immutable();
