import { describe, expect, it, vi } from 'vitest';
import { keepFromCleanup } from './library-actions.ts';

const ids = (n: number) => Array.from({ length: n }, (_, i) => i + 1);

describe('keeping many titles from clean-up', () => {
	it('sends a big selection in parts of at most 1000', async () => {
		const send = vi.fn(async (body: { ids: number[]; keep: boolean }) => ({ applied: body.ids.length }));
		expect(await keepFromCleanup(ids(2500), true, send)).toBe(0);
		expect(send.mock.calls.map(([b]) => b.ids.length)).toEqual([1000, 1000, 500]);
		expect(send.mock.calls.flatMap(([b]) => b.ids)).toEqual(ids(2500));
		expect(send.mock.calls.every(([b]) => b.keep)).toBe(true);
	});
	it('counts a part that fails and titles that are gone, and goes on with the rest', async () => {
		let n = 0;
		const failed = await keepFromCleanup(ids(2500), false, async (body) => {
			if (++n === 2) throw new Error('no answer');
			return { applied: body.ids.length - 1 };
		});
		expect(n).toBe(3);
		expect(failed).toBe(1002);
	});
});
