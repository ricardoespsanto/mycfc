-- #415 explicit in-app session audience. A SESSION target is mandatory: an
-- empty or failed resolution can never use announcement's legacy global path.
ALTER TYPE public.announcement_target_type ADD VALUE 'SESSION';
-- This new target kind is in-app only; never extend WhatsApp targeting.
ALTER TABLE public.whatsapp_group_targets ADD CONSTRAINT whatsapp_group_no_session_target CHECK (target_type::text <> 'SESSION');
CREATE TABLE public.announcement_session_context (
 announcement_id uuid PRIMARY KEY REFERENCES public.announcements(id) ON DELETE RESTRICT,
 session_id uuid NOT NULL REFERENCES public.training_sessions(id) ON DELETE RESTRICT,
 group_id uuid NOT NULL REFERENCES public.training_groups(id) ON DELETE RESTRICT,
 session_on date NOT NULL,
 reviewed_audience_sha256 text NOT NULL CHECK (reviewed_audience_sha256 ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX announcement_session_context_session_idx ON public.announcement_session_context(session_id,announcement_id);
CREATE TABLE public.announcement_session_recipients (
 announcement_id uuid NOT NULL REFERENCES public.announcement_session_context(announcement_id) ON DELETE RESTRICT,
 subject_user_id uuid NOT NULL REFERENCES public.users(id) ON DELETE RESTRICT,
 membership_id uuid NOT NULL REFERENCES public.user_memberships(id) ON DELETE RESTRICT,
 PRIMARY KEY (announcement_id,subject_user_id)
);
CREATE INDEX announcement_session_recipients_subject_idx ON public.announcement_session_recipients(subject_user_id,announcement_id);
