import { describe, expect, it } from 'vitest';
import { stopItems } from './version-stop.ts';
import type { VersionView } from '#lib/core/types.ts';

const version = (keep: boolean, look_only = false) => ({ id: 2, label: '4K', keep_up_to_date: keep, look_only }) as VersionView;
const icons = (v: VersionView, opts: { show?: boolean; hasFiles?: boolean }) => stopItems(1, v, opts, () => {}).map((i) => i.icon);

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
