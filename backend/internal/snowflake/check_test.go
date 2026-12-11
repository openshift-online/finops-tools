package snowflake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	coresnowflake "github.com/openshift-online/finops-tools/core/snowflake"
)

func TestLazyServiceCheckConnectsAndReusesHealthyPool(t *testing.T) {
	t.Parallel()
	l, _ := newCheckTestService(t)
	pool := new(sql.DB)
	opens, pings := 0, 0
	l.openDB = func(coresnowflake.ConnectParams) (*sql.DB, error) {
		opens++
		return pool, nil
	}
	l.ping = func(_ context.Context, db *sql.DB) error {
		pings++
		if db != pool {
			return fmt.Errorf("pinged pool %p, want %p", db, pool)
		}
		return nil
	}

	if err := l.Check(t.Context()); err != nil {
		t.Fatalf("initial Check: %v", err)
	}
	if opens != 1 || pings != 1 {
		t.Fatalf("opens = %d, pings = %d; want one of each", opens, pings)
	}
	assertCheckPool(t, l, pool)

	if err := l.Check(t.Context()); err != nil {
		t.Fatalf("Check on existing pool: %v", err)
	}
	if opens != 1 || pings != 2 {
		t.Fatalf("opens = %d, pings = %d; want reuse with another ping", opens, pings)
	}
	assertCheckPool(t, l, pool)
}

func TestLazyServiceCheckReportsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name         string
		existingPool bool
		openFails    bool
		wantPings    int
		wantClosed   []string
	}{
		{name: "initial open fails", openFails: true},
		{name: "initial ping fails", wantPings: 1, wantClosed: []string{"new"}},
		{name: "recovery open fails", existingPool: true, openFails: true, wantPings: 1, wantClosed: []string{"old"}},
		{name: "recovery ping fails", existingPool: true, wantPings: 2, wantClosed: []string{"old", "new"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			l, closed := newCheckTestService(t)
			pools := map[string]*sql.DB{"old": new(sql.DB), "new": new(sql.DB)}
			if tc.existingPool {
				l.db = pools["old"]
				l.svc = &Service{DB: pools["old"]}
			}
			failure := errors.New("simulated connection failure")
			opens, pings := 0, 0
			l.openDB = func(coresnowflake.ConnectParams) (*sql.DB, error) {
				opens++
				if tc.openFails {
					return nil, failure
				}
				return pools["new"], nil
			}
			l.ping = func(_ context.Context, db *sql.DB) error {
				pings++
				switch db {
				case pools["old"]:
					return errors.New("existing pool is unhealthy")
				case pools["new"]:
					return failure
				default:
					return fmt.Errorf("pinged unexpected pool %p", db)
				}
			}

			err := l.Check(ctx)
			if !errors.Is(err, ErrUnavailable) || !errors.Is(err, failure) {
				t.Fatalf("Check error = %v, want ErrUnavailable wrapping %v", err, failure)
			}
			if opens != 1 || pings != tc.wantPings {
				t.Errorf("opens = %d, pings = %d; want 1 and %d", opens, pings, tc.wantPings)
			}
			assertCheckPool(t, l, nil)
			var wantClosed []*sql.DB
			for _, name := range tc.wantClosed {
				wantClosed = append(wantClosed, pools[name])
			}
			assertCheckPoolsClosed(t, ctx, closed, wantClosed...)
		})
	}
}

func TestLazyServiceCheckRecoversUnhealthyPool(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	l, closed := newCheckTestService(t)
	oldPool, newPool := new(sql.DB), new(sql.DB)
	l.db = oldPool
	l.svc = &Service{DB: oldPool}
	opens, oldPings, newPings := 0, 0, 0
	l.openDB = func(coresnowflake.ConnectParams) (*sql.DB, error) {
		opens++
		return newPool, nil
	}
	l.ping = func(_ context.Context, db *sql.DB) error {
		switch db {
		case oldPool:
			oldPings++
			return errors.New("existing pool is unhealthy")
		case newPool:
			newPings++
			return nil
		default:
			return fmt.Errorf("pinged unexpected pool %p", db)
		}
	}

	if err := l.Check(ctx); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if opens != 1 || oldPings != 1 || newPings != 1 {
		t.Errorf("opens = %d, old pings = %d, new pings = %d; want one of each", opens, oldPings, newPings)
	}
	assertCheckPool(t, l, newPool)
	assertCheckPoolsClosed(t, ctx, closed, oldPool)
}

func TestLazyServiceCheckRetriesAfterInitFailure(t *testing.T) {
	t.Parallel()
	l, _ := newCheckTestService(t)
	pool := new(sql.DB)
	failure := errors.New("initial connection failed")
	opens, pings := 0, 0
	l.openDB = func(coresnowflake.ConnectParams) (*sql.DB, error) {
		opens++
		if opens == 1 {
			return nil, failure
		}
		return pool, nil
	}
	l.ping = func(_ context.Context, db *sql.DB) error {
		pings++
		if db != pool {
			return fmt.Errorf("pinged pool %p, want %p", db, pool)
		}
		return nil
	}
	if _, err := l.connectService(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("initial connection error = %v, want %v", err, failure)
	}

	if err := l.Check(t.Context()); err != nil {
		t.Fatalf("Check after initial failure: %v", err)
	}
	if opens != 2 || pings != 1 {
		t.Errorf("opens = %d, pings = %d; want 2 and 1", opens, pings)
	}
	assertCheckPool(t, l, pool)
}

func TestLazyServiceCheckConcurrentWithClose(t *testing.T) {
	for _, replaceBeforePingReturns := range []bool{false, true} {
		name := "close while pinging"
		if replaceBeforePingReturns {
			name = "close and replace while pinging"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			l, closed := newCheckTestService(t)
			oldPool, newPool := new(sql.DB), new(sql.DB)
			l.db = oldPool
			l.svc = &Service{DB: oldPool}
			pinged := make(chan *sql.DB, 8)
			releasePing := make(chan struct{})
			var releaseOnce sync.Once
			unblockPing := func() { releaseOnce.Do(func() { close(releasePing) }) }
			defer unblockPing()
			opens := 0
			l.openDB = func(coresnowflake.ConnectParams) (*sql.DB, error) {
				opens++
				return newPool, nil
			}
			l.ping = func(ctx context.Context, db *sql.DB) error {
				select {
				case pinged <- db:
				case <-ctx.Done():
					return ctx.Err()
				}
				switch db {
				case oldPool:
					select {
					case <-releasePing:
						return errors.New("old pool closed during ping")
					case <-ctx.Done():
						return ctx.Err()
					}
				case newPool:
					return nil
				default:
					return fmt.Errorf("pinged unexpected pool %p", db)
				}
			}
			checkDone := make(chan error, 1)
			go func() { checkDone <- l.Check(ctx) }()
			select {
			case db := <-pinged:
				if db != oldPool {
					t.Fatalf("first ping used %p, want old pool %p", db, oldPool)
				}
			case err := <-checkDone:
				t.Fatalf("Check returned before pinging the existing pool: %v", err)
			case <-ctx.Done():
				t.Fatal("timed out waiting for the existing pool ping")
			}

			closeDone := make(chan error, 1)
			go func() { closeDone <- l.Close() }()
			select {
			case err := <-closeDone:
				if err != nil {
					t.Fatalf("Close: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("Close blocked while Check was pinging")
			}
			assertCheckPool(t, l, nil)
			assertCheckPoolsClosed(t, ctx, closed, oldPool)
			wantNewPings := 1
			if replaceBeforePingReturns {
				if db, err := l.Database(ctx); err != nil || db != newPool {
					t.Fatalf("replacement database = %p, error = %v; want %p", db, err, newPool)
				}
				wantNewPings = 2 // The replacement must be revalidated after the stale ping fails.
			}
			unblockPing()

			select {
			case err := <-checkDone:
				if err != nil {
					t.Fatalf("Check after concurrent Close: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("Check did not finish after the ping was released")
			}
			if opens != 1 {
				t.Errorf("opens = %d, want exactly one replacement pool", opens)
			}
			assertCheckPool(t, l, newPool)
			if len(pinged) != wantNewPings {
				t.Fatalf("replacement pings = %d, want %d", len(pinged), wantNewPings)
			}
			for range wantNewPings {
				if db := <-pinged; db != newPool {
					t.Errorf("pinged pool %p after Close, want replacement %p", db, newPool)
				}
			}
		})
	}
}

func newCheckTestService(t *testing.T) (*LazyService, <-chan *sql.DB) {
	t.Helper()
	l := NewLazyService(coresnowflake.ConnectParams{}, 100, nil)
	l.openDB = func(coresnowflake.ConnectParams) (*sql.DB, error) {
		return nil, errors.New("unexpected connection attempt")
	}
	l.ping = func(context.Context, *sql.DB) error {
		return errors.New("unexpected ping")
	}
	// Pools in these tests are identity tokens; every DB operation uses a hook.
	closed := make(chan *sql.DB, 8)
	l.closeDB = func(db *sql.DB) error {
		closed <- db
		return nil
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Errorf("Close during cleanup: %v", err)
		}
	})
	return l, closed
}

func assertCheckPool(t *testing.T, l *LazyService, want *sql.DB) {
	t.Helper()
	l.mu.Lock()
	db, svc := l.db, l.svc
	l.mu.Unlock()
	if want == nil {
		if db != nil || svc != nil {
			t.Errorf("unavailable service retained pool %p or service %#v", db, svc)
		}
		return
	}
	if db != want || svc == nil || svc.DB != want {
		t.Errorf("active pool = %p, service = %#v; want pool %p", db, svc, want)
	}
}

func assertCheckPoolsClosed(t *testing.T, ctx context.Context, closed <-chan *sql.DB, pools ...*sql.DB) {
	t.Helper()
	want := make(map[*sql.DB]int)
	for _, pool := range pools {
		want[pool]++
	}
	for range len(pools) {
		select {
		case pool := <-closed:
			if want[pool] == 0 {
				t.Fatalf("closed unexpected or duplicate pool %p", pool)
			}
			want[pool]--
		case <-ctx.Done():
			t.Fatalf("timed out waiting for pool closure: %v", want)
		}
	}
}
