export interface AvatarPalette {
  primary: string;
  secondary: string;
  accent: string;
  glow: string;
}

export interface AvatarBuild {
  height: number;
  frame: 'slim' | 'balanced' | 'athletic' | 'heavy';
  hair: 'none' | 'short' | 'long' | 'crest';
  eyes: 'glow' | 'human' | 'visor' | 'none';
  outfit: string;
}

export interface AvatarMotion {
  float: boolean;
  amplitude: number;
  speed: number;
}

export interface AvatarEffects {
  particles: boolean;
  particles_count: number;
  scanlines: boolean;
  bloom: number;
  trail: boolean;
}

export interface AvatarSpec {
  format: string;
  edition: 'business' | 'personal' | 'youth';
  age_band: 'adult' | 'teen' | 'youth' | 'child';
  form: 'humanoid' | 'android' | 'hologram' | 'orb' | 'liquid';
  palette: AvatarPalette;
  build: AvatarBuild;
  motion: AvatarMotion;
  effects: AvatarEffects;
  background: 'void' | 'grid' | 'nebula';
  quality: 'ultra' | 'high' | 'balanced' | 'performance' | 'mobile';
  model_url?: string;
  notes?: string[];
}

export interface AvatarChange {
  field: string;
  from: string;
  to: string;
  note?: string;
}

export interface AvatarVersion {
  revision: number;
  spec: AvatarSpec;
  summary: string;
  changes?: AvatarChange[];
  actor?: string;
  at: string;
}

export interface AvatarDecision {
  allowed: boolean;
  reason?: string;
  flags?: string[];
  requires_review?: boolean;
  edition: string;
  age_band: string;
}

export interface AvatarEngineInfo {
  name: string;
  webgl: boolean;
  webgpu: boolean;
  gltf_loader: boolean;
  procedural: boolean;
  detail?: string;
  assets: Record<string, boolean>;
}

export interface AvatarState {
  workspace: string;
  spec: AvatarSpec;
  versions: AvatarVersion[];
  current: number;
  edition: AvatarSpec['edition'];
  age_band: AvatarSpec['age_band'];
  capabilities: Record<string, boolean>;
  engine: AvatarEngineInfo;
  policy?: { disclaimer: string };
  decision?: AvatarDecision;
  changes?: AvatarChange[];
  result?: { applied: boolean; reason?: string; prompt?: string };
}

export type AvatarMood = 'idle' | 'listening' | 'thinking' | 'speaking' | 'celebrating' | 'alert';

export const DEFAULT_AVATAR: AvatarSpec = {
  format: 'omnibot-avatar/v1',
  edition: 'business',
  age_band: 'adult',
  form: 'hologram',
  palette: { primary: '#0b1220', secondary: '#1f2937', accent: '#34d399', glow: '#22d3ee' },
  build: { height: 1, frame: 'balanced', hair: 'short', eyes: 'glow', outfit: 'interface suit' },
  motion: { float: true, amplitude: 0.08, speed: 0.6 },
  effects: { particles: true, particles_count: 240, scanlines: true, bloom: 0.55, trail: false },
  background: 'grid',
  quality: 'balanced',
};
