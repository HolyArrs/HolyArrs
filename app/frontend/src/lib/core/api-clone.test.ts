import { afterEach, describe, expect, it, vi } from 'vitest';
import { createClient } from './api.ts';

describe('api client clone & forgetMatching', () => {
	afterEach(() => vi.restoreAllMocks());

	it('skips structuredClone for uncached single-caller responses and isolates shared ones', async () => {
		const cloneSpy = vi.spyOn(globalThis, 'structuredClone');
		vi.stubGlobal('fetch', async (url: string) => {
			const isNoStore = url.includes('nostore');
			return new Response(JSON.stringify({ items: [1, 2, 3] }), {
				headers: {
					'Content-Type': 'application/json',
					'Cache-Control': isNoStore ? 'no-store' : 'private, max-age=30'
				}
			});
		});
		const client = createClient();
		const a = await client.get<{ items: number[] }>('/nostore');
		expect(a.items).toEqual([1, 2, 3]);
		expect(cloneSpy).toHaveBeenCalledTimes(0);

		const b = await client.get<{ items: number[] }>('/cached');
		b.items.push(99);
		const c = await client.get<{ items: number[] }>('/cached');
		expect(c.items).toEqual([1, 2, 3]);
		expect(cloneSpy.mock.calls.length).toBeGreaterThanOrEqual(1);
		vi.unstubAllGlobals();
	});

	it('forgetMatching clears only matching prefixes', async () => {
		let hits: string[] = [];
		vi.stubGlobal('fetch', async (url: string) => {
			hits.push(url.replace(/^.*\/api\/v1/, ''));
			return new Response('{}', { headers: { 'Cache-Control': 'private, max-age=30' } });
		});
		const client = createClient();
		await client.warm('/health', 30_000);
		await client.warm('/titles/1', 30_000);
		hits = [];
		client.forgetMatching(['/health']);
		await client.get('/health');
		await client.get('/titles/1');
		expect(hits).toEqual(['/health']);
		vi.unstubAllGlobals();
	});
});
