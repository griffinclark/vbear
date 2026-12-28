// The order and state of first-run setup. The server says what is done, so a
// reload or a run of vbear init in a terminal never repeats a step.

export const toolNames = { claude: 'Claude Code', codex: 'Codex' };
export const toolSites = { claude: 'https://claude.com/product/claude-code', codex: 'https://openai.com/codex/' };

const toolsIn = (tool) => (tool === 'both' ? ['claude', 'codex'] : tool ? [tool] : []);

/** The tools someone picked, in words. */
export const toolsNamed = (tool) =>
  toolsIn(tool)
    .map((command) => toolNames[command])
    .join(' and ');

export const usesCodex = (tool) => toolsIn(tool).includes('codex');

/** Codex follows a harness only in projects it was told about, so only Codex needs that step. */
export function setupSteps(tool) {
  return ['tool', 'rules', ...(tool ? toolsIn(tool) : ['connect']), ...(usesCodex(tool) ? ['project'] : []), 'try'];
}

export const agentIn = (state, command) => state.agents.find((agent) => agent.command === command);
export const projectAdded = (project) => ['registered', 'already_registered'].includes(project.status);

export function stepDone(step, tool, state) {
  if (step === 'tool') return Boolean(tool);
  if (step === 'rules') return Boolean(state.harness);
  if (step === 'project') return projectAdded(state.project);
  return Boolean(toolNames[step] && agentIn(state, step)?.connected);
}

/** The first step that still needs a press. `skipped` steps were put off. */
export const nextStep = (tool, state, skipped = []) =>
  setupSteps(tool).find((step) => step !== 'try' && !skipped.includes(step) && !stepDone(step, tool, state)) ?? 'try';

const numbers = ['no', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine'];
export const word = (n) => numbers[n] ?? String(n);
/** "two rules", "one skill" or "12 files". */
export const count = (n, thing) => word(n) + ' ' + thing + (n === 1 ? '' : 's');
export const sentence = (text) => text[0].toUpperCase() + text.slice(1);
