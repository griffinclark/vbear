import { useEffect, useRef, useState } from 'react';

function publishedFiles(release, changes) {
  const paths = new Set(release.files.map((file) => file.path));
  const files = release.files.map((file) => changes.has(file.path) ? { ...file, content: changes.get(file.path) } : file);
  for (const [path, content] of changes) {
    if (!paths.has(path)) files.push({ path, content });
  }
  return files;
}

function samePublication(actual, intended) {
  if (actual.name !== intended.name || actual.version !== intended.version || actual.source !== intended.source ||
      actual.files.length !== intended.files.length) return false;
  const contents = new Map(actual.files.map((file) => [file.path, file]));
  return intended.files.every((file) => {
    const observed = contents.get(file.path);
    return observed?.content === file.content && Boolean(observed.executable) === Boolean(file.executable);
  });
}

// The draft belongs to the mounted workspace. Keep its exact snapshot until a
// deliberate publication or reconciliation, including while another view is open.
export function useNotebookDraft({ client, refresh, onPublished }) {
  const [draft, setDraft] = useState(null);
  const [merge, setMerge] = useState(null);
  const [busy, setBusy] = useState(false);
  const locked = useRef(false);
  const dirty = Boolean(draft);
  useEffect(() => {
    if (!dirty) return;
    function beforeUnload(event) { event.preventDefault(); event.returnValue = ''; }
    window.addEventListener('beforeunload', beforeUnload);
    return () => window.removeEventListener('beforeunload', beforeUnload);
  }, [dirty]);

  function edit(base, release, path, contents, publicationBase = base, primaryBase) {
    if (locked.current) return;
    setMerge(null);
    setDraft((previous) => {
      if (previous && previous.base !== base) return previous;
      const original = previous?.release || release;
      const file = original.files.find((item) => item.path === path);
      const changes = new Map(previous?.changes);
      if (file && contents === file.content) changes.delete(path);
      else changes.set(path, contents);
      return changes.size ? { base, originBase: previous?.originBase ?? base, publicationBase: previous?.publicationBase ?? publicationBase, primaryBase: previous?.primaryBase ?? primaryBase, release: original, changes } : null;
    });
  }

  function discard() {
    if (locked.current) return;
    setDraft(null); setMerge(null);
  }

  async function withLock(operation) {
    if (locked.current) throw new Error('Another draft action is still in progress.');
    locked.current = true; setBusy(true);
    try { return await operation(); }
    finally { locked.current = false; setBusy(false); }
  }

  async function publish(version, adopt = false) {
    return withLock(async () => {
      if (!draft || merge) throw new Error('Review your draft against the current release first.');
      const value = { ...draft.release, version, source: 'Edited in vbear from ' + draft.base,
        files: publishedFiles(draft.release, draft.changes) };
      let digest;
      try {
        ({ digest } = await client.publish(draft.publicationBase, value));
      } catch (cause) {
        // A duplicate version or a dropped response may follow a committed write.
        if (cause.status && cause.status < 500 && ![409, 412].includes(cause.status)) throw cause;
        const observed = await refresh().catch(() => null);
        for (const item of observed?.releases || []) {
          if (item.version !== version || (item.name && item.name !== value.name) ||
              (item.source && item.source !== value.source)) continue;
          const actual = await client.read(item.digest).catch(() => null);
          if (actual && samePublication(actual, value)) {
            digest = item.digest;
            break;
          }
        }
        if (!digest) throw cause;
      }
      if (!digest) throw new Error('The server returned no release receipt. Check version history before retrying.');
      try {
        if (adopt) await onPublished(digest, version, { primaryBase: draft.primaryBase });
        else await onPublished(digest, version);
      } finally {
        setDraft(null); setMerge(null);
      }
    });
  }

  function acceptMerge(next) {
    setDraft(next.changes.size ? { base: next.base, originBase: draft.originBase, publicationBase: next.base, primaryBase: draft.primaryBase, release: next.release, changes: next.changes } : null);
    setMerge(null);
  }

  async function reconcile() {
    return withLock(async () => {
      if (!draft) return;
      const index = await refresh();
      if (!index.current) throw new Error('The current release is unavailable. Your draft is still in this tab.');
      if (index.current === draft.publicationBase) { setMerge(null); return; }
      const release = await client.read(index.current);
      // A version explicitly started from an older selection keeps that edition's
      // entire file set. Review the new publication head before retrying the CAS.
      if (draft.base !== draft.publicationBase || release.name !== draft.release.name) {
        setDraft({ ...draft, publicationBase: index.current });
        setMerge(null);
       
        return;
      }
      const original = new Map(draft.release.files.map((file) => [file.path, file.content]));
      const latest = new Map(release.files.map((file) => [file.path, file.content]));
      const changes = new Map(draft.changes);
      const conflicts = [];
      for (const [path, text] of changes) {
        if (text === latest.get(path)) changes.delete(path);
        else if (original.get(path) !== latest.get(path)) conflicts.push({ path, latest: latest.get(path) ?? null });
      }
      const next = { base: index.current, release, changes, conflicts };
      if (conflicts.length) setMerge(next);
      else acceptMerge(next);
    });
  }

  function resolve(path, keepMine) {
    const conflict = merge?.conflicts.find((item) => item.path === path);
    if (!conflict || locked.current || (keepMine && conflict.latest === null)) return;
    const changes = new Map(merge.changes);
    if (!keepMine) changes.delete(path);
    const next = { ...merge, changes, conflicts: merge.conflicts.filter((item) => item.path !== path) };
    if (next.conflicts.length) setMerge(next);
    else acceptMerge(next);
  }

  return { draft, busy, edit, publish, reconcile, resolve, conflicts: merge?.conflicts, discard };
}
