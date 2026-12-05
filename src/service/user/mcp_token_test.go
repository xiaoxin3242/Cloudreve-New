package user

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
)

// TestAgentTokenViewArraysAreNeverNull is a regression test for a page-wide
// crash: an unrestricted token stores a nil Scopes slice, which encoding/json
// emits as null. The list renderer reads .length on that value, so one
// default-created token used to take down the whole table. Both arrays must be
// real (possibly empty) arrays on the wire.
func TestAgentTokenViewArraysAreNeverNull(t *testing.T) {
	view := agentTokenView(auth.AgentTokenMeta{}, time.Now())
	if view.Scopes == nil {
		t.Fatal("Scopes must be non-nil in the view")
	}
	if view.Roots == nil {
		t.Fatal("Roots must be non-nil in the view")
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	if strings.Contains(string(raw), `"scopes":null`) || strings.Contains(string(raw), `"roots":null`) {
		t.Fatalf("view must serialise arrays, got %s", raw)
	}
}

// TestValidRootsNormalises pins the path-shape tolerance the UI depends on:
// the picker always hands back a full cloudreve:// URI, but hand-edited configs
// and older clients may send a bare path.
func TestValidRootsNormalises(t *testing.T) {
	roots, disabled, err := validRoots([]AgentRootInput{
		{Path: "cloudreve://my/Documents", Enabled: true},
		{Path: "/Photos", Enabled: true},
		{Path: "Music", Enabled: true},
	})
	if err != nil {
		t.Fatalf("validRoots: %v", err)
	}
	want := []string{"cloudreve://my/Documents", "cloudreve://my/Photos", "cloudreve://my/Music"}
	if len(roots) != len(want) {
		t.Fatalf("expected %v, got %v", want, roots)
	}
	for i := range want {
		if roots[i] != want[i] {
			t.Fatalf("root %d: expected %q, got %q", i, want[i], roots[i])
		}
	}
	if len(disabled) != 0 {
		t.Fatalf("no root was disabled, got %v", disabled)
	}
}

// TestValidRootsKeepsDisabledOrder is the important one: a suspended folder must
// stay in the ordered list so re-enabling it does not move it to the end, and
// the disabled set must reference the normalised form rather than the raw input.
func TestValidRootsKeepsDisabledOrder(t *testing.T) {
	roots, disabled, err := validRoots([]AgentRootInput{
		{Path: "cloudreve://my/A", Enabled: true},
		{Path: "/B", Enabled: false},
		{Path: "cloudreve://my/C", Enabled: true},
	})
	if err != nil {
		t.Fatalf("validRoots: %v", err)
	}
	if len(roots) != 3 || roots[1] != "cloudreve://my/B" {
		t.Fatalf("disabled root must keep its position, got %v", roots)
	}
	if len(disabled) != 1 || disabled[0] != "cloudreve://my/B" {
		t.Fatalf("disabled set must use the normalised path, got %v", disabled)
	}
}

// TestValidRootsAllDisabled keeps the deny-all intent intact: the roots list is
// still non-empty (so the token is recognised as restricted), while every entry
// is in the disabled set. pkg/mcp turns that combination into denyAll.
func TestValidRootsAllDisabled(t *testing.T) {
	roots, disabled, err := validRoots([]AgentRootInput{
		{Path: "cloudreve://my/A", Enabled: false},
		{Path: "cloudreve://my/B", Enabled: false},
	})
	if err != nil {
		t.Fatalf("validRoots: %v", err)
	}
	if len(roots) != 2 {
		t.Fatalf("both folders must be kept, got %v", roots)
	}
	if len(disabled) != 2 {
		t.Fatalf("both folders must be marked disabled, got %v", disabled)
	}
}

// TestValidRootsDeduplicates guards the contradictory-state case: two rows
// normalising to the same URI cannot carry opposite enabled flags, so the first
// one wins.
func TestValidRootsDeduplicates(t *testing.T) {
	roots, disabled, err := validRoots([]AgentRootInput{
		{Path: "cloudreve://my/A", Enabled: true},
		{Path: "/A", Enabled: false},
	})
	if err != nil {
		t.Fatalf("validRoots: %v", err)
	}
	if len(roots) != 1 {
		t.Fatalf("duplicate must collapse, got %v", roots)
	}
	if len(disabled) != 0 {
		t.Fatalf("the first occurrence was enabled, so nothing is disabled, got %v", disabled)
	}
}

// TestValidRootsEmpty covers the "no restriction" contract: a blank list, or a
// list of only blank entries, means anywhere.
func TestValidRootsEmpty(t *testing.T) {
	if roots, disabled, err := validRoots(nil); err != nil || roots != nil || disabled != nil {
		t.Fatalf("nil input must stay nil, got %v %v %v", roots, disabled, err)
	}
	if roots, disabled, err := validRoots([]AgentRootInput{{Path: "  "}}); err != nil || roots != nil || disabled != nil {
		t.Fatalf("blank entries must collapse to nil, got %v %v %v", roots, disabled, err)
	}
}

// TestValidRootsRejectsGarbage makes sure a malformed URI is refused at the API
// boundary instead of becoming a permanently deny-all token later.
func TestValidRootsRejectsGarbage(t *testing.T) {
	if _, _, err := validRoots([]AgentRootInput{{Path: "cloudreve://unknown-fs/x", Enabled: true}}); err == nil {
		t.Fatal("an unknown filesystem must be rejected")
	}
}

// TestAgentRootInputUnmarshal accepts both wire shapes so an older cached
// frontend cannot silently send something the server misreads.
func TestAgentRootInputUnmarshal(t *testing.T) {
	var plain AgentRootInput
	if err := plain.UnmarshalJSON([]byte(`"cloudreve://my/A"`)); err != nil {
		t.Fatalf("string form: %v", err)
	}
	if plain.Path != "cloudreve://my/A" || !plain.Enabled {
		t.Fatalf("a bare string must default to enabled, got %+v", plain)
	}

	var object AgentRootInput
	if err := object.UnmarshalJSON([]byte(`{"path":"cloudreve://my/B","enabled":false}`)); err != nil {
		t.Fatalf("object form: %v", err)
	}
	if object.Path != "cloudreve://my/B" || object.Enabled {
		t.Fatalf("explicit enabled:false must be honoured, got %+v", object)
	}

	var omitted AgentRootInput
	if err := omitted.UnmarshalJSON([]byte(`{"path":"cloudreve://my/C"}`)); err != nil {
		t.Fatalf("object without enabled: %v", err)
	}
	if !omitted.Enabled {
		t.Fatal("a missing enabled flag must default to enabled")
	}
}
