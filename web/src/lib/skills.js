import { fileLink } from './harness';
import { listNames, projectNames } from './layers';
import { frontmatter, markdownTree } from './workbenchFiles';

/** The file in which vbear remembers where a skill came from. */
export const isSkillSource = (path) => /^skills\/[^/]+\/skill-source\.json$/.test(path);

export function hostOf(source) {
  try {
    const { protocol, host } = new URL(source);
    return /^https?:$/.test(protocol) ? host : '';
  } catch {
    return '';
  }
}

const count = (n, one) => n + ' ' + one + (n === 1 ? '' : 's');
const has = (place) => Boolean(place.copy?.same);

/** What the file says about itself. vbear can't check any of it. */
export function skillIntro(skill) {
  const host = hostOf(skill.source);
  const version = skill.version && 'Version ' + skill.version;
  const scripts = skill.scripts.length;
  const texts = skill.files.length - scripts;
  return [
    host
      ? (version ? version + ', from ' : 'From ') + host + ' according to the file.'
      : (version ? version + '. ' : '') + 'The file doesn’t say where it came from.',
    [texts && count(texts, 'text file'), scripts ? count(scripts, 'script') : 'no scripts'].filter(Boolean).join(', ') + '.',
    !skill.license ? 'No license given.' : skill.license + (/licen[cs]e/i.test(skill.license) ? '.' : ' license.'),
  ].join(' ');
}

const invisible =
  /[\u00ad\u034f\u061c\u115f\u1160\u180e\u200b-\u200f\u202a-\u202e\u2060-\u206f\u3164\ufeff\uffa0\u{e0000}-\u{e0fff}\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u;

/** A line of a file, with a name in place of each character that isn't drawn. */
export function visibleParts(line) {
  const parts = [];
  let text = '';
  let previous = '';
  for (const character of line) {
    // A joiner after an emoji builds a combined emoji.
    if (invisible.test(character) && !(character === '\u200d' && previous >= '\u2190')) {
      if (text) parts.push({ text });
      text = '';
      parts.push({ code: 'U+' + character.codePointAt(0).toString(16).toUpperCase().padStart(4, '0') });
    } else text += character;
    previous = character;
  }
  if (text) parts.push({ text });
  return parts;
}

const hiddenKinds = {
  comment: 'a comment',
  invisible: 'characters that aren’t drawn',
  html: 'HTML',
  link: 'a link’s address',
  title: 'a link’s title',
  label: 'a link’s name',
  image: 'an image’s address',
  definition: 'a link that isn’t used',
  footnote: 'a footnote that isn’t used',
  code: 'text next to a code block’s language',
  cell: 'a table cell without a column',
};

// Tags with nothing to read in them.
const plainTag =
  /^<\/?(?:a|abbr|b|blockquote|br|center|code|dd|del|details|div|dl|dt|em|h[1-6]|hr|i|img|ins|kbd|li|mark|ol|p|picture|pre|q|s|samp|section|small|span|strong|sub|summary|sup|table|tbody|td|tfoot|th|thead|tr|u|ul|var|wbr)\s*\/?>$/i;

/** Whether a part that names or points at something is long enough to say something. */
const wordy = (text) => text.length > 40 || text.split(/[^\p{L}\p{N}]+/u).filter(Boolean).length > 3;

const decoded = (text) => {
  try {
    return decodeURIComponent(text);
  } catch {
    return text;
  }
};

/** The anchors of a file's headings. */
function anchors(children) {
  const found = new Set();
  const visit = (node) => {
    if (node.type === 'heading')
      found.add(plainText(node).trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s/g, '-'));
    node.children?.forEach(visit);
  };
  children.forEach(visit);
  return found;
}

const plainText = (node) => (node.value ?? node.alt ?? '') + (node.children || []).map(plainText).join('');

/**
 * The parts of a Markdown file that Page view drops, as [node, kind] pairs.
 * `opens` says whether the page opens an address that isn't on the web.
 */
function leftOut(children, opens) {
  const found = [];
  const definitions = new Map();
  const footnotes = new Map();
  const collect = (node) => {
    const known = node.type === 'definition' ? definitions : node.type === 'footnoteDefinition' ? footnotes : null;
    // The first one with a name counts, as on the page.
    if (known && !known.has(node.identifier)) known.set(node.identifier, node);
    node.children?.forEach(collect);
  };
  children.forEach(collect);
  const used = new Set();
  const address = (node, url, title) => {
    // Pointing at a web link shows its address. Other links that go nowhere, and links without text, show nothing.
    const text = plainText(node).trim();
    if (!text || !(/^https?:\/\//i.test(url) || opens(url) || text === url || text === decoded(url))) found.push([node, 'link']);
    if (node.referenceType === 'full' && wordy(node.label)) found.push([node, 'label']);
    if (title) found.push([node, 'title']);
  };
  const visit = (node, columns) => {
    switch (node.type) {
      case 'definition':
      case 'footnoteDefinition':
        return;
      case 'html':
        if (!plainTag.test(node.value.trim())) found.push([node, 'html']);
        break;
      case 'code':
        if (node.meta || (node.lang && !/^[\w+#.-]{1,20}$/.test(node.lang))) found.push([node, 'code']);
        break;
      case 'link':
        address(node, node.url, node.title);
        break;
      case 'linkReference': {
        const target = definitions.get(node.identifier);
        used.add(target);
        if (target) address(node, target.url, target.title);
        break;
      }
      case 'image':
      case 'imageReference':
        found.push([node, 'image']);
        break;
      case 'footnoteReference': {
        const note = footnotes.get(node.identifier);
        if (wordy(node.label)) found.push([node, 'label']);
        if (note && !used.has(note)) {
          used.add(note);
          note.children.forEach((child) => visit(child));
        }
        break;
      }
      case 'tableRow':
        node.children.slice(columns).forEach((cell) => found.push([cell, 'cell']));
        node.children.slice(0, columns).forEach((cell) => visit(cell));
        return;
      default:
    }
    node.children?.forEach((child) => visit(child, node.type === 'table' ? node.align.length : undefined));
  };
  children.forEach((child) => visit(child));
  const unused = (node) => {
    if (node.type === 'definition' && !used.has(node)) found.push([node, 'definition']);
    else if (node.type === 'footnoteDefinition' && !used.has(node)) found.push([node, 'footnote']);
    else node.children?.forEach(unused);
  };
  children.forEach(unused);
  return found;
}

/** Text that the Page view leaves out, which an agent still reads. */
export function hiddenText(skill) {
  const found = new Map();
  const note = (path, line, kind) => {
    const key = path + ':' + line;
    if (!found.has(key)) found.set(key, { path, line, what: hiddenKinds[kind] || kind });
  };
  for (const item of skill.hidden) note(item.path, item.line, item.kind);
  const folder = 'skills/' + skill.name + '/';
  const files = skill.files.map((file) => ({ path: folder + file.path, content: file.content }));
  // A table of contents asks for the same file once for each heading.
  const known = new Map();
  const anchorsOf = (path) => {
    if (!known.has(path)) known.set(path, anchors(markdownTree(files.find((item) => item.path === path).content).children));
    return known.get(path);
  };
  for (const file of skill.files) {
    if (!/\.md$/i.test(file.path)) continue;
    const { children, offset } = markdownTree(file.content);
    const before = file.content.slice(0, offset).split('\n').length - 1;
    const opens = (url) => {
      const path = fileLink(folder + file.path, url, files);
      const [, query, anchor] = /^[^?#]*(\?[^#]*)?#?([^]*)$/.exec(url);
      if (!path || query) return false;
      const name = decoded(anchor);
      return !wordy(name) || anchorsOf(path).has(name);
    };
    for (const [node, kind] of leftOut(children, opens)) note(file.path, before + node.position.start.line, kind);
  }
  const order = skill.files.map((file) => file.path);
  return [...found.values()].sort((a, b) => order.indexOf(a.path) - order.indexOf(b.path) || a.line - b.line);
}

/** How many lines of settings a Markdown file starts with. Page view leaves them out. */
export function settingsLines(file) {
  const header = /\.md$/i.test(file.path) && frontmatter(file.content);
  return header ? header.yaml.split('\n').filter((line) => line.trim()).length : 0;
}

/** Whether a place is already ticked, and how, when the page opens. */
export function startingChoice(review, moving) {
  const primary = review.places.find((place) => place.kind === 'primary');
  const held = moving ? review.places.filter(has).map((place) => place.id) : review.selected;
  if (held.includes(primary.id)) return { where: 'all', ticked: new Set(held.filter((id) => id !== primary.id)) };
  if (held.length) return { where: 'some', ticked: new Set(held) };
  return { where: isFirst(review) && !has(primary) ? 'all' : '', ticked: new Set() };
}

/** Without subharnesses there is only this project to choose besides every project. */
export const isFirst = (review) =>
  !review.places.some((place) => place.kind === 'shared' || (place.kind === 'project' && place.id !== review.here));

export const target = ({ id, digest, projects }) => ({ place: id, digest, projects });

/** What saving a choice does, and what stops it. */
export function planChange(review, { where, ticked }, moving) {
  const primary = review.places.find((place) => place.kind === 'primary');
  const wanted =
    where === 'all' ? [primary] : where === 'some' ? review.places.filter((place) => place !== primary && ticked.has(place.id)) : [];
  const adding = wanted.filter((place) => !has(place));
  const removing =
    moving && wanted.length && !(where === 'all' && has(primary))
      ? review.places.filter((place) => has(place) && !wanted.includes(place))
      : [];
  const replaces = adding.filter((place) => place.copy);
  let clash = null;
  for (const place of adding) {
    const other = place.clashes.find((item) => !adding.some((one) => one.id === item.place));
    if (other) {
      clash = { place, other };
      break;
    }
  }
  // A project's own rules win, then shared subharnesses, then the primary harness.
  const others = review.places.filter((place) => place.copy && !has(place) && !adding.includes(place) && !removing.includes(place));
  const on = (kind, from) => others.filter((place) => place.kind === kind && place.projects.some((id) => adding.some((one) => one.kind === from && one.projects.includes(id))));
  const keeps = on('project', 'shared');
  const reach = [...new Set((moving ? wanted : adding).flatMap((place) => (place.kind === 'primary' ? [] : place.projects)))]
    .filter((id) => !keeps.some((place) => place.projects.includes(id)))
    .sort();
  return {
    all: where === 'all',
    wanted,
    adding,
    removing,
    replaces,
    clash,
    keeps,
    overrides: where === 'all' || !adding.length ? [] : [...others.filter((place) => place === primary), ...on('shared', 'project')],
    reach: projectNames(reach),
    replace: replaces.some((place) => place.copy.edited.length > 0 || place.copy.relation !== 'newer'),
    ready: adding.length + removing.length > 0 && !clash,
  };
}

const titles = (places) => listNames(places.map((place) => place.title));

/** The sentence above the button. */
export function planSentence(review, plan, where, moving) {
  const { name } = review.skill;
  const primary = review.places.find((place) => place.kind === 'primary');
  if (!plan.wanted.length) {
    if (!where) return 'Choose where agents should use it.';
    return moving ? 'Choose at least one place. To take it out everywhere, use Remove on its page.' : 'Choose at least one place.';
  }
  if (!plan.adding.length && !plan.removing.length)
    return moving ? 'Nothing changes yet.' : titles(plan.wanted) + (plan.wanted.length > 1 ? ' have' : ' has') + ' it already.';
  const said = [];
  if (plan.all) {
    said.push('New chats in every project can use it.');
    if (review.pinned.length)
      said.push(listNames(review.pinned) + (review.pinned.length > 1 ? ' keep their own releases, so they don’t' : ' keeps its own release, so it doesn’t') + ' get it.');
    const own = review.places.filter((place) => place !== primary && place.copy && !has(place));
    if (own.length) said.push('Where ' + titles(own) + (own.length > 1 ? ' are' : ' is') + ' on, agents keep using the ' + name + ' there.');
  } else if (plan.reach.length) said.push('New chats in ' + listNames(plan.reach) + ' can use it.');
  else if (!plan.keeps.length) said.push(titles(plan.wanted) + (plan.wanted.length > 1 ? ' aren’t' : ' isn’t') + ' on in any project yet, so no chat gets it until you switch it on.');
  if (plan.keeps.length)
    said.push(titles(plan.keeps) + (plan.keeps.length > 1 ? ' have their' : ' has its') + ' own ' + name + ', so chats there keep using that one.');
  if (plan.overrides.length && (plan.reach.length || !plan.keeps.length))
    said.push(
      (plan.reach.length ? 'There, agents' : 'Where it is on, agents') + ' use it instead of the ' + name + ' in ' +
        listNames(plan.overrides.map((place) => (place === primary ? 'your primary harness' : place.title))) + '.',
    );
  if (plan.replaces.length) said.push('It replaces the ' + name + ' in ' + titles(plan.replaces) + '.');
  if (plan.removing.length) said.push('It is removed from ' + titles(plan.removing) + '.');
  return said.join(' ');
}

export function planButton(plan, moving) {
  if (moving) return 'Save change';
  const { adding } = plan;
  if (!adding.length) return 'Add';
  if (plan.all) return 'Add to primary harness';
  if (adding.length === 1) return 'Add to ' + adding[0].title;
  return 'Add to ' + adding.length + (adding.every((place) => place.kind === 'shared') ? ' subharnesses' : ' places');
}

/** What a place has under this name already. */
export function copyNote(place, name) {
  const { copy } = place;
  if (!copy) return '';
  if (copy.same) return 'Has it already.';
  const host = hostOf(copy.source);
  const what = copy.relation && copy.version
    ? 'version ' + copy.version
    : copy.from_file && host
      ? 'a ' + name + ' from ' + host
      : 'its own ' + name;
  return 'Has ' + what + (copy.from_file && copy.edited.length ? ', with your edits' : '') + '. Adding replaces it.';
}

function changedFiles(before, after, edited) {
  const old = new Map(before.map((file) => [file.path, file]));
  const next = new Map(after.map((file) => [file.path, file]));
  const paths = [...next.keys(), ...[...old.keys()].filter((path) => !next.has(path))];
  return paths.flatMap((path) => {
    const a = old.get(path);
    const b = next.get(path);
    if (a?.content === b?.content && Boolean(a?.executable) === Boolean(b?.executable)) return [];
    return { path, before: a?.content ?? '', after: b?.content ?? '', what: !a ? 'New file' : !b ? 'Removed' : '', edited: edited.includes(path) };
  });
}

/**
 * How a file relates to the copies of the same skill that the reader has.
 * Null when they have none, so there is only something to add.
 */
export function updateOf(review) {
  const mine = review.places.filter((place) => place.copy?.from_file && place.copy.relation && !place.problem);
  if (!mine.length) return null;
  const places = mine.filter((place) => !has(place));
  if (!places.length) return { kind: 'same', places: mine, groups: [], edited: [] };
  const relations = places.map((place) => place.copy.relation);
  const edited = places.filter((place) => place.copy.edited.length);
  const kind = ['newer', 'older', 'different'].find((relation) => relations.includes(relation)) || (edited.length ? 'edited' : 'changed');
  const groups = [];
  for (const place of places) {
    const key = JSON.stringify(place.copy.files);
    const group = groups.find((item) => item.key === key);
    if (group) group.places.push(place);
    else
      groups.push({
        key,
        places: [place],
        version: place.copy.version,
        files: changedFiles(place.copy.files, review.skill.files, place.copy.edited),
      });
  }
  return { kind, places, groups, edited, versions: [...new Set(places.map((place) => place.copy.version).filter(Boolean))] };
}
