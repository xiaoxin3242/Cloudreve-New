package auth

import (
	"testing"
	"time"
)

// TestEffectiveRoots covers the folder-suspension filter. The dangerous case is
// the last one: when every configured root is disabled the result is empty, and
// an empty root list means "anywhere" everywhere downstream. Callers must
// therefore treat "had roots but none active" as deny-all, which is asserted
// here at the data layer and again in pkg/mcp's roots().
func TestEffectiveRoots(t *testing.T) {
	all := []string{"cloudreve://my/A", "cloudreve://my/B", "cloudreve://my/C"}

	noneDisabled := AgentTokenMeta{Roots: all}
	if got := noneDisabled.EffectiveRoots(); len(got) != 3 {
		t.Fatalf("expected all 3 roots active, got %v", got)
	}

	partial := AgentTokenMeta{Roots: all, DisabledRoots: []string{"cloudreve://my/B"}}
	got := partial.EffectiveRoots()
	if len(got) != 2 || got[0] != "cloudreve://my/A" || got[1] != "cloudreve://my/C" {
		t.Fatalf("expected A and C in order, got %v", got)
	}

	// A stale disabled entry that no longer matches any root must not drop
	// anything: the folder list is edited independently of the disabled list.
	stale := AgentTokenMeta{Roots: all, DisabledRoots: []string{"cloudreve://my/Gone"}}
	if got := stale.EffectiveRoots(); len(got) != 3 {
		t.Fatalf("a stale disabled entry must be ignored, got %v", got)
	}

	allOff := AgentTokenMeta{Roots: all, DisabledRoots: all}
	if got := allOff.EffectiveRoots(); len(got) != 0 {
		t.Fatalf("all-disabled must yield an empty list, got %v", got)
	}

	if got := (AgentTokenMeta{}).EffectiveRoots(); len(got) != 0 {
		t.Fatalf("no restriction must stay empty, got %v", got)
	}
}

// TestRootDisabled pins the per-folder flag the UI renders.
func TestRootDisabled(t *testing.T) {
	meta := AgentTokenMeta{
		Roots:         []string{"cloudreve://my/A", "cloudreve://my/B"},
		DisabledRoots: []string{"cloudreve://my/B"},
	}
	if meta.RootDisabled("cloudreve://my/A") {
		t.Fatal("A must report enabled")
	}
	if !meta.RootDisabled("cloudreve://my/B") {
		t.Fatal("B must report disabled")
	}
	if meta.RootDisabled("cloudreve://my/C") {
		t.Fatal("an unconfigured root must not report disabled")
	}
}

// TestActiveSeparatesDisabledFromExpired locks the distinction the UI relies on:
// a paused token is revivable, an expired one is not, and neither is active.
func TestActiveSeparatesDisabledFromExpired(t *testing.T) {
	now := time.Now()

	live := AgentTokenMeta{}
	if !live.Active(now) {
		t.Fatal("a token with no expiry and no pause must be active")
	}

	paused := AgentTokenMeta{Disabled: true}
	if paused.Active(now) {
		t.Fatal("a paused token must not be active")
	}
	// Still not expired: the UI shows "paused", not "expired", so the toggle can
	// stay available.
	if paused.Expired(now) {
		t.Fatal("pausing must not be reported as an expiry")
	}

	expired := AgentTokenMeta{Expires: now.Add(-time.Hour)}
	if expired.Active(now) {
		t.Fatal("an expired token must not be active")
	}

	// Expiry wins over the pause flag in the UI, so Active must stay false.
	both := AgentTokenMeta{Disabled: true, Expires: now.Add(-time.Hour)}
	if both.Active(now) {
		t.Fatal("disabled plus expired must not be active")
	}
}

// TestHardCeilingFallback keeps the "record predates the Ceiling field" path
// working: those tokens fall back to their own Expires.
func TestHardCeilingFallback(t *testing.T) {
	expires := time.Now().Add(24 * time.Hour)
	legacy := AgentTokenMeta{Expires: expires}
	if !legacy.HardCeiling().Equal(expires) {
		t.Fatalf("legacy record must fall back to Expires, got %v", legacy.HardCeiling())
	}

	ceiling := time.Now().Add(48 * time.Hour)
	withCeiling := AgentTokenMeta{Expires: expires, Ceiling: ceiling}
	if !withCeiling.HardCeiling().Equal(ceiling) {
		t.Fatalf("explicit ceiling must win, got %v", withCeiling.HardCeiling())
	}
}
