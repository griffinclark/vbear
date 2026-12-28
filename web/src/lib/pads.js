import { topics } from './topics';

const order = new Intl.Collator('en', { sensitivity: 'base', numeric: true });

/** The folder of the skill that `path` supports, or '' for a file of its own. */
export function owningSkill(path, folders) {
  for (let at = path.lastIndexOf('/'); at > 0; at = path.lastIndexOf('/', at - 1)) {
    const folder = path.slice(0, at);
    if (folders.has(folder)) return folder;
  }
  return '';
}

/** Sorts a new file by its path, because its heading is still being typed. */
export const newFileName = (path) =>
  path
    .replace(/\/(?:SKILL|role)\.md$/, '')
    .split('/')
    .at(-1)
    .replace(/-/g, ' ');

/**
 * One pad per file, A to Z. A skill's supporting files travel with its pad.
 * `sortTitle` holds a file in place while its title changes.
 */
export function padList(files) {
  const pads = files.map((file) => ({ file, parts: [] }));
  const skills = new Map(
    pads.filter(({ file }) => file.kind === 'skill').map((pad) => [pad.file.path.slice(0, -'/SKILL.md'.length), pad])
  );
  const own = [];
  for (const pad of pads) {
    const owner = pad.file.kind === 'skill' ? '' : owningSkill(pad.file.path, skills);
    if (owner) skills.get(owner).parts.push(pad.file);
    else own.push(pad);
  }
  const name = (file) => file.sortTitle ?? file.title;
  const sort = (a, b) => order.compare(name(a), name(b)) || order.compare(a.path, b.path);
  for (const pad of own) pad.parts.sort(sort);
  return own.sort((a, b) => sort(a.file, b.file));
}

// How well a file fits the search. Every word has to be somewhere in it, and a
// word in the title says more than one in the text. 0 means it does not match.
function fit(file, term, content) {
  const title = file.title.toLowerCase();
  const path = file.path.toLowerCase();
  const text = (content || '').toLowerCase();
  const purpose = /^description: *(.+)$/m.exec(text)?.[1] || '';
  let score = title === term ? 100 : title.startsWith(term) ? 50 : 0;
  for (const word of term.split(/\s+/)) {
    if ((' ' + title).includes(' ' + word)) score += 8;
    else if (title.includes(word)) score += 6;
    else if (path.includes(word)) score += 4;
    else if (purpose.includes(word)) score += 2;
    else if (text.includes(word)) score += 1;
    else return 0;
  }
  return score;
}

/**
 * Whether a pad matches the filters, and how well. `part` is the supporting
 * file to open when it fits the search better than the pad's own file.
 */
export function matchPad({ file, parts }, { query, topic, type }, about, textOf = (item) => item.content) {
  if (type && file.group !== type) return null;
  if (topic && !about.get(file.path)?.includes(topic)) return null;
  const term = query.trim().toLowerCase();
  if (!term) return { score: 0 };
  let best = { score: fit(file, term, textOf(file)) };
  for (const part of parts) {
    const score = fit(part, term, textOf(part));
    if (score > best.score) best = { score, part };
  }
  return best.score ? best : null;
}

/** The first of the best matches: the pad that Enter opens. */
export function bestMatch(pads, matches) {
  let best;
  for (const pad of pads) {
    const match = matches.get(pad);
    if (match && (!best || match.score > matches.get(best).score)) best = pad;
  }
  return best;
}

const tone = (hue, light, chroma) => 'oklch(' + light + ' ' + chroma + ' ' + hue + ')';

/** The two ends of a pad's gradient. */
export function padColors(names = []) {
  const [first, second] = names.map((name) => topics[name].hue);
  if (first === undefined) return [tone(100, 0.76, 0.004), tone(100, 0.64, 0.004)];
  if (second === undefined) return [tone(first - 10, 0.84, 0.06), tone(first + 8, 0.7, 0.105)];
  return [tone(first, 0.79, 0.09), tone(second, 0.74, 0.1)];
}

const angles = [100, 135, 160, 200, 225, 260, 315, 45];

/** A file always gets the same slant, so neighbors on one topic still differ. */
export function padAngle(path) {
  let hash = 7;
  for (const letter of path) hash = (hash * 31 + letter.charCodeAt(0)) >>> 0;
  return angles[hash % angles.length];
}
