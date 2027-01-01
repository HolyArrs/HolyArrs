import { beforeEach, describe, expect, it, vi } from 'vitest';

const apiGet = vi.fn();
const listeners = new Map<string, Set<(d: unknown) => void>>();

vi.mock('../core/api.ts', () => ({
	api: {
		get: (...args: unknown[]) => apiGet(...args)
	}
}));

vi.mock('../core/live.svelte.ts', () => ({
	live: {
		on: (topic: string, fn: (d: unknown) => void) => {
			if (!listeners.has(topic)) listeners.set(topic, new Set());
			listeners.get(topic)!.add(fn);
			return () => {
				listeners.get(topic)?.delete(fn);
			};
		}
	}
}));

function emit(topic: string, data: unknown) {
	for (const fn of [...(listeners.get(topic) ?? [])]) fn(data);
}

import { MissingSubtitleSearch } from './missing-search.svelte.ts';

describe('MissingSubtitleSearch', () => {
	const store = new Map<string, string>();

	beforeEach(() => {
		store.clear();
		listeners.clear();
		apiGet.mockReset();
		vi.stubGlobal('sessionStorage', {
			getItem: (k: string) => store.get(k) ?? null,
			setItem: (k: string, v: string) => store.set(k, v),
			removeItem: (k: string) => store.delete(k)
		});
	});

	it('persists and hydrates tracked jobs across navigation', async () => {
		const first = new MissingSubtitleSearch();
		first.track([11, 12, 13], true);
		expect(first.running).toBe(true);
		expect(first.done).toBe(0);
		expect(listeners.get('job')?.size).toBe(1);

		emit('job', { id: 11, state: 'done' });
		expect(first.done).toBe(1);

		const second = new MissingSubtitleSearch();
		apiGet.mockResolvedValueOnce({ active_job_ids: [12, 13] });
		await second.sync();
		expect(second.jobIds).toEqual([11, 12, 13]);
		expect(second.done).toBe(1);
		expect(second.running).toBe(true);
		expect(apiGet).toHaveBeenCalledWith('/subtitles/missing?active_only=1');

		first.resetForTest();
		second.resetForTest();
	});

	it('recovers active searches from the server when storage is empty', async () => {
		const s = new MissingSubtitleSearch();
		apiGet.mockResolvedValueOnce({ active_job_ids: [101, 102] });
		await s.sync();
		expect(apiGet).toHaveBeenCalledWith('/subtitles/missing?active_only=1');
		expect(s.jobIds).toEqual([101, 102]);
		expect(s.running).toBe(true);

		emit('job', { id: 101, state: 'done' });
		emit('job', { id: 102, state: 'failed' });
		expect(s.done).toBe(2);
		expect(s.running).toBe(false);
		expect(listeners.get('job')?.size ?? 0).toBe(0);
		expect(store.size).toBe(0);
	});

	it('marks jobs absent from active_job_ids as finished when below the 1000 cap', () => {
		const s = new MissingSubtitleSearch();
		s.track([501, 502], true);
		s.reconcileActive([501]);
		expect(s.done).toBe(1);
		expect(s.running).toBe(true);

		s.reconcileActive([]);
		expect(s.done).toBe(2);
		expect(s.running).toBe(false);
		expect(store.size).toBe(0);
	});

	it('does not falsely finish absent jobs when active_job_ids hits the 1000 cap', () => {
		const capped = Array.from({ length: 1000 }, (_, i) => i + 1);
		const s = new MissingSubtitleSearch();
		s.track([2001, 2002], true);
		s.reconcileActive(capped);
		expect(s.done).toBe(0);
		expect(s.running).toBe(true);
		s.resetForTest();
	});

	it('reconciles more than 200 tracked jobs from active_job_ids', () => {
		const ids = Array.from({ length: 250 }, (_, i) => i + 1);
		const active = ids.slice(200);

		const s = new MissingSubtitleSearch();
		s.track(ids, true);
		s.reconcileActive(active);
		expect(s.done).toBe(200);
		expect(s.running).toBe(true);
		s.resetForTest();
	});
});
