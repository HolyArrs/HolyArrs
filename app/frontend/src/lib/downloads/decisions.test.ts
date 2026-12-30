import { beforeEach, describe, expect, it, vi } from 'vitest';

const getMock = vi.fn();
vi.mock('../core/api.ts', () => ({
	api: { get: (...args: unknown[]) => getMock(...args) }
}));

import { decisions, refreshDecisions } from './decisions.svelte.ts';

describe('refreshDecisions', () => {
	beforeEach(() => {
		getMock.mockReset();
		decisions.count = 0;
		decisions.items = [];
	});

	it('coalesces concurrent calls into one in-flight read plus one trailing read', async () => {
		let resolveFirst!: (v: { count: number; items: unknown[] }) => void;
		getMock
			.mockImplementationOnce(() => new Promise((r) => (resolveFirst = r)))
			.mockResolvedValueOnce({ count: 3, items: [{ id: 1 }] });

		const p1 = refreshDecisions();
		const p2 = refreshDecisions();
		const p3 = refreshDecisions();
		expect(getMock).toHaveBeenCalledTimes(1);

		resolveFirst({ count: 1, items: [] });
		await Promise.all([p1, p2, p3]);
		// Allow trailing microtask to complete.
		await Promise.resolve();
		await Promise.resolve();

		expect(getMock).toHaveBeenCalledTimes(2);
		expect(decisions.count).toBe(3);
	});

	it('keeps previous decisions when the request fails', async () => {
		decisions.count = 2;
		decisions.items = [{ id: 9 } as never];
		getMock.mockRejectedValueOnce(new Error('network'));
		await refreshDecisions();
		expect(decisions.count).toBe(2);
		expect(decisions.items).toHaveLength(1);
	});
});
