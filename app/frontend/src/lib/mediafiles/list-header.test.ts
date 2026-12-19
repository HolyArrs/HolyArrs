import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

const list = readFileSync(new URL('./LibraryList.svelte', import.meta.url), 'utf8');

// A source pin like keep-bell.test.ts: it keeps the rule from being put back, it does not lay anything out.
describe('the column headings of the Library list', () => {
	it('may wrap, so a long translated label stays inside its column', () => {
		const h = /^\t\.h \{([^\n]*)\}$/m.exec(list)?.[1] ?? '';
		expect(h).toContain('white-space: normal');
	});
});
