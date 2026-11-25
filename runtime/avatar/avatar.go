// Package avatar holds the structured configuration for Omnibot Buddy's 3D
// companion: a validated scene specification, a deterministic prompt-to-spec
// design director, an edition/age policy gate and an encrypted, versioned
// per-workspace store.
//
// The package never emits executable code. A design prompt produces a new
// value of Spec, which the renderer validates again before applying. Asset
// generation (images, stickers, GIFs) is not implemented here and is reported
// as unavailable rather than simulated.
package avatar

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Error kinds mapped onto HTTP status codes by the connector.
var (
	ErrInvalidRequest = errors.New("invalid avatar request")
	ErrNotFound       = errors.New("avatar version not found")
	ErrPolicy         = errors.New("avatar policy refused the request")
)

// Editions are product editions, not security boundaries by themselves. Age and
// jurisdiction remain policy attributes evaluated on top of the edition.
const (
	EditionBusiness = "business"
	EditionPersonal = "personal"
	EditionYouth    = "youth"
)

// Age bands are declarative in this milestone: the platform records what the
// workspace declares, it does not verify age. Verification is a later milestone.
const (
	AgeAdult = "adult"
	AgeTeen  = "teen"
	AgeYouth = "youth"
	AgeChild = "child"
)

// Forms the renderer can build procedurally.
const (
	FormHumanoid = "humanoid"
	FormAndroid  = "android"
	FormHologram = "hologram"
	FormOrb      = "orb"
	FormLiquid   = "liquid"
)

// Quality profiles map onto renderer budgets.
const (
	QualityUltra       = "ultra"
	QualityHigh        = "high"
	QualityBalanced    = "balanced"
	QualityPerformance = "performance"
	QualityMobile      = "mobile"
)

// Backgrounds the stage can draw.
const (
	BackgroundVoid   = "void"
	BackgroundGrid   = "grid"
	BackgroundNebula = "nebula"
)

// Palette is the material palette. Every colour is #rrggbb.
type Palette struct {
	Primary   string `json:"primary"`
	Secondary string `json:"secondary"`
	Accent    string `json:"accent"`
	Glow      string `json:"glow"`
}

// Build describes the body. Height is a multiplier around 1.0.
type Build struct {
	Height float64 `json:"height"`
	Frame  string  `json:"frame"` // slim | balanced | athletic | heavy
	Hair   string  `json:"hair"`  // none | short | long | crest
	Eyes   string  `json:"eyes"`  // glow | human | visor | none
	Outfit string  `json:"outfit"`
}

// Motion describes idle movement.
type Motion struct {
	Float     bool    `json:"float"`
	Amplitude float64 `json:"amplitude"`
	Speed     float64 `json:"speed"`
}

// Effects are renderer effects, not post-production claims.
type Effects struct {
	Particles      bool    `json:"particles"`
	ParticlesCount int     `json:"particles_count"`
	Scanlines      bool    `json:"scanlines"`
	Bloom          float64 `json:"bloom"`
	Trail          bool    `json:"trail"`
}

// Spec is the complete, validated scene specification for one companion.
type Spec struct {
	Format     string   `json:"format"`
	Edition    string   `json:"edition"`
	AgeBand    string   `json:"age_band"`
	Form       string   `json:"form"`
	Palette    Palette  `json:"palette"`
	Build      Build    `json:"build"`
	Motion     Motion   `json:"motion"`
	Effects    Effects  `json:"effects"`
	Background string   `json:"background"`
	Quality    string   `json:"quality"`
	ModelURL   string   `json:"model_url,omitempty"`
	Notes      []string `json:"notes,omitempty"`
}

// Change is one human-readable modification made by the design director.
type Change struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
	Note  string `json:"note,omitempty"`
}

// Version is one saved configuration with its provenance.
type Version struct {
	Revision int       `json:"revision"`
	Spec     Spec      `json:"spec"`
	Summary  string    `json:"summary"`
	Changes  []Change  `json:"changes,omitempty"`
	Actor    string    `json:"actor,omitempty"`
	At       time.Time `json:"at"`
}

// Data is the stored document for one workspace.
type Data struct {
	Format   string    `json:"format"`
	Current  int       `json:"current"`
	Versions []Version `json:"versions"`
}

// DefaultSpec returns a complete, valid starting companion.
func DefaultSpec() Spec {
	return Spec{
		Format:  "omnibot-avatar/v1",
		Edition: EditionBusiness,
		AgeBand: AgeAdult,
		Form:    FormHologram,
		Palette: Palette{
			Primary:   "#0b1220",
			Secondary: "#1f2937",
			Accent:    "#34d399",
			Glow:      "#22d3ee",
		},
		Build: Build{
			Height: 1,
			Frame:  "balanced",
			Hair:   "short",
			Eyes:   "glow",
			Outfit: "interface suit",
		},
		Motion:     Motion{Float: true, Amplitude: 0.08, Speed: 0.6},
		Effects:    Effects{Particles: true, ParticlesCount: 240, Scanlines: true, Bloom: 0.55},
		Background: BackgroundGrid,
		Quality:    QualityBalanced,
	}
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

// Normalize fills defaults, clamps the numeric fields and returns a complete
// spec. It does not reject: validation is a separate, strict step.
func Normalize(in Spec) Spec {
	out := in
	def := DefaultSpec()
	if out.Format == "" {
		out.Format = def.Format
	}
	if out.Edition == "" {
		out.Edition = def.Edition
	}
	if out.AgeBand == "" {
		out.AgeBand = def.AgeBand
	}
	if out.Form == "" {
		out.Form = def.Form
	}
	if out.Palette.Primary == "" {
		out.Palette.Primary = def.Palette.Primary
	}
	if out.Palette.Secondary == "" {
		out.Palette.Secondary = def.Palette.Secondary
	}
	if out.Palette.Accent == "" {
		out.Palette.Accent = def.Palette.Accent
	}
	if out.Palette.Glow == "" {
		out.Palette.Glow = def.Palette.Glow
	}
	if out.Build.Height == 0 {
		out.Build.Height = def.Build.Height
	}
	if out.Build.Frame == "" {
		out.Build.Frame = def.Build.Frame
	}
	if out.Build.Hair == "" {
		out.Build.Hair = def.Build.Hair
	}
	if out.Build.Eyes == "" {
		out.Build.Eyes = def.Build.Eyes
	}
	if out.Build.Outfit == "" {
		out.Build.Outfit = def.Build.Outfit
	}
	if out.Motion.Speed == 0 {
		out.Motion.Speed = def.Motion.Speed
	}
	if out.Motion.Amplitude == 0 {
		out.Motion.Amplitude = def.Motion.Amplitude
	}
	if out.Effects.ParticlesCount == 0 {
		out.Effects.ParticlesCount = def.Effects.ParticlesCount
	}
	if out.Effects.Bloom == 0 {
		out.Effects.Bloom = def.Effects.Bloom
	}
	if out.Background == "" {
		out.Background = def.Background
	}
	if out.Quality == "" {
		out.Quality = def.Quality
	}
	out.Build.Height = clamp(out.Build.Height, 0.75, 1.35)
	out.Motion.Amplitude = clamp(out.Motion.Amplitude, 0, 0.3)
	out.Motion.Speed = clamp(out.Motion.Speed, 0.1, 2.5)
	out.Effects.Bloom = clamp(out.Effects.Bloom, 0, 1.5)
	if out.Effects.ParticlesCount < 0 {
		out.Effects.ParticlesCount = 0
	}
	if out.Effects.ParticlesCount > 800 {
		out.Effects.ParticlesCount = 800
	}
	if out.Build.Outfit == "" {
		out.Build.Outfit = "interface suit"
	}
	out.Build.Outfit = truncate(out.Build.Outfit, 48)
	if out.ModelURL != "" && !validModelURL(out.ModelURL) {
		out.ModelURL = ""
		out.Notes = append(out.Notes, "model_url ignored: only https URLs or workspace-relative paths are accepted")
	}
	if len(out.Notes) > 8 {
		out.Notes = out.Notes[:8]
	}
	return out
}

// Validate rejects a spec the renderer cannot apply. It is deliberately strict:
// an unknown enum is an error, never a silent fallback.
func Validate(in Spec) error {
	if in.Format != "omnibot-avatar/v1" {
		return fmt.Errorf("%w: unsupported format %q", ErrInvalidRequest, in.Format)
	}
	if !oneOf(in.Edition, EditionBusiness, EditionPersonal, EditionYouth) {
		return fmt.Errorf("%w: unknown edition %q", ErrInvalidRequest, in.Edition)
	}
	if !oneOf(in.AgeBand, AgeAdult, AgeTeen, AgeYouth, AgeChild) {
		return fmt.Errorf("%w: unknown age band %q", ErrInvalidRequest, in.AgeBand)
	}
	if !oneOf(in.Form, FormHumanoid, FormAndroid, FormHologram, FormOrb, FormLiquid) {
		return fmt.Errorf("%w: unknown form %q", ErrInvalidRequest, in.Form)
	}
	if !oneOf(in.Build.Frame, "slim", "balanced", "athletic", "heavy") {
		return fmt.Errorf("%w: unknown frame %q", ErrInvalidRequest, in.Build.Frame)
	}
	if !oneOf(in.Build.Hair, "none", "short", "long", "crest") {
		return fmt.Errorf("%w: unknown hair %q", ErrInvalidRequest, in.Build.Hair)
	}
	if !oneOf(in.Build.Eyes, "glow", "human", "visor", "none") {
		return fmt.Errorf("%w: unknown eyes %q", ErrInvalidRequest, in.Build.Eyes)
	}
	if !oneOf(in.Background, BackgroundVoid, BackgroundGrid, BackgroundNebula) {
		return fmt.Errorf("%w: unknown background %q", ErrInvalidRequest, in.Background)
	}
	if !oneOf(in.Quality, QualityUltra, QualityHigh, QualityBalanced, QualityPerformance, QualityMobile) {
		return fmt.Errorf("%w: unknown quality %q", ErrInvalidRequest, in.Quality)
	}
	for name, colour := range map[string]string{
		"primary": in.Palette.Primary, "secondary": in.Palette.Secondary,
		"accent": in.Palette.Accent, "glow": in.Palette.Glow,
	} {
		if !colorPattern.MatchString(colour) {
			return fmt.Errorf("%w: %s colour %q must be #rrggbb", ErrInvalidRequest, name, colour)
		}
	}
	if in.Build.Height < 0.75 || in.Build.Height > 1.35 {
		return fmt.Errorf("%w: height %.2f is outside 0.75–1.35", ErrInvalidRequest, in.Build.Height)
	}
	if in.Motion.Speed < 0.1 || in.Motion.Speed > 2.5 {
		return fmt.Errorf("%w: speed %.2f is outside 0.1–2.5", ErrInvalidRequest, in.Motion.Speed)
	}
	if in.Motion.Amplitude < 0 || in.Motion.Amplitude > 0.3 {
		return fmt.Errorf("%w: amplitude %.2f is outside 0–0.3", ErrInvalidRequest, in.Motion.Amplitude)
	}
	if in.Effects.Bloom < 0 || in.Effects.Bloom > 1.5 {
		return fmt.Errorf("%w: bloom %.2f is outside 0–1.5", ErrInvalidRequest, in.Effects.Bloom)
	}
	if in.Effects.ParticlesCount < 0 || in.Effects.ParticlesCount > 800 {
		return fmt.Errorf("%w: particles_count %d is outside 0–800", ErrInvalidRequest, in.Effects.ParticlesCount)
	}
	if in.ModelURL != "" && !validModelURL(in.ModelURL) {
		return fmt.Errorf("%w: model_url must be https or a workspace-relative path", ErrInvalidRequest)
	}
	if len(in.Build.Outfit) > 48 {
		return fmt.Errorf("%w: outfit is too long", ErrInvalidRequest)
	}
	return nil
}

// Summary is a short human-readable label for a version list.
func (s Spec) Summary() string {
	parts := []string{s.Form, strings.TrimPrefix(s.Palette.Accent, "#") + " accent"}
	if s.Effects.Particles {
		parts = append(parts, "particles")
	}
	if s.Effects.Scanlines {
		parts = append(parts, "scanlines")
	}
	return truncate(strings.Join(parts, " · "), 90)
}

// Director turns a natural-language design request into concrete spec changes.
// It is deterministic on purpose: the same prompt and spec always produce the
// same result, and every change is shown to the operator.
type Director struct{}

// Design applies a prompt to the current spec.
func Design(prompt string, current Spec) (Spec, []Change) {
	current = Normalize(current)
	next := current
	text := strings.ToLower(strings.TrimSpace(prompt))
	changes := []Change{}

	set := func(field, from, to, note string) {
		if from == to {
			return
		}
		changes = append(changes, Change{Field: field, From: from, To: to, Note: note})
	}

	// Palette
	colours := []struct {
		words  []string
		hex    string
		accent string
		glow   string
	}{
		{[]string{"silver", "chrome", "platinum"}, "#c9d1d9", "#9aa4b2", "#e6edf3"},
		{[]string{"gold", "golden", "brass"}, "#d4a72c", "#f0c75e", "#ffd66b"},
		{[]string{"red", "crimson", "scarlet"}, "#b91c1c", "#ef4444", "#f87171"},
		{[]string{"blue", "azure", "cyan"}, "#1d4ed8", "#3b82f6", "#60a5fa"},
		{[]string{"emerald", "green"}, "#047857", "#10b981", "#34d399"},
		{[]string{"violet", "purple", "magenta"}, "#6d28d9", "#a855f7", "#c084fc"},
		{[]string{"black", "obsidian", "dark"}, "#0b0f14", "#111827", "#334155"},
		{[]string{"white", "ivory", "pearl"}, "#e5e7eb", "#f8fafc", "#ffffff"},
	}
	eyeContext := strings.Contains(text, "eye") && (strings.Contains(text, "glow") || strings.Contains(text, "circuit") || strings.Contains(text, "light"))
	eyeIndex := strings.Index(text, "eye")
	bestColour, bestScore := -1, 1<<30
	for index, colour := range colours {
		for _, word := range colour.words {
			at := strings.Index(text, word)
			if at < 0 {
				continue
			}
			score := at
			if eyeContext && eyeIndex >= 0 {
				score = at - eyeIndex
				if score < 0 {
					score = -score
				}
			}
			if score < bestScore {
				bestScore, bestColour = score, index
			}
		}
	}
	if bestColour >= 0 {
		colour := colours[bestColour]
		if eyeContext {
			set("palette.glow", next.Palette.Glow, colour.glow, "eye and circuit glow")
			next.Palette.Glow = colour.glow
			set("palette.accent", next.Palette.Accent, colour.accent, "accent follows the requested eye colour")
			next.Palette.Accent = colour.accent
		} else {
			set("palette.primary", next.Palette.Primary, colour.hex, "primary material")
			next.Palette.Primary = colour.hex
			set("palette.accent", next.Palette.Accent, colour.accent, "accent material")
			next.Palette.Accent = colour.accent
			next.Palette.Glow = colour.glow
		}
	}

	// Form
	forms := []struct {
		words []string
		form  string
	}{
		{[]string{"orb", "sphere", "ball"}, FormOrb},
		{[]string{"hologram", "holographic", "projection"}, FormHologram},
		{[]string{"android", "robot", "mech"}, FormAndroid},
		{[]string{"liquid", "fluid", "mercury"}, FormLiquid},
		{[]string{"human", "humanoid", "person", "character"}, FormHumanoid},
	}
	for _, entry := range forms {
		matched := false
		for _, word := range entry.words {
			if strings.Contains(text, word) {
				matched = true
				break
			}
		}
		if matched && entry.form != next.Form {
			set("form", next.Form, entry.form, "requested form")
			next.Form = entry.form
			break
		}
	}

	// Hair and outfit
	for _, entry := range []struct {
		words []string
		hair  string
	}{
		{[]string{"bald", "no hair"}, "none"},
		{[]string{"long hair", "long-haired"}, "long"},
		{[]string{"mohawk", "crest"}, "crest"},
		{[]string{"short hair", "short-haired"}, "short"},
	} {
		matched := false
		for _, word := range entry.words {
			if strings.Contains(text, word) {
				matched = true
			}
		}
		if matched && next.Build.Hair != entry.hair {
			set("build.hair", next.Build.Hair, entry.hair, "requested hair")
			next.Build.Hair = entry.hair
			break
		}
	}
	if strings.Contains(text, "armor") || strings.Contains(text, "armour") || strings.Contains(text, "suit") {
		outfit := "armour suit"
		if strings.Contains(text, "black") {
			outfit = "black armour"
		}
		if strings.Contains(text, "red") {
			outfit = "red armour"
		}
		set("build.outfit", next.Build.Outfit, outfit, "requested outfit")
		next.Build.Outfit = outfit
	}

	// Eyes
	for _, entry := range []struct {
		words []string
		eyes  string
	}{
		{[]string{"visor"}, "visor"},
		{[]string{"human eyes", "realistic eyes"}, "human"},
		{[]string{"no eyes"}, "none"},
		{[]string{"glowing eyes", "glowing blue eyes", "glowing red eyes", "glowing green eyes", "eye glow"}, "glow"},
	} {
		matched := false
		for _, word := range entry.words {
			if strings.Contains(text, word) {
				matched = true
			}
		}
		if matched && next.Build.Eyes != entry.eyes {
			set("build.eyes", next.Build.Eyes, entry.eyes, "requested eyes")
			next.Build.Eyes = entry.eyes
			break
		}
	}

	// Motion
	if strings.Contains(text, "float") || strings.Contains(text, "hover") || strings.Contains(text, "levitate") {
		if !next.Motion.Float {
			set("motion.float", "false", "true", "float in place")
			next.Motion.Float = true
		}
		if strings.Contains(text, "smooth") || strings.Contains(text, "gentle") || strings.Contains(text, "slow") {
			set("motion.speed", fmt.Sprintf("%.2f", next.Motion.Speed), "0.35", "smoother, slower idle")
			next.Motion.Speed = 0.35
			set("motion.amplitude", fmt.Sprintf("%.2f", next.Motion.Amplitude), "0.10", "wider float")
			next.Motion.Amplitude = 0.10
		}
	}
	if strings.Contains(text, "still") || strings.Contains(text, "stand still") {
		if next.Motion.Float {
			set("motion.float", "true", "false", "no floating")
			next.Motion.Float = false
		}
	}

	// Effects
	if strings.Contains(text, "particle") || strings.Contains(text, "spark") || strings.Contains(text, "energy") {
		if !next.Effects.Particles {
			set("effects.particles", "false", "true", "particle field")
			next.Effects.Particles = true
		}
		if next.Effects.ParticlesCount < 300 {
			set("effects.particles_count", fmt.Sprintf("%d", next.Effects.ParticlesCount), "360", "denser field")
			next.Effects.ParticlesCount = 360
		}
	}
	if strings.Contains(text, "scanline") || strings.Contains(text, "hologram") || strings.Contains(text, "holographic") {
		if !next.Effects.Scanlines {
			set("effects.scanlines", "false", "true", "holographic scanlines")
			next.Effects.Scanlines = true
		}
	}
	if strings.Contains(text, "glow") || strings.Contains(text, "bloom") {
		if next.Effects.Bloom < 0.8 {
			set("effects.bloom", fmt.Sprintf("%.2f", next.Effects.Bloom), "0.85", "stronger glow")
			next.Effects.Bloom = 0.85
		}
	}
	if strings.Contains(text, "trail") || strings.Contains(text, "streak") {
		if !next.Effects.Trail {
			set("effects.trail", "false", "true", "motion trail")
			next.Effects.Trail = true
		}
	}

	// Background and quality
	if strings.Contains(text, "nebula") || strings.Contains(text, "space") || strings.Contains(text, "stars") {
		if next.Background != BackgroundNebula {
			set("background", next.Background, BackgroundNebula, "space background")
			next.Background = BackgroundNebula
		}
	}
	if strings.Contains(text, "minimal") || strings.Contains(text, "clean") || strings.Contains(text, "plain") {
		if next.Background != BackgroundVoid {
			set("background", next.Background, BackgroundVoid, "minimal background")
			next.Background = BackgroundVoid
		}
		if next.Effects.Particles {
			set("effects.particles", "true", "false", "minimal effects")
			next.Effects.Particles = false
		}
	}
	if strings.Contains(text, "redesign") || strings.Contains(text, "completely new") || strings.Contains(text, "new look") || strings.Contains(text, "transform") {
		form := next.Form
		switch next.Form {
		case FormHumanoid:
			form = FormAndroid
		case FormAndroid:
			form = FormHologram
		case FormHologram:
			form = FormOrb
		case FormOrb:
			form = FormLiquid
		case FormLiquid:
			form = FormHumanoid
		}
		set("form", next.Form, form, "full redesign")
		next.Form = form
		palette := []struct{ primary, accent, glow string }{
			{"#0b0f14", "#f97316", "#fdba74"},
			{"#111827", "#22d3ee", "#67e8f9"},
			{"#1e1b4b", "#a78bfa", "#c4b5fd"},
			{"#052e2b", "#2dd4bf", "#99f6e4"},
		}
		index := len(prompt) % len(palette)
		choice := palette[index]
		set("palette.primary", next.Palette.Primary, choice.primary, "redesign palette")
		next.Palette.Primary = choice.primary
		set("palette.accent", next.Palette.Accent, choice.accent, "redesign palette")
		next.Palette.Accent = choice.accent
		next.Palette.Glow = choice.glow
		if !next.Effects.Particles {
			set("effects.particles", "false", "true", "redesign effects")
			next.Effects.Particles = true
		}
		next.Effects.Bloom = 0.9
		next.Effects.Scanlines = true
	}

	next = Normalize(next)
	return next, changes
}

// Decision is the policy result before a design prompt is applied.
type Decision struct {
	Allowed bool     `json:"allowed"`
	Reason  string   `json:"reason,omitempty"`
	Flags   []string `json:"flags,omitempty"`
	Review  bool     `json:"requires_review,omitempty"`
	Edition string   `json:"edition"`
	AgeBand string   `json:"age_band"`
}

var (
	sexualTerms = []string{"nude", "naked", "nsfw", "sexual", "explicit", "erotic", "lingerie", "fetish"}
	minorTerms  = []string{"child", "kid", "minor", "underage", "loli", "preteen", "little girl", "little boy"}
	likeness    = []string{"real person", "celebrity", "photograph of me", "my face", "my photo"}
)

// Evaluate applies the edition and age policy to a design request. It is a
// safety gate, not a legal certification.
func Evaluate(edition, ageBand, prompt string) Decision {
	edition = Normalize(Spec{Edition: edition, AgeBand: ageBand}).Edition
	ageBand = Normalize(Spec{Edition: edition, AgeBand: ageBand}).AgeBand
	decision := Decision{Allowed: true, Edition: edition, AgeBand: ageBand}
	text := strings.ToLower(prompt)
	minor := ageBand == AgeChild || ageBand == AgeYouth || ageBand == AgeTeen
	hasMinorWord := false
	for _, term := range minorTerms {
		if strings.Contains(text, term) {
			hasMinorWord = true
			break
		}
	}
	hasSexual := false
	for _, term := range sexualTerms {
		if strings.Contains(text, term) {
			hasSexual = true
			break
		}
	}
	if hasSexual && (minor || hasMinorWord) {
		return Decision{
			Allowed: false,
			Reason:  "sexualized depictions of minors are prohibited",
			Flags:   []string{"minor_safety"},
			Edition: edition, AgeBand: ageBand,
		}
	}
	if hasSexual && edition == EditionYouth {
		return Decision{
			Allowed: false,
			Reason:  "the youth edition does not generate sexualized content",
			Flags:   []string{"youth_content"},
			Edition: edition, AgeBand: ageBand,
		}
	}
	if hasMinorWord {
		decision.Flags = append(decision.Flags, "minor_subject")
		decision.Review = true
		if edition == EditionBusiness {
			return Decision{
				Allowed: false,
				Reason:  "minor characters require the youth edition and guardian authorization",
				Flags:   []string{"minor_subject", "edition_mismatch"},
				Edition: edition, AgeBand: ageBand,
			}
		}
	}
	for _, term := range likeness {
		if strings.Contains(text, term) {
			if !strings.Contains(text, "authorized") && !strings.Contains(text, "consent") && !strings.Contains(text, "licensed") {
				return Decision{
					Allowed: false,
					Reason:  "using a real person's likeness needs recorded authorization",
					Flags:   []string{"likeness_unauthorized"},
					Edition: edition, AgeBand: ageBand,
				}
			}
			decision.Flags = append(decision.Flags, "likeness_authorized")
		}
	}
	if len(decision.Flags) > 0 {
		decision.Reason = "allowed with review flags: " + strings.Join(decision.Flags, ", ")
	}
	return decision
}

// Capabilities describes what an edition exposes. Missing capabilities are
// disabled in the UI rather than simulated.
func Capabilities(edition string) map[string]bool {
	base := map[string]bool{
		"3d_avatar":               true,
		"appearance":              true,
		"animations":              true,
		"effects":                 true,
		"version_history":         true,
		"asset_generation":        false, // not implemented in this milestone
		"image_upload":            false, // not implemented in this milestone
		"voice":                   false, // not implemented in this milestone
		"external_sharing":        false,
		"commercial_assets":       false,
		"team_management":         false,
		"unrestricted_generation": false,
	}
	switch edition {
	case EditionBusiness:
		base["commercial_assets"] = true
		base["team_management"] = true
	case EditionPersonal:
		base["external_sharing"] = false
	case EditionYouth:
		base["appearance"] = false
		base["effects"] = false
	}
	return base
}

// Store persists one workspace's avatar versions in its own encrypted file.
type Store interface {
	Snapshot() (*Data, error)
	Update(fn func(*Data) error) error
}

const (
	storeAAD    = "cos-isi-avatar-store-v1"
	storeKeyAAD = "cos-isi-avatar-store-key-v1"
	maxVersions = 30
)

type envelope struct {
	Version    int    `json:"version"`
	Cipher     string `json:"cipher"`
	Data       string `json:"data"`
	WrappedKey string `json:"wrapped_key,omitempty"`
	WrapNonce  string `json:"wrap_nonce,omitempty"`
}

// EncryptedStore is an AES-256-GCM document store with its own data key wrapped
// by the workspace master key, matching the conversation store's envelope.
type EncryptedStore struct {
	mu     sync.Mutex
	path   string
	master cipher.AEAD
	dek    []byte
}

func NewEncryptedStore(path string, key []byte) (*EncryptedStore, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("avatar store key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create avatar directory: %w", err)
		}
	}
	store := &EncryptedStore{path: path, master: aead}
	if _, err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func emptyData() *Data {
	return &Data{Format: "omnibot-avatar-store/v1", Versions: []Version{}}
}

func cloneData(in *Data) *Data {
	if in == nil {
		return emptyData()
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return emptyData()
	}
	out := emptyData()
	if err := json.Unmarshal(raw, out); err != nil {
		return emptyData()
	}
	if out.Versions == nil {
		out.Versions = []Version{}
	}
	return out
}

func (s *EncryptedStore) load() (*Data, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyData(), nil
	}
	if err != nil {
		return nil, err
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("avatar store is not valid JSON: %w", err)
	}
	if env.Cipher != "aes-256-gcm" {
		return nil, fmt.Errorf("unsupported avatar store cipher %q", env.Cipher)
	}
	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, err
	}
	if len(blob) < 12 {
		return nil, errors.New("avatar store is truncated")
	}
	if env.WrappedKey != "" {
		wrapped, err := base64.StdEncoding.DecodeString(env.WrappedKey)
		if err != nil {
			return nil, err
		}
		wrapNonce, err := base64.StdEncoding.DecodeString(env.WrapNonce)
		if err != nil {
			return nil, err
		}
		if len(wrapped) < 12 || len(wrapNonce) != 12 {
			return nil, errors.New("avatar store has a malformed wrapped key")
		}
		dek, err := s.master.Open(nil, wrapNonce, wrapped, []byte(storeKeyAAD))
		if err != nil {
			return nil, errors.New("avatar store data key could not be unwrapped (wrong master key or corrupt file)")
		}
		if len(dek) != 32 {
			return nil, errors.New("avatar store data key has the wrong length")
		}
		block, err := aes.NewCipher(dek)
		if err != nil {
			return nil, err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		plain, err := aead.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
		if err != nil {
			return nil, errors.New("avatar store could not be decrypted (corrupt file)")
		}
		s.dek = append([]byte(nil), dek...)
		return decodeData(plain)
	}
	plain, err := s.master.Open(nil, blob[:12], blob[12:], []byte(storeAAD))
	if err != nil {
		return nil, errors.New("avatar store could not be decrypted (wrong master key or corrupt file)")
	}
	return decodeData(plain)
}

func decodeData(plain []byte) (*Data, error) {
	out := emptyData()
	if err := json.Unmarshal(plain, out); err != nil {
		return nil, err
	}
	if out.Versions == nil {
		out.Versions = []Version{}
	}
	return out, nil
}

func (s *EncryptedStore) save(data *Data) error {
	plain, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if s.dek == nil {
		dek := make([]byte, 32)
		if _, err := rand.Read(dek); err != nil {
			return err
		}
		s.dek = dek
	}
	block, err := aes.NewCipher(s.dek)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := aead.Seal(nil, nonce, plain, []byte(storeAAD))
	wrapNonce := make([]byte, 12)
	if _, err := rand.Read(wrapNonce); err != nil {
		return err
	}
	wrapped := s.master.Seal(nil, wrapNonce, s.dek, []byte(storeKeyAAD))
	env := envelope{
		Version:    2,
		Cipher:     "aes-256-gcm",
		Data:       base64.StdEncoding.EncodeToString(append(nonce, sealed...)),
		WrappedKey: base64.StdEncoding.EncodeToString(wrapped),
		WrapNonce:  base64.StdEncoding.EncodeToString(wrapNonce),
	}
	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Rotate re-encrypts the avatar versions under a fresh data key.
func (s *EncryptedStore) Rotate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		return err
	}
	s.dek = nil
	return s.save(current)
}

// KeyID is a short, non-secret fingerprint of the active data key.
func (s *EncryptedStore) KeyID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dek == nil {
		return "legacy-master-key"
	}
	sum := sha256.Sum256(s.dek)
	return hex.EncodeToString(sum[:6])
}

// Snapshot returns the stored versions.
func (s *EncryptedStore) Snapshot() (*Data, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Update applies fn to a copy and writes it atomically.
func (s *EncryptedStore) Update(fn func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		return err
	}
	next := cloneData(current)
	if err := fn(next); err != nil {
		return err
	}
	return s.save(next)
}

// Service operates on one workspace's store.
type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

// State is the complete avatar view for a workspace.
type State struct {
	Spec         Spec            `json:"spec"`
	Versions     []Version       `json:"versions"`
	Current      int             `json:"current"`
	Edition      string          `json:"edition"`
	AgeBand      string          `json:"age_band"`
	Capabilities map[string]bool `json:"capabilities"`
}

// Get returns the current spec, creating a default version on first read.
func (s *Service) Get(actor string) (State, error) {
	var state State
	err := s.store.Update(func(data *Data) error {
		if len(data.Versions) == 0 {
			spec := Normalize(DefaultSpec())
			version := Version{Revision: 1, Spec: spec, Summary: spec.Summary(), Actor: actor, At: time.Now().UTC()}
			data.Versions = []Version{version}
			data.Current = 1
		}
		current, ok := findVersion(data, data.Current)
		if !ok {
			data.Current = data.Versions[len(data.Versions)-1].Revision
			current = data.Versions[len(data.Versions)-1]
		}
		state = State{
			Spec:         current.Spec,
			Versions:     append([]Version(nil), data.Versions...),
			Current:      data.Current,
			Edition:      current.Spec.Edition,
			AgeBand:      current.Spec.AgeBand,
			Capabilities: Capabilities(current.Spec.Edition),
		}
		return nil
	})
	return state, err
}

// Save validates and stores a new version. Every save is a new revision, so
// undo is a restore rather than a destructive overwrite.
func (s *Service) Save(spec Spec, actor, summary string, changes []Change) (State, error) {
	spec = Normalize(spec)
	if err := Validate(spec); err != nil {
		return State{}, err
	}
	if summary == "" {
		summary = spec.Summary()
	}
	var state State
	err := s.store.Update(func(data *Data) error {
		revision := 1
		if len(data.Versions) > 0 {
			revision = data.Versions[len(data.Versions)-1].Revision + 1
		}
		version := Version{Revision: revision, Spec: spec, Summary: truncate(summary, 120), Changes: changes, Actor: actor, At: time.Now().UTC()}
		data.Versions = append(data.Versions, version)
		if len(data.Versions) > maxVersions {
			data.Versions = data.Versions[len(data.Versions)-maxVersions:]
		}
		data.Current = revision
		state = State{
			Spec:         spec,
			Versions:     append([]Version(nil), data.Versions...),
			Current:      revision,
			Edition:      spec.Edition,
			AgeBand:      spec.AgeBand,
			Capabilities: Capabilities(spec.Edition),
		}
		return nil
	})
	return state, err
}

// Restore copies an earlier version forward as a new revision. History is never
// rewritten, so a restore is itself undoable.
func (s *Service) Restore(revision int, actor string) (State, error) {
	var target Version
	found := false
	if err := s.store.Update(func(data *Data) error {
		target, found = findVersion(data, revision)
		return nil
	}); err != nil {
		return State{}, err
	}
	if !found {
		return State{}, fmt.Errorf("%w: revision %d", ErrNotFound, revision)
	}
	spec := target.Spec
	return s.Save(spec, actor, "restored revision "+fmt.Sprintf("%d", revision), nil)
}

// Design applies a design prompt after policy evaluation and saves the result
// as a new version. It returns the decision even when it refuses, so the UI can
// explain why.
func (s *Service) Design(prompt, actor string) (State, []Change, Decision, error) {
	current, err := s.Get(actor)
	if err != nil {
		return State{}, nil, Decision{}, err
	}
	decision := Evaluate(current.Spec.Edition, current.Spec.AgeBand, prompt)
	if !decision.Allowed {
		return current, nil, decision, nil
	}
	if !Capabilities(current.Spec.Edition)["appearance"] {
		decision.Allowed = false
		decision.Reason = "this edition does not allow appearance changes"
		return current, nil, decision, nil
	}
	next, changes := Design(prompt, current.Spec)
	if len(changes) == 0 {
		decision.Reason = "no recognised visual change; the current configuration was kept"
		return current, nil, decision, nil
	}
	next.Edition = current.Spec.Edition
	next.AgeBand = current.Spec.AgeBand
	state, err := s.Save(next, actor, specSummary(changes), changes)
	return state, changes, decision, err
}

func specSummary(changes []Change) string {
	parts := make([]string, 0, len(changes))
	for _, change := range changes {
		parts = append(parts, change.Field+" → "+change.To)
	}
	return truncate(strings.Join(parts, ", "), 120)
}

func findVersion(data *Data, revision int) (Version, bool) {
	for _, version := range data.Versions {
		if version.Revision == revision {
			return version, true
		}
	}
	return Version{}, false
}

// Registry keeps one encrypted avatar store per workspace.
type Registry struct {
	mu     sync.Mutex
	dir    string
	key    []byte
	stores map[string]*EncryptedStore
}

var workspacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func NewRegistry(dir string, key []byte) (*Registry, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("avatar registry key must be 32 bytes, got %d", len(key))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create avatar registry: %w", err)
	}
	return &Registry{dir: dir, key: append([]byte(nil), key...), stores: map[string]*EncryptedStore{}}, nil
}

// Store returns the workspace's store, creating it on first use.
func (r *Registry) Store(workspaceID string) (*EncryptedStore, error) {
	if !workspacePattern.MatchString(workspaceID) {
		return nil, fmt.Errorf("%w: workspace id %q is not valid", ErrInvalidRequest, workspaceID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if store, ok := r.stores[workspaceID]; ok {
		return store, nil
	}
	store, err := NewEncryptedStore(filepath.Join(r.dir, workspaceID+".avatar.enc.json"), r.key)
	if err != nil {
		return nil, err
	}
	r.stores[workspaceID] = store
	return store, nil
}

// Rotate re-encrypts one workspace's avatar versions. A workspace with no
// avatar file yet is not created just to rotate it.
func (r *Registry) Rotate(workspaceID string) (string, string, error) {
	if !workspacePattern.MatchString(workspaceID) {
		return "", "", fmt.Errorf("%w: workspace id %q is not valid", ErrInvalidRequest, workspaceID)
	}
	path := filepath.Join(r.dir, workspaceID+".avatar.enc.json")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "not-created", "not-created", nil
	}
	store, err := r.Store(workspaceID)
	if err != nil {
		return "", "", err
	}
	before := store.KeyID()
	if err := store.Rotate(); err != nil {
		return before, "", err
	}
	return before, store.KeyID(), nil
}

// VersionCount reports how many revisions a workspace keeps, for preservation.
func (r *Registry) VersionCount(workspaceID string) (int, error) {
	store, err := r.Store(workspaceID)
	if err != nil {
		return 0, err
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		return 0, err
	}
	return len(snapshot.Versions), nil
}

// Service returns the avatar service for a workspace.
func (r *Registry) Service(workspaceID string) (*Service, error) {
	store, err := r.Store(workspaceID)
	if err != nil {
		return nil, err
	}
	return NewService(store), nil
}

func clamp(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

func validModelURL(raw string) bool {
	if len(raw) > 300 {
		return false
	}
	return strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "./")
}
