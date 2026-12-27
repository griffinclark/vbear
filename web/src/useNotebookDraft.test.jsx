import { act, renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { useNotebookDraft } from './useNotebookDraft';

it('reconciles a lost publish response only for the exact file bytes and modes', async () => {
  const base = { name: 'Atlas', version: '1', files: [
    { path: 'AGENTS.md', content: 'Read this.' },
    { path: 'tools/check.sh', content: 'exit 0\n', executable: true },
  ] };
  const saved = { ...base, version: '2', source: 'Edited in vbear from old',
    files: [{ ...base.files[0], content: 'Read this twice.' }, base.files[1]] };
  const error = new Error('Connection closed');
  const client = { publish: vi.fn().mockRejectedValue(error), read: vi.fn()
    .mockResolvedValueOnce({ ...saved, files: [saved.files[0], { ...saved.files[1], executable: false }] })
    .mockResolvedValueOnce(saved) };
  const refresh = async () => ({ current: 'new', releases: [{ version: '2', digest: 'new' }] });
  const onPublished = vi.fn();
  const { result } = renderHook(() => useNotebookDraft({ client, refresh, onPublished }));
  act(() => result.current.edit('old', base, 'AGENTS.md', saved.files[0].content));
  await act(async () => { await expect(result.current.publish('2')).rejects.toThrow('Connection closed'); });
  expect(onPublished).not.toHaveBeenCalled();
  expect(result.current.draft.changes.size).toBe(1);
  await act(async () => { await result.current.publish('2'); });
  expect(client.publish.mock.calls[1]).toEqual(client.publish.mock.calls[0]);
  expect(result.current.draft).toBeNull();
  expect(onPublished).toHaveBeenCalledWith('new', '2');
});

it('keeps the selected edition when a different release is published during review', async () => {
  const selected = { name: 'Personal', version: '3', files: [{ path: 'AGENTS.md', content: 'Personal rules.' }] };
  const head = { name: 'Team', version: '8', files: [{ path: 'team.md', content: 'Team rules.' }] };
  const client = { read: vi.fn().mockResolvedValue(head), publish: vi.fn().mockResolvedValue({ digest: 'saved' }) };
  const onPublished = vi.fn();
  const { result } = renderHook(() => useNotebookDraft({ client, refresh: async () => ({ current: 'team-8' }), onPublished }));
  act(() => result.current.edit('personal-3', selected, 'context/new.md', '', 'team-7', 'primary-when-opened'));
  await act(async () => result.current.reconcile());
  expect(result.current.draft.release).toBe(selected);
  expect(result.current.draft.publicationBase).toBe('team-8');
  await act(async () => result.current.publish('4', true));
  expect(client.publish).toHaveBeenCalledWith('team-8', expect.objectContaining({
    name: 'Personal', files: [...selected.files, { path: 'context/new.md', content: '' }],
  }));
  expect(onPublished).toHaveBeenCalledWith('saved', '4', { primaryBase: 'primary-when-opened' });
});
