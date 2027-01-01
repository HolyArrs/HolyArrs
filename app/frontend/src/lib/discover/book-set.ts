// An author's page and a book series' page: what is here, what is missing, and the words for it.
import type { BookForm, BookSetBook, BookSetCopy, BookSetView } from '#lib/core/types-system.ts';
import { bytes } from '#lib/core/format.ts';
import { t, tn } from '#lib/core/i18n/i18n.svelte.ts';
import { bookLength } from '#lib/mediafiles/index.ts';
import { outWords } from './book-page.ts';

export const FORMS: BookForm[] = ['ebook', 'audiobook'];

const here = (b: BookSetBook) => b.copies.filter((c) => c.state === 'here').length;

/** Not out yet, in no form that is kept. */
export const soon = (b: BookSetBook): boolean => !!b.out_at || (b.copies.length > 0 && b.copies.every((c) => c.state === 'soon'));

export interface SetCounts { all: number; out: number; have: number; away: BookSetBook[]; gaps: number }

/** The books there are, those that are out, those with a copy here, the ones to add, and the copies that are missing. */
export function countSet(set: BookSetView | null): SetCounts {
	const books = (set?.groups ?? []).flatMap((g) => g.books);
	const out = books.filter((b) => !soon(b));
	return {
		all: books.length,
		out: out.length,
		have: out.filter(here).length,
		away: out.filter((b) => !b.title_id && b.id),
		gaps: books.flatMap((b) => b.copies).filter((c) => c.state === 'missing').length
	};
}

/** The status card: how many books are here, and what is missing. */
export function setHead(n: SetCounts): { kind: 'have' | 'missing'; title: string; sub: string } {
	if (!n.out) return { kind: 'have', title: tn('books.set.count', n.all), sub: t('books.set.noneOut') };
	const sub = [n.away.length ? tn('books.set.away', n.away.length) : '', n.gaps ? tn('books.set.copies', n.gaps) : ''].filter(Boolean).join(' · ');
	const whole = n.have === n.out && !sub;
	return { kind: whole ? 'have' : 'missing', title: t(n.out === 1 ? 'books.set.ofOne' : 'books.set.of', { have: n.have, total: n.out }), sub: whole ? t('books.set.complete') : sub };
}

/** The line under a book: its number, and the year or the day it comes out. */
export function setLine(b: BookSetBook): string {
	const when = soon(b) ? (b.out_at ? t('books.comes', { date: outWords(b.out_at, b.out_precision) }) : t('books.state.soon')) : (b.year ?? '');
	return [b.position ? t('books.numberOf', { n: b.position }) : '', when].filter(Boolean).join(' · ');
}

/** What of a book is here, in words, for its row. */
export function stateLine(b: BookSetBook): string {
	if (!b.title_id) return t('books.set.notHere');
	if (!b.copies.length) return t('books.notKept');
	if (soon(b)) return '';
	const gone = b.copies.filter((c) => c.state !== 'here');
	if (!here(b)) return t('mediafiles.state.missing');
	if (gone.length) return t(`books.form.${gone[0].format}${gone[0].state === 'soon' ? 'Soon' : 'Missing'}`);
	const forms = FORMS.filter((f) => b.copies.some((c) => c.format === f));
	return t(forms.length === 2 ? 'books.form.both' : `books.form.${forms[0]}`);
}

/** The count at the end of a row: copies here of the copies kept. */
export function copyCount(b: BookSetBook): { count?: string; countTone: 'full' | 'part' | 'none' | '' } {
	const [n, all] = [here(b), b.copies.length];
	if (!all) return { countTone: '' };
	return { count: `${n} / ${all}`, countTone: soon(b) ? '' : n === all ? 'full' : n ? 'part' : 'none' };
}

/** The mark on a cover. */
export function ownMark(b: BookSetBook): { state: 'available' | 'partial'; label: string } | null {
	const n = here(b);
	if (!n) return null;
	return n === b.copies.length ? { state: 'available', label: t('discover.titleOwned.inLibrary') } : { state: 'partial', label: t('books.set.someHere', { n, total: b.copies.length }) };
}

/** What a copy is: EPUB · 2 MB, or M4B · 9h 12m · Read by Imogen Vale. */
export function copyFacts(c: BookSetCopy): string {
	return [
		c.type?.toUpperCase() ?? '',
		(c.parts ?? 0) > 1 ? t('books.parts', { n: c.parts! }) : '',
		c.format === 'audiobook' ? bookLength(c.length_ms) : '',
		c.size ? bytes(c.size) : '',
		c.narrators.length ? t('books.readByLine', { names: c.narrators.join(', ') }) : '',
		c.state === 'soon' && c.out_at ? t('books.comes', { date: outWords(c.out_at, c.out_precision) }) : ''
	].filter(Boolean).join(' · ');
}

/** The forms to ask for: those picked that the book comes in, or all it comes in when none of them is. */
export function formsFor(b: BookSetBook, picked: BookForm[]): BookForm[] {
	if (!b.forms.length) return picked;
	const both = picked.filter((f) => b.forms.includes(f));
	return both.length ? both : b.forms;
}
