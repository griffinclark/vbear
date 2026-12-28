import { describe, expect, it } from 'vitest';
import { bestMatch, matchPad, newFileName, padAngle, padColors, padList } from './pads';
import { topicAverage, topicsFor } from './topics';
import { fileInfo } from './workbenchFiles';

const skill = (name, title, words) => ({
  path: 'skills/' + name + '/SKILL.md',
  content: '---\nname: ' + name + '\ndescription: ' + words + '\n---\n# ' + title + '\n\n' + words + '\n',
});

describe('topics', () => {
  const files = [
    skill('bugfix', 'Bugfix', 'Repair the defect, find its cause, then check it with a test.'),
    skill('publish', 'Publish', 'Push the branch, merge it and deploy the release.'),
    { path: 'zebra.txt', content: 'Nothing in here is about any of them.' },
  ];

  it('finds what a file is about from its own words', () => {
    const about = topicsFor(files);
    expect(about.get(files[0].path)[0]).toBe('fixing');
    expect(about.get(files[1].path)).toEqual(['shipping']);
    expect(about.get('zebra.txt')).toEqual([]);
  });

  it('names at most two topics', () => {
    const text = 'bug write release design test build';
    for (const names of topicsFor([skill('all', text, text)]).values()) expect(names.length).toBeLessThanOrEqual(2);
  });

  it('goes by the file name when there is no text yet', () => {
    const typical = topicAverage(files);
    expect(topicsFor([{ path: 'skills/deploy/SKILL.md' }], typical).get('skills/deploy/SKILL.md')).toEqual(['shipping']);
    expect(topicsFor([])).toEqual(new Map());
  });
});

describe('pads', () => {
  const files = ['zebra.md', 'skills/beta/SKILL.md', 'skills/beta/references/notes.md', 'step-10.sh', 'step-9.sh', 'Alpha.md'];
  const pads = padList(files.map((path) => fileInfo({ path, content: '' })));

  it('run A to Z in one list, whatever their type', () => {
    expect(pads.map((pad) => pad.file.path)).toEqual([
      'Alpha.md', 'skills/beta/SKILL.md', 'step-9.sh', 'step-10.sh', 'zebra.md',
    ]);
  });

  it('keep supporting files with their skill', () => {
    expect(pads[1].parts.map((file) => file.path)).toEqual(['skills/beta/references/notes.md']);
  });

  it('sort a new file by its path, so typing a heading does not move it', () => {
    const file = (title) => ({ ...fileInfo({ path: 'guides/middle-way.md', content: '# ' + title }), sortTitle: newFileName('guides/middle-way.md') });
    const place = (title) => padList([...pads.map((pad) => pad.file), file(title)]).findIndex((pad) => pad.file.path === 'guides/middle-way.md');
    expect(place('Aardvark')).toBe(place('Zulu'));
  });

  it('match when every filter does, and point to the supporting file that holds the words', () => {
    const about = new Map([['skills/beta/SKILL.md', ['fixing']]]);
    const none = { query: '', topic: '', type: '' };
    const beta = pads[1];
    expect(matchPad(beta, { ...none, topic: 'fixing', type: 'Skills' }, about)).toEqual({ score: 0 });
    expect(matchPad(beta, { ...none, topic: 'fixing', type: 'Tools' }, about)).toBeNull();
    expect(matchPad(beta, { ...none, topic: 'design' }, about)).toBeNull();
    expect(matchPad(beta, { ...none, query: 'NOTES' }, about).part.path).toBe('skills/beta/references/notes.md');
    expect(matchPad(beta, { ...none, query: 'beta' }, about).part).toBeUndefined();
  });

  it('find every word anywhere in a file, and put the closest title first', () => {
    const list = padList([
      { path: 'AGENTS.md', content: '# Rules\n\nUse the bugfix skill to fix bugs. Write release notes.' },
      skill('bugfix', 'Bugfix', 'Repair the defect.'),
      skill('bugfix-notes', 'Bugfix notes', 'Record what was done.'),
      skill('report', 'Report', 'Say what the bugfix changed.'),
    ].map(fileInfo));
    const best = (query) => {
      const matches = new Map(list.map((pad) => [pad, matchPad(pad, { query, topic: '', type: '' }, new Map())]).filter(([, match]) => match));
      return [bestMatch(list, matches)?.file.title, matches.size];
    };
    expect(best('bugfix')).toEqual(['Bugfix', 4]);
    expect(best('notes bugfix')).toEqual(['Bugfix notes', 2]);
    expect(best('repair')).toEqual(['Bugfix', 1]);
    expect(best('nowhere')).toEqual([undefined, 0]);
  });

  it('keep one slant and color for a file, and leave a file with no topic gray', () => {
    expect(padAngle('AGENTS.md')).toBe(padAngle('AGENTS.md'));
    expect(padColors([])).toEqual(padColors());
    expect(new Set([padColors([]), padColors(['fixing']), padColors(['fixing', 'design'])].map(String)).size).toBe(3);
  });
});
