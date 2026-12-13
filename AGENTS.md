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

- Run a DOX pass for every meaningful change.
- Update nearest owning AGENTS.md when behavior, responsibilities, or verification changes.
- Keep Child DOX Index entries current and delete stale rules.

## User Preferences

- Web themes default to the Busnes.app cream/light and charcoal/dark palettes with orange accents, following the OS until a browser-local choice is saved. Preserve existing named themes and saved choices.

- Best-effort 90-second keyword refresh policy (foreground cadence; background catch-up on resume).
- DOX hierarchy scope is app-only.

## Shared browser UI

- Theme pickers use the Ky catalog from ky-ui 0.21.1. Keystone and Damson replace Ocean and Ky. Retired preferences fall back to the system setting.
- `internal/web/static/ky-ui/` is generated from Busnes-app/ky-ui, pinned by `VERSION` file hashes. Change shared colors, navigation states and storage helpers upstream, then run its consumer sync with an explicit worktree map; do not hand-edit vendored files.
- Settings is one page of tabs, each its own URL: `/settings/{account,appearance,server,views,tokens,sso,backups}` (`settingsTabs` in `internal/web/settings.go`), the personal Account and Appearance first. It is a page head, then ky-ui `.ky-settings-tabs` (layout block `subnav`), then the open section. `GET /settings` and the old `GET /appearance` answer 301 to `/settings/account` and `/settings/appearance`; an unknown tab is 404. Forms keep their `/settings/...` actions; `tabFor` maps a post to its tab, so a redirect or a re-rendered error lands where it was sent. Account shows the administrator, the password change form (current password checked; `Store.ChangeAdminPassword` ends every session and deletes unbound tokens in one transaction; the browser is signed in again) with the reset command for a lost one, and the linked SSO identity (link/unlink; unlinking or a new issuer/client ends its sessions); the provider form stays on Single sign-on. Creating a token, raising an agent token's access (read to write, or the query log on; lowering needs nothing), saving the SSO provider, and pinning a recovery key or pairing KyRecovery (Backups) in the browser need a step-up (`stepUp`): the current password or an SSO login with `auth_time` under five minutes (`POST /settings/tokens/stepup` sends `max_age=0`; `back=sso` or `back=backups` returns to that tab (`stepUpPages`); those forms show the password field only when the admin has one). Tokens, the SSO provider and the linked identity are node-local, so the replica write gates exempt their routes (`writeExempt`/`exempt`, `webWriteExempt`) and the replica Settings says they apply to this node only. Verify with `go test ./internal/web -run 'StepUp|TokenCreate|TokenAccess|ChangePassword|SSOUnlink|SSOSettings|Replica'`. KyDNS has no app passwords or devices, so it has no Phones & apps tab; API tokens are server credentials and stay a server tab. Verify with `go test ./internal/web -run SettingsTabs`.
- `/settings/appearance` (session only) is the theme picker. `static/theme.js` is a classic `<head>` script after the generated `ky-ui/themes-browser.js` (`window.kyThemes`), so the saved choice applies before first paint; after `DOMContentLoaded` it builds KyCalendar's reference picker with DOM calls: one card per ky-ui pair with Match system / Light / Dark in one native radio group (the selected segment shows a check), and the same choices as a grouped select on sign-in and setup. `kydns-theme` stores a pair ID (follows the OS) or a half ID; Busnes Match system removes the key; older saved names and aliases resolve unchanged, removed palettes fall back to system. It sets `data-scheme` on `<html>`, which inverts the `.app-mark` tile on dark palettes. `app.css` aliases local colours to the shared tokens and named palettes override them inline. Verify with `go test ./internal/web -run Theme` and `browser/dashboard.spec.mjs`.
- The app frame is ky-ui's shell markup as written (`.ky-app`, `.ky-sidebar`, `.ky-brand`, `.ky-nav`, `.ky-sidebar-foot`, `.ky-content`, `.ky-mobile-head`, `.ky-content-foot`). KyDNS is an admin console: Settings is the last navigation item (current on every tab) and there is no Settings icon button in the footer or phone header; Account and Appearance are Settings tabs, not navigation items; `app.css` keeps no local frame, brand or navigation rules (the marketing `styles.css` owns `.nav-links`). The mark is monochrome (cream glyph on the dark tile). At 720px and below the sidebar is ky-ui's phone header; `static/nav.js` scrolls only the tab row to keep the current page in view, also after the web font loads. Tables and forms switch to one column at 860px. Dashboard charts draw in CSS pixels: `charts.js` sets the viewBox width to the rendered width and keeps the template height, so axis text stays 12px. The queries chart opens on the last 24 hours (`history_day` in `/stats.json`: 144 ten-minute slots, outcomes only, zero counts omitted) as stacked bars with a labelled time axis and unit, merges bars on phones, and switches to the last hour by button; its "Show as table" view is the text alternative. State badges use ky-ui `.ky-status` (word plus dot); `.badge` is only for names and tags. Rate/latency windows with no samples replace the axis with an empty-state panel (title, one-line reason) and an accessible description; real 0%/0ms samples remain plotted and clear the empty description on refresh.
- App sections are flat. Services, Records and Blacklist sources retain native table headers and expose labelled two-column rows below 860px; optional service routing edits use native `details` with the existing POST form. Every page opens with the shared `ky-page-head` (title, one-sentence lede from the page's `lede` block, optional `action` block). Records, Services and Blacklists each have one primary page-head button with a leading "+" (`plus` template) that opens a native `<dialog>` add form; a rejected add re-renders it open (`data-open`, reopened by `nav.js`) with the typed values (`Form`) and the error (`AddError`) inside. There are no inline add forms behind text links. Records has a client-side filter (`input[data-filter]` in `nav.js`). Checkbox/help rows share the input column, routing disclosures use a chevron, and Dashboard shows four tiles (Queries, Blocked %, Cache hit rate, Avg response; `BlockedRate` rounds down like `CacheHitRate` and `live.js` mirrors it) and one muted `dl.facts` line (Uptime, Last query, Upstreams); NXDOMAIN, SERVFAIL, refusals and cached names each join it only while non-zero (`data-nonzero`, toggled by `live.js`). The chart legend carries the local/forwarded/blocked split. Per-row destructive and secondary actions (Records, Services, Blacklist lists and rules, Views, API tokens, Replicas) live in a ⋯ row menu (`details.row-menu`); `nav.js` places the open list `position: fixed` beside its trigger (upward near the window bottom) so a card scrolling a wide table cannot clip it, and closes it on Escape, an outside click, scroll or resize. A row with one non-destructive action (Promote to service, Reserve, Rename) keeps it inline as a compact 28px outline button; Discovered leases use Records' 40px rows with mono address and MAC. Services and Records share metadata sizing; phone labels sit above paired values and the menu shares the name row. Records shows the type as plain monospace text, pairs Type/View above a full-width Value on phones and keeps precedence help inside the add dialog. Blacklist on/off states use text, with built-in metadata and amber loading/error badges retained. Filtering owns its on/off action; Refresh all lists stays a CSRF-protected POST beside the Lists heading as a quiet button. Blacklist name, description and source URL share one readable column; escaped URL segments prefer slash breaks and retain emergency long-token wrapping. Phone grid rows reserve only intrinsic height for navigation, including short empty pages. Server settings retain native fieldset/replica disabling, use plain group dividers and an explicitly associated Save button at the top. `browser/dashboard.spec.mjs` verifies shipped-size containment, keyboard disclosure and real routing persistence.
- The sign-in, setup and read-only screens use ky-ui's `ky-auth` card; the sidebar ends in the shared `ky-user` block (name over role, then `.ky-user-actions` holding only the icon-only Sign out `.ky-icon-button`, `aria-label` and `title` "Sign out", from the `signout-form` template; the phone header repeats it in `.ky-mobile-actions`) and the `© year · MIT License` line, which opens the `ky-about` dialog (version pill without the `git describe` `-g<sha>`, which `kydns version` keeps; licence text embedded from `static/mit.txt`) through `commandfor`/`command`, with a `nav.js` fallback for browsers without invoker commands. `render` passes `License` to every full page.
- Products own layout, routes and saved choice keys; the catalog and palette values come only from ky-ui. Busnes aliases consume shared tokens; mark primary navigation with `ky-nav-item` while preserving current-page semantics.
- Pages are sent with `Cache-Control: no-cache` (`execute` in `internal/web/render.go`; a stricter header set earlier stays). The vendored `update.js` is not loaded: the templates name no hashed assets for it to compare.
- Verify vendored files with `node internal/web/static/ky-ui/check-vendor.mjs` from this document's directory. Builds/CI run that check.

## Child DOX Index

- `docs/AGENTS.md` — mdBook manual, chapter ownership and documentation checks.

Keep these aligned:

- `browser/AGENTS.md` — real-server Chromium regressions for dashboard, refresh,
  Appearance and record forms; CI and tag releases run them before publishing.
- `README.md` — product scope and user-facing capabilities.
- `DESIGN.md` — architecture. Replication ships (`internal/replica`).
- `LOGGING.md` — logging and privacy requirements.
- `SECURITY.md` — security policy and trust boundaries.
- `CONTRIBUTING.md` — contribution and verification workflow.
- `docs/STRONG-CRYPTO.md`, `docker-compose.strong-crypto.yml` — supported process/edge key policy and data-preserving migration; `scripts/check-strong-crypto-compose.py` verifies overlay preservation.
- `Dockerfile`, `.dockerignore` — the ignore file is an allowlist; a new `COPY` needs a `!` line. `scripts/check-docker-context.sh` (CI `docker` job) fails if a planted `.env`, key, certificate or `secrets/` file reaches the build context.
- `Makefile`, `scripts/build-rpi-image.sh` — release artifacts, including the
  Raspberry Pi OS Lite arm64 SD-image builder.
- `.github/workflows/release.yml`, `.github/workflows/dependency-release.yml` —
  tag releases `vX.Y.Z` and the daily Dependabot releases `vX.Y.Z.N`; the tag is
  the only version source. Described in `CONTRIBUTING.md` "Releases".
- `docs/superpowers/specs/2026-08-11-kydns-v1-design.md` — approved v1 design.
  Single-node with per-subnet views; replication deferred to a later spec.
- `docs/superpowers/specs/2026-08-12-kydns-blacklists.md` — approved DNS
  blackhole filtering design.
- `docs/superpowers/specs/2026-08-13-kydns-settings-in-the-ui-design.md` —
  approved design for settings in the database: what stays in the config file,
  what moves, what applies live, and the `allow_query` guardrail.
- `docs/superpowers/plans/2026-08-13-kydns-settings-in-the-ui.md` — the
  implementation plan for that spec.
- `docs/superpowers/plans/2026-09-04-kydns-kyrecovery-deposit.md` — implementation
  plan for adopting `ky-primitives` and adding sealed KyRecovery pairing,
  capsule export, scheduled deposits, drills, and restore.
- `docs/superpowers/plans/2026-09-04-kydns-backup-to-suite-spec.md` — follow-on plan
  bringing that integration to the suite spec on `ky-primitives/recoveryclient`: local
  copies, admin schedule, pin by hand, unpair, restore runbook. Phase B is on
  ky-primitives v0.5.0.
- `docs/superpowers/specs/2026-10-20-kydns-mcp-agent-access-design.md` — MCP
  endpoint for AI agents: agent token scopes, the query-log grant, the in-memory
  query ring, bounded pause.
- `docs/superpowers/specs/2026-11-15-rdnss-design.md` — IPv6 DNS advertisement
  (RDNSS/DNSSL router advertisements): threat model, packet, timing, routes.
- `docs/RESTORE.md` — restore runbook; `scripts/restore-drill.sh` proves Step 1.
- `docs/superpowers/plans/2026-09-05-kydns-recoveryclient-v051.md` — v0.5.1
  drill migration, existing-pairing compatibility, and separate fixture/live proof.

Code, one concern per package:

- `cmd/kydns` — command dispatch. `serve`, `admin`, and the API-backed verbs. Restore
  checks the unverified manifest for service `KyDNS` before reading shares; authenticated
  extraction then proves that same service binding.
- `internal/app` — process wiring: config, store, servers, background loops. It wires
  the local store check into the public instance `/healthz` endpoint. The scheduled
  backup loop is quiet only for unconfigured backups; a pinned key whose file is missing is
  audited and logged as a failed backup run.
- `internal/config` — the YAML config and its defaults. The file owns three
  keys (`data_dir`, `dns.listen`, `admin.listen`); every other key it carries
  is a first-run seed for the database. `internal/config/example_test.go`
  asserts `kydns.example.yaml` against the defaults and against that split, so
  a key the file no longer controls cannot be documented as if it did.
- `internal/settings` — the settings snapshot the runtime reads, and the single
  path by which it changes: validate, persist, rebuild, apply, all or nothing.
- `internal/store` — SQLite schema and migrations, the single write chokepoint.
  `ResetAdmin` atomically revokes all API tokens and browser sessions, unlinks local
  SSO, and disables unmanaged SSO; installer-managed SSO remains unchanged.
  Sessions bind to the monotonic recovery generation captured before authentication,
  so an in-flight login using old credentials cannot survive recovery. Token issuance
  carries that generation from browser/API authentication and checks it in the insert
  transaction; a pre-recovery request cannot mint a surviving replacement token.
  Verify with `go test ./internal/store ./internal/app -run Reset`.
  `sso_settings` seeds an empty issuer, and the settings form refuses to enable
  SSO without one. Verify with `go test ./internal/web -run EnableNeedsIssuer`.
  The last migration slot is an empty placeholder for a retired one-off cleanup;
  keep it, since `user_version` counts slots.
  `PingContext` checks the local database for instance health.
  `SnapshotTo` delegates to `recoveryclient.SQLiteSnapshot`, which binds the
  `VACUUM INTO` destination path rather than interpolating it.
  `OpenSnapshot` verifies and opens restored artifacts read-only without migrations.
  Connection pragmas live in the DSN so every pooled connection gets them.
  `Open` creates the database 0600 (SQLite copies that to `-wal`/`-shm`).
  A permission error there names the uid and the `chown` that fixes it. Verify
  with `go test ./internal/store -run OwnershipFix` as a non-root user.
  `ReplicationSnapshot` reads the replicated config in one transaction;
  `ApplySnapshot` runs its check on the merged row before writing anything.
- `internal/registry`, `internal/zone` — services, records, views, validation,
  and the immutable zone snapshot the DNS server reads. `ValidateDocument` is
  the store-free whole-registry check import and replica apply share; the
  name/alias collision and CNAME-conflict checks run only on import
  (`ReplaceAllIn`), so a replica still follows a primary holding legacy rows.
- `internal/backup` — the KyDNS adapter over `ky-primitives/recoveryclient`: what a
  capsule carries, the drill checks, and the `Service` the routes, scheduler and CLI
  share. Pairing, pinning, delivery and schedule live in the library.
- `internal/replica` — linked-node pairing accepts only literal IP:port peer
  addresses and authenticates self-signed peers by Ed25519 key fingerprint.
  `node_key` (raw 32-byte seed) loads through `keyfile`, so a non-0600 key is
  refused. A replica validates a pulled snapshot (settings and registry) before
  committing it. A peer's `Address` is the host it paired from, for display
  only; the primary never dials a replica. Replica TLS pins TLS 1.3 and
  `X25519MLKEM768` via `ky-primitives/pqtls.HybridOnly` (no classical
  downgrade); `scripts/check-pqc-tls.sh` guards against direct
  `CurvePreferences` or `tlsmlkem` overrides and runs hybrid handshake proofs
  under default and `GODEBUG=fips140=on` modes.
- `internal/dnsserver` — ACL, authoritative answers, cache, forwarding, and the
  in-memory query ring (`QueryLog`) that fills only under `log_queries`, holds
  clients only under `log_client_ip`, and empties when either turns off.
- `internal/dnssec` — local DNSSEC validation ("Validate DNSSEC locally",
  `dnssec_validate`, node-local). `Forwarder` asks upstreams with DO=1, CD=1 and
  runs `Validator.Check` before caching. Check trims a Secure answer to the
  RRsets that verified (authority proofs included) and caps its TTLs by Original
  TTL and signature expiry. ANY is never forwarded while validating (RFC 8482
  HINFO answer); an RRSIG answer keeps only the qname's RRSIGs, AD=0; NXDOMAIN
  with data at the chain's end is bogus. The
  verdict rides in the cached AD bit,
  a bogus answer becomes SERVFAIL with an RFC 8914 EDE, and the server sets AD
  only for DO/AD clients and strips RRSIG/NSEC/NSEC3 for non-DO ones. Root
  anchors are embedded and checked against `testdata/root-anchors.xml`; Ed448
  goes through circl over miekg's own signed data. `Clock` skips signature
  dates only (build floor, adjtimex). Never write crypto here, keep the
  signature budgets, and test on `dnssectest` hierarchies (no network). Verify
  with `go test ./internal/dnssec ./internal/dnsserver ./internal/web -run 'DNSSEC|Validat|Verdict|Tamper|Clock|Secure'`.
  Design: `docs/superpowers/specs/2026-11-15-dnssec-validation-design.md`.
- `internal/upstream` — DoT, DoH, and opt-in plain-UDP upstreams. Outbound
  DoT/DoH TLS keeps Go's default `X25519MLKEM768` preference, verified by
  `TestOutboundTLSNegotiatesHybrid`.
- `internal/policy` — blacklist normalization, list parsing, fetch, refresh,
  and decision (deny/allow/list) for the DNS pipeline. `Explain` names every
  matching source; a pause is an in-memory deadline (at most `MaxPause`) that
  `Decide` compares on every query, so it resumes with no timer.
- `internal/discovery`, `internal/health` — DHCP leases and check probes.
  Runtime state only; never persisted unless an operator promotes it.
- `internal/rdnss` — the optional IPv6 DNS advertisement: router advertisements
  with router lifetime 0 carrying only RDNSS and DNSSL (RFC 8106), on one
  interface, from a raw ICMPv6 socket (`CAP_NET_RAW`, granted by the packaged
  unit). It never sends prefix information. The address is configured or a
  stable ULA/global read with its kernel flags from `/proc/net/if_inet6`;
  temporary, deprecated, tentative and link-local addresses are refused.
  `internal/app/rdnss.go` runs it like DHCP: node-local `rdnss_*` settings, never
  on a replica, refused when `dns.listen` does not answer on the address.
  `TestAdvertBytes` pins the packet; `TestNetnsAdvertisement` sends a real one
  over a veth pair in a user namespace (CI runs it with namespaces allowed).
  Verify with `go test ./internal/rdnss ./internal/app ./internal/web ./internal/adminapi -run 'RDNSS|Advert|Netns|ListensOn|ACLWarning|Choose|Solicit'`.
- `internal/dhcpd` — the optional built-in DHCPv4 server. It implements
  `discovery/dhcp.Source`, so its leases reach DNS by the lease-file path.
  Node-local: its settings never replicate, and a replica never serves it.
  Its leases are the one discovery result that is persisted, so a restart
  cannot re-issue an address that is still in use.
- `internal/adminapi`, `internal/web`, `internal/auth` — JSON API, server-side
  rendered UI, sessions, password hashing, and verified OIDC login.
  The Services page owns names, addresses, aliases and routing; health-check
  configuration and status remain available through the CLI/API.
  `POST /auth/sso/backchannel-logout` is the anonymous OpenID Connect Back-Channel
  Logout receiver: the provider-signed `logout_token` is its authority, and it is not
  rate limited (a KyIdentity restore sends a burst; a refusal spends a retry), so
  `auth.LogoutVerifier` discovers once per (issuer, client ID), keeps the key set, and
  retries a failed discovery after 30s; never build a verifier per request. Sessions
  record the login's issuer, subject, ID-token `sid` and ID-token `iat`; a logout ends
  the issuer's `sid`, or the subject's logins issued before the second after its `iat`,
  and fences that `sid` or (issuer, subject) cutoff for ten minutes so an in-flight
  callback answers 401, all under the session store's one lock. The subject fence is
  keyed by subject, so it covers a subject with no session yet, and never moves back. Verify with `go test ./internal/auth ./internal/web -run 'Logout'`.
  `render` fills the chrome every screen shares: replica read-only state and
  the open-resolver banner (`PublicRanges`), so no page opts in by hand.
  `internal/adminapi/mcp.go` serves `/mcp` for AI agents on the admin listener
  only. Agent tokens are `tokens` rows with an MCP `scope` and a separate
  `query_log` grant; they never authenticate `/api/v1`, admin tokens never
  authenticate `/mcp`, and an agent token idle 90 days is revoked. Every tool is
  in `TestMCPAccessMatrix`. Verify with `go test ./internal/adminapi -run 'MCP|Agent'`.
- `internal/web/origin.go` — browser-origin gate in `TransportGate`: Host must be
  `localhost`, an IP or in `KYDNS_ADMIN_HOSTNAMES` (DNS rebinding); cross-origin
  state changes and preflights are refused; no route ever sends CORS headers.
  Verify with `go test ./internal/web -run 'MCPRefuses|NoCORS|Forged|HostHeader|TokenScreen'`.
- `internal/agentskill` — the embedded `SKILL.md` served at
  `/agent/skills/kydns/SKILL.md`; see its `AGENTS.md`. The admin API
  serves public `ky.health/1` JSON on `/healthz` and `/api/v1/healthz` from one
  five-second cache. A failed local database check returns 503 with safe status
  codes; service discovery health remains on the authenticated `/api/v1/health`.
- `internal/cli` — the API client behind the non-`serve` commands. It refuses
  plain `http://` to a non-loopback `KYDNS_URL`, since the token is a bearer.

The build must stay cgo-free: the image is distroless, so the pure-Go SQLite
driver is not optional.
- KyRecovery owns the authoritative pairing and deposit contract in
  `kyrecovery-server/zero_code_pairing_handoff_spec.md`. KyDNS implements the product
  client and keeps pairing settings, audit events, keys, and receipts node-local.

## Installer boundary

- `docs/INSTALLER_SETUP.md` owns the container-local `apply-setup` contract; dispatch lives in `cmd/kydns`, private live IPC in `internal/app` and `internal/web`, atomic owned configuration and directory fences in `internal/store`.
- Managed SSO grants exact verified issuer/subject administrators without adopting the local recovery account. KyDNS is administrator-only; everyday identities are refused. Missing local accounts receive an empty disabled password slot, never a generated password.
- Check and matching resume never migrate, generate keys, audit, claim pairing codes or reactivate revoked authority. Existing DNS data, local recovery passwords and unbound legacy tokens stay intact.
- Signed installer directory events require durable SCIM revisions and the `kydns.admin` app role. Revocation removes sessions' authority and deletes issuer/subject-bound API tokens and descendants; their authority is checked per request. Sessions are fenced by the directory state's `RevokedAt` revision; only `Store.SSOClient` (the OIDC exchange) reads a managed client secret, while rendered views use `SSOSettings`.
- Managed SSO cannot replace native configuration or link its identities to the independent recovery account. Backup collection includes every protected managed credential and its original destination map; only local recovery authority (password session or unbound token) enrolls the first recovery key, on both pin and pair paths.
- `KYDNS_TRUSTED_PROXIES` supplies explicit trusted peers and refuses `/0`; public `/api/v1/installer/network`, rate keys, callback scheme and secure cookies share that trust.
- Verify `go test -race ./internal/store ./internal/registry ./internal/adminapi ./internal/web ./internal/auth ./internal/config ./internal/app ./internal/backup ./cmd/kydns` and `go vet` for those packages. New shared setup code uses the isolated development Go workspace until its release is published.

## Browser verification

- CI and tag releases give dependency installation its own 20-minute budget, followed by the browser suite’s separate 10-minute limit. Keep install/audit/browser execution as required steps; a download delay must not consume the test budget.

## Backup verification

- CI's `test` job and the tag-release job run `scripts/restore-drill.sh` and `scripts/backup-live-proof.sh` before publishing. They require Go, curl and sqlite3, use disposable data and recovery keys, and do not contact KyRecovery.
- The live proof defaults to loopback DNS port 15353/admin port 18053; use `KYDNS_LIVE_DNS` and `KYDNS_LIVE_ADMIN` for unused ports on shared machines. Never point `KYDNS_LIVE_DIR` at existing data: the script deletes its owned fixture.

## Operator documentation

`INSTALL.md` is the root-owned standalone entry point. When installation prerequisites, bootstrap, persistence or verification change, update it together with `README.md` and the linked operator guides.


## README and topic guides

Keep `README.md` as the concise product overview and navigation. Detailed procedures live in `docs/AI-AGENTS.md`, `docs/BACKUPS.md`, `docs/FEATURES.md`, `docs/CONFIGURATION.md`, `docs/REPLICATION.md`, `docs/PACKAGES.md`, `docs/RASPBERRY-PI.md`, `docs/RUNNING.md`, `docs/SECURITY-MODEL.md`, `docs/VERIFYING-RELEASES.md`. `docs/ASSURANCE-CASE.md` is the security argument; keep it aligned with `SECURITY.md`. Update the owning topic guide and preserve README links when a procedure changes. Commands in these guides run from the repository root.

## Strong-key configuration

- `docs/STRONG-CRYPTO.md` owns the supported `GODEBUG=fips140=on` process/edge profile and migration; the optional Compose overlay adds only that setting. Preserve node/backup keys, database, recovery pin and credential paths.
- OIDC keeps coreos/go-oidc signature/claim checks. Its private JWKS transport matches the verifier's envelope/member parsing and refuses every RSA modulus below 2048 bits, bounded malformed inputs and redirects. `TestOIDCSigningKeyFloor` covers real signatures and case-variant members in both process modes. Configured-mode discovery/exchange requires direct HTTPS metadata endpoints and returns an explicit login failure. Preserve injected trust roots/timeouts.
- `internal/upstream/strong_crypto_test.go` runs the TLS peer in a separate ordinary-mode process so the selected client's key policy is what is tested. Keep strong acceptance and weak-leaf/trusted-root refusal evidence for both DoT and DoH.
- Run full ordinary and `GODEBUG=fips140=on` race suites; `python3 scripts/check-strong-crypto-compose.py` proves overlay preservation. Docker CI reuses its data volume to verify DNS after enabling the profile; review the selected profile's integration tests and local-data/restore checks before rollout. Health certificate opt-out is outside the profile; pinned Ed25519 replication and durable recovery remain supported.

## Application version

- `cmd/kydns/main.go` holds the source release line; packaged builds override `main.version` with the exact tag or source revision. Keep CLI and web version reporting on that same variable.

## Release notes

- `CHANGELOG.md` owns pending application release notes and upgrade impact. A version bump alone does not publish a release.
