import { describe, expect, it } from 'vitest';
import type { BookSetBook, BookSetCopy, BookSetView } from '#lib/core/types-system.ts';
import { copyCount, copyFacts, countSet, formsFor, ownMark, setHead, setLine, soon, stateLine } from './book-set.ts';

const copy = (format: 'ebook' | 'audiobook', state: BookSetCopy['state'], more: Partial<BookSetCopy> = {}): BookSetCopy => ({ format, label: format, state, narrators: [], ...more });
const book = (id: string, more: Partial<BookSetBook> = {}): BookSetBook => ({ id, name: id, forms: [], copies: [], ...more });
const set = (...books: BookSetBook[]): BookSetView => ({ id: 'x', name: 'x', groups: [{ name: '', books }] });

const both = book('both', { title_id: 1, copies: [copy('ebook', 'here'), copy('audiobook', 'here')] });
const half = book('half', { title_id: 2, position: '1.5', year: 2020, copies: [copy('ebook', 'here'), copy('audiobook', 'missing')] });
const away = book('away', { forms: ['ebook'] });
const later = book('later', { position: '3', out_at: '2031-06-30T00:00:00Z', out_precision: 'month' });
const kept = book('kept', { title_id: 3, copies: [copy('ebook', 'soon')] });
const idle = book('idle', { title_id: 4 });

describe('a set of books', () => {
	it('counts only books that are out, and both forms', () => {
		const n = countSet(set(both, half, away, later, kept, idle));
		expect(n).toMatchObject({ all: 6, out: 4, have: 2, gaps: 1 });
		expect(n.away.map((b) => b.id)).toEqual(['away']);
		expect(setHead(n)).toEqual({ kind: 'missing', title: '2 of 4 books', sub: '1 book not in the library · 1 copy missing' });
		expect(setHead(countSet(set(both, later)))).toEqual({ kind: 'have', title: '1 of 1 book', sub: 'Every book is in your library' });
		expect(setHead(countSet(set(later)))).toMatchObject({ kind: 'have', sub: 'No book is out yet' });
		// A book that is only noted here is neither missing nor here.
		expect(setHead(countSet(set(both, idle)))).toEqual({ kind: 'missing', title: '1 of 2 books', sub: '' });
	});

	it('says what each book is', () => {
		expect([both, half, away, later, kept, idle].map(stateLine)).toEqual(['Ebook and audiobook', 'Audiobook missing', 'Not in library', 'Not in library', '', 'No file, not kept up to date']);
		expect([half, later, kept].map(setLine)).toEqual(['Book 1.5 · 2020', 'Book 3 · Out June 2031', 'Not out yet']);
		expect([both, half, away, kept].map((b) => copyCount(b).count)).toEqual(['2 / 2', '1 / 2', undefined, '0 / 1']);
		expect([both, half, away].map((b) => ownMark(b)?.state)).toEqual(['available', 'partial', undefined]);
		expect([both, later, kept].map(soon)).toEqual([false, true, true]);
	});

	it('says what a copy is', () => {
		expect(copyFacts(copy('audiobook', 'here', { type: 'mp3', parts: 3, length_ms: 33_120_000, narrators: ['Imogen Vale'] }))).toBe('MP3 · 3 parts · 9h 12m · Read by Imogen Vale');
	});

	it('asks for the forms a book comes in', () => {
		expect(formsFor(away, ['ebook', 'audiobook'])).toEqual(['ebook']);
		expect(formsFor(away, ['audiobook'])).toEqual(['ebook']);
		expect(formsFor(book('unknown'), ['audiobook'])).toEqual(['audiobook']);
	});
});
