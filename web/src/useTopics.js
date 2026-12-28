import { useEffect, useMemo, useRef, useState } from 'react';
import { topicAverage, topicsFor } from './lib/topics';

const none = [];

/**
 * Reads the text of each file once per revision, one file at a time, so that
 * opening a file never waits long. A file that cannot be read stays unknown and
 * is tried again when the list changes.
 */
function useTexts(files, read) {
  const [texts, setTexts] = useState(() => new Map());
  const [done, setDone] = useState('');
  // Finished reads, kept when the list changes before the rest are done.
  const found = useRef(new Map());
  const reader = useRef(read);
  reader.current = read;
  const wanted = files.map((file) => file.id).join('\n');
  useEffect(() => {
    let live = true;
    async function readAll() {
      for (const file of files) {
        if (found.current.has(file.id)) continue;
        try {
          const { content } = await reader.current(file);
          if (typeof content === 'string') found.current.set(file.id, content);
        } catch {
          // The page reports its own failures. This pad only stays gray.
        }
        if (!live) return;
      }
      // One update at the end, so pads take their colors together.
      setTexts((old) => (old.size === found.current.size ? old : new Map(found.current)));
      setDone(wanted);
    }
    void readAll();
    return () => {
      live = false;
    };
  }, [wanted]);
  return [texts, done !== wanted];
}

/**
 * What the files on a page say, for a page that lists them without their text.
 * Returns a Map by group of `topics`, a Map by path, and `textOf`, for searching.
 * Its `reading` is true until every file has been tried.
 * `digest` names the release most of the files come from, which takes one read.
 * A group with `own` files needs one read per file.
 */
export function useTopics({ client, digest, groups, read }) {
  const [release, setRelease] = useState(null);
  useEffect(() => {
    if (!digest) return;
    let live = true;
    Promise.resolve(client.read(digest)).then(
      (value) => live && setRelease({ digest, files: value?.files || none }),
      () => {}, // The page reports its own failures. Pads only stay gray.
    );
    return () => {
      live = false;
    };
  }, [client, digest]);
  const shared = release && release.digest === digest ? release.files : none;
  const files = groups
    .filter((group) => group.own)
    .flatMap((group) =>
      group.files.map((file) => ({ ...file, group: group.id, id: JSON.stringify([group.id, file.path, file.revision]) })),
    );
  const [texts, reading] = useTexts(files, read);
  return useMemo(() => {
    const typical = topicAverage(shared.length ? shared : files.map((file) => ({ ...file, content: texts.get(file.id) })));
    const known = new Map(shared.map((file) => [file.path, file]));
    const pages = new Map(
      groups.map((group) => {
        const textOf = (file) =>
          group.own
            ? texts.get(JSON.stringify([group.id, file.path, file.revision]))
            : known.get(file.path)?.content;
        const files = group.files.map((file) => ({ path: file.path, content: textOf(file) }));
        return [group.id, { topics: topicsFor(files, typical), textOf }];
      }),
    );
    return Object.assign(pages, { reading });
  }, [groups, shared, texts, reading]);
}
