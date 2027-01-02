import { describe, expect, it } from 'vitest';
import type { TitleView } from '../core/types.ts';
import { bookAuthors, bookForms, bookLength, bookMatches, booksetText, buildBookEntries, sortBooks } from './book-shelf.ts';
import { libraryState } from './library-state.ts';
import { libraryAddress, readFilter, readGrouping } from './library-url.ts';
import { buildEntryIndexes, cell } from './library-view.ts';
import { columnsFor, filterCounts, noFilter, passes, sortTitles } from './table.ts';

type Part = { form: 'ebook' | 'audiobook'; state?: string; file?: boolean; keep?: boolean };
const mara = { id: 1, name: 'Mara Ellwood', sort_name: 'Ellwood, Mara' };
const zoe = { id: 2, name: 'Zoë Adler', sort_name: 'Adler, Zoë' };
const akari = { id: 3, name: '灯村 汐音', sort_name: '灯村 汐音' };

function book(id: number, name: string, parts: Part[], more: Partial<NonNullable<TitleView['book']>> = {}, top: Partial<TitleView> = {}): TitleView {
	return {
		id, kind: 'book', name, year: 2010 + id, keep_up_to_date: true, artwork: [],
		versions: parts.map((p, i) => ({ id: id * 10 + i, book_format: p.form, keep_up_to_date: p.keep ?? true, library_folder_id: 4 })),
		slots: parts.map((p, i) => ({ id: id * 10 + i, version_id: id * 10 + i, state: p.state ?? (p.file ? 'in_library' : 'wanted'), ...(p.file ? { file: { State: 'present' } } : {}) })),
		book: { authors: [mara], narrators: [], ...more }, ...top
	} as unknown as TitleView;
}
const lantern = (position: string, order?: number) => ({ series: { id: 7, name: 'The Lantern Coast', position, order } });

const both = book(1, 'Saltglass', [{ form: 'audiobook', file: true }, { form: 'ebook', file: true }], { ...lantern('10', 10), length_ms: 42_480_000 });
const half = book(2, 'The Ferry', [{ form: 'ebook', file: true }, { form: 'audiobook' }], lantern('2', 2));
const gone = book(3, 'Émile and the Tide', [{ form: 'ebook' }], { authors: [zoe, mara] });
const soon = book(4, '夜市の灯台守', [{ form: 'ebook', file: true }, { form: 'audiobook', state: 'not_out_yet' }], { authors: [akari] });
const all = [both, half, gone, soon];
const ids = (ts: TitleView[]) => ts.map((t) => t.id);
const ctx = { askers: () => [], seriesOf: () => undefined };

describe('book forms', () => {
	it('says which kept forms are there, missing or not out yet, ebook first', () => {
		expect(bookForms(both)).toEqual([{ form: 'ebook', state: 'here' }, { form: 'audiobook', state: 'here' }]);
		expect(bookForms(half)).toEqual([{ form: 'ebook', state: 'here' }, { form: 'audiobook', state: 'missing' }]);
		expect(bookForms(soon)[1]).toEqual({ form: 'audiobook', state: 'soon' });
	});
	it('leaves out a form that is not kept, but not its file', () => {
		expect(bookForms(book(5, 'x', [{ form: 'ebook', file: true, keep: false }, { form: 'audiobook', keep: false }]))).toEqual([{ form: 'ebook', state: 'here' }]);
		expect(bookForms(book(5, 'x', [{ form: 'ebook' }], {}, { keep_up_to_date: false }))).toEqual([]);
	});
	it('names the missing form in the status, with a half dot', () => {
		expect(libraryState(half)).toMatchObject({ key: 'in_library', label: 'Audiobook missing', half: true });
		expect(libraryState(both)).toMatchObject({ key: 'in_library', label: 'In library' });
		expect(libraryState(both)?.half).toBeUndefined();
		expect(libraryState(soon)?.label).toBe('In library');
		expect(libraryState(gone)).toMatchObject({ key: 'missing', label: 'Missing' });
	});
});

describe('book filters', () => {
	it('counts a book with one form missing as Missing and as In library', () => {
		const c = filterCounts(all, noFilter, ctx);
		expect(c.status).toMatchObject({ all: 4, missing: 2, have: 3 });
		expect(c.forms).toEqual({ any: 4, ebook: 3, audiobook: 1, both: 1 });
		expect([...c.authors]).toEqual([[1, 3], [2, 1], [3, 1]]);
	});
	it('keeps the forms and the author picked, also a second author', () => {
		expect(ids(all.filter((t) => passes(t, { ...noFilter, forms: 'both' }, ctx)))).toEqual([1]);
		expect(ids(all.filter((t) => passes(t, { ...noFilter, author: 1 }, ctx)))).toEqual([1, 2, 3]);
	});
	it('goes to the address and back, for books only', () => {
		const at = libraryAddress({ href: 'http://x/library' }, { kind: 'book', filter: { ...noFilter, forms: 'both', author: 2 }, q: '', sort: { key: 'author', dir: 'asc' }, groupSets: true, byAuthor: true, missingMode: 'off' });
		expect(at.search).toBe('?kind=book&forms=both&author=2&sort=author&group=author');
		expect(readFilter(at.searchParams)).toMatchObject({ forms: 'both', author: 2 });
		expect(readGrouping(at.searchParams)).toEqual({ sets: true, byAuthor: true });
		const movies = new URLSearchParams('kind=movie&forms=both&author=2&group=author');
		expect(readFilter(movies)).toMatchObject({ forms: 'any', author: 0 });
		expect(readGrouping(movies)).toEqual({ sets: false, byAuthor: false });
		expect(readFilter(new URLSearchParams('kind=book&forms=paper&author=-2'))).toMatchObject({ forms: 'any', author: 0 });
	});
});

describe('book sorts and groups', () => {
	it('sorts by the sort name of the first author', () => {
		expect(ids(sortTitles(all, 'author', 'asc'))).toEqual([3, 2, 1, 4]);
		expect(ids(sortTitles(all, 'author', 'desc'))).toEqual([4, 2, 1, 3]);
	});
	it('sorts by the place in the series as a number, books without one last', () => {
		expect(ids(sortBooks(all, 'bookset', 'asc'))).toEqual([2, 1, 3, 4]);
		expect(ids(sortBooks(all, 'bookset', 'desc'))).toEqual([1, 2, 3, 4]);
	});
	it('puts books under their series, the rest last', () => {
		const e = buildBookEntries(sortBooks(all, 'bookset', 'asc'), 'series');
		expect(e.map((x) => (x.type === 'head' ? `${x.name} ${x.count}` : x.t.id))).toEqual(['The Lantern Coast 2', 2, 1, 'Not in a series 2', 3, 4]);
	});
	it('puts a book under each of its authors, every row with its own key and place', () => {
		const e = buildBookEntries(all, 'author');
		expect(e.map((x) => (x.type === 'head' ? x.name : x.key))).toEqual(['Zoë Adler', 'r3', 'Mara Ellwood', 'r1', 'r2', 'r3-1', '灯村 汐音', 'r4']);
		const idx = buildEntryIndexes(e, all);
		expect(idx.rowByKey.get('r3-1')).toBe(3);
		expect(idx.rowById.get(3)).toBe(0);
	});
	it('lists every author once, by sort name', () => {
		expect(bookAuthors(all).map((a) => a.id)).toEqual([2, 1, 3]);
	});
});

describe('book search and words', () => {
	it('finds a book by title, author or series, whatever the accents', () => {
		expect(bookMatches(gone, ['emile', 'zoe'])).toBe(true);
		expect(bookMatches(both, ['lantern', 'ellwood'])).toBe(true);
		expect(bookMatches(soon, ['灯台'])).toBe(true);
		expect(bookMatches(both, ['ferry'])).toBe(false);
	});
	it('prints the columns', () => {
		const show = (t: TitleView) => Object.fromEntries(columnsFor('book').map((c) => [c.id, cell(t, c, '')]));
		expect(show(both)).toMatchObject({ forms: 'Ebook, Audiobook', author: 'Mara Ellwood', bookset: 'The Lantern Coast, book 10', length: '11h 48m' });
		expect(show(gone)).toMatchObject({ author: 'Zoë Adler, Mara Ellwood', bookset: '', length: '' });
		expect(booksetText({ authors: [], narrators: [], series: { id: 1, name: 'Odd Tales', position: '' } })).toBe('Odd Tales');
		expect(bookLength(3_599_999)).toBe('1h 0m');
	});
});
