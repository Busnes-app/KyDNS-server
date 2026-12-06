package dnsserver

import (
	"io"
	"log/slog"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Busnes-app/kydns-server/internal/store"
	"github.com/Busnes-app/kydns-server/internal/zone"
)

func entries(l *QueryLog, f QueryFilter) []QueryEntry {
	var out []QueryEntry
	l.Each(f, func(e QueryEntry) bool { out = append(out, e); return true })
	return out
}

// The in-memory log holds only what the operator opted into: nothing with
// query logging off, no client without log_client_ip, and nothing at all once
// either is turned off again.
func TestQueryLogFollowsTheLoggingOptIns(t *testing.T) {
	t.Parallel()
	h := zone.NewHolder(func() (zone.Input, error) {
		return zone.Input{Zone: "home.arpa.", Services: []store.Service{{ID: 1, Name: "nas", Addresses: []store.Address{{Address: "192.168.1.30"}}}}}, nil
	}, nil)
	if err := h.Rebuild(); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Holder: h, ACL: NewACL(prefixes(t, "0.0.0.0/0")), Auth: NewAuthoritative("home.arpa.", 60, nil),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})

	s.query(t, "nas.home.arpa.", "192.168.1.5")
	if n := len(entries(s.QueryLog(), QueryFilter{})); n != 0 {
		t.Fatalf("%d entries with query logging off", n)
	}
	s.SetLogging(true, false)
	s.query(t, "nas.home.arpa.", "192.168.1.5")
	got := entries(s.QueryLog(), QueryFilter{})
	if len(got) != 1 || got[0].Name != "nas.home.arpa" || got[0].Client != "" || got[0].Policy != "local" {
		t.Fatalf("with query logging only: %+v", got)
	}
	s.SetLogging(true, true)
	s.query(t, "nas.home.arpa.", "192.168.1.5")
	if got := entries(s.QueryLog(), QueryFilter{Client: "192.168.1.5"}); len(got) != 1 {
		t.Fatalf("with client IP logging: %+v", got)
	}
	s.SetLogging(true, false)
	if n := len(entries(s.QueryLog(), QueryFilter{})); n != 0 {
		t.Errorf("%d entries survived turning client IP logging off", n)
	}
	s.query(t, "nas.home.arpa.", "192.168.1.5")
	s.SetLogging(false, false)
	if n := len(entries(s.QueryLog(), QueryFilter{})); n != 0 {
		t.Errorf("%d entries survived turning query logging off", n)
	}
}

// The ring keeps the newest entries and filters by suffix at label boundaries.
func TestQueryLogRingAndFilters(t *testing.T) {
	t.Parallel()
	l := NewQueryLog(3)
	l.SetOptIns(true, false)
	at := time.Unix(1000, 0)
	for i, name := range []string{"a.example", "b.example", "badexample", "c.example"} {
		l.Add(QueryEntry{Time: at.Add(time.Duration(i) * time.Second), Name: name})
	}
	var names []string
	oldest := l.Each(QueryFilter{}, func(e QueryEntry) bool { names = append(names, e.Name); return true })
	if len(names) != 3 || names[0] != "c.example" || names[2] != "b.example" || !oldest.Equal(at.Add(time.Second)) {
		t.Fatalf("ring = %v oldest %v", names, oldest)
	}
	if got := entries(l, QueryFilter{Domain: "Example."}); len(got) != 2 {
		t.Errorf("suffix filter matched %+v; badexample must not match example", got)
	}
}

// The opt-ins are checked under the ring's lock: a query answered while client
// IP logging is being turned off cannot land with its client after the clear.
// A writer races the switch; the moment SetOptIns returns, no client remains,
// though the writer keeps adding entries that carry one.
func TestQueryLogOptOutCannotRace(t *testing.T) {
	t.Parallel()
	for range 50 {
		l := NewQueryLog(64)
		l.SetOptIns(true, true)
		stop, done := make(chan struct{}), make(chan struct{})
		var added atomic.Int64
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
					l.Add(QueryEntry{Name: "x.example", Client: "192.168.1.5"})
					added.Add(1)
				}
			}
		}()
		for added.Load() < 10 { // the writer is running before the switch
			runtime.Gosched()
		}
		l.SetOptIns(true, false)
		for after := added.Load(); added.Load() < after+100; { // and keeps writing after it
			runtime.Gosched()
		}
		for _, e := range entries(l, QueryFilter{}) {
			if e.Client != "" {
				t.Fatalf("a client survived the opt-out: %+v", e)
			}
		}
		l.SetOptIns(false, false)
		close(stop)
		<-done
		if n := len(entries(l, QueryFilter{})); n != 0 {
			t.Fatalf("%d entries recorded after query logging was turned off", n)
		}
	}
}
