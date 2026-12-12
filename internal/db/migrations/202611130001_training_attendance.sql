-- #412 actual attendance, separate from RSVP, outcomes and prescriptions.
-- An absent row means UNMARKED. Explicit corrections retain a versioned row;
-- every effective transition appends a durable actor/context record.
CREATE TABLE public.training_session_attendance (
 session_id uuid NOT NULL REFERENCES public.training_sessions(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL REFERENCES public.user_memberships(id) ON DELETE RESTRICT,
 state text NOT NULL CHECK (state IN ('UNMARKED','PRESENT','ABSENT')),
 version bigint NOT NULL CHECK (version > 0),
 updated_by_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(session_id,membership_id)
);
CREATE TABLE public.training_session_attendance_events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 session_id uuid NOT NULL REFERENCES public.training_sessions(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL REFERENCES public.user_memberships(id) ON DELETE RESTRICT,
 group_id uuid NOT NULL REFERENCES public.training_groups(id) ON DELETE RESTRICT,
 session_on date NOT NULL,
 from_state text NOT NULL CHECK (from_state IN ('UNMARKED','PRESENT','ABSENT')),
 to_state text NOT NULL CHECK (to_state IN ('UNMARKED','PRESENT','ABSENT') AND to_state <> from_state),
 version bigint NOT NULL CHECK(version > 0),
 actor_user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(session_id,membership_id,version)
);
CREATE INDEX training_session_attendance_events_session_idx ON public.training_session_attendance_events(session_id,occurred_at,id);
CREATE FUNCTION public.training_attendance_event_immutable() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='training_attendance_event_immutable';
END $$;
CREATE TRIGGER training_session_attendance_events_immutable BEFORE UPDATE OR DELETE ON public.training_session_attendance_events FOR EACH ROW EXECUTE FUNCTION public.training_attendance_event_immutable();
