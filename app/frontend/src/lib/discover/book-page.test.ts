import { describe, expect, it } from 'vitest';
import type { BookEdition, BookPageView } from '#lib/core/types-system.ts';
import type { TitleView } from '#lib/core/types.ts';
import { bookHead, copyLabel, copyLength, editionLine, firstChoice, outWords, shelfMark, taken } from './book-page.ts';

const ed = (id: number, format: 'ebook' | 'audiobook', more: Partial<BookEdition> = {}): BookEdition => ({ id, format, name: 'The Salt Lantern', narrators: [], isbns: [], ...more });
const copy = (version_id: number, format: 'ebook' | 'audiobook', more: Partial<BookPageView['copies'][number]> = {}): BookPageView['copies'][number] => ({ version_id, format, files: [], ...more });

describe("a book's page", () => {
	it('says a release day no more exactly than it is known', () => {
		expect(outWords('2021-11-01T00:00:00Z', 'day')).toBe('Nov 1, 2021');
		expect(outWords('2021-11-01T00:00:00Z', 'month')).toBe('November 2021');
		expect(outWords('2021-01-01T00:00:00Z', 'year')).toBe('2021');
	});

	it('starts the add form on the form that is missing, else on a narration no copy is for', () => {
		const editions = [ed(1, 'ebook'), ed(2, 'audiobook', { dropped: true }), ed(3, 'audiobook'), ed(4, 'audiobook')];
		expect(firstChoice({ copies: [copy(1, 'audiobook')], editions })).toEqual({ form: 'ebook', edition: 0 });
		expect(firstChoice({ copies: [copy(1, 'ebook')], editions })).toEqual({ form: 'audiobook', edition: 0 });
		const page = { copies: [copy(1, 'ebook'), copy(2, 'audiobook'), copy(3, 'audiobook', { picked_id: 3 })], editions };
		expect(firstChoice(page)).toEqual({ form: 'audiobook', edition: 4 });
		expect([...taken(page, 'audiobook', 3)]).toEqual([0]);
	});

	it('takes the length from the files only when every part has one', () => {
		const editions = [ed(3, 'audiobook', { length_ms: 9000 })];
		const file = (id: number, length_ms?: number) => ({ id, type: 'mp3', size: 1, state: 'present', length_ms });
		expect(copyLength({ copies: [], editions }, copy(2, 'audiobook', { shown_id: 3, files: [file(1, 10), file(2, 20)] }))).toBe(30);
		expect(copyLength({ copies: [], editions }, copy(2, 'audiobook', { shown_id: 3, files: [file(1, 10), file(2)] }))).toBe(9000);
	});

	it('tells editions apart and keeps a name a person gave', () => {
		expect(editionLine(ed(3, 'audiobook', { narrators: ['Oren Pike'], length_ms: 50_400_000, production: 'full_cast', out_at: '2021-11-01T00:00:00Z', out_precision: 'month' }))).toBe('Read by Oren Pike · 14h 0m · Full cast · November 2021');
		expect(copyLabel({ label: 'Audiobook 2' })).toBe('Audiobook 2');
		expect(copyLabel({ label: 'For the car' })).toBe('For the car');
	});

	it('names the form that is here and the one that is not', () => {
		const v = (id: number, book_format: string) => ({ id, book_format, keep_up_to_date: true });
		const book = { kind: 'book', keep_up_to_date: true, versions: [v(1, 'ebook'), v(2, 'audiobook')], slots: [{ version_id: 1, state: 'in_library', file: { State: 'present' } }, { version_id: 2, state: 'not_out_yet' }] } as unknown as TitleView;
		expect(bookHead(book)).toEqual({ title: 'Ebook in your library', sub: 'The audiobook is not out yet.' });
		expect(bookHead({ ...book, slots: [] } as TitleView)).toBeNull();
	});

	it('marks a book on a shelf as whole only when each form that is kept is here', () => {
		const forms = (ebook: boolean, audiobook: boolean) => ({ forms: [{ format: 'ebook' as const, here: ebook }, { format: 'audiobook' as const, here: audiobook }] });
		expect(shelfMark(forms(true, true))).toEqual({ state: 'available', label: 'In library' });
		expect(shelfMark(forms(false, true))).toEqual({ state: 'partial', label: 'Audiobook in library' });
		expect(shelfMark(forms(false, false))).toBeNull();
		expect(shelfMark({ forms: [] })).toBeNull();
	});
});
