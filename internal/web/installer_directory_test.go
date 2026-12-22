package web

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Busnes-app/ky-primitives/syncauth"
	"github.com/Busnes-app/kydns-server/internal/store"
)

// failDirectoryWrites makes every directory update fail in the database: when it is read ("read"),
// inside its transaction ("write"), or only when that commits ("commit", a deferred foreign key).
// It returns the repair.
func failDirectoryWrites(t *testing.T, path, when string) (repair func()) {
	t.Helper()
	conn, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	exec := func(statements ...string) {
		t.Helper()
		for _, q := range statements {
			if _, err := conn.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	}
	undo := []string{`DROP TRIGGER directory_down`}
	switch when {
	case "read":
		exec(`ALTER TABLE local_settings RENAME TO directory_down`)
		undo = []string{`ALTER TABLE directory_down RENAME TO local_settings`}
	case "write":
		exec(`CREATE TRIGGER directory_down BEFORE INSERT ON audit_events BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)
	case "commit":
		exec(`CREATE TABLE directory_orphans (key TEXT REFERENCES local_settings(key) DEFERRABLE INITIALLY DEFERRED)`,
			`CREATE TRIGGER directory_down AFTER INSERT ON audit_events BEGIN INSERT INTO directory_orphans VALUES ('nobody'); END`)
		undo = append(undo, `DROP TABLE directory_orphans`)
	}
	return func() {
		t.Helper()
		exec(undo...)
		_ = conn.Close()
	}
}

// A directory delivery the database could not apply is 503 with Retry-After and changes nothing, and
// the same delivery applies once the database works. One that can never apply (an older revision, a
// person who was not assigned) is 422, and a wrong signature 401.
func TestInstallerDirectoryAnswersTemporaryFailuresWith503(t *testing.T) {
	for _, when := range []string{"read", "write", "commit"} {
		t.Run(when, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "directory.db")
			st, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			h, _ := newWeb(t, func(o *Options) { o.Store = st })
			const issuer = "https://identity.example"
			b := webInstallerBundle(t, issuer)
			if _, err := st.ApplyInstaller(ctx, b, false); err != nil {
				t.Fatal(err)
			}
			allowed := func() bool {
				t.Helper()
				_, ok, err := st.InstallerAdministrator(issuer, "owner")
				if err != nil {
					t.Fatal(err)
				}
				return ok
			}
			deliver := func(secret, subject, revision string) *httptest.ResponseRecorder {
				t.Helper()
				body := `{"id":"` + subject + `","active":false,"meta":{"version":"W/\"` + revision + `\""}}`
				headers, err := syncauth.Sign([]byte(secret), time.Now(), "user.updated", "delivery-"+subject+revision, []byte(body))
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(http.MethodPost, PathInstallerDirectory, strings.NewReader(body))
				headers.Apply(r)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			const credential = "fixture-directory-secret-at-least-16"
			var logs bytes.Buffer
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })
			repair := failDirectoryWrites(t, path, when)
			w := deliver(credential, "owner", "5")
			if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
				t.Errorf("a removal while the database fails: %d %s, Retry-After %q", w.Code, w.Body, w.Header().Get("Retry-After"))
			}
			if got, want := logs.String(), map[bool]string{true: "setup unreadable", false: "store failed"}[when == "read"]; !strings.Contains(got, "delivery not applied: "+want+"\n") {
				t.Errorf("logged %q, want %q alone", got, want)
			}
			if when != "read" {
				if w := deliver("another-disposable-credential-of-32-bytes", "owner", "5"); w.Code != http.StatusUnauthorized {
					t.Errorf("a wrong signature while the database fails: %d", w.Code)
				}
			}
			repair()
			if !allowed() {
				t.Error("the failed removal changed the access")
			}
			if w := deliver(credential, "owner", "5"); w.Code != http.StatusNoContent || allowed() {
				t.Errorf("the same removal again: %d %s, still allowed %t", w.Code, w.Body, allowed())
			}
			for what, w := range map[string]*httptest.ResponseRecorder{"an older revision": deliver(credential, "owner", "4"), "an unassigned person": deliver(credential, "stranger", "6")} {
				if w.Code != http.StatusUnprocessableEntity {
					t.Errorf("%s: %d %s, want 422", what, w.Code, w.Body)
				}
			}
			if w := deliver("another-disposable-credential-of-32-bytes", "owner", "7"); w.Code != http.StatusUnauthorized {
				t.Errorf("a wrong signature: %d", w.Code)
			}
			// This server's own records, missing or unreadable, refuse nothing: the same removal applies
			// once they are repaired. Nor does a credential it cannot use.
			raw, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			exec := func(q string) {
				t.Helper()
				if _, err := raw.Exec(q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", "''") + "'" }
			var last string
			if err := raw.QueryRow(`SELECT key FROM local_settings WHERE key LIKE 'installer.directory.%'`).Scan(&last); err != nil {
				t.Fatal(err)
			}
			revision := 10
			again := func(what string, brokenBy, repairedBy func()) {
				t.Helper()
				revision++
				brokenBy()
				if w := deliver(credential, "owner", strconv.Itoa(revision)); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
					t.Errorf("%s: %d %s, Retry-After %q, want 503", what, w.Code, w.Body, w.Header().Get("Retry-After"))
				}
				repairedBy()
				if w := deliver(credential, "owner", strconv.Itoa(revision)); w.Code != http.StatusNoContent {
					t.Errorf("%s, repaired: %d %s, want the same removal applied", what, w.Code, w.Body)
				}
			}
			for _, record := range []string{"installer.config", last} {
				for _, broken := range []string{"{", "{}"} {
					var kept string
					if err := raw.QueryRow(`SELECT value FROM local_settings WHERE key=` + quote(record)).Scan(&kept); err != nil {
						t.Fatal(record, err)
					}
					set := func(v string) func() {
						return func() { exec(`UPDATE local_settings SET value=` + quote(v) + ` WHERE key=` + quote(record)) }
					}
					again(record+" = "+broken, set(broken), set(kept))
				}
			}
			again("no setup", func() { exec(`UPDATE local_settings SET key='kept' WHERE key='installer.config'`) }, func() { exec(`UPDATE local_settings SET key='installer.config' WHERE key='kept'`) })
			write := func(v string) func() {
				return func() {
					if err := os.WriteFile(b.SSO.DirectorySecretFile, []byte(v), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			again("a credential too short", write("short"), write(credential))
			again("an empty credential", write(""), write(credential))
		})
	}
}
