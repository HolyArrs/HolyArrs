// Books on the Library page: their forms, authors and book series, and the sorts and groups made of them.
import type { BookForm, BookInfo } from '../core/types-system.ts';
import type { TitleView } from '../core/types.ts';
import { t as tr } from '../core/i18n/i18n.svelte.ts';
import type { Entry } from './library-view.ts';

export type FormFilter = 'any' | BookForm | 'both';
export const formFilters: FormFilter[] = ['ebook', 'audiobook', 'both'];

/** A kept form: here, still missing, or not out yet. */
export interface FormMark { form: BookForm; state: 'here' | 'missing' | 'soon' }

type Book = Pick<TitleView, 'kind' | 'keep_up_to_date' | 'versions' | 'slots' | 'book'>;

/** A book's forms, ebook first: each one that is in the Library or is still kept up to date. */
export function bookForms(t: Book): FormMark[] {
	if (t.kind !== 'book') return [];
	return (['ebook', 'audiobook'] as const).flatMap((form): FormMark[] => {
		const of = (t.versions ?? []).filter((v) => v.book_format === form);
		const slots = (t.slots ?? []).filter((s) => of.some((v) => v.id === s.version_id));
		if (slots.some((s) => s.file && s.file.State !== 'missing')) return [{ form, state: 'here' }];
		if (!t.keep_up_to_date || !of.some((v) => v.keep_up_to_date)) return [];
		return [{ form, state: slots.length > 0 && slots.every((s) => s.state === 'not_out_yet') ? 'soon' : 'missing' }];
	});
}

export function hasForms(t: Book, want: FormFilter): boolean {
	const here = bookForms(t).filter((f) => f.state === 'here').map((f) => f.form);
	return want === 'any' || (want === 'both' ? here.length === 2 : here.includes(want));
}

export const authorNames = (t: Pick<TitleView, 'book'>): string => (t.book?.authors ?? []).map((a) => a.name).join(', ');

/** "The Lantern Coast, book 2"; without a number, the name alone. */
export function booksetText(b: BookInfo | undefined): string {
	if (!b?.series) return '';
	return b.series.position ? tr('books.inSet', { name: b.series.name, n: b.series.position }) : b.series.name;
}

/** An audiobook's length, 11h 48m. */
export function bookLength(ms: number | undefined): string {
	const m = Math.round((ms ?? 0) / 60_000);
	return m > 0 ? tr('mediafiles.view.runtime', { h: Math.floor(m / 60), m: m % 60 }) : '';
}

const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

/** Whether every word typed is in the title, an author's name or the book series; accents do not matter. */
export function bookMatches(t: Pick<TitleView, 'name' | 'year' | 'book'>, words: string[]): boolean {
	const all = plain([t.name, authorNames(t), t.book?.series?.name ?? ''].join(' '));
	return words.every((w) => all.includes(plain(w)) || String(t.year ?? '') === w);
}

const collator = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });
const noArticle = (s: string) => s.trim().replace(/^(the|a|an)\s+/i, '');
const byTitle = (a: TitleView, b: TitleView) => collator.compare(noArticle(a.name), noArticle(b.name)) || a.id - b.id;

/** Sorts by the first author's sort name, or by book series and the place in it. Books without one come last either way. */
export function sortBooks(ts: TitleView[], key: 'author' | 'bookset', dir: 'asc' | 'desc'): TitleView[] {
	const sign = dir === 'asc' ? 1 : -1;
	const name = (t: TitleView) => (key === 'author' ? t.book?.authors[0]?.sort_name || t.book?.authors[0]?.name : t.book?.series && noArticle(t.book.series.name));
	const place = (t: TitleView) => (key === 'bookset' ? (t.book?.series?.order ?? Infinity) : 0);
	return ts.toSorted((a, b) => {
		const [x, y] = [name(a), name(b)];
		if (!x || !y) return Number(!x) - Number(!y) || byTitle(a, b);
		const [p, q] = [place(a), place(b)];
		return collator.compare(x, y) * sign || (key === 'bookset' ? (a.book!.series!.id - b.book!.series!.id) * sign : 0) || (p === q ? 0 : p < q ? -sign : sign) || byTitle(a, b);
	});
}

/** Everyone who wrote one of these books, once each, by sort name. */
export function bookAuthors(ts: TitleView[]): { id: number; name: string }[] {
	const all = new Map(ts.flatMap((t) => (t.book?.authors ?? []).map((a) => [a.id, a] as const)));
	return [...all.values()].sort((a, b) => collator.compare(a.sort_name || a.name, b.sort_name || b.name) || a.id - b.id);
}

export type BookGroup = 'series' | 'author';

/** The Library's rows under a heading for each book series or author. A book by several authors is under each of them. */
export function buildBookEntries(shown: TitleView[], by: BookGroup): Entry[] {
	const groups = new Map<number, { id: number; name: string; sort: string; ts: TitleView[] }>();
	const loose: TitleView[] = [];
	for (const t of shown) {
		const of = by === 'author' ? (t.book?.authors ?? []) : t.book?.series ? [{ ...t.book.series, sort_name: noArticle(t.book.series.name) }] : [];
		if (!of.length) loose.push(t);
		for (const g of of) {
			const had = groups.get(g.id);
			if (had) had.ts.push(t);
			else groups.set(g.id, { id: g.id, name: g.name, sort: g.sort_name || g.name, ts: [t] });
		}
	}
	const drawn = new Set<number>();
	const rows = (id: number, ts: TitleView[]) => ts.map((t): Entry => {
		// The first row of a book has the usual key; the next ones name their group too.
		const key = drawn.has(t.id) ? `r${t.id}-${id}` : `r${t.id}`;
		drawn.add(t.id);
		return { type: 'row', key, kind: t.kind, t };
	});
	const sorted = [...groups.values()].sort((a, b) => collator.compare(a.sort, b.sort) || a.id - b.id);
	const out = sorted.flatMap((g): Entry[] => [{ type: 'head', key: `h${g.id}`, id: g.id, name: g.name, count: g.ts.length }, ...rows(g.id, g.ts)]);
	if (loose.length) out.push({ type: 'head', key: 'h0', id: 0, name: tr(by === 'author' ? 'books.noAuthor' : 'mediafiles.view.noCollection'), count: loose.length }, ...rows(0, loose));
	return out;
}
