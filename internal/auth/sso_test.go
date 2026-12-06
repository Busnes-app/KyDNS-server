package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func testOIDCServer(t *testing.T, clientID, nonce string, claims map[string]any, tamper ...bool) *httptest.Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": srv.URL, "authorization_endpoint": srv.URL + "/oauth/authorize",
				"token_endpoint": srv.URL + "/oauth/token", "userinfo_endpoint": srv.URL + "/oauth/userinfo",
				"jwks_uri": srv.URL + "/oauth/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
			})
		case "/oauth/jwks":
			_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
				Key: &key.PublicKey, KeyID: "test", Algorithm: string(jose.RS256), Use: "sig",
			}}})
		case "/oauth/token":
			signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
				(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "test"))
			base := map[string]any{"iss": srv.URL, "aud": clientID, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": nonce}
			for k, v := range claims {
				base[k] = v
			}
			raw, _ := jwt.Signed(signer).Claims(base).Serialize()
			if len(tamper) != 0 && tamper[0] {
				parts := strings.Split(raw, ".")
				// Flip the first character; a fixed replacement is a no-op 1 time in 64.
				flip := map[bool]string{true: "y", false: "x"}[parts[2][0] == 'x']
				parts[2] = flip + parts[2][1:]
				raw = strings.Join(parts, ".")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "mock-access-token", "id_token": raw, "token_type": "Bearer"})
		case "/oauth/userinfo":
			_ = json.NewEncoder(w).Encode(claims)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGeneratePKCEAndState(t *testing.T) {
	t.Parallel()
	verifier, challenge, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE() error = %v", err)
	}
	if len(verifier) < 40 {
		t.Errorf("verifier too short: %q", verifier)
	}
	if len(challenge) < 40 {
		t.Errorf("challenge too short: %q", challenge)
	}

	state, err := GenerateState()
	if err != nil {
		t.Fatalf("GenerateState() error = %v", err)
	}
	if len(state) != 32 {
		t.Errorf("state length = %d, want 32", len(state))
	}
}

func TestSSOAuthURLAndExchangeCode(t *testing.T) {
	t.Parallel()
	mockServer := testOIDCServer(t, "kydns-client", "nonce123", map[string]any{
		"sub": "user-uuid-12345", "username": "admin_yoshi", "email": "admin@example.com", "role": "admin",
	})

	client := NewSSOClient(mockServer.URL, "kydns-client", "secret")
	client.HTTPClient = mockServer.Client()
	authURL, err := client.AuthURL("http://localhost:8053/auth/sso/callback", "state123", "nonce123", "challenge123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(authURL, "/oauth/authorize") || !strings.Contains(authURL, "client_id=kydns-client") {
		t.Errorf("unexpected AuthURL: %s", authURL)
	}

	claims, err := client.ExchangeCode(context.Background(), "http://localhost:8053/auth/sso/callback", "valid-test-code", "verifier123", "nonce123")
	if err != nil {
		t.Fatalf("ExchangeCode failed: %v", err)
	}
	if claims.Sub != "user-uuid-12345" || claims.Username != "admin_yoshi" || claims.Role != "admin" {
		t.Errorf("unexpected claims: %+v", claims)
	}
}

func TestExchangeCodeRejectsWrongNonce(t *testing.T) {
	t.Parallel()
	mockServer := testOIDCServer(t, "kydns-client", "issued-nonce", map[string]any{"sub": "user-1"})
	client := NewSSOClient(mockServer.URL, "kydns-client", "")
	client.HTTPClient = mockServer.Client()
	if _, err := client.ExchangeCode(context.Background(), "http://localhost/callback", "code", "verifier", "different-nonce"); err == nil || !strings.Contains(err.Error(), "nonce mismatch") {
		t.Fatalf("ExchangeCode error = %v, want nonce mismatch", err)
	}
}

func TestExchangeCodeRejectsInvalidSignature(t *testing.T) {
	t.Parallel()
	mockServer := testOIDCServer(t, "kydns-client", "nonce", map[string]any{"sub": "user-1"}, true)
	client := NewSSOClient(mockServer.URL, "kydns-client", "")
	client.HTTPClient = mockServer.Client()
	if _, err := client.ExchangeCode(context.Background(), "http://localhost/callback", "code", "verifier", "nonce"); err == nil || !strings.Contains(err.Error(), "verify ID token") {
		t.Fatalf("ExchangeCode error = %v, want signature verification failure", err)
	}
}

func TestAuthentikOIDCDiscoveryAndGroups(t *testing.T) {
	t.Parallel()
	mockServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jwks_uri":               "https://authentik.example.com/application/o/keys/",
				"authorization_endpoint": "https://authentik.example.com/application/o/authorize/",
				"token_endpoint":         "https://authentik.example.com/application/o/token/",
				"userinfo_endpoint":      "https://authentik.example.com/application/o/userinfo/",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockServer.Close()

	client := NewSSOClient(mockServer.URL, "authentik-client", "secret")
	client.HTTPClient = mockServer.Client()
	endpoints, err := client.DiscoverEndpoints(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if endpoints.AuthorizationEndpoint != "https://authentik.example.com/application/o/authorize/" {
		t.Errorf("unexpected discovered auth endpoint: %s", endpoints.AuthorizationEndpoint)
	}

	// Test Authentik group claims
	authentikClaims := map[string]any{
		"sub":                "authentik-sub-123",
		"preferred_username": "akadmin",
		"email":              "admin@example.com",
		"groups":             []string{"authentik default admins", "kydns_admin"},
	}
	parsed := parseClaimsMap(authentikClaims)
	if !slices.Contains(parsed.Groups, "kydns_admin") {
		t.Errorf("Authentik groups not parsed: %v", parsed.Groups)
	}
	if parsed.Username != "akadmin" {
		t.Errorf("expected username 'akadmin', got %q", parsed.Username)
	}

	// Test Keycloak realm_access claims
	keycloakClaims := map[string]any{
		"sub":      "kc-sub-456",
		"username": "kcadmin",
		"realm_access": map[string]any{
			"roles": []any{"admin", "offline_access"},
		},
	}
	kcParsed := parseClaimsMap(keycloakClaims)
	if !slices.Contains(kcParsed.Roles, "admin") {
		t.Errorf("Keycloak realm_access.roles not parsed: %v", kcParsed.Roles)
	}
}

// Authentik publishes its issuer with a trailing slash. go-oidc compares the
// issuer exactly, so the slash the operator typed must survive.
func TestIssuerWithTrailingSlashIsKept(t *testing.T) {
	t.Parallel()
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/application/o/kydns/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		issuer := srv.URL + "/application/o/kydns/"
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "authorize/",
			"token_endpoint": issuer + "token/", "jwks_uri": issuer + "jwks/",
		})
	}))
	t.Cleanup(srv.Close)
	c := NewSSOClient(srv.URL+"/application/o/kydns/", "kydns", "")
	c.HTTPClient = srv.Client()
	if _, _, _, err := c.providerVerifier(context.Background()); err != nil {
		t.Fatalf("providerVerifier() = %v, want the slashed issuer accepted", err)
	}
	if ep, err := c.DiscoverEndpoints(context.Background()); err != nil || ep.TokenEndpoint != srv.URL+"/application/o/kydns/token/" {
		t.Fatalf("DiscoverEndpoints() = %+v, %v", ep, err)
	}
}

// Earlier versions trimmed the slash, so a stored issuer may differ from the
// published one by exactly that. Either way round it still signs in; any other
// difference is still an issuer mismatch.
func TestIssuerDifferingOnlyByATrailingSlashIsAccepted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ published, configured string }{
		{"/app", "/app/"}, {"/app/", "/app"},
	} {
		var srv *httptest.Server
		srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": srv.URL + tc.published, "authorization_endpoint": srv.URL + "/authorize",
				"token_endpoint": srv.URL + "/token", "jwks_uri": srv.URL + "/jwks",
			})
		}))
		c := NewSSOClient(srv.URL+tc.configured, "kydns", "")
		c.HTTPClient = srv.Client()
		if _, _, _, err := c.providerVerifier(context.Background()); err != nil {
			t.Errorf("published %q, configured %q: %v", tc.published, tc.configured, err)
		}
		c = NewSSOClient(srv.URL+"/other", "kydns", "")
		c.HTTPClient = srv.Client()
		if _, _, _, err := c.providerVerifier(context.Background()); err == nil {
			t.Errorf("published %q: a different issuer was accepted", tc.published)
		}
		srv.Close()
	}
}
