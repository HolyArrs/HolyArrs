import { describe, expect, it } from 'vitest';
import { pinned } from './attention-alerts.ts';
import { fromServer } from './settings-status.ts';
import { buildRows } from '../health/rows.ts';

const page = '/settings/library-folders';
const pages = [{ href: page, label: 'Library folders' }];

describe('Copying is expected on the hardlink warning', () => {
	it('is offered on the card of the folder the server names, beside the link', () => {
		const a = fromServer({ items: [{ group: 'library', page, text: '/media/tv: copied', severity: 'warning' }, { group: 'library', page, text: '/media/tv: low', severity: 'warning' }], unset: {}, known: [], no_hardlink: { '/media/tv: copied': 3 } });
		const [copied, low] = pinned(a.items, pages);
		expect(copied.run).toMatchObject({ label: 'Copying is expected', beside: true });
		expect(low.run).toBeUndefined();
	});

	it('is offered on the Health row of that warning only', () => {
		const check = (id: number, kind: 'library_folder' | 'disk_space', state: 'ok' | 'warning' | 'error') => ({ id, key: `${kind}:${id}`, kind, subject: '/m', state, message: 'x', since: '', checked_at: '' });
		const rows = buildRows({ checks: [check(3, 'library_folder', 'warning'), check(4, 'library_folder', 'error'), check(5, 'disk_space', 'warning'), check(6, 'library_folder', 'ok')] });
		expect(rows.map((r) => r.copies)).toEqual([3, undefined, undefined, undefined]);
	});
});
