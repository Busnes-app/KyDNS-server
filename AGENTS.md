# KyDNS Server

KyDNS is a Homelab DNS server with easy domain name assignments and blackhole filtering.

Please see `internal/web/static/` (`styles.css`, `fonts/`) for look and feel.

# Ponytail, lazy senior dev mode

Use the smallest correct change.

1. Reuse what already exists.
2. Prefer stdlib and native platform APIs.
3. Add dependencies only when they remove meaningful code.
4. Fix shared root causes, not one caller.
5. If a shortcut has a limit, mark it with `ponytail:` and name the upgrade path.

Non-trivial logic must include one runnable check (unit test or minimal self-check).

# DOX framework

## Core Contract

- AGENTS.md files are binding contracts for their subtree.
- Read from root to nearest AGENTS.md before editing.
- The nearest AGENTS.md controls local details; parent docs keep global rules.

## Update After Editing

- Keep this root file under 16 KB; put new detail in the child doc that owns it.

- Run a DOX pass for every meaningful change.
- Update nearest owning AGENTS.md when behavior, responsibilities, or verification changes.
- Keep Child DOX Index entries current and delete stale rules.

## User Preferences

- Web themes default to the Busnes.app cream/light and charcoal/dark palettes with orange accents, following the OS until a browser-local choice is saved. Preserve existing named themes and saved choices.

- Best-effort 90-second keyword refresh policy (foreground cadence; background catch-up on resume).
- DOX hierarchy scope is app-only.


## Child DOX Index

- `docs/agents/kydns-server.md#shared-browser-ui` — covers Shared browser UI; read before editing the related project area.
- `docs/agents/kydns-server.md#child-dox-index` — covers Child DOX Index; read before editing the related project area.
- `docs/agents/kydns-server.md#installer-boundary` — covers Installer boundary; read before editing the related project area.
- `docs/agents/kydns-server.md#browser-verification` — covers Browser verification; read before editing the related project area.
- `docs/agents/kydns-server.md#backup-verification` — covers Backup verification; read before editing the related project area.
- `docs/agents/kydns-server.md#operator-documentation` — covers Operator documentation; read before editing the related project area.
- `docs/agents/kydns-server.md#readme-and-topic-guides` — covers README and topic guides; read before editing the related project area.
- `docs/agents/kydns-server.md#strong-key-configuration` — covers Strong-key configuration; read before editing the related project area.
- `docs/agents/kydns-server.md#application-version` — covers Application version; read before editing the related project area.
- `docs/agents/kydns-server.md#release-notes` — covers Release notes; read before editing the related project area.
- `docs/AGENTS.md`, `browser/AGENTS.md`, `internal/agentskill/AGENTS.md`, `internal/backup/AGENTS.md` — owned documentation, browser, agent-skill and backup areas.

## Verification

Run checks for the changed package; detailed commands are in `docs/agents/kydns-server.md`.
