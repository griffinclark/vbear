import { unified } from 'unified';
import remarkParse from 'remark-parse';
import remarkGfm from 'remark-gfm';
import { isMap, isScalar, isSeq, parseDocument } from 'yaml';
import { editedBlock } from './notebookText';

export const fileKinds = {
  instructions: ['Instructions', 'Instructions'],
  context: ['Context', 'Context'],
  skill: ['Skill', 'Skills'],
  guide: ['Guide', 'Guides'],
  checklist: ['Checklist', 'Guides'],
  role: ['Managed subagent', 'Managed subagents'],
  tool: ['Tool', 'Tools'],
  hook: ['Hook', 'Tools'],
  config: ['Configuration', 'Configuration'],
  asset: ['Text asset', 'Other files'],
  other: ['File', 'Other files'],
};
export const groupOrder = [
  'Instructions',
  'Context',
  'Skills',
  'Guides',
  'Tools',
  'Managed subagents',
  'Configuration',
  'Other files',
];
export const roleSections = ['Assignment', 'Allowed actions', 'Handoff'];
const slugPattern = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
export function slugify(name) {
  return name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '');
}
const eolOf = (text) => text.match(/\r\n?|\n/)?.[0] || '\n';

/** The heading that names a Markdown file. A list of files has it before their text is here. */
export const headingOf = (file) =>
  typeof file.content === 'string'
    ? /^(?:\uFEFF)?# +([^\r\n]+)$/m.exec(file.content)?.[1]?.trim()
    : file.title;

export function fileInfo(file) {
  const { path, content = '' } = file;
  const name = path.split('/').at(-1);
  let kind = 'other';
  if (/^managed-subagents\/[^/]+\/role\.md$/i.test(path)) kind = 'role';
  else if (/^skills\/.+\/SKILL\.md$/.test(path)) kind = 'skill';
  else if (/^(?:AGENTS|CLAUDE|lifecycle)\.md$|^instructions\//i.test(path)) kind = 'instructions';
  else if (/^context\/|^context\.md$/i.test(path)) kind = 'context';
  else if (/(?:^|\/)hooks?\//i.test(path)) kind = 'hook';
  else if (/\.(?:yaml|yml|json)$/i.test(name)) kind = 'config';
  else if (/checklist/i.test(name) || (/\.md$/i.test(name) && /^\s*[-*+] \[[ xX]\] /m.test(content)))
    kind = 'checklist';
  else if (/\/assets\/|^assets\/|\/templates\/.*\.(html|txt)$/i.test(path)) kind = 'asset';
  else if (/\.md$/i.test(name)) kind = 'guide';
  else if (file.executable || /^tools\//.test(path) || /\.(?:py|sh|js|mjs|cjs|ts|sql|rb|go|rs)$/i.test(name))
    kind = 'tool';
  const heading = headingOf(file);
  let title = name;
  if (kind === 'skill' || kind === 'role') title = heading || path.split('/').at(-2);
  else if (path === 'AGENTS.md') title = 'Agent instructions';
  else if (/\.md$/i.test(path)) title = heading || name.replace(/\.md$/i, '').replace(/[-_]/g, ' ');
  return { ...file, kind, group: fileKinds[kind][1], title };
}

export function creationPath(kind, name) {
  const slug = slugify(name);
  if (!slug) return '';
  return {
    instructions: 'instructions/' + slug + '.md',
    context: 'context/' + slug + '.md',
    skill: 'skills/' + slug + '/SKILL.md',
    guide: 'guides/' + slug + '.md',
    checklist: 'guides/' + slug + '-checklist.md',
    role: 'managed-subagents/' + slug + '/role.md',
    tool: 'tools/' + slug + '.py',
    hook: 'tools/templates/hooks/' + slug,
    config: 'config/' + slug + '.json',
    asset: 'assets/' + slug + '.txt',
    other: slug + '.txt',
  }[kind];
}

export function validateNewPath(path, existing) {
  if (!path || path.length > 512 || !/^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$/.test(path))
    return 'Use a portable relative file path of up to 512 characters.';
  const parts = path.toLowerCase().split('/');
  if (
    parts.some(
      (part) =>
        !part ||
        part.length > 255 ||
        part.startsWith('.') ||
        part.endsWith('.') ||
        /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)/.test(part) ||
        /\.(sqlite3?|db|key|p12|pfx)$/.test(part)
    )
  )
    return 'This path contains a reserved or invalid name.';
  const lower = path.toLowerCase();
  if (parts[0] === 'skills' && parts.length === 3 && parts[2] === 'skill-source.json')
    return 'vbear writes this file itself. Choose another name.';
  if (
    parts[0] === 'state' ||
    ['project.md', 'project.json', 'telemetry.json', 'products.json'].includes(lower) ||
    (lower.endsWith('.pem') && !lower.endsWith('.pub.pem'))
  )
    return 'This path is reserved for private or checkout-specific files.';
  for (const item of existing) {
    const old = item.path.toLowerCase();
    if (
      ['primary', 'pinned'].includes(item.source) &&
      (/^skills\/.+\/skill\.md$/.test(old) || /^managed-subagents\/[^/]+\/role\.md$/.test(old)) &&
      lower.startsWith(old.slice(0, old.lastIndexOf('/') + 1))
    )
      return 'This package belongs to the inherited harness. Choose another path.';
    if (old === lower || old.startsWith(lower + '/') || lower.startsWith(old + '/'))
      return 'A file or directory already uses this path.';
    const left = item.path.split('/'),
      right = path.split('/');
    for (
      let i = 0;
      i < Math.min(left.length, right.length) - 1 && left[i].toLowerCase() === right[i].toLowerCase();
      i++
    ) {
      if (left[i] !== right[i]) return 'Use the existing capitalization for this directory.';
    }
  }
  return '';
}

export function createRoleDocument(name) {
  return '# ' + name + '\n\n## Assignment\n\n## Allowed actions\n\n## Handoff\n';
}

export function createDocument(kind, name, path, description = '') {
  if (kind === 'role') return createRoleDocument(name);
  if (kind === 'skill')
    return (
      '---\nname: ' +
      path.split('/').at(-2) +
      '\ndescription: ' +
      JSON.stringify(description.trim()) +
      '\n---\n\n# ' +
      name +
      '\n'
    );
  if (kind === 'checklist') return '# ' + name + '\n\n- [ ] First step\n';
  if (/\.md$/i.test(path)) return '# ' + name + '\n';
  if (/\.json$/i.test(path)) return '{}\n';
  if (/\.ya?ml$/i.test(path)) return '{}\n';
  if (kind === 'hook' || /\.sh$/.test(path)) return '#!/bin/sh\n';
  if (/\.py$/.test(path)) return '#!/usr/bin/env python3\n';
  return '';
}

// The body and header share one canonical source. All returned offsets refer to that source.
export function frontmatter(text) {
  const match = /^(?:\uFEFF)?---[ \t]*(?:\r\n|\n|\r)([\s\S]*?)^---[ \t]*(?:\r\n|\n|\r|$)/m.exec(text);
  if (!match || match.index !== 0) return null;
  const offset = match[0].indexOf(match[1], match[0].match(/\r\n?|\n/).index + 1);
  return { yaml: match[1], offset, end: match[0].length };
}

export function structuredFields(text, json = false) {
  try {
    if (json) JSON.parse(text.replace(/^\uFEFF/, ''));
    const doc = parseDocument(text, { schema: 'core', logLevel: 'silent', uniqueKeys: true });
    if (doc.errors.length) return { fields: [], error: doc.errors[0].message.split('\n')[0] };
    const fields = [];
    function walk(node, parts) {
      if (isMap(node)) {
        for (const entry of node.items)
          if (isScalar(entry.key)) walk(entry.value, [...parts, String(entry.key.value)]);
      } else if (isSeq(node)) {
        node.items.forEach((child, i) => walk(child, [...parts, i]));
      } else if (
        isScalar(node) &&
        node.range &&
        (node.value === null || ['string', 'number', 'boolean'].includes(typeof node.value))
      ) {
        fields.push({
          parts,
          value: node.value,
          start: node.range[0],
          end: node.range[1],
          style: node.type,
          comment: node.comment,
        });
      }
    }
    walk(doc.contents, []);
    return { fields, error: '', root: doc.contents };
  } catch (cause) {
    return { fields: [], error: cause.message };
  }
}

export function writeScalar(text, field, value, json = false, offset = 0) {
  const start = offset + field.start,
    end = offset + field.end;
  if (Object.is(field.value, value)) return text;
  let token = JSON.stringify(value);
  if (!json && typeof value === 'string') {
    if (field.style === 'QUOTE_SINGLE' && !/[\r\n]/.test(value))
      token = "'" + value.replace(/'/g, "''") + "'";
    else if (
      field.style === 'PLAIN' &&
      /^[\p{L}\p{N}_][\p{L}\p{N} ._\/-]*$/u.test(value) &&
      !/\s$/.test(value)
    ) {
      const test = parseDocument(value);
      if (!test.errors.length && test.contents?.value === value) token = value;
    }
    if (field.style === 'BLOCK_LITERAL' || field.style === 'BLOCK_FOLDED') {
      const block = text.slice(start, end);
      const headerComment = /^[^\r\n]*?([ \t]+#[^\r\n]*)/.exec(block)?.[1] || '';
      token += headerComment + (block.match(/(?:\r\n|\r|\n)$/)?.[0] || '');
    }
  }
  return text.slice(0, start) + token + text.slice(end);
}

export function replaceRange(text, range, next) {
  const value = editedBlock(text.slice(range.start, range.end), next, eolOf(text));
  return (
    text.slice(0, range.start) + (range.prefix || '') + value + (range.suffix || '') + text.slice(range.end)
  );
}

const markdownParser = unified().use(remarkParse).use(remarkGfm);

export function markdownTree(text) {
  const header = frontmatter(text);
  const offset = header?.end ?? (text.startsWith('\uFEFF') ? 1 : 0);
  return { children: markdownParser.parse(text.slice(offset)).children, offset };
}

// The portable role headings form a small source contract shared with the vbear program.
// Keep the original offsets so an edit cannot replace unknown sections or mixed line endings.
function roleLayout(text) {
  const newline = eolOf(text);
  const first = text.match(/^# ([^\r\n]*)/);
  const heading = first?.[1].trimEnd();
  const boundaries = [];
  let fence = null;
  for (const match of text.matchAll(/[^\r\n]*(?:\r\n|\n|\r|$)/g)) {
    const line = match[0].replace(/(?:\r\n|\r|\n)$/, '');
    const stripped = line.replace(/^[ \t]+|[ \t]+$/g, '');
    const mark = /^(`{3,}|~{3,})(.*)$/.exec(stripped);
    if (fence) {
      if (mark && mark[1][0] === fence[0] && mark[1].length >= fence.length && !mark[2].trim()) fence = null;
      continue;
    }
    if (mark) {
      fence = mark[1];
      continue;
    }
    if (stripped.startsWith('## '))
      boundaries.push({ label: stripped, start: match.index, end: match.index + line.length });
  }
  function body(start, end) {
    const raw = text.slice(start, end);
    const trimmed = raw.replace(/^(?:[ \t]*(?:\r\n|\r|\n))+/, '').replace(/(?:\r\n|\r|\n)[ \t\r\n]*$/, '');
    if (!trimmed) return { start, end: start, prefix: newline.repeat(2) };
    const at = start + raw.indexOf(trimmed);
    return { start: at, end: at + trimmed.length };
  }
  const fields = {
    'Role name': first ? { start: 2, end: 2 + heading.length } : null,
    Purpose: first ? body(first[0].length, boundaries[0]?.start ?? text.length) : null,
  };
  const order = [];
  for (const name of roleSections) fields[name] = null;
  boundaries.forEach((item, i) => {
    const name = roleSections.find((section) => item.label === '## ' + section);
    if (name) {
      order.push(name);
      if (!fields[name]) fields[name] = body(item.end, boundaries[i + 1]?.start ?? text.length);
    }
  });
  return { fields, order };
}

export function roleFields(text) {
  return roleLayout(text).fields;
}

export function writeRoleField(text, fields, name, value) {
  if (fields[name]) return replaceRange(text, fields[name], value);
  const nl = eolOf(text);
  if (name === 'Role name') return '# ' + value + nl + nl + text;
  if (name === 'Purpose') return '# Role' + nl + nl + value + nl + nl + text;
  return appendBlock(text, '## ' + name + nl + nl + value);
}

export function appendBlock(text, block) {
  const nl = eolOf(text);
  const gap =
    !text || /(?:\r\n|(?<!\r)\n|\r(?!\n)){2}$/.test(text) ? '' : /[\r\n]$/.test(text) ? nl : nl + nl;
  return text + gap + block.replace(/\r\n?|\n/g, nl) + nl;
}

export function checklistSteps(text, includeOrdinaryLists = false) {
  const { children, offset } = markdownTree(text);
  const sections = [];
  for (const node of children) {
    if (node.type !== 'list') continue;
    const list = [];
    for (const item of node.children) {
      const start = offset + item.position.start.offset,
        end = offset + item.position.end.offset;
      const line = text.slice(start, end);
      const prefix = /^(\s*(?:[-*+]|\d+[.)])[ \t]+(?:\[([ xX])\][ \t]*)?)/.exec(line);
      if (!prefix || (!includeOrdinaryLists && prefix[2] === undefined)) continue;
      // Nested content stays attached to the item when its first line is edited.
      const tail = line.slice(prefix[0].length).search(/[\r\n]/);
      const contentStart = start + prefix[0].length;
      list.push({
        start: contentStart,
        end: tail < 0 ? end : contentStart + tail,
        lineStart: start,
        itemEnd: end,
        checked: prefix[2] !== ' ',
        marker: prefix[1],
      });
    }
    if (list.length) sections.push(list);
  }
  return sections;
}

export function markdownTables(text) {
  const { children, offset } = markdownTree(text);
  return children
    .filter((node) => node.type === 'table')
    .map((table) => ({
      end: offset + table.position.end.offset,
      rows: table.children.map((row) => ({
        start: offset + row.position.start.offset,
        end: offset + row.position.end.offset,
        cells: row.children.map((cell) => {
          if (cell.children.length)
            return {
              start: offset + cell.children[0].position.start.offset,
              end: offset + cell.children.at(-1).position.end.offset,
            };
          const start = offset + cell.position.start.offset;
          const insertion = start + (text[start] === '|' ? 1 : 0);
          return { start: insertion, end: insertion };
        }),
      })),
    }));
}

export function validateWorkbenchFile(path, content, originalContent) {
  if (
    typeof content !== 'string' ||
    content.includes('\0') ||
    (content.isWellFormed && !content.isWellFormed())
  )
    return 'Use valid UTF-8 text without NUL characters.';
  if (/^managed-subagents\/(?:.*\/)?role\.md$/i.test(path)) {
    if (
      !/^managed-subagents\/[a-z0-9]+(?:-[a-z0-9]+)*\/role\.md$/.test(path) ||
      path.split('/')[1].length > 64
    )
      return 'Use a managed subagent name of up to 64 lowercase letters, digits and single hyphens.';
    const { fields, order } = roleLayout(content);
    if (!fields['Role name'] || order.join('\n') !== roleSections.join('\n'))
      return 'Use a title followed by Assignment, Allowed actions, and Handoff in that order.';
    const missing = Object.entries(fields).find(
      ([, range]) => !range || !content.slice(range.start, range.end).trim()
    );
    if (missing) return 'Complete ' + missing[0] + ' in the managed subagent definition.';
  }
  if (/^skills\/.+\/SKILL\.md$/.test(path)) {
    const header = frontmatter(content);
    if (!header) return 'Add YAML frontmatter with a name and description.';
    const parsed = structuredFields(header.yaml);
    if (parsed.error) return parsed.error;
    const name =
      parsed.fields.find((f) => f.parts.length === 1 && f.parts[0] === 'name')?.value ??
      path.split('/').at(-2);
    const description = parsed.fields.find(
      (f) => f.parts.length === 1 && f.parts[0] === 'description'
    )?.value;
    if (typeof name !== 'string' || !name.trim()) return 'Add a skill name.';
    if (!slugPattern.test(name) || name.length > 64) {
      const previous = typeof originalContent === 'string' && frontmatter(originalContent);
      const oldName =
        previous &&
        (structuredFields(previous.yaml).fields.find((f) => f.parts.length === 1 && f.parts[0] === 'name')
          ?.value ??
          path.split('/').at(-2));
      if (name !== oldName) return 'Use a lowercase skill name up to 64 characters, with single hyphens.';
    }
    if (typeof description !== 'string' || !description.trim()) return 'Add a skill description.';
  }
  if (/\.(?:ya?ml|json)$/i.test(path)) return structuredFields(content, /\.json$/i.test(path)).error;
  return '';
}
