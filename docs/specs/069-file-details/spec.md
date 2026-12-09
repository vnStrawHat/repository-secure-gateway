# 069: A file's details in groups; its downloads by day; delete a stored file

Status: Done · Updated: 2026-12-09

## Context

In Browse a picked file showed one list of facts and its recent downloads ([068](../068-browse-component/spec.md)). The list mixed what the file is, where it is kept and how it is used; its downloads were three totals; and a file could be removed only through a client of its format, or not at all from a proxy's cache.

## Goals / Non-goals

Goals: a file's details in groups, each a cell: its downloads by day, what it is, where it is kept and where it came from; download, copy the address and delete from the details.

Non-goals: checksums other than the stored SHA-256 (a blob is not read to answer a request for details), and so no cell of their own; the ETag the gateway itself answers with (it is the SHA-256 in quotes); the address a single file has upstream (it follows each format's own layout; the repository's upstream is shown); how long a proxy keeps a file before it asks the upstream again (the repository's setting, in its own details); deleting one file of a hosted repository whose format keeps an index (Maven, npm, PyPI, Helm, apk, apt, yum) or of a Docker repository: there one file is not a unit, a version or an image is.

## Design

| # | Decision | Why |
|---|---|---|
| 1 | A picked file's column is four cells in this order: "Trends", "File info", "Storage and origin", "Recent downloads" | Use first, then what it is, then where it lives |
| 2 | "Trends" is a line of the downloads of each of the last 30 days, the first day and "today" under it, in the browser's time zone like the stamps of "Recent downloads"; days without a download are zero. Under it, the totals: 7 days, 30 days, all time, and the last download. A day shows its date and count on hover; the plot says its whole to a screen reader and the totals are its text view. The line is drawn with the page's own elements, as the bars of [068](../068-browse-component/spec.md) are, in the accent's ink ([067](../067-kit-sync-2/spec.md)) | The log holds each download; thirty points show a rhythm the three totals hide |
| 3 | "File info": the coordinate (the package and the version, joined as the format writes them: `group:artifact:version`, `name:tag`, else `name@version`; a raw file has its name alone), the path, the size, the content type, and the SHA-256 with a copy button: the one digest stored. Its head holds, at the right, "Download", "Copy URL" and "Delete" | |
| 4 | "Download" and "Copy URL" use the file's address in the repository being browsed, `/repo/<repository><path>`: a group serves a member's file at the same path. A Docker manifest has no such address and has neither. "Download" is a link with `download`, so the browser saves the file and never renders it in the app's origin; it is a download like any other: checked by the policy and counted | One address for people and clients |
| 5 | "Storage and origin": the repository that holds the file (a group's member) and its type, when the file was stored there; the blob store, when its content was first written to that store ("Blob created") and when the same content was last written there again ("Blob updated": a blob is addressed by its content and never changes, and another file or repository with the same bytes shares it; a move to another blob store writes it there, so after one "Blob created" is the move's time); for a proxy, the repository's upstream address, when the file was last verified there, and the upstream's ETag and Last-Modified it was stored with. The upstream comes from the repository's own detail, which the viewer may already read; a member the viewer may not read shows none | Where the bytes are and where they came from |
| 6 | `DELETE /api/v1/repositories/{name}/files?path=` deletes one stored file from a proxy's cache (any format but Docker) or from a hosted raw repository. It needs the repository permission `delete` on that path, as a format's own delete does, and writes the audit action `content.delete`. A group, the other repositories and an offline one answer 409; an unknown path 404; no sign-in 401, and a repository the caller cannot see 404. A version left without a file is removed with it; the blob is left to blob-gc. From a proxy this is an eviction: the gateway fetches the file again when it is next asked for, if the policy still allows it; it is then a new stored file, and its downloads here count from that moment | A cached file is safe to drop; a raw file is its own unit; elsewhere a lone file missing from a version or an index is a state no client can produce |
| 7 | `GET .../node` for a file adds `blob_created` and `blob_touched`, `daily` (30 counts, oldest first, by the `offset` asked for: minutes east of UTC, one offset for all the days), `last_verified`, `upstream_etag` and `upstream_modified` for a proxy's file, and `can_delete`: whether this caller may delete it by 6 | The details say what the button may do, as `can_edit` does for a repository |
| 8 | "Delete" shows only with `can_delete`. It asks first, naming the file and what follows (an eviction, or a removal for good). After it, the tree and the column reload and the selection moves to the nearest level above the file that still holds something: its version, its package, its namespace, else the repository | Nothing shown stays stale |

Files: `internal/repository/browse/node.go`; `internal/api/search.go`, `files.go`, `files_test.go`, `api.go`, `openapi.json`; `web/src/features/browse/FileCells.tsx`, `NodePane.tsx`, `ComponentTabs.tsx`, `BrowsePage.tsx`; `web/src/components/DayLine.tsx`; `web/src/api/endpoints.ts`, `types.ts`.

## Tasks

- [x] Spec
- [x] `/node`: the days, the cache facts, `can_delete`
- [x] The delete route, its tests
- [x] The four cells; the line; the three buttons
- [x] Docs: 022, 068, README index
- [x] Verification below

## Verification

- `go build ./... && go test ./internal/api/ ./web/`; `cd web && bun run typecheck && bun test src && bun run build`.
- Delete over the API (`TestDeleteFile`): without the permission 403; a content scope respected; an unknown path 404; a group, a hosted Maven repository and an offline repository 409; no sign-in 401; no path 422; a proxy's file and a raw file gone with their versions; an audit entry each time.
- On the embedded build at 1440, 1280, 1024 and 400: the four cells; the line against the list of recent downloads; the buttons in the head; a proxy's upstream.
- Delete in the UI on a file put there for the test, in a hosted raw repository and in a proxy; the proxy's file fetched again.

## Handoff

- The four cells show for a file in the Files tab, in both themes. In a 1440px window the column is 511px; at 1280, 351px, where the head's three buttons take 213px and the title is whole, and the path, the SHA-256 and the upstream's validators wrap inside their rows; at 1024 and 400 the cells stack under the files.
- The line: three downloads today read 3 at the right end, the tooltip "2026-12-09", "3 downloads"; a file downloaded on one day a week ago is one peak there, and its three downloads are the three rows of "Recent downloads".
- A file of a proxy seen through a group: its address is the group's (it answers 200 to the signed-in browser), "Repository" names the member and "proxy", and the upstream, the last verification, the upstream's ETag and Last-Modified show. Its blob was created with the file and updated a week later, at the minute of the last verification: the proxy stored the same bytes again.
- Delete in the UI: a raw file's delete moved the selection to its namespace (its version and package went with it) and the tree reloaded; a proxy's eviction left its repository empty, and the next request for the file stored it again, its totals back at 1. A hosted Maven file has no "Delete". Both deletes wrote `content.delete` with the signed-in user.
- The days use the browser's offset of now for all thirty days: across a clock change a download in the hour around midnight counts on the neighbouring day.
- Not seen: a file of no package; a file never downloaded (a flat line at 0); "Download" pressed (the browser's own save); a download of a version the policy blocks (the address answers 403; the browser reports a failed download); the clipboard after "Copy URL"; a viewer who may not read the member (no upstream) or the download history (an empty "Recent downloads"); a file with downloads on several days.
