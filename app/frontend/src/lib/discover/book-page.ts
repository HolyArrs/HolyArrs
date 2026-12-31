// A book's page: words and choices made from its copies, editions and shelves.
import type { BookCopy, BookEdition, BookForm, BookPageView, BookShelf } from '#lib/core/types-system.ts';
import type { TitleView, VersionView } from '#lib/core/types.ts';
import { appLocale, t } from '#lib/core/i18n/i18n.svelte.ts';
import { bookForms, bookLength } from '#lib/mediafiles/index.ts';
import { langName } from './title-words.ts';

/** A release day as precise as it is known: a day, a month or only the year. */
export function outWords(iso?: string, precision: BookCopy['out_precision'] = 'day'): string {
	if (!iso) return '';
	const parts: Intl.DateTimeFormatOptions = precision === 'year' ? { year: 'numeric' } : precision === 'month' ? { year: 'numeric', month: 'long' } : { year: 'numeric', month: 'short', day: 'numeric' };
	return new Date(iso).toLocaleDateString(appLocale(), { ...parts, timeZone: 'UTC' });
}

/** A copy's name. The names the server makes itself, such as Audiobook 2, are in the reader's language. */
export function copyLabel(v: Pick<VersionView, 'label'>): string {
	const m = /^(Ebook|Audiobook)( \d+)?$/.exec(v.label);
	return m ? t(`books.form.${m[1].toLowerCase()}`) + (m[2] ?? '') : v.label;
}

const productions: Record<string, string> = { full_cast: 'books.edition.fullCast', dramatized: 'books.edition.dramatized' };

/** How an edition was made: full cast or dramatized, abridged or not. */
export function madeAs(e?: BookEdition): string[] {
	if (!e) return [];
	const out = productions[e.production ?? ''] ? [t(productions[e.production!])] : [];
	if (e.abridged !== undefined) out.push(t(e.abridged ? 'books.edition.abridged' : 'books.edition.unabridged'));
	return out;
}

/** One line that tells an edition from the others: a narration by who reads it, an ebook by its name and language. */
export function editionLine(e: BookEdition): string {
	const readers = e.narrators.length ? t('books.readByLine', { names: e.narrators.join(', ') }) : e.name;
	const out = e.format === 'audiobook' ? [readers, bookLength(e.length_ms), ...madeAs(e)] : [e.name];
	return [...out, langName(e.language), outWords(e.out_at, e.out_precision), e.format === 'ebook' ? e.isbns[0] : '', e.dropped ? t('books.edition.gone') : ''].filter(Boolean).join(' · ');
}

export const editionOf = (page: BookPageView | null, id?: number): BookEdition | undefined => (id ? page?.editions.find((e) => e.id === id) : undefined);

/** Who reads the copies that are kept, once each. */
export function readersOf(page: BookPageView | null): string[] {
	return [...new Set((page?.copies ?? []).filter((c) => c.format === 'audiobook').flatMap((c) => editionOf(page, c.shown_id)?.narrators ?? []))];
}

/** How long a copy plays: its files when each of them says so, else its edition. */
export function copyLength(page: BookPageView | null, c?: BookCopy): number {
	if (c?.format !== 'audiobook') return 0;
	if (c.files.length && c.files.every((f) => f.length_ms)) return c.files.reduce((n, f) => n + f.length_ms!, 0);
	return editionOf(page, c.shown_id)?.length_ms ?? 0;
}

/** The editions of a form that no other copy is for already; 0 stands for any. */
export function taken(page: BookPageView | null, form: BookForm, but = 0): Set<number> {
	return new Set((page?.copies ?? []).filter((c) => c.format === form && c.version_id !== but).map((c) => c.picked_id ?? 0));
}

/** What the add form starts with: the form that is missing, else one more narration. */
export function firstChoice(page: BookPageView | null): { form: BookForm; edition: number } {
	const has = (f: BookForm) => (page?.copies ?? []).some((c) => c.format === f);
	const form: BookForm = has('ebook') ? 'audiobook' : 'ebook';
	return { form, edition: freeEdition(page, form) };
}

/** Any edition while no copy takes any, else the first one that is free. */
export function freeEdition(page: BookPageView | null, form: BookForm): number {
	const used = taken(page, form);
	return used.has(0) ? (page?.editions.find((e) => e.format === form && !used.has(e.id) && !e.dropped)?.id ?? 0) : 0;
}

/** The status card of a book: what is here and what is not. */
export function bookHead(o: TitleView): { title: string; sub: string } | null {
	const forms = bookForms(o);
	const here = forms.filter((f) => f.state === 'here');
	const gap = forms.find((f) => f.state !== 'here');
	const words = (f: BookForm, s: string) => t(`books.head.${f}${s}`);
	if (!here.length) return null;
	return { title: here.length === 2 ? t('discover.titleLibrary.inYourLibrary') : words(here[0].form, 'Here'), sub: gap ? words(gap.form, gap.state === 'soon' ? 'Soon' : 'Missing') : '' };
}

/** Whether every form that is kept is not out yet. */
export function bookSoon(o: TitleView): boolean {
	const forms = bookForms(o);
	return forms.length > 0 && forms.every((f) => f.state === 'soon');
}

/** The line under a book on a shelf: its place in the book series, the year, and what of it is in the Library. */
export const shelfLine = (b: BookShelf['books'][number]): string => [b.position ? t('books.numberOf', { n: b.position }) : '', b.year ?? ''].filter(Boolean).join(' · ');

/** The mark on a cover of a shelf: whole when each form that is kept is here, else the form that is. */
export function shelfMark(b: Pick<BookShelf['books'][number], 'forms'>): { state: 'available' | 'partial'; label: string } | null {
	const here = b.forms.filter((f) => f.here);
	if (!here.length) return null;
	return here.length === b.forms.length ? { state: 'available', label: t('discover.titleOwned.inLibrary') } : { state: 'partial', label: t(`books.form.${here[0].format}Here`) };
}
