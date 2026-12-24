/**
 * Creative phase — fixes the brief before any model runs, so free-form output
 * still has an explicit, auditable contract.
 */
export async function creativeBrief(state, context) {
  const input = state.data.input ?? {};
  const prompt = String(input.prompt ?? input.message ?? input.question ?? '').trim();

  const brief = {
    prompt: prompt.slice(0, 2000),
    objective: String(input.objective ?? 'produce a coherent creative synthesis').slice(0, 500),
    tone: String(input.tone ?? 'confident, concrete, no filler').slice(0, 200),
    constraints: [
      'No fabricated citations or statistics.',
      'Post-verification runs before anything is stored in memory.',
      'Output length is bounded by the mode constraint budget.',
    ],
    maxWords: Number(context.mode.constraints?.maxWords ?? 400),
  };

  return state.transition('creative_brief', { creativeBrief: brief }, [
    { stage: 'creative_brief_ready', hasPrompt: brief.prompt.length > 0 },
  ]);
}

export const PHASES = Object.freeze({
  creative_brief: creativeBrief,
});
