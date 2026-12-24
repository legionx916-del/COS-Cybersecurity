/**
 * Pipeline Registry.
 *
 * Cognition modes are composable lists of phase names, not if/else chains.
 * A phase can be registered globally or scoped to one mode, so two modes may
 * both have a "memory_update" phase with different behaviour.
 */
export class PipelineRegistry {
  constructor() {
    this.globalPhases = new Map();
    this.scopedPhases = new Map();
    this.modePhases = new Map();
  }

  registerPhase(name, fn, { mode = null } = {}) {
    if (typeof name !== 'string' || name.length === 0) {
      throw new TypeError('Phase name must be a non-empty string');
    }
    if (typeof fn !== 'function') {
      throw new TypeError(`Phase "${name}" must be a function`);
    }

    if (mode === null) {
      this.globalPhases.set(name, fn);
    } else {
      if (!this.scopedPhases.has(mode)) this.scopedPhases.set(mode, new Map());
      this.scopedPhases.get(mode).set(name, fn);
    }
    return this;
  }

  registerPhases(phases = {}, options = {}) {
    for (const [name, fn] of Object.entries(phases)) {
      this.registerPhase(name, fn, options);
    }
    return this;
  }

  registerMode(modeName, phases) {
    if (typeof modeName !== 'string' || modeName.length === 0) {
      throw new TypeError('Mode name must be a non-empty string');
    }
    if (!Array.isArray(phases) || phases.length === 0) {
      throw new TypeError(`Mode "${modeName}" must declare at least one phase`);
    }
    this.modePhases.set(modeName, Object.freeze(phases.map((p) => String(p))));
    return this;
  }

  hasMode(modeName) {
    return this.modePhases.has(modeName);
  }

  modes() {
    return [...this.modePhases.keys()];
  }

  phasesFor(modeName) {
    return this.modePhases.get(modeName) ?? [];
  }

  resolvePhase(name, modeName) {
    return this.scopedPhases.get(modeName)?.get(name) ?? this.globalPhases.get(name) ?? null;
  }

  /**
   * Runs every phase of a mode in order, threading immutable state through.
   */
  async executeMode(modeName, initialState, context = {}) {
    const phases = this.modePhases.get(modeName);
    if (!phases) throw new Error(`Cognition mode ${modeName} not found.`);

    let currentState = initialState;

    for (const entry of phases) {
      const fn = typeof entry === 'function' ? entry : this.resolvePhase(entry, modeName);
      const phaseName = typeof entry === 'function' ? fn.name || 'anonymous' : entry;

      if (!fn) {
        throw new Error(`Phase "${phaseName}" is not registered for mode ${modeName}.`);
      }

      currentState = await fn(currentState, { ...context, phase: phaseName });

      if (!currentState || typeof currentState.transition !== 'function') {
        throw new TypeError(`Phase "${phaseName}" returned an invalid CognitionState.`);
      }
    }

    return currentState;
  }
}
