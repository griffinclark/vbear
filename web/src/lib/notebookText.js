// Browser text controls use LF offsets. Apply only their actual edits to the
// original string so mixed line endings elsewhere in the file survive.
export function normalizedText(source) {
  return source.replace(/\r\n?/g, '\n');
}

export function applyTextChanges(source, changes) {
  const crlfs = source.matchAll(/\r\n/g);
  let match = crlfs.next();
  let extra = 0;
  function sourceOffset(offset) {
    while (!match.done && match.value.index - extra < offset) {
      extra++;
      match = crlfs.next();
    }
    return offset + extra;
  }
  let result = '';
  let previous = 0;
  const lineEnding = source.match(/\r\n?|\n/)?.[0] ?? '\n';
  for (const { from, to, insert } of changes) {
    const start = sourceOffset(from);
    const end = sourceOffset(to);
    result += source.slice(previous, start) + insert.replace(/\n/g, lineEnding);
    previous = end;
  }
  return result + source.slice(previous);
}

export function editedBlock(original, next, fallbackEnding) {
  const before = normalizedText(original);
  if (before === next) return original;
  let from = 0;
  while (from < before.length && from < next.length && before[from] === next[from]) from++;
  let to = before.length;
  let end = next.length;
  while (to > from && end > from && before[to - 1] === next[end - 1]) { to--; end--; }
  const insert = next.slice(from, end);
  if (!/[\r\n]/.test(original)) {
    return original.slice(0, from) + insert.replace(/\n/g, fallbackEnding) + original.slice(to);
  }
  return applyTextChanges(original, [{ from, to, insert }]);
}
