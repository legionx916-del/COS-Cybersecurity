# Omnibot Buddy 3D Companion Engine v1

Date: 2026-11-25
Base checkpoint: `intelligence-engine-v1` (`d865bf5`)
Status: implemented, tested and browser-verified. Not deployed; nothing pushed.

## What this milestone adds

A real-time 3D companion inside `/assistant`: a Three.js WebGL scene, a validated
scene specification, a natural-language design director, encrypted per-workspace
version history and an edition/age policy gate. The assistant remains the
primary experience; the companion floats over it in a collapsible, draggable
studio and reacts to assistant activity.

**Not built in this milestone:** WebGPU rendering, image/sticker/GIF generation,
voice, lip-sync, facial blend shapes, IK, asset upload, multiple saved identities
per user, age verification and legal certification. The UI states these as
unavailable instead of simulating them.

## Backend — `runtime/avatar`

| Piece | Responsibility |
| --- | --- |
| `Spec` / `Normalize` / `Validate` | Strict, versioned scene contract: form, palette, build, motion, effects, background, quality, optional GLB URL. Unknown enums are rejected; numbers are clamped and bounded. |
| `Design` | Deterministic prompt → spec changes. Colour words, form, hair, outfit, eyes, float, particles, scanlines, glow, trail, background, quality and full redesign. Every change is returned with field, old value and new value. Unrecognised prompts change nothing. |
| `Evaluate` | Policy gate before any prompt is applied: sexualized-minor refusal, youth-edition restrictions, real-person likeness requiring recorded authorization, minor-subject review flags. |
| `Capabilities` | Per-edition feature flags (business / personal / youth). Missing capabilities are disabled, not emulated. |
| `EncryptedStore` / `Registry` | AES-256-GCM envelope with a per-workspace data key, atomic writes, 30-revision cap, rotate and key fingerprint. One file per workspace: `<workspace>.avatar.enc.json`. |
| `Service` | `Get` creates the default companion on first read; `Save`, `Design` and `Restore` always append a new revision. Restore never rewrites history, so it is itself undoable. |

## Connector API

```
GET    /v1/workspaces/{ws}/avatar                current spec + versions + capabilities + engine
GET    /v1/workspaces/{ws}/avatar/versions       revision list
POST   /v1/workspaces/{ws}/avatar/design         prompt → validated spec, change list, policy decision
PUT    /v1/workspaces/{ws}/avatar                manual spec save (new revision)
POST   /v1/workspaces/{ws}/avatar/restore        restore an earlier revision forward
```

`design` needs only `read`, like asking the assistant; manual `PUT`/`restore`
need `write`. The store is inventoried by the Preservation Manager and included
in workspace key rotation.

## Renderer — `components/AvatarStage.tsx`

- Three.js `WebGLRenderer` (WebGL2 observed in the browser), ACES tone mapping,
  sRGB output, responsive sizing with `ResizeObserver`, full disposal on unmount.
- Procedural characters built from geometry: capsule humanoid, android (plates,
  antenna, tip light), hologram (translucent shell + halo), orb (core, wireframe,
  transmission shell, three rotating rings) and liquid (high-metalness blob with
  wobble). Optional `model_url` uses `GLTFLoader`; a failed load keeps the
  procedural character.
- Lighting: hemisphere, key direction, accent and rim point lights. Background:
  grid, nebula starfield or void, with a floor disc.
- Effects: GPU particle field with additive glow texture, animated scanline
  shader, emissive trim, bloom intensity mapped to material emissive strength.
- Animation: float/hover, idle sway, blinking, pointer gaze, speaking gestures,
  thinking pose, celebration and alert pulse. Moods are driven by real assistant
  events (`thinking` while a turn runs, `celebrating` when the reply is verified,
  `alert` on failure).
- Quality profiles `ultra|high|balanced|performance|mobile` change device pixel
  ratio, antialiasing and particle density. `prefers-reduced-motion` disables
  floating.

## Studio — `components/AvatarStudio.tsx`

Collapsed floating companion over the assistant; expands to a draggable studio
with the live scene, prompt box, suggestion chips, applied/refused feedback,
quality and edition selectors, declared age band and revision history with
restore. All edits go through the validated API; no generated code is executed.

## Verification

| Check | Result |
| --- | --- |
| `gofmt -w runtime/avatar cmd/isi-connector` | clean |
| `go vet ./...` | exit 0 |
| `go test ./runtime/... ./cmd/...` | all packages pass, including the new avatar package and connector tests |
| `npm run typecheck` | exit 0 |
| `npm run build` | exit 0, all routes built |
| Live connector | avatar default, design, restore and versions respond; assistant still answers (`mode answered`, profile `local-stub-b`, `verified`, 2 tools) after the upgrade |
| Key rotation | `assistant 07a3cfabb0a1 → bd0ece45cfec`, `avatar 32d20033b7b1 → 07b818097fb5`; avatar still readable with 4 revisions |
| Preservation | `Avatar configuration (default)` present, `{versions: 4}` |
| Browser | WebGL2, 10,744 triangles for the hologram; after a studio prompt, form `android`, 8,556 triangles, notice “Applied 5 changes as revision 4” |

Tests cover: default spec validity, rejection of unknown enums/bad colours/out-of-range numbers/`javascript:` model URLs, prompt-driven appearance, no-op prompts, redesign, sexualized-minor refusal, youth-edition restriction, likeness authorization, capability gating, refusal leaving the current revision untouched, version history, forward restore, encrypted reload, workspace isolation, invalid workspace ids, per-workspace files, connector versioning/restore, policy refusal before storage, and read-role design with write-role manual save denied.

Screenshots: `artifacts/screenshots/avatar-studio-v1.png` (hologram) and
`artifacts/screenshots/avatar-studio-android.png` (android after prompt).

## Limits and honest gaps

- **WebGPU is not enabled.** The engine advertises `webgpu: false`; the scene runs
  on WebGL2. A WebGPU renderer would be a separate, verified port.
- **No bundled GLB/VRM character.** The default companion is procedural geometry,
  which is real 3D but stylised, not a photoreal humanoid. `model_url` accepts an
  https GLB/glTF path and the loader is wired, but no model asset ships and the
  load path was not exercised in the browser.
- **No asset generation, upload, stickers, GIFs, voice or lip-sync.** The API and
  UI report these as unavailable. No provider was called.
- **No facial blend shapes, skeletal rig, IK or physics secondary motion.** Limbs
  are transformed groups; motion is procedural.
- **One companion per workspace.** Per-user identities, asset libraries and
  import/export are not implemented.
- **Editions are product configuration, not a security boundary.** The policy
  gate refuses unsafe prompts and hides capabilities, but age is declared by the
  workspace, not verified; guardian consent, jurisdiction rules and legal review
  are not implemented. This is not a legal certification.
- **The studio overlays the assistant** rather than reflowing it; it is collapsed
  by default, minimisable and draggable, but on narrow screens it covers part of
  the right column while open.
- Client rendering needs WebGL; without it the canvas stays empty and the studio
  shows `starting` rather than a fake avatar.

## Rollback

Previous checkpoint: tag `intelligence-engine-v1` (`d865bf5`). Changes are
additive:

- New: `runtime/avatar/`, `cmd/isi-connector/avatar.go`,
  `cmd/isi-connector/avatar_test.go`, `components/AvatarStage.tsx`,
  `components/AvatarStudio.tsx`, `lib/avatar.ts`, `audit/avatar-engine-v1.md`.
- Modified: `cmd/isi-connector/main.go` (registry, route, import),
  `cmd/isi-connector/identity.go` (design permission + rotation),
  `cmd/isi-connector/preservation.go` (avatar inventory),
  `cmd/isi-connector/identity_test.go` (harness engine + avatar registry),
  `components/Assistant.tsx` (studio, moods), `package.json`/lockfile (three,
  @types/three).

Reverting the commit removes the companion; conversations, credentials and
business records are untouched, and `data/avatar` can be left in place.

## Preservation

```
ISI_KEY_FILE=/tmp/omni-assistant-live/master.key \
ISI_DATA_DIR=/tmp/omni-assistant-live \
./scripts/isi-preserve.sh --snapshot
```
