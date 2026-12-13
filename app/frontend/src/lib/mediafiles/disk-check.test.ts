import assert from 'node:assert/strict';
import { test } from 'vitest';
import { matches, type DiskReport } from './disk-check.ts';

const clean: DiskReport = { folder_id: 1, empty: false, checked: 3, unread: 0, gone: [], back: [], titles: [], gone_total: 0, back_total: 0, titles_total: 0, no_files: 2 };

test('a folder matches only when nothing differs and it could be read', () => {
	assert.equal(matches(clean), true);
	assert.equal(matches({ ...clean, reason: 'gone' }), false);
	assert.equal(matches({ ...clean, gone_total: 1 }), false);
	assert.equal(matches({ ...clean, titles_total: 1 }), false);
});
