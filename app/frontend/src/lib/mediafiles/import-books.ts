// The ebooks and audiobooks a scan of a books folder found: what is brought in of each book, and how it is told.
import { api } from '#lib/core/api.ts';
import { appLocale, t } from '#lib/core/i18n/i18n.svelte.ts';
import { duration } from '../core/format.ts';
import { unit } from './organise.ts';

export type Format = 'ebook' | 'audiobook';

/** One thing the files say, compared with the book or edition. */
export interface BookEvidence {
	what: 'title' | 'author' | 'series' | 'isbn' | 'asin' | 'length' | 'narrator' | 'abridged' | 'language';
	result: 'fits' | 'differs' | 'unknown';
	files: string;
	book: string;
}

export interface BookEdition {
	id: string;
	format: Format;
	title: string;
	language?: string;
	published?: string;
	publisher?: string;
	narrators?: string[];
	length_ms?: number;
	abridged?: boolean;
}

export interface BookForm {
	/** Its first file, which names it in a choice. */
	key: string;
	format: Format;
	types: string[];
	files: number;
	size: number;
	length_ms?: number;
	narrators?: string[];
	/** The edition the files surely are; empty takes any. */
	edition: string;
	why?: string;
	doubts: { kind: string; detail?: string }[];
	evidence: BookEvidence[];
	in_library?: boolean;
}

export interface AdoptBook {
	forms: BookForm[];
	evidence: BookEvidence[];
	editions: BookEdition[];
	extras: { path: string; size: number }[];
	refused: { path: string; why: string; detail?: string }[];
}

/** What a person changed about one book's forms, by their key: left out, or an edition picked ('' takes any). */
export type FormPicks = Record<string, { leave?: boolean; edition?: string }>;

/** The forms that can come in. */
export const openForms = (b: AdoptBook | undefined): BookForm[] => (b?.forms ?? []).filter((f) => !f.in_library);

/** The forms to send with a folder: none when nothing was changed, which brings in all of them. null: every one was left out. */
export function formsToSend(b: AdoptBook | undefined, picks: FormPicks | undefined): { key: string; edition?: string }[] | undefined | null {
	const open = openForms(b);
	if (!picks || !open.some((f) => picks[f.key]?.leave || picks[f.key]?.edition !== undefined)) return undefined;
	const out = open.filter((f) => !picks[f.key]?.leave).map((f) => ({ key: f.key, ...(picks[f.key]?.edition !== undefined && { edition: picks[f.key].edition }) }));
	return out.length ? out : null;
}

/** The choices with each book's forms in them; a book with every form left out is not sent. */
export function withForms<T extends { folder: string }>(choices: T[], folders: { folder: string; book?: AdoptBook }[], picks: Record<string, FormPicks>): T[] {
	const by = new Map(folders.map((f) => [f.folder, f.book]));
	return choices.flatMap((c) => {
		const forms = formsToSend(by.get(c.folder), picks[c.folder]);
		return forms === null ? [] : [forms ? { ...c, forms } : c];
	});
}

/** How long an audiobook runs: always in hours, also past two days. */
export function lengthText(ms: number | undefined): string {
	const minutes = Math.floor((ms ?? 0) / 60_000);
	return minutes < 48 * 60 ? duration(ms ? Math.round(ms / 1000) : undefined) : `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
}

export function languageName(code: string): string {
	try {
		return new Intl.DisplayNames([appLocale() ?? 'en'], { type: 'language' }).of(code) ?? code;
	} catch {
		return code;
	}
}

/** "80 parts", or the number of files an ebook has. */
export function partsText(f: Pick<BookForm, 'format' | 'files'>): string {
	if (f.format === 'ebook') return unit('file', f.files);
	return f.files === 1 ? t('importBooks.onePart') : t('importBooks.parts', { n: f.files.toLocaleString(appLocale()) });
}

/** What tells one edition from the others: who reads it and for how long, or its language and publisher. */
export function editionText(e: BookEdition): string {
	const year = e.published?.slice(0, 4) ?? '';
	const parts =
		e.format === 'audiobook'
			? [e.narrators?.length ? t('importBooks.readBy', { names: e.narrators.join(', ') }) : e.title, lengthText(e.length_ms), e.abridged ? t('importBooks.abridged') : '', e.publisher ?? '', year]
			: [e.title, e.language ? languageName(e.language) : '', e.publisher ?? '', year];
	return parts.filter(Boolean).join(' · ');
}

/** One side of a compared fact in the person's words. */
export function evidenceText(what: BookEvidence['what'], v: string): string {
	if (!v) return t('importBooks.notSaid');
	if (what === 'length') return lengthText(Number(v)) || v;
	if (what === 'language') return v.split(', ').map(languageName).join(', ');
	if (what === 'abridged') return t(v === 'abridged' ? 'importBooks.abridged' : 'importBooks.unabridged');
	return v;
}

const asked = new Map<string, Promise<BookEdition[]>>();

/** The editions of a book picked by hand, asked for once. */
export function editionsOf(id: string): Promise<BookEdition[]> {
	let p = asked.get(id);
	if (!p) {
		p = api.get<{ books: { editions?: BookEdition[] }[] }>(`/books/lookup?term=${encodeURIComponent(id)}`).then((r) => r.books[0]?.editions ?? []);
		asked.set(id, p);
		p.catch(() => asked.delete(id));
	}
	return p;
}
