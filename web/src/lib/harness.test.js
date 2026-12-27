import { afterEach, describe, expect, it, vi } from 'vitest';
import { createLibraryClient, detectLocalRuntime, fileLink } from './harness';

afterEach(() => vi.unstubAllGlobals());

describe('harness library transport', () => {
  it('publishes and reopens large escaped UTF-8 content without changing portable files', async () => {
    const release = { name: 'Field notes', version: '2', source: 'Test', files: [
      { path: 'AGENTS.md', content: '\ufeffé\r\n' + '"\n'.repeat(2 * 1024 * 1024) }, { path: 'lifecycle.md', content: 'Read the rules.', executable: true },
    ] };
    const fetch = vi.fn(async (_url, options) => Response.json(options.method === 'POST' ? { digest: 'receipt' } : release));
    vi.stubGlobal('fetch', fetch);
    const client = createLibraryClient();
    expect(await client.publish('prior', release)).toEqual({ digest: 'receipt' });
    const [url, options] = fetch.mock.calls[0];
    expect(url).toBe('/api/v1/harness-library/releases');
    expect(options).toMatchObject({ credentials: 'same-origin', redirect: 'error', headers: { 'content-type': 'application/json' } });
    expect(JSON.parse(options.body)).toEqual({ base: 'prior', release });
    expect(await client.read('receipt')).toEqual(release);
    expect(fetch.mock.lastCall[0]).toBe('/api/v1/harness-library/releases/receipt');
  });
  it('only opens the editor when the vbear program answers', async () => {
    const fetch = vi.fn(async () => new Response('<html>vbear</html>', { headers: { 'Content-Type': 'text/html' } }));
    vi.stubGlobal('fetch', fetch);
    expect(await detectLocalRuntime()).toBe(false);
    fetch.mockResolvedValue(Response.json({ local: true }));
    expect(await detectLocalRuntime()).toBe(true);
    fetch.mockRejectedValue(new TypeError('offline'));
    expect(await detectLocalRuntime()).toBe(false);
  });
  it('reports what the program said and how to recover an old page', async () => {
    const fetch = vi.fn(async () => Response.json({ detail: 'the library changed' }, { status: 409 }));
    vi.stubGlobal('fetch', fetch);
    await expect(createLibraryClient().index()).rejects.toMatchObject({ message: 'the library changed', status: 409 });
    fetch.mockResolvedValue(new Response('Open the harness editor', { status: 401 }));
    await expect(createLibraryClient().index()).rejects.toThrow('Run vbear harness ui again');
  });
  it('resolves a reference against the open file within this release', () => {
    const files = [{ path: 'guides/guide one.md' }];
    expect(fileLink('skills/open/SKILL.md', '../../guides/guide%20one.md#check', files)).toBe('guides/guide one.md');
    expect(fileLink('skills/open/SKILL.md', 'https://outside.example/guides/guide%20one.md', files)).toBeNull();
  });
});
