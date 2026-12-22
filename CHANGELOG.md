# Changelog

## 0.6.1 — pending

- Installer-managed directory: temporary failures now answer 503. When KyDNS could not apply a signed directory delivery (`POST /api/v1/installer/directory`) because its database failed, it answered 422 as if the delivery had been refused. It now answers 503 with `Retry-After`, so the same delivery can be sent again. A delivery that can never apply (an older or conflicting revision, a person who was not assigned) is still 422, a wrong signature 401. The same goes for a cause on the server's own side: a missing or unreadable setup, directory record or credential. The delivery applies once that is repaired, and the log names a fixed category instead of the raw error.

- Keep SQLite `v1.62.0` with its upstream-required libc `v1.80.1` and memory `v1.12.1`; defer independent updates of those runtime dependencies.

- Prepare application version `0.6.1` (from `0.6.0`) for the compatible dependency refresh. Rebuild or install the updated application; this version bump requires no additional data, account, key or configuration migration.
