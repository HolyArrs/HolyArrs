import { describe, expect, it } from 'vitest';
import { editionText, evidenceText, formsToSend, withForms, type AdoptBook, type BookForm } from './import-books.ts';

const form = (key: string, over: Partial<BookForm> = {}): BookForm => ({ key, format: 'ebook', types: ['epub'], files: 1, size: 10, edition: '', doubts: [], evidence: [], ...over });
const book = (...forms: BookForm[]): AdoptBook => ({ forms, evidence: [], editions: [], extras: [], refused: [] });

describe('the forms sent with a book', () => {
	const b = book(form('a.epub'), form('b.m4b', { format: 'audiobook' }), form('c.m4b', { format: 'audiobook', in_library: true }));

	it('sends none when nothing was changed, so all come in', () => {
		expect(formsToSend(b, undefined)).toBeUndefined();
		expect(formsToSend(b, { 'a.epub': {} })).toBeUndefined();
	});

	it('sends what is left with the edition picked, also "any"', () => {
		expect(formsToSend(b, { 'a.epub': { leave: true } })).toEqual([{ key: 'b.m4b' }]);
		expect(formsToSend(b, { 'b.m4b': { edition: '' } })).toEqual([{ key: 'a.epub' }, { key: 'b.m4b', edition: '' }]);
	});

	it('leaves out a book with every form left out, and other kinds as they are', () => {
		const all = { 'a.epub': { leave: true }, 'b.m4b': { leave: true } };
		expect(withForms([{ folder: 'x' }, { folder: 'y' }, { folder: 'z' }], [{ folder: 'x', book: b }, { folder: 'y', book: b }, { folder: 'z' }], { x: all, y: { 'a.epub': { leave: true } } })).toEqual([
			{ folder: 'y', forms: [{ key: 'b.m4b' }] },
			{ folder: 'z' }
		]);
	});
});

describe('how an edition and a compared fact read', () => {
	it('names the reader and the length of an audiobook', () => {
		expect(editionText({ id: 'e', format: 'audiobook', title: 'The Salt Lantern', narrators: ['Imogen Vale'], length_ms: 48_060_000, published: '2015-09-01' })).toBe('Read by Imogen Vale · 13h 21m · 2015');
		expect(editionText({ id: 'e', format: 'ebook', title: 'Die Salzlaterne', language: 'de' })).toBe('Die Salzlaterne · German');
	});

	it('says when one side says nothing', () => {
		expect(evidenceText('length', '')).toBe('not said');
		expect(evidenceText('length', String(61 * 3_600_000))).toBe('61h 0m');
		expect(evidenceText('language', 'en, de')).toBe('English, German');
	});
});
