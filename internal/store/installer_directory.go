package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type InstallerDirectoryState struct {
	Revision uint64 `json:"revision"`
	Digest   string `json:"digest"`
	Allowed  bool   `json:"allowed"`
	// RevokedAt is the latest revoking revision; sessions from before it stay dead.
	RevokedAt uint64 `json:"revokedAt,omitempty"`
}

func installerDirectoryKey(issuer, subject string) string {
	sum := sha256.Sum256([]byte(issuer + "\x00" + subject))
	return "installer.directory." + hex.EncodeToString(sum[:])
}

// ErrDirectoryRefused is an event ApplyInstallerDirectory can never apply as sent. Any other error
// is a temporary failure: the same event may apply when it is sent again.
var ErrDirectoryRefused = errors.New("directory event refused")

func refuseDirectory(why string) error { return fmt.Errorf("%w: %s", ErrDirectoryRefused, why) }

// ErrDirectoryState is this server's own record for the event, its configuration, an identity's
// binding or the last event applied, missing or unreadable. The event is not at fault: once the
// record is repaired it applies as sent.
var ErrDirectoryState = errors.New("retained directory state unreadable")

func directoryState(why string) error { return fmt.Errorf("%w: %s", ErrDirectoryState, why) }

// ApplyInstallerDirectory receives verified signed SCIM desired state. A durable
// revision/digest fence refuses reordered authority and conflicting duplicate events.
func (s *Store) ApplyInstallerDirectory(ctx context.Context, issuer, event string, raw []byte) error {
	var u struct {
		ID     string `json:"id"`
		Active *bool  `json:"active"`
		Roles  []struct {
			Value string `json:"value"`
		} `json:"roles"`
		Meta struct {
			Version string `json:"version"`
		} `json:"meta"`
	}
	if len(raw) > 64<<10 || json.Unmarshal(raw, &u) != nil || u.ID == "" || len(u.ID) > 256 {
		return refuseDirectory("invalid directory identity")
	}
	version := strings.TrimSuffix(strings.TrimPrefix(u.Meta.Version, `W/"`), `"`)
	revision, err := strconv.ParseUint(version, 10, 64)
	if err != nil || revision == 0 || u.Meta.Version != `W/"`+strconv.FormatUint(revision, 10)+`"` {
		return refuseDirectory("invalid directory revision")
	}
	allowed := false
	switch event {
	case "user.created", "user.updated":
		if u.Active == nil {
			return refuseDirectory("directory active state is required")
		}
		for _, r := range u.Roles {
			if r.Value == "kydns.admin" {
				allowed = *u.Active
			}
		}
	case "user.deactivated", "user.deleted":
	default:
		return refuseDirectory("unsupported directory event")
	}
	b, managed, err := s.InstallerConfiguration()
	if err != nil {
		return err
	}
	if !managed || b.SSO.IssuerURL != issuer {
		return directoryState("configuration")
	}
	found := false
	for _, id := range b.Admins {
		if id.Subject == u.ID {
			found = true
		}
	}
	if !found {
		return refuseDirectory("directory cannot grant an unassigned administrator")
	}
	sum := sha256.Sum256(append([]byte(event+"\x00"), raw...))
	digest := hex.EncodeToString(sum[:])
	key := installerDirectoryKey(issuer, u.ID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prior string
	var state InstallerDirectoryState
	err = tx.QueryRowContext(ctx, "SELECT value FROM local_settings WHERE key=?", key).Scan(&prior)
	if err == nil {
		if json.Unmarshal([]byte(prior), &state) != nil || state.Revision == 0 || state.Digest == "" {
			return directoryState("last event")
		}
		if state.Revision > revision {
			return refuseDirectory("stale directory event")
		}
		if state.Revision == revision {
			if state.Digest != digest {
				return refuseDirectory("conflicting directory revision")
			}
			return nil
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !allowed {
		state.RevokedAt = revision
	}
	value, _ := json.Marshal(InstallerDirectoryState{revision, digest, allowed, state.RevokedAt})
	if _, err = tx.ExecContext(ctx, "INSERT INTO local_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(value)); err != nil {
		return err
	}
	if !allowed {
		// Revoked credentials stay revoked after a later explicit reactivation.
		if _, err = tx.ExecContext(ctx, "DELETE FROM tokens WHERE issuer=? AND subject=?", issuer, u.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO audit_events(actor,action,resource,details,ip,outcome) VALUES(?,?,?,?,?,?)", "kyidentity", "installer.directory_applied", key, strconv.FormatUint(revision, 10), "", "success"); err != nil {
		return err
	}
	return tx.Commit()
}
