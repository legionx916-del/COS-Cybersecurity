/**
 * Research phase — turns the request into an explicit, auditable research plan.
 * It cannot reach the network directly; any retrieval must arrive as a
 * capability request that the ISI kernel authorizes.
 */
export async function researchBrief(state, context) {
  const input = state.data.input ?? {};
  const question = String(input.question ?? input.query ?? input.message ?? '').trim();

  const brief = {
    question: question.slice(0, 2000),
    mode: context.mode.mode,
    subQuestions: deriveSubQuestions(question),
    allowedTools: Object.keys(context.mode.policies?.capabilities ?? {}),
    cloudAllowed: Boolean(context.mode.sandbox_policy?.cloud_models_allowed),
    citationPolicy: 'Every claim must name its source; unsourced claims are marked UNVERIFIED.',
  };

  return state.transition('research_brief', { researchBrief: brief }, [
    { stage: 'research_brief_ready', subQuestions: brief.subQuestions.length },
  ]);
}

export function deriveSubQuestions(question) {
  const cleaned = question.replace(/\s+/g, ' ').trim();
  if (!cleaned) return [];
  const base = cleaned.replace(/[?.!]+$/, '');
  return [
    `What is the current definition of ${base}?`,
    `What evidence supports or contradicts ${base}?`,
    `What are the security and governance implications of ${base}?`,
  ];
}

export const PHASES = Object.freeze({
  research_brief: researchBrief,
});
