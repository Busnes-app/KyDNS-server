package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Busnes-app/ky-primitives/applysetup"
	"github.com/Busnes-app/ky-primitives/syncauth"
	"github.com/Busnes-app/kydns-server/internal/auth"
	"github.com/Busnes-app/kydns-server/internal/store"
)

func (s *Server) ApplyInstaller(ctx context.Context, raw []byte, check bool) (applysetup.Report, error) {
	var b applysetup.Common
	if err := applysetup.DecodeRaw(raw, &b); err != nil {
		return applysetup.Report{}, err
	}
	return s.o.Store.ApplyInstaller(ctx, b, check)
}

func (s *Server) installerNetwork(w http.ResponseWriter, r *http.Request) {
	ip, trusted, scheme := auth.RequestNetwork(r, s.o.Config.Admin.TrustedProxies)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"clientIp": ip, "proxyHeadersTrusted": trusted, "scheme": scheme})
}

// directoryUnavailable answers a directory delivery this server cannot take now, for a reason of
// its own: 503, so KyIdentity sends the same one again. why is logged: fixed text, since the cause
// may name the person.
func directoryUnavailable(w http.ResponseWriter, why string) {
	log.Printf("installer directory delivery not applied: %s", why)
	w.Header().Set("Retry-After", "5")
	http.Error(w, "directory temporarily unavailable", http.StatusServiceUnavailable)
}

func (s *Server) installerDirectory(w http.ResponseWriter, r *http.Request) {
	b, managed, err := s.o.Store.InstallerConfiguration()
	if err != nil {
		directoryUnavailable(w, "setup unreadable")
		return
	}
	if !managed {
		directoryUnavailable(w, "setup missing")
		return
	}
	secret, err := applysetup.Secret(b.SSO.DirectorySecretFile)
	if err != nil || len(secret) < syncauth.MinKeyBytes {
		directoryUnavailable(w, "credential unavailable")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	if err != nil || len(raw) > 64<<10 {
		http.Error(w, "invalid directory body", 400)
		return
	}
	event, err := syncauth.Verify([]byte(secret), syncauth.FromRequest(r), raw, syncauth.Options{})
	if err != nil {
		http.Error(w, "invalid directory signature", 401)
		return
	}
	if err = s.o.Store.ApplyInstallerDirectory(r.Context(), b.SSO.IssuerURL, event.Type, raw); err != nil {
		switch {
		case errors.Is(err, store.ErrDirectoryRefused):
			http.Error(w, "directory event refused; inspect revision and assigned subject", 422)
		case errors.Is(err, store.ErrDirectoryState):
			directoryUnavailable(w, "retained state unreadable")
		default:
			directoryUnavailable(w, "store failed")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
