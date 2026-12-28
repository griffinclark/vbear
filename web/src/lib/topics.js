// What a file is about, judged from its own words. Orange is missing from these
// hues on purpose: in the editor it only ever means edited or publishing.
export const topics = {
  fixing: {
    hue: 5,
    words:
      'bug bugs bugfix fix fixes repair broken break cause causes diagnose diagnosis incident incidents outage regression regressions problem problems failure failures error errors defect defects trace logging log wrong triage troubleshoot debug recovery',
  },
  writing: {
    hue: 95,
    words:
      'write writing written document documents documentation docs spec specs specification words wording text copy notes glossary explain report reports brief proposal prose readers style naming name names translate strings language sentences message messages presentation powerpoint slides',
  },
  shipping: {
    hue: 145,
    words:
      'release releases ship publish published publication deploy deployment version versions push commit branch worktree merge flags rollout migration migrate launch traffic lifecycle handoff update updates upgrade dependency install board',
  },
  design: {
    hue: 195,
    words:
      'people person user users customer customers feedback accessibility accessible design designs designer ui ux interface screen screens visual layout frontend onboarding usability human interaction input fields navigation display density mockup see hear',
  },
  checking: {
    hue: 245,
    words:
      'check checks checking test tests testing tested verify verified verification review reviews reviewer audit audits inspect qa validate validation evidence security secure adversarial suite measure performance speed slow latency benchmark load profile red-team attack',
  },
  building: {
    hue: 300,
    words:
      'build building feature features plan planning architecture architect api apis code refactor refactoring domain pattern patterns model schema data service services database implement implementation config configuration tool tools simplify subagent subagents delegate parallel agent agents',
  },
};
export const topicNames = Object.keys(topics);
const topicOf = new Map(topicNames.flatMap((name) => topics[name].words.split(' ').map((word) => [word, name])));

function addWords(counts, text, weight) {
  const words = text.toLowerCase().match(/[a-z][a-z-]*/g) || [];
  for (const word of words) {
    const name = topicOf.get(word);
    if (name) counts[name] += weight / Math.sqrt(words.length);
  }
}

// The name and title say most, then the description, then the body.
function countTopics({ path, content }) {
  const text = typeof content === 'string' ? content : '';
  const counts = Object.fromEntries(topicNames.map((name) => [name, 0]));
  const name = path
    .replace(/\/(?:SKILL|role)\.md$/, '')
    .split('/')
    .at(-1)
    .replace(/\.\w+$/, '')
    .replace(/[-_]/g, ' ');
  addWords(counts, name + ' ' + (/^# (.+)$/m.exec(text)?.[1] || ''), 4);
  addWords(counts, /^description: *(.+)$/m.exec(text)?.[1] || '', 3);
  addWords(counts, text.replace(/^---[\s\S]*?\n---/, ''), 1);
  return counts;
}

/** How much a typical file in this set says about each topic. */
export function topicAverage(files) {
  const all = files.map(countTopics);
  return Object.fromEntries(
    topicNames.map((name) => [name, all.reduce((sum, counts) => sum + counts[name], 0) / all.length || 1])
  );
}

/**
 * The one or two main topics of each file, by path. Files are compared with the
 * average, so a word that every file uses does not color them all.
 */
export function topicsFor(files, average = topicAverage(files)) {
  return new Map(
    files.map((file) => {
      const counts = countTopics(file);
      const best = topicNames
        .map((name) => {
          const above = Math.max(0, counts[name] - average[name] / 2);
          return { name, score: above / Math.sqrt(average[name] + 0.3) };
        })
        .filter((topic) => topic.score > 0.05)
        .sort((a, b) => b.score - a.score)
        .slice(0, 2);
      const total = best.reduce((sum, topic) => sum + topic.score, 0);
      return [file.path, best.filter((topic) => topic.score / total > 0.2).map((topic) => topic.name)];
    })
  );
}
