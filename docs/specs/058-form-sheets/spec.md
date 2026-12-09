# 058: Forms in a side sheet

Status: Done · Updated: 2026-12-08

## Context

A form that creates or edits a record opened as a centred dialog over the list it belongs to ([055](../055-frontend-redesign/spec.md)). It now opens as a sheet that slides in from the right edge, as tall as the window, so a long form has the whole height and its buttons stay in view. Creating a repository, which was a page of its own, is such a sheet too. Fields, validation, API calls and permissions stay.

## Goals / Non-goals

Goals: one frame for every form that creates or edits a record.

Non-goals: changing a form's fields; sheets for confirmations, actions or read-only views. A repository as a whole is a sheet since [061](../061-repository-sheet/spec.md).

## Design

### Decisions

| # | Decision | Why |
|---|---|---|
| 1 | A form that creates or edits a record is a sheet from the right (`FormSheet`). A confirmation, a form that runs an action (move a repository, test a provider, change or reset a password) and a read-only view (a job, a cleanup preview, a channel's deliveries) stay a centred dialog | One rule a user can predict from what the button does |
| 2 | A form that only edits (an intel source, a task) is a sheet too | "Edit" opens the same way on every list |
| 3 | The sheet is the window's height: a ruled head (title, description, close), the fields in the only scrolling part, a ruled foot that stays put with the server's message above Cancel and the submit button | The buttons and a failure are in view whatever the form's length |
| 4 | Width: 512px, 672px for a form with many fields (`wide`); the window's full width below `sm` | The widths of the two dialog frames these forms shared; the exception form was 576px and is now 512px |
| 5 | The kit's sheet is used as it is, with its motion (a 40px slide with a fade, 200ms) and its overlay; sizes are set by the frame | The sidebar's sheet shares the primitive |
| 6 | The frame opens the sheet after it has mounted and, on Cancel, the close button, Escape or a click outside, closes it before it calls `onClose` | A sheet mounted already open has no entrance, and one unmounted at once has no exit |
| 7 | Creating a repository opens from the Repositories list in the wide sheet and keeps its five steps (format, type, settings, review, client setup). The head names the step ("Step 2 of 5 · Type"); the submit button is the step's way forward (Next, Create repository, then Open repository); Back is at the start of the foot. After the repository exists the foot offers Create another, Close and Open repository, and the list behind has already reloaded | One frame for every create; the step's main action is always in the same place |
| 8 | The page `/new-repository` is gone; the sheet has no address | Nothing linked to it but the list's button |

The form is mounted only while open, as before.

### Files

| Path | What |
|---|---|
| `web/src/components/FormSheet.tsx` | The frame, a `SideSheet` (059) around a form; `cancel` names the closing button, `extra` holds buttons at the start of the foot |
| `web/src/features/repositories/CreateSheet.tsx`, `ListPage.tsx` | The create steps in the sheet, opened from the list |
| `web/src/App.tsx`, `web/src/layout/Sidebar.tsx` | The create route removed |
| `web/src/features/access/FormDialog.tsx` | Stays, for the forms that run an action (move a repository, test a provider, reset a user's password) |
| `web/src/features/access/UserDialog.tsx`, `RoleDialog.tsx`, `PrivilegeDialog.tsx`, `ScopesTab.tsx` | Sheet |
| `web/src/features/blobstores/CreateStoreDialog.tsx`, `web/src/features/cleanup/PolicyDialog.tsx` | Sheet |
| `web/src/features/policy/RuleDialog.tsx`, `ExceptionDialog.tsx` | Sheet |
| `web/src/features/intel/EditSourceDialog.tsx`, `web/src/features/tasks/EditTaskDialog.tsx` | Sheet |
| `web/src/features/settings/providers/ProviderDialog.tsx`, `SigningKeysSection.tsx`, `notifications/ChannelsSection.tsx` | Sheet |

## Tasks

- [x] Spec
- [x] `FormSheet`
- [x] The thirteen forms
- [x] Docs: 055, README index
- [x] Verification below
- [x] Create repository in the sheet

## Verification

- `cd web && bun run typecheck && bun test src && bun run build`; `go test ./web/`.
- On the embedded build: the sheet enters from the right (its starting offset is seen on first paint) and leaves the same way, is 512px or 672px wide at 1440 and the window's width at 400.
- At 1440x600 with the longest form, the foot is in view and only the fields scroll; a server failure shows in the foot without scrolling.
- Enter submits; Escape, Cancel and the close button close and unmount; a save closes it and leaves nothing over the page.
- "Add exception" from a component opens the sheet prefilled, over the component ([071](../071-exception-in-place/spec.md)).
- Create repository at 1440 and 400: the settings of a proxy, a hosted and a group repository fit without sideways scroll; an empty name stops at Settings with its message; a taken name shows the server's message in the foot; a new step starts at its top; one repository created, seen in the list behind, opened, then deleted.

## Handoff

- Done. Measured on the embedded build, per frame: the sheet starts 40px to the right at opacity 0 and is in place within 200ms; on Escape it leaves the same way and is unmounted 250ms later. Thirteen forms open as a sheet (user, role, privilege, content scope, blob store, cleanup policy, policy rule, exception, intel source, task, sign-in provider, signing key, notification channel), 512px wide, the provider and the channel 672px; at 400px the sheet is the window's width. "Reset password" and "Test" still open a dialog.
- At 1440x600 the provider form scrolls inside the sheet (456px of 1088px) with the foot at the window's bottom; an invalid schedule on an intel source shows the server's message in the foot and the field's own error.
- Enter submits. Escape, Cancel and the close button close and unmount; saving a task closes the sheet with no overlay, scroll lock or inert content left.
- "Add exception" with a prefilled link opens the sheet with the format, package and versions filled; closing it clears the link's parameters.
- Create repository, on the embedded build: 672px wide at 1440, the window's width at 400. The settings of a proxy, a hosted and a group repository (with a member added) fit without sideways scroll at 1440; at 400 the proxy settings do, the other two were not seen; formats are three columns from `sm` and two below, types three and one. Next with an empty name stays on Settings with the field messages; Enter in the name field goes to Review; adding a member does not change the step. A taken name stays on Review with the server's message in the foot (the server names no field). One proxy repository was created: the list behind showed its row at once, Open repository went to its page with nothing left over it, and it was deleted afterwards. Scrolled to the end of Settings at 400x700, Back opened the type step at its top. Escape closed it from the first step, after going back. Back was clicked, not reached by keyboard. On the last step only Open repository was used; Close and Create another were not. Escape or a click outside drops what was entered, at any step, as on the other sheets. `/new-repository` now lands on the home page.
- The step list under the page title is gone: the head's "Step n of 5" line names the step.
- The fields are inside a form now, so the browser checks the TTL inputs (a whole number, at least -1) before the gateway's own checks run.
- "Not-found cache TTL (minutes)" is "Not-found TTL (minutes)": the longer label wrapped in the sheet's three columns and pushed its input down.
- Seen in dark; in light, the exception form only.
- A save unmounts the sheet at once: the caller calls `onClose` itself. For an exit after a save, the caller has to close through the frame.
- The date field is the browser's own. A select's popup opens above the sheet (059).
- The kit's overlay dims and blurs the page behind the sheet, as it does behind a dialog.
