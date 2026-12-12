# Final UI presentation inventory (source disposition, not route acceptance)

Baseline `758ea8a3ae9fa0f8e06e201154dc676e28bb4f7a`: 45 original page templates (31 changed, 14 compatible references) and 8 shared component templates (1 changed, 7 compatible references), mechanically validated against staged tree. Each original template appears exactly once below. `Changed` means a source diff from that baseline, not a browser PASS. `Compatible reference` means source reused without cosmetic churn, not that every actor/state was tested. No identified presentation defect requires another edit in this slice. See `ui-migration-checklist.md` for exact-tree browser evidence and gaps; earlier PASS does not automatically transfer to the final tree. New #407 templates are additive and outside this original-template denominator.

| Original page template | Source disposition | Presentation role / evidence boundary |
| --- | --- | --- |
| `ui/pages/announcements.templ` | Changed | Member dated browse; 2b bounded native; delivery/read states remain separate. |
| `ui/pages/athlete_self_reports.templ` | Changed | Optional own intention/actual; 2a bounded native and render; full state matrix open. |
| `ui/pages/calendar.templ` | Compatible reference | BasicCalendar shared native dated links; visible in 2c training browse; month controls/enhanced calendar distinct. |
| `ui/pages/coach_announcement.templ` | Compatible reference | Scoped exact-session compose/review/send surface; Go tests; final native send NOT RUN. |
| `ui/pages/coach_attendance.templ` | Compatible reference | Separate scoped attendance task/coach provenance; final native write NOT RUN. |
| `ui/pages/coach_attendance_period.templ` | Compatible reference | Month/period attendance reference; final native period matrix NOT RUN. |
| `ui/pages/coach_session.templ` | Compatible reference | Scoped native TaskRoute with separate publication, attendance, notes and Back; final read-only pointer. |
| `ui/pages/coach_today.templ` | Compatible reference | Additive Hoje coach-day module with explicit read failure and scoped links; no standalone route; final reference pointer. |
| `ui/pages/dashboard.templ` | Changed | Current programme agenda hierarchy; 2c Initiation bounded native, other programmes open. |
| `ui/pages/email_verification.templ` | Changed | Account entry/invalid token 5a bounded native; valid token lifecycle open. |
| `ui/pages/equipment.templ` | Changed | Admin scoped asset editor; 4b bounded GET/Back; status/upload writes open. |
| `ui/pages/event_results.templ` | Changed | Official link edit consequence; 2c bounded GET/Back; URL write open. |
| `ui/pages/events.templ` | Changed | Member dated event browse and calendar disclosure; 2b bounded native; RSVP writes open. |
| `ui/pages/fleet.templ` | Changed | Admin paged equipment/repairs browse; 4b bounded native; status writes open. |
| `ui/pages/fleet_report.templ` | Changed | Member repair report entry; 4b bounded native; submission/upload open. |
| `ui/pages/foundation.templ` | Compatible reference | Shared component gallery, not a member task; source-reviewed at 4a4ff7, no dedicated native gallery claim. |
| `ui/pages/guardian.templ` | Changed | Current-authority dependent browse separated from pending; 2a bounded native; revocation transition open. |
| `ui/pages/guardian_authority.templ` | Changed | Pending admin review; 5d bounded native; conflict/decision/verified authority open. |
| `ui/pages/guardian_handoff.templ` | Changed | Age-handoff states/render; subject eligible native 200 NOT RUN; ordinary member 404 is denial only. |
| `ui/pages/landing.templ` | Changed | Public account entry; 5b scratch-corrected native, original locator FAIL retained. |
| `ui/pages/legal.templ` | Changed | Versioned legal content; 5b bounded terms browse, full history/doc matrix open. |
| `ui/pages/login.templ` | Changed | Login/recovery entry; 5a bounded native, error/credential lifecycle open. |
| `ui/pages/members.templ` | Changed | Admin member collections; 4a bounded native; write/pagination matrix open. |
| `ui/pages/news.templ` | Changed | Dated admin news; 5c bounded confirmation GET, publishing open. |
| `ui/pages/password_recovery.templ` | Changed | Generic recovery request; 5a bounded native, actual delivery/reset open. |
| `ui/pages/photo_albums.templ` | Changed | Private member album browse; 5c bounded native, media uploads/opening open. |
| `ui/pages/polar_integration.templ` | Changed | Own optional connection state; 5e unavailable bounded native; connected/provider lifecycle open. |
| `ui/pages/profile.templ` | Changed | Own profile/consent; 2a/5e bounded native, dependent/admin variant open. |
| `ui/pages/registration.templ` | Changed | Adult consent entry; 5b scratch-corrected browse; POST/Turnstile open. |
| `ui/pages/releases.templ` | Changed | Admin `/admin/sistema` version and operational modes; 5e light native GET, mode writes/dark open. |
| `ui/pages/seasons.templ` | Changed | Admin dated seasons; 4a bounded selection GET; confirm writes open. |
| `ui/pages/structured_training.templ` | Changed | Member current-subject and staff group selector; 2a/3a bounded native; full publication matrix open. |
| `ui/pages/structured_training_reuse.templ` | Compatible reference | Scoped native reuse TaskRoute/review/unknown states; existing render/regression tests; final native reuse write NOT RUN. |
| `ui/pages/structured_training_task.templ` | Compatible reference | Native workout TaskRoute with explicit preview/confirm/stale/recovery; existing render/regression tests; final native mutation NOT RUN. |
| `ui/pages/structured_week_workspace.templ` | Compatible reference | Native day/week disclosures and distinct attendance task; existing tests and 3a bounded coach browse; full route matrix open. |
| `ui/pages/structured_workout_task.templ` | Compatible reference | Focused water/gym TaskRoute and retained values/errors; existing tests; final native writes NOT RUN. |
| `ui/pages/suggestions.templ` | Changed | Own suggestion and staff triage; 5c bounded native browse/denial; create/triage open. |
| `ui/pages/system.templ` | Compatible reference | HTTP error safe primary action/request reference; 4a4ff7 source review; final 404/403 pointer, real 500/501 native NOT RUN. |
| `ui/pages/today.templ` | Changed | Current role's entry/guardian-only no own response; 2a bounded native; expanded menu SR open. |
| `ui/pages/training.templ` | Changed | Own sessions before BasicCalendar; 2c bounded native; outcomes/feedback write open. |
| `ui/pages/training_groups.templ` | Changed | Coach group discovery and native placement entry; 3a bounded native, mutations open. |
| `ui/pages/training_placements.templ` | Compatible reference | Scoped native placement preview/confirm/recovery; existing render/regression tests; final native mutation NOT RUN. |
| `ui/pages/training_prescription_choices.templ` | Changed | Private published revision choice; 2c bounded native own view; full withdrawal matrix open. |
| `ui/pages/training_publication_review.templ` | Changed | Publication audience/consequence; 3a bounded native confirmation, stale/no-op open. |
| `ui/pages/training_schedule.templ` | Compatible reference | Shared schedule renderer, not standalone route; existing schedule tests, no independent browser route claim. |

| Original shared component template | Source disposition | Presentation role / evidence boundary |
| --- | --- | --- |
| `ui/components/base.templ` | Compatible reference | Auth/public shell and skip/legal/navigation retained; 2a bounded native, full role matrix open. |
| `ui/components/errors.templ` | Compatible reference | Field/summary semantics reused by changed pages; no dedicated all-error native matrix. |
| `ui/components/flash.templ` | Compatible reference | Status/flash semantics reused; no dedicated all-flash native matrix. |
| `ui/components/form.templ` | Compatible reference | Native labels/CSRF field structure reused; validation states remain route-specific. |
| `ui/components/foundation.templ` | Compatible reference | Shared heading/surface/list/empty primitives; individual pages tested, gallery not a task route. |
| `ui/components/nav.templ` | Changed | Cumulative role destinations/native disclosure; 2a bounded native; full expanded-menu axe/SR open. |
| `ui/components/repair_form.templ` | Compatible reference | Repair form/upload reference; 4b entry browse, actual upload NOT RUN. |
| `ui/components/task.templ` | Compatible reference | Native TaskRoute/dialog and return behavior; source unchanged from baseline; multiple bounded routes exercised, all variants NOT RUN. |

Final reference smoke pointer: `e2e/ui-reference-smoke.spec.mjs` (opt-in, read-only). On exact `c5de34171f618ad898c19f00b57496f59ee95411`, the original unchanged tracked spec had two light/dark reference-case FAILs from an ambiguous coach title heading locator (valid h1 plus h3 instruction heading), while safe 404/403 navigation PASS. Lead's one scratch-only `level: 1` locator correction passed setup plus three cases on the same source: member calendar disclosure and coach session read/Fechar in both themes, signed-out 404→root and authenticated 403→Hoje, separate JS axe/width, protected-record invariance and cleanup. Axe reloaded the calendar CLOSED; expanded-calendar axe and enhanced controls NOT RUN. The tracked selector is corrected in a separate successor; corrected tracked native execution is NOT RUN until its own exact-tree verification. Full Tab/SR/zoom, eligible guardian handoff subject, all actor/error/empty states, external provider and consequential writes remain NOT RUN. The remote preview/production are unchanged. This document is a source disposition, not a release certificate.
