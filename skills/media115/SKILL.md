---
name: media115
description: Manage authorized cloud-drive media in a self-hosted library with media115 CLI, TMDB identification, STRM/NFO synchronization, and Emby or Jellyfin refresh.
---

Use the installed `media115` CLI rather than writing ad hoc cloud API scripts. Check `media115 --help` for the actual available commands. `media115 search --query TITLE --provider 115` queries the user-configured PanSou instance for candidate references to authorized sources; do not install a second search service or fetch protected media from unverified sources.

1. Recognize the requested work using `media115 identify --query 'TITLE'`. Choose a matching TMDB ID and media type from title/year/season evidence; ask only on genuine ambiguity. Derive organization from metadata, not arbitrary folder choices.
2. Use the existing authorized 115 folder or a user-provided authorized copy. List with `media115 list --folder ID`. Do not search or rearrange the entire drive when a work folder is enough.
3. Generate a read-only plan: `media115 plan --folder ID --type tv --tmdb ID > plan.json`. Inspect count, season/episode mapping, and duplicate paths. Resolve ambiguity before any writes. Never infer episode numbers from unrelated digits.
4. If the user authorized moving this source into the library, run `media115 apply --plan plan.json --confirm`. Category roots come from configuration; verify the result. Otherwise skip cloud writes.
5. `media115 sync --plan plan.json --output DIR --base PLAYBACK_URL` writes local STRM/NFO only, refusing conflicting files. Use configured output and playback base; never include tokens in messages or command arguments.
6. `media115 refresh --url MEDIA_SERVER_URL` requests a library refresh, then verify the item appears and playback works. If 302 fails, report the error; don't download full files as a fallback.

The initial implementation covers existing owned folders, not automatic share transfer yet. Do not invent commands or claim those operations completed. Future providers must implement the common drive contract and expose only their actual capabilities. Keep organization plans non-destructive; no source deletes or overwrite unless explicitly authorized and supported.
