import { randomUUID } from 'node:crypto';

/**
 * Immutable Cognition State.
 *
 * Every phase reads the state it is given and returns a brand new instance via
 * transition(). Nothing is mutated in place, so a cognition run can be replayed,
 * diffed and audited phase by phase.
 */
export class CognitionState {
  #data;
  #logs;
  #traceId;

  constructor(seed = {}) {
    this.#data = Object.freeze({ ...(seed.data ?? {}) });
    this.#logs = Object.freeze([...(seed.logs ?? [])]);
    this.#traceId =
      seed.traceId ?? `cog_trace_${randomUUID().replace(/-/g, '').slice(0, 24)}`;
    Object.freeze(this);
  }

  static create(initialData = {}) {
    return new CognitionState({ data: initialData });
  }

  get data() {
    return this.#data;
  }

  get logs() {
    return this.#logs;
  }

  get traceId() {
    return this.#traceId;
  }

  /**
   * Returns a new state with explicit outputs merged in and log entries
   * appended. The current state is never modified.
   */
  transition(phaseName, explicitOutputs = {}, logEntries = []) {
    const updatedData = Object.freeze({ ...this.#data, ...explicitOutputs });
    const updatedLogs = Object.freeze([
      ...this.#logs,
      ...logEntries.map((entry) =>
        Object.freeze({ ...entry, phase: phaseName, timestamp: Date.now() }),
      ),
    ]);

    return new CognitionState({
      data: updatedData,
      logs: updatedLogs,
      traceId: this.#traceId,
    });
  }

  toJSON() {
    return {
      traceId: this.#traceId,
      data: this.#data,
      logs: this.#logs,
    };
  }
}
