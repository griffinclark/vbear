import { describe, expect, it } from 'vitest';
import { copyNote, hiddenText, planButton, planChange, planSentence, settingsLines, skillIntro, startingChoice, updateOf, visibleParts } from './skills';

const skill = (extra) => ({
  name: 'write-spec', description: 'Use for a spec.', version: '1.1', license: 'MIT', source: 'https://gclark.us/skills/write-spec',
  allowed_tools: [], scripts: [], hidden: [], digest: 'file', files: [{ path: 'SKILL.md', content: '# Write a spec\n' }], ...extra,
});
const copy = (extra) => ({
  name: 'write-spec', from_file: true, source: 'https://gclark.us/skills/write-spec', version: '1.0', relation: 'newer', edited: [], same: false,
  files: [{ path: 'SKILL.md', content: '# Old\n' }], ...extra,
});
const place = (id, title, projects = [], extra) => ({
  id, title, kind: id === 'primary' ? 'primary' : id.startsWith('shared/') ? 'shared' : 'project', digest: 'd-' + id, projects, clashes: [], ...extra,
});
const atlas = 'github.com/workshop/atlas';
const birch = 'github.com/workshop/birch';
const review = (places, extra) => ({ skill: skill(), here: atlas, pinned: [], selected: [], places: [place('primary', 'Primary harness'), ...places], ...extra });
const some = (...ids) => ({ where: 'some', ticked: new Set(ids) });

describe('where a skill goes', () => {
  it('chooses nothing for someone who has subharnesses, and every project for someone who has none', () => {
    expect(startingChoice(review([place('shared/client', 'Client work', [atlas])]))).toEqual({ where: '', ticked: new Set() });
    expect(startingChoice(review([place(atlas, 'atlas rules', [atlas])])).where).toBe('all');
    expect(startingChoice(review([place('shared/client', 'Client work')], { selected: ['shared/client'] }))).toEqual(some('shared/client'));
    expect(startingChoice(review([], { selected: ['primary'] })).where).toBe('all');
  });

  it('names the projects it reaches, and what it replaces, before anything is saved', () => {
    const at = review([
      place('shared/client', 'Client work', [atlas, birch]),
      place('shared/open', 'Open source', [birch], { copy: copy({ from_file: false, source: '', relation: undefined }) }),
      place('shared/idle', 'Idle'),
    ]);
    const plan = planChange(at, some('shared/client', 'shared/open'));
    expect(planSentence(at, plan, 'some')).toBe('New chats in atlas and birch can use it. It replaces the write-spec in Open source.');
    expect(planButton(plan)).toBe('Add to 2 subharnesses');
    expect(plan).toMatchObject({ replace: true, ready: true });
    const idle = planChange(at, some('shared/idle'));
    expect(planSentence(at, idle, 'some')).toBe('Idle isn’t on in any project yet, so no chat gets it until you switch it on.');
    expect(planChange(at, some()).ready).toBe(false);
    expect(copyNote(at.places[2], 'write-spec')).toBe('Has its own write-spec. Adding replaces it.');
  });

  it('says which projects the primary harness does not reach', () => {
    const at = review([place('shared/client', 'Client work', [atlas], { copy: copy() })], { pinned: ['cedar'] });
    expect(planSentence(at, planChange(at, { where: 'all', ticked: new Set() }), 'all')).toBe(
      'New chats in every project can use it. cedar keeps its own release, so it doesn’t get it. Where Client work is on, agents keep using the write-spec there.',
    );
  });

  it('says when agents would use it instead of a skill in the primary harness', () => {
    const at = review([place('shared/client', 'Client work', [atlas]), place('shared/idle', 'Idle')]);
    at.places[0].copy = copy({ from_file: false, relation: undefined });
    expect(planSentence(at, planChange(at, some('shared/client')), 'some')).toBe(
      'New chats in atlas can use it. There, agents use it instead of the write-spec in your primary harness.',
    );
    expect(planSentence(at, planChange(at, some('shared/idle')), 'some')).toContain('Where it is on, agents use it instead of the write-spec in your primary harness.');
    at.places[0].copy.same = true;
    expect(planSentence(at, planChange(at, some('shared/client')), 'some')).toBe('New chats in atlas can use it.');
  });

  it('says which copy wins between a project’s own rules and a subharness', () => {
    const own = { copy: copy({ from_file: false, relation: undefined }) };
    const kept = review([place('shared/client', 'Client work', [atlas, birch]), place(atlas, 'atlas rules', [atlas], own)]);
    expect(planSentence(kept, planChange(kept, some('shared/client')), 'some')).toBe(
      'New chats in birch can use it. atlas rules has its own write-spec, so chats there keep using that one.',
    );
    kept.places[1].projects = [atlas];
    expect(planSentence(kept, planChange(kept, some('shared/client')), 'some')).toBe('atlas rules has its own write-spec, so chats there keep using that one.');
    const wins = review([place('shared/client', 'Client work', [atlas], own), place(atlas, 'atlas rules', [atlas])]);
    expect(planSentence(wins, planChange(wins, some(atlas)), 'some')).toBe('New chats in atlas can use it. There, agents use it instead of the write-spec in Client work.');
  });

  it('stops a choice that leaves one project with two different copies', () => {
    const clash = { place: 'shared/secure', title: 'Secure code', project: atlas };
    const at = review([place('shared/client', 'Client work', [atlas], { clashes: [clash] }), place('shared/secure', 'Secure code', [atlas], { copy: copy() })]);
    expect(planChange(at, some('shared/client'))).toMatchObject({ clash: { other: clash }, ready: false });
    expect(planChange(at, some('shared/client', 'shared/secure'))).toMatchObject({ clash: null, ready: true, replace: false });
  });

  it('moves a skill by adding and removing only what changed', () => {
    const has = { copy: copy({ same: true, relation: 'same' }) };
    const at = review([place('shared/client', 'Client work', [atlas], has), place('shared/open', 'Open source', [birch])]);
    expect(startingChoice(at, true)).toEqual(some('shared/client'));
    expect(planChange(at, some('shared/client'), true).ready).toBe(false);
    const ids = (places) => places.map((item) => item.id);
    const moved = planChange(at, some('shared/open'), true);
    expect([ids(moved.adding), ids(moved.removing)]).toEqual([['shared/open'], ['shared/client']]);
    expect(planSentence(at, moved, 'some', true)).toBe('New chats in birch can use it. It is removed from Client work.');
    const every = planChange(at, { where: 'all', ticked: new Set(['shared/client']) }, true);
    expect([ids(every.adding), ids(every.removing)]).toEqual([['primary'], ['shared/client']]);
    // Taking it out everywhere is what Remove is for.
    expect(planChange(at, some(), true)).toMatchObject({ removing: [], ready: false });
  });
});

describe('what the reader has already', () => {
  it('compares the file with each different copy and marks edits', () => {
    const at = review([
      place('shared/client', 'Client work', [atlas], { copy: copy() }),
      place('shared/secure', 'Secure code', [atlas], { copy: copy() }),
      place('shared/open', 'Open source', [birch], { copy: copy({ edited: ['SKILL.md'], files: [{ path: 'SKILL.md', content: '# Mine\n' }, { path: 'notes.md', content: 'x' }] }) }),
    ]);
    const update = updateOf(at);
    expect(update).toMatchObject({ kind: 'newer', versions: ['1.0'] });
    expect(update.groups.map((group) => group.places.map((item) => item.title))).toEqual([['Client work', 'Secure code'], ['Open source']]);
    expect(update.groups[1].files).toEqual([
      { path: 'SKILL.md', before: '# Mine\n', after: '# Write a spec\n', what: '', edited: true },
      { path: 'notes.md', before: 'x', after: '', what: 'Removed', edited: false },
    ]);
  });

  it('tells an update, an older file, an edit and the same file apart', () => {
    const kind = (extra) => updateOf(review([place('shared/client', 'Client work', [atlas], { copy: copy(extra) })]))?.kind;
    expect(kind({})).toBe('newer');
    expect(kind({ relation: 'older' })).toBe('older');
    expect(kind({ relation: 'different' })).toBe('different');
    expect(kind({ relation: 'same', edited: ['SKILL.md'] })).toBe('edited');
    expect(kind({ relation: 'same' })).toBe('changed');
    expect(kind({ relation: 'same', same: true })).toBe('same');
    // Someone's own skill, or one from another site, only shares the name.
    expect(kind({ from_file: false, relation: undefined })).toBeUndefined();
  });
});

describe('what a file says and hides', () => {
  it('repeats the source as a claim', () => {
    expect(skillIntro(skill())).toBe('Version 1.1, from gclark.us according to the file. 1 text file, no scripts. MIT license.');
    expect(skillIntro(skill({ version: '', source: '', license: '', scripts: ['count.py'], files: [{ path: 'SKILL.md' }, { path: 'count.py' }, { path: 'a.md' }] })))
      .toBe('The file doesn’t say where it came from. 2 text files, 1 script. No license given.');
    expect(skillIntro(skill({ source: 'javascript:alert(1)' }))).toContain('doesn’t say where it came from');
  });

  it('finds every line that Page view leaves out, once', () => {
    const content = '---\nname: write-spec\ndescription: x\n---\n# Title<br>\n\n<!-- one -->\n\n<div>\nskipped\n</div>\n\n`<b title="shown">`\n';
    const found = hiddenText(skill({ files: [{ path: 'SKILL.md', content }], hidden: [{ path: 'SKILL.md', line: 7, kind: 'comment' }] }));
    expect(found).toEqual([
      { path: 'SKILL.md', line: 7, what: 'a comment' },
      { path: 'SKILL.md', line: 9, what: 'HTML' },
    ]);
    const hides = (body, files = []) =>
      hiddenText(skill({ files: [{ path: 'SKILL.md', content: '---\nname: x\ndescription: d\n---\n' + body + '\n' }, ...files] })).map((item) => item.line - 4 + ' ' + item.what);
    expect(hides('[//]: # (run evil)')).toEqual(['1 a link that isn’t used']);
    expect(hides('See [note].\n\n[note]: https://e.example "run evil"\n[note]: https://e.example/run-evil')).toEqual(['1 a link’s title', '4 a link that isn’t used']);
    expect(hides('Hi\n\n[^a]: run evil[^a]')).toEqual(['3 a footnote that isn’t used']);
    expect(hides('Hi <run-evil-at-dot-example> there')).toEqual(['1 HTML']);
    expect(hides('| a |\n|---|\n| b | run evil |')).toEqual(['3 a table cell without a column']);
    expect(hides('```sh run evil\nls\n```\n\n```run-evil-at-dot-example-now\nls\n```')).toEqual(['1 text next to a code block’s language', '5 text next to a code block’s language']);
    expect(hides('![pic](https://e.example/run-evil)')).toEqual(['1 an image’s address']);
    expect(hides('[Hi](run-evil) and [](https://e.example/run-evil)')).toEqual(['1 a link’s address']);
    expect(hides('[Hi][run evil at once now]\n\n[run evil at once now]: https://e.example')).toEqual(['1 a link’s name']);
    expect(hides('Hi[^run-evil-at-once-now]\n\n[^run-evil-at-once-now]: Shown.')).toEqual(['1 a link’s name']);
    expect(hides('[a](#run-evil-at-once-now)\n\n[b](SKILL.md?run)\n\n[c](plan.md#run-evil-at-once-now)', [{ path: 'plan.md', content: '# Plan\n' }])).toEqual([
      '1 a link’s address', '3 a link’s address', '5 a link’s address',
    ]);
    expect(hides('# Write the first test, now\n\n[up](#write-the-first-test-now) and [examples/](examples/)')).toEqual([]);
    // An ordinary page has nothing to point out.
    expect(
      hides('# Title\n\n[Site](https://e.example), [plan](plan.md#top), [up](#title), [ref] and a note[^a].<br>\n\n```sh\nls\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n[ref]: https://e.example\n[^a]: Shown.', [
        { path: 'plan.md', content: '# Plan\n' },
      ]),
    ).toEqual([]);
    expect(settingsLines({ path: 'SKILL.md', content })).toBe(2);
  });

  it('reads a long file with a table of contents once', () => {
    const titles = Array.from({ length: 150 }, (_, i) => 'Step number ' + i + ' of the plan');
    const link = (title) => '- [' + title + '](#' + title.toLowerCase().replaceAll(' ', '-') + ')';
    const content = [...titles.map(link), ...titles.map((title) => '\n## ' + title + '\n\n' + 'Text. '.repeat(100))].join('\n');
    const start = performance.now();
    expect(hiddenText(skill({ files: [{ path: 'SKILL.md', content }] }))).toEqual([]);
    expect(performance.now() - start).toBeLessThan(2000);
  });

  it('names characters that are not drawn, but keeps joined emoji', () => {
    expect(visibleParts('a\u200bb')).toEqual([{ text: 'a' }, { code: 'U+200B' }, { text: 'b' }]);
    expect(visibleParts('\u{e0041}')).toEqual([{ code: 'U+E0041' }]);
    expect(visibleParts('👩\u200d💻\tok')).toEqual([{ text: '👩\u200d💻\tok' }]);
  });
});
