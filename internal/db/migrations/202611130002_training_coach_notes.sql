-- #413 private coach-only session note. No lifecycle/athlete/publication state.
CREATE TABLE public.training_session_coach_notes (
 session_id uuid PRIMARY KEY REFERENCES public.training_sessions(id) ON DELETE RESTRICT,
 note text NOT NULL CHECK(char_length(note)<=2000),
 version bigint NOT NULL CHECK(version>0),
 updated_by_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
