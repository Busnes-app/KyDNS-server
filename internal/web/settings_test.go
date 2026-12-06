package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Busnes-app/kydns-server/internal/config"
	"github.com/Busnes-app/kydns-server/internal/dnsserver"

	"github.com/Busnes-app/kydns-server/internal/store"
)

func TestViewCreateAndList(t *testing.T) {
	t.Parallel()
	h, _, c, csrf := loggedIn(t)
	rec := postForm(t, h, "/settings/views/new", url.Values{
		"name": {"tailnet"}, "subnets": {"100.64.0.0/10"}, "csrf_token": {csrf},
	}, c)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create view = %d: %s", rec.Code, rec.Body)
	}
	body := page(t, h, "/settings/views", c)
	if !strings.Contains(body, "tailnet") || !strings.Contains(body, "100.64.0.0/10") {
		t.Errorf("settings page missing the view:\n%s", body)
	}
}

// Condition 2 of the banner, rendered inline where the operator is standing.
func TestUnreachableViewFlaggedInline(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	setAllowTailscale(t, srv, false)
	postForm(t, h, "/settings/views/new", url.Values{
		"name": {"tailnet"}, "subnets": {"100.64.0.0/10"}, "csrf_token": {csrf},
	}, c)
	body := page(t, h, "/settings/views", c)
	if !strings.Contains(strings.ToLower(body), "unreachable") {
		t.Errorf("CGNAT view not flagged as unreachable:\n%s", body)
	}
	if !strings.Contains(body, "allow_tailscale") {
		t.Error("inline flag does not name the config key")
	}
}

func TestReachableViewNotFlagged(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	setAllowTailscale(t, srv, true)
	postForm(t, h, "/settings/views/new", url.Values{
		"name": {"tailnet"}, "subnets": {"100.64.0.0/10"}, "csrf_token": {csrf},
	}, c)
	if strings.Contains(strings.ToLower(page(t, h, "/settings/views", c)), "unreachable") {
		t.Error("view flagged unreachable while allow_tailscale is on")
	}
}

func TestViewShowsReferenceCount(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	addView(t, srv, "tailnet", "100.64.0.0/10")
	postForm(t, h, "/services/new", url.Values{
		"name": {"kypost"}, "address": {"100.101.102.103"}, "view": {"tailnet"},
		"csrf_token": {csrf},
	}, c)
	views, err := srv.o.Registry.Views()
	if err != nil || len(views) != 1 {
		t.Fatalf("Views() = %v, %v", views, err)
	}
	if !strings.Contains(page(t, h, "/settings/views", c), "Used by") {
		t.Error("settings page does not show a reference count column")
	}
}

func TestDeleteViewInUseShowsError(t *testing.T) {
	t.Parallel()
	h, _, c, csrf := loggedIn(t)
	postForm(t, h, "/settings/views/new", url.Values{
		"name": {"tailnet"}, "subnets": {"100.64.0.0/10"}, "csrf_token": {csrf},
	}, c)
	postForm(t, h, "/services/new", url.Values{
		"name": {"kypost"}, "address": {"100.101.102.103"}, "view": {"tailnet"},
		"csrf_token": {csrf},
	}, c)
	rec := postForm(t, h, "/settings/views/delete", url.Values{
		"name": {"tailnet"}, "csrf_token": {csrf},
	}, c)
	if rec.Code == http.StatusSeeOther {
		t.Fatal("deleting an in-use view succeeded")
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "referenced") {
		t.Errorf("error does not explain the view is in use:\n%s", rec.Body)
	}
}

func TestDeleteUnusedView(t *testing.T) {
	t.Parallel()
	h, _, c, csrf := loggedIn(t)
	postForm(t, h, "/settings/views/new", url.Values{
		"name": {"spare"}, "subnets": {"10.9.0.0/16"}, "csrf_token": {csrf},
	}, c)
	if rec := postForm(t, h, "/settings/views/delete", url.Values{
		"name": {"spare"}, "csrf_token": {csrf},
	}, c); rec.Code != http.StatusSeeOther {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body)
	}
	if strings.Contains(page(t, h, "/settings/views", c), "spare") {
		t.Error("deleted view still listed")
	}
}

// A new token's plaintext is shown exactly once, then never again.
func TestTokenShownOnceThenNever(t *testing.T) {
	t.Parallel()
	h, _, c, csrf := loggedIn(t)
	rec := postForm(t, h, "/settings/tokens/new", url.Values{
		"label": {"laptop"}, "csrf_token": {csrf}, "current_password": {testPassword},
	}, c)
	if rec.Code != http.StatusOK {
		t.Fatalf("create token = %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	idx := strings.Index(body, "kydns_")
	if idx < 0 {
		t.Fatal("plaintext token not shown on creation")
	}
	plaintext := body[idx : idx+70]
	later := page(t, h, "/settings/tokens", c)
	if strings.Contains(later, plaintext) {
		t.Error("token plaintext still visible on a later page load")
	}
	if !strings.Contains(later, "laptop") {
		t.Error("token label missing from the list")
	}
}

func TestTokenRevoke(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	postForm(t, h, "/settings/tokens/new", url.Values{"label": {"gone"}, "csrf_token": {csrf}, "current_password": {testPassword}}, c)
	toks, err := srv.o.Registry.Tokens()
	if err != nil || len(toks) != 1 {
		t.Fatalf("Tokens() = %v, %v", toks, err)
	}
	if rec := postForm(t, h, "/settings/tokens/delete", url.Values{
		"id": {itoa(toks[0].ID)}, "csrf_token": {csrf},
	}, c); rec.Code != http.StatusSeeOther {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body)
	}
	if toks, _ = srv.o.Registry.Tokens(); len(toks) != 0 {
		t.Errorf("Tokens() = %+v after revoke, want empty", toks)
	}
}

func TestExportDownloads(t *testing.T) {
	t.Parallel()
	h, _, c, csrf := loggedIn(t)
	postForm(t, h, "/services/new", url.Values{
		"name": {"kypost"}, "address": {"192.168.1.20"}, "csrf_token": {csrf},
	}, c)
	body := page(t, h, "/settings/export?format=yaml", c)
	if !strings.Contains(body, "kypost") {
		t.Errorf("export missing the service:\n%s", body)
	}
	for _, forbidden := range []string{"password_hash", "argon2", "kydns_"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("export leaked %q", forbidden)
		}
	}
}

func TestCacheFlushButton(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	if rec := postForm(t, h, "/settings/cache/flush", url.Values{"csrf_token": {csrf}}, c); rec.Code != http.StatusSeeOther {
		t.Fatalf("flush = %d: %s", rec.Code, rec.Body)
	}
	if srv.o.Cache.Len() != 0 {
		t.Error("cache not flushed")
	}
}

func TestSettingsShowsReadOnlyConfig(t *testing.T) {
	t.Parallel()
	h, srv, c, _ := loggedIn(t)
	srv.o.Config = testConfig()
	body := page(t, h, "/settings/server", c)
	for _, want := range []string{
		"data_dir", "/var/lib/kydns", "dns.listen", "admin.listen", "127.0.0.1:8053",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("config view missing %q", want)
		}
	}
	if !strings.Contains(strings.ToLower(body), "read at startup") {
		t.Error("config view does not say these are read once at startup")
	}
}

// The section is omitted rather than rendering an empty table when no config
// is wired in.
func TestConfigViewAbsentWithoutConfig(t *testing.T) {
	t.Parallel()
	h, srv, c, _ := loggedIn(t)
	srv.o.Config = nil
	if strings.Contains(page(t, h, "/settings/server", c), "dns.listen") {
		t.Error("config section rendered with no config loaded")
	}
}

// Config carries no secrets today; this guards against one being added to the
// display later without thought.
func TestConfigViewCarriesNoSecrets(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	srv.o.Config = &config.Config{DataDir: "/tmp", DNS: config.DNSConfig{Listen: ":53"}}
	postForm(t, h, "/settings/tokens/new", url.Values{"label": {"x"}, "csrf_token": {csrf}, "current_password": {testPassword}}, c)
	body := page(t, h, "/settings/server", c)
	for _, forbidden := range []string{"password_hash", "argon2", "kydns_"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("settings page leaked %q", forbidden)
		}
	}
}

// Strict mode is only survivable if the operator can see why it is failing.
func TestSettingsShowsUpstreamStatus(t *testing.T) {
	t.Parallel()
	h, srv, c, _ := loggedIn(t)
	srv.o.Upstreams = func() []dnsserver.UpstreamStatus {
		return []dnsserver.UpstreamStatus{
			{
				Spec: "tls://1.1.1.1:853", Secure: true,
				LastError: "dial tcp 1.1.1.1:853: i/o timeout",
				LastErrAt: time.Date(2026, 8, 14, 9, 30, 0, 0, time.UTC),
			},
			{Spec: "udp://192.168.1.1:53"},
		}
	}
	body := page(t, h, "/settings/server", c)
	for _, want := range []string{
		"tls://1.1.1.1:853",
		"i/o timeout",
		// A three-second-old timeout and a three-day-old one read alike
		// without this.
		"2026-08-14 09:30:00 UTC",
		"udp://192.168.1.1:53",
		"plaintext",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings page does not contain %q", want)
		}
	}
}

// With no forwarder wired the card is absent rather than an empty table.
func TestSettingsOmitsUpstreamsWhenUnset(t *testing.T) {
	t.Parallel()
	h, _, c, _ := loggedIn(t)
	if strings.Contains(page(t, h, "/settings/server", c), "<h3>Upstreams</h3>") {
		t.Error("settings renders an upstream card with no forwarder wired")
	}
}

// The Discovered nav link exists; it must not 404 before plan 3.
func TestDiscoveredPlaceholder(t *testing.T) {
	t.Parallel()
	h, _, c, _ := loggedIn(t)
	if !strings.Contains(page(t, h, "/discovered", c), "DHCP") {
		t.Error("discovered placeholder does not explain what will appear here")
	}
}

// An AI agent token is created with its access level and shown with its MCP
// setup; its access can change later between agent levels only.
func TestAgentTokenCreatedAndChanged(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	rec := postForm(t, h, "/settings/tokens/new", url.Values{
		"label": {"hermes"}, "access": {"mcp:read"}, "query_log": {"on"}, "csrf_token": {csrf}, "current_password": {testPassword},
	}, c)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "/mcp") || !strings.Contains(body, "/agent/skills/kydns/SKILL.md") {
		t.Fatalf("create agent token = %d, no MCP setup shown", rec.Code)
	}
	toks, _ := srv.o.Registry.Tokens()
	agent := toks[len(toks)-1]
	if agent.Scope != store.ScopeMCPRead || !agent.QueryLog {
		t.Fatalf("created %+v", agent)
	}
	if later := page(t, h, "/settings/tokens", c); !strings.Contains(later, "Revoked if unused by") {
		t.Error("the agent token's revocation date is not shown")
	}
	id := strconv.FormatInt(agent.ID, 10)
	if rec := postForm(t, h, "/settings/tokens/access", url.Values{"id": {id}, "access": {"mcp:write"}, "csrf_token": {csrf}, "current_password": {testPassword}}, c); rec.Code != http.StatusSeeOther {
		t.Fatalf("change access = %d: %s", rec.Code, rec.Body)
	}
	toks, _ = srv.o.Registry.Tokens()
	if got := toks[len(toks)-1]; got.Scope != store.ScopeMCPWrite || got.QueryLog {
		t.Errorf("after the change %+v, want read and write without the query log", got)
	}
	if rec := postForm(t, h, "/settings/tokens/access", url.Values{"id": {id}, "access": {"admin"}, "csrf_token": {csrf}}, c); rec.Code == http.StatusSeeOther {
		t.Error("an agent token was made an admin token")
	}
}

// A pause shows on the blacklists page with a way to end it early.
func TestPausedBlockingIsShownAndResumable(t *testing.T) {
	t.Parallel()
	h, srv, c, csrf := loggedIn(t)
	if _, err := srv.o.Policy.Pause(10 * time.Minute); err != nil {
		t.Fatal(err)
	}
	if body := page(t, h, "/blacklists", c); !strings.Contains(body, "Blocking is paused until") {
		t.Fatal("the pause is not shown")
	}
	if rec := postForm(t, h, "/blacklists/resume", url.Values{"csrf_token": {csrf}}, c); rec.Code != http.StatusSeeOther {
		t.Fatalf("resume = %d", rec.Code)
	}
	if !srv.o.Policy.PausedUntil().IsZero() {
		t.Error("blocking is still paused")
	}
}

// Settings is one page of tabs: /settings and the old /appearance page land on a tab,
// each tab has its own URL, and a form returns to the tab it was posted from.
func TestSettingsTabsAndOldRoutes(t *testing.T) {
	t.Parallel()
	h, _, c, csrf := loggedIn(t)
	for old, want := range map[string]string{"/settings": "/settings/account", "/appearance": "/settings/appearance"} {
		rec := get(t, h, old, c)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != want {
			t.Errorf("GET %s = %d to %q, want 301 to %s", old, rec.Code, rec.Header().Get("Location"), want)
		}
	}
	for _, tab := range settingsTabs {
		body := page(t, h, "/settings/"+tab.ID, c)
		if !strings.Contains(body, `<section class="settings-section" aria-label="`+tab.Label+`">`) || !strings.Contains(body, `href="/settings/`+tab.ID+`" aria-current="page"`) {
			t.Errorf("/settings/%s does not open its own section", tab.ID)
		}
		if strings.Count(body, `aria-current="page"`) != 2 { // the tab and the Settings nav row
			t.Errorf("/settings/%s marks %d items current, want the tab and the nav row", tab.ID, strings.Count(body, `aria-current="page"`))
		}
	}
	if rec := get(t, h, "/settings/nope", c); rec.Code != http.StatusNotFound {
		t.Errorf("GET /settings/nope = %d, want 404", rec.Code)
	}
	if rec := get(t, h, "/settings/export", c); rec.Code == http.StatusNotFound {
		t.Error("the export download must not be taken for a tab")
	}
	rec := postForm(t, h, "/settings/views/new", url.Values{"name": {"lan"}, "subnets": {"10.0.0.0/8"}, "csrf_token": {csrf}}, c)
	if rec.Header().Get("Location") != "/settings/views" {
		t.Errorf("adding a view returns to %q, want /settings/views", rec.Header().Get("Location"))
	}
	rec = postForm(t, h, "/settings/views/new", url.Values{"name": {"bad"}, "subnets": {"not-a-cidr"}, "csrf_token": {csrf}}, c)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `<section class="settings-section" aria-label="Views">`) {
		t.Errorf("a rejected view = %d, want 400 on the Views tab", rec.Code)
	}
}

// The account footer and phone header carry Sign out as an icon button only, and an
// admin console has no Settings button beside it: Settings is a navigation item.
func TestAccountFooterSignOutIsAnIconButton(t *testing.T) {
	t.Parallel()
	h, _, c, _ := loggedIn(t)
	body := page(t, h, "/", c)
	if n := strings.Count(body, `<button class="ky-icon-button" type="submit" aria-label="Sign out" title="Sign out">`); n != 2 {
		t.Errorf("found %d icon Sign out buttons, want the footer's and the phone header's", n)
	}
	for _, gone := range []string{`ky-user-signout`, `ky-mobile-signout`, `href="/appearance"`, `aria-label="Settings"`, `>Sign out<`} {
		if strings.Contains(body, gone) {
			t.Errorf("app frame still renders %s", gone)
		}
	}
}
