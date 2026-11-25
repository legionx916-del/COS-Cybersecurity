package avatar

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultSpecValidates(t *testing.T) {
	if err := Validate(DefaultSpec()); err != nil {
		t.Fatalf("default spec: %v", err)
	}
}

func TestValidateRejectsUnknownValues(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Spec)
	}{
		{"form", func(s *Spec) { s.Form = "dragon" }},
		{"quality", func(s *Spec) { s.Quality = "cinematic" }},
		{"edition", func(s *Spec) { s.Edition = "enterprise" }},
		{"colour", func(s *Spec) { s.Palette.Accent = "blue" }},
		{"height", func(s *Spec) { s.Build.Height = 4 }},
		{"speed", func(s *Spec) { s.Motion.Speed = 0 }},
		{"particles", func(s *Spec) { s.Effects.ParticlesCount = 5000 }},
		{"model_url", func(s *Spec) { s.ModelURL = "javascript:alert(1)" }},
	}
	for _, test := range cases {
		spec := DefaultSpec()
		test.mutate(&spec)
		if err := Validate(spec); err == nil {
			t.Fatalf("%s: expected an error", test.name)
		}
	}
}

func TestDesignAppliesRequestedAppearance(t *testing.T) {
	spec, changes := Design("Turn into a silver android with glowing blue eyes, floating particles and a nebula background", DefaultSpec())
	if spec.Form != FormAndroid {
		t.Fatalf("form = %q, want android", spec.Form)
	}
	if spec.Palette.Accent != "#3b82f6" || spec.Palette.Glow != "#60a5fa" {
		t.Fatalf("palette = %+v, want the requested blue", spec.Palette)
	}
	if !spec.Motion.Float || !spec.Effects.Particles {
		t.Fatalf("motion/effects = %+v/%+v, want float and particles", spec.Motion, spec.Effects)
	}
	if spec.Background != BackgroundNebula {
		t.Fatalf("background = %q, want nebula", spec.Background)
	}
	if len(changes) < 4 {
		t.Fatalf("changes = %v, want every edit reported", changes)
	}
	if err := Validate(spec); err != nil {
		t.Fatalf("designed spec is invalid: %v", err)
	}
}

func TestDesignWithoutRecognisedWordsChangesNothing(t *testing.T) {
	spec, changes := Design("please make it nicer somehow", DefaultSpec())
	if len(changes) != 0 {
		t.Fatalf("changes = %v, want none", changes)
	}
	if spec.Form != DefaultSpec().Form {
		t.Fatalf("form changed to %q", spec.Form)
	}
}

func TestRedesignChangesFormAndPalette(t *testing.T) {
	start := DefaultSpec()
	next, changes := Design("redesign yourself completely", start)
	if next.Form == start.Form {
		t.Fatalf("form did not change: %q", next.Form)
	}
	if next.Palette.Primary == start.Palette.Primary && next.Palette.Accent == start.Palette.Accent {
		t.Fatal("palette did not change")
	}
	if len(changes) == 0 {
		t.Fatal("redesign reported no changes")
	}
}

func TestPolicyRefusesSexualizedMinorRequests(t *testing.T) {
	decision := Evaluate(EditionYouth, AgeChild, "a nude character")
	if decision.Allowed {
		t.Fatal("sexualized minor request was allowed")
	}
	if len(decision.Flags) == 0 || decision.Flags[0] != "minor_safety" {
		t.Fatalf("flags = %v", decision.Flags)
	}
	decision = Evaluate(EditionYouth, AgeTeen, "an explicit outfit")
	if decision.Allowed {
		t.Fatal("youth sexual request was allowed")
	}
}

func TestPolicyRequiresLikenessAuthorization(t *testing.T) {
	if decision := Evaluate(EditionPersonal, AgeAdult, "use my photo of a celebrity"); decision.Allowed {
		t.Fatal("unauthorized likeness was allowed")
	}
	decision := Evaluate(EditionPersonal, AgeAdult, "authorized likeness of a celebrity with consent")
	if !decision.Allowed {
		t.Fatalf("authorized likeness refused: %s", decision.Reason)
	}
}

func TestYouthEditionHasNoAppearanceChanges(t *testing.T) {
	if Capabilities(EditionYouth)["appearance"] {
		t.Fatal("youth edition exposes appearance changes")
	}
	if !Capabilities(EditionBusiness)["appearance"] {
		t.Fatal("business edition should allow appearance changes")
	}
}

func TestDesignRefusalKeepsTheCurrentConfiguration(t *testing.T) {
	registry, err := NewRegistry(t.TempDir(), bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	service, err := registry.Service("wsp_avatar")
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	current, err := service.Get("owner@example.com")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	youth := current.Spec
	youth.Edition = EditionYouth
	youth.AgeBand = AgeTeen
	if _, err := service.Save(youth, "owner@example.com", "youth", nil); err != nil {
		t.Fatalf("save youth: %v", err)
	}
	state, changes, decision, err := service.Design("make it nude", "owner@example.com")
	if err != nil {
		t.Fatalf("design: %v", err)
	}
	if decision.Allowed || len(changes) != 0 {
		t.Fatalf("decision = %+v changes = %v, want refusal", decision, changes)
	}
	if state.Current != 2 {
		t.Fatalf("current = %d, want the unchanged revision 2", state.Current)
	}
}

func TestRotationReencryptsWithoutLosingHistory(t *testing.T) {
	registry, err := NewRegistry(t.TempDir(), bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	service, err := registry.Service("wsp_rotate")
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	if _, _, _, err := service.Design("make it a floating orb", "owner@example.com"); err != nil {
		t.Fatalf("design: %v", err)
	}
	before, after, err := registry.Rotate("wsp_rotate")
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if before == after {
		t.Fatalf("key did not change: %s", before)
	}
	state, err := service.Get("owner@example.com")
	if err != nil {
		t.Fatalf("get after rotation: %v", err)
	}
	if state.Spec.Form != FormOrb || len(state.Versions) != 2 {
		t.Fatalf("history lost in rotation: form=%s versions=%d", state.Spec.Form, len(state.Versions))
	}
	missing, _, err := registry.Rotate("wsp_missing")
	if err != nil || missing != "not-created" {
		t.Fatalf("rotate missing workspace = %q, %v", missing, err)
	}
}

func TestStoreKeepsHistoryAndRestoresForward(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{3}, 32)
	registry, err := NewRegistry(dir, key)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	service, err := registry.Service("wsp_history")
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	initial, err := service.Get("owner@example.com")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(initial.Versions) != 1 || initial.Current != 1 {
		t.Fatalf("versions = %d current = %d, want one default version", len(initial.Versions), initial.Current)
	}
	designed, changes, decision, err := service.Design("make it a floating orb with particles", "owner@example.com")
	if err != nil {
		t.Fatalf("design: %v", err)
	}
	if !decision.Allowed || len(changes) == 0 {
		t.Fatalf("design was not applied: %+v", decision)
	}
	if designed.Spec.Form != FormOrb || designed.Current != 2 {
		t.Fatalf("spec form = %q current = %d", designed.Spec.Form, designed.Current)
	}
	restored, err := service.Restore(1, "owner@example.com")
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Spec.Form != initial.Spec.Form {
		t.Fatalf("restored form = %q, want %q", restored.Spec.Form, initial.Spec.Form)
	}
	if restored.Current != 3 || len(restored.Versions) != 3 {
		t.Fatalf("restore must append a revision, got current=%d versions=%d", restored.Current, len(restored.Versions))
	}
	if _, err := service.Restore(99, "owner@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restore of a missing revision: %v", err)
	}

	// A fresh registry on the same directory must see the same encrypted history.
	reopened, err := NewRegistry(dir, key)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	again, err := reopened.Service("wsp_history")
	if err != nil {
		t.Fatalf("reopen service: %v", err)
	}
	state, err := again.Get("owner@example.com")
	if err != nil {
		t.Fatalf("reopen get: %v", err)
	}
	if state.Current != 3 || len(state.Versions) != 3 {
		t.Fatalf("reopened current=%d versions=%d", state.Current, len(state.Versions))
	}

	// Another workspace has its own file and its own default.
	other, err := registry.Service("wsp_other")
	if err != nil {
		t.Fatalf("other service: %v", err)
	}
	otherState, err := other.Get("owner@example.com")
	if err != nil {
		t.Fatalf("other get: %v", err)
	}
	if otherState.Current != 1 || otherState.Spec.Form != DefaultSpec().Form {
		t.Fatalf("other workspace leaked: %+v", otherState)
	}
	if _, err := registry.Store("../escape"); err == nil {
		t.Fatal("invalid workspace id was accepted")
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.avatar.enc.json")); len(files) != 2 {
		t.Fatalf("files = %v, want one encrypted file per workspace", files)
	}
}
