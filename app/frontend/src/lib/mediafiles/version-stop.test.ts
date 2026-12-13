import { describe, expect, it, vi } from 'vitest';
import { api } from '#lib/core/api.ts';
import { ask } from '#lib/ui/ask.svelte.ts';
import { stopDelete, stopItems } from './version-stop.ts';
import type { VersionView } from '#lib/core/types.ts';

vi.mock('#lib/core/api.ts', () => ({ api: { post: vi.fn(), put: vi.fn() }, message: () => '' }));
vi.mock('#lib/ui/ask.svelte.ts', () => ({ ask: vi.fn(async () => true) }));

const version = (keep: boolean, look_only = false) => ({ id: 2, label: '4K', keep_up_to_date: keep, look_only }) as VersionView;
const icons = (v: VersionView, opts: { show?: boolean; hasFiles?: boolean }) => stopItems(1, v, opts, () => {}).map((i) => ('icon' in i ? i.icon : undefined));

describe('stopping one copy', () => {
	it('offers to stop a kept copy, and to delete its files when it has some', () => {
		expect(icons(version(true), {})).toEqual(['pause']);
		expect(icons(version(true), { hasFiles: true })).toEqual(['pause', 'trash']);
	});

	it('offers to keep a stopped movie copy again', () => {
		expect(icons(version(false), {})).toEqual(['bell']);
	});

	it('still offers to stop a stopped show copy, whose own kept episodes may be on', () => {
		expect(icons(version(false), { show: true })).toEqual(['bell', 'pause']);
	});

	it('never keeps or deletes in a look-only folder', () => {
		expect(icons(version(false, true), { hasFiles: true })).toEqual([]);
	});
});

describe('delete on a copy with no files', () => {
	it('asks the plain stop instead, and deletes nothing', async () => {
		vi.mocked(api.post).mockResolvedValue({ held: [], kept: [] });
		await stopDelete(1, version(true), () => {});
		expect(ask).toHaveBeenCalledTimes(1);
		expect(vi.mocked(api.post).mock.calls.at(-1)).toEqual(['/titles/1/delete', { version_id: 2, apply: true }]);
	});
});
