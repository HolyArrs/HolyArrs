import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import LibrarySelectBar from './LibrarySelectBar.svelte';

const none = () => {};
const props = (phone: boolean) => ({ selecting: true, phone, kind: 'movie' as const, busy: false, pickedCount: 2, pickedIds: [1, 2], shownCount: 5, allPicked: false, copyPicksCount: 0, phoneActs: [], moveItems: [], rulesItems: [], tagsItems: [{ label: 'Add tags' }, { label: 'Remove tags' }], pickAll: none, setKeep: none, searchTitles: none, reviewCopies: none, renameTitles: none, relinkTitles: none, askDelete: none, stopSelecting: none });

describe('Library select bar', () => {
	it('has its own Tags button on a computer, with or without pick rules', () => {
		expect(render(LibrarySelectBar, { props: props(false) }).body).toMatch(/>(<!---->)?Tags(<!---->)?</);
	});
	it('keeps tags inside the one actions menu on a phone', () => {
		expect(render(LibrarySelectBar, { props: props(true) }).body).not.toMatch(/>(<!---->)?Tags(<!---->)?</);
	});
	it('offers Relink folders on a computer, and leaves it out in hands-off mode', () => {
		expect(render(LibrarySelectBar, { props: props(false) }).body).toContain('data-testid="select-relink"');
		expect(render(LibrarySelectBar, { props: { ...props(false), relinkOn: false } }).body).not.toContain('data-testid="select-relink"');
	});
});
