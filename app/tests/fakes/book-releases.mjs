// The book Releases of the fake Source: made-up names in the ways real sites
// write them, each there for one thing the app must tell apart. The books are
// the ones of fakes/books.mjs, and an audiobook's size fits its running time.
import { statSync } from 'node:fs';
import { filesIn, makeTorrent } from './torrents.mjs';
import { indexerPort } from './ports.mjs';

/** @typedef {import('./torrents.mjs').ListedFile} ListedFile */
/** @typedef {{ id: string, title: string, categories: number[], posted: string, seeders: number, size: number, files: ListedFile[], why: string }} BookRelease */

const mb = 1_000_000;
/** The size of a recording. @param {number} kbps @param {number} hours */
const audio = (kbps, hours) => Math.round(kbps * 125 * hours * 3600);
/** Equal parts named by number. @param {number} n @param {number} size @param {(two: string) => string} name @returns {ListedFile[]} */
const parts = (n, size, name) => Array.from({ length: n }, (_, i) => [name(String(i + 1).padStart(2, '0')), Math.floor(size / n)]);

/** @param {string} id @param {string} title @param {number[]} categories @param {string} posted @param {number} seeders @param {ListedFile[]} files @param {string} why @returns {BookRelease} */
const release = (id, title, categories, posted, seeders, files, why) => ({ id, title, categories, posted, seeders, files, why, size: files.reduce((n, f) => n + f[1], 0) });

const lantern = 13.35;
const castLantern = 14;
const observatory = 16.75;

export const bookReleases = [
	release('lantern-epub', 'Mara Ellwood - The Salt Lantern (2015) [EPUB]', [7020], '2015-04-02', 24, [['Mara Ellwood - The Salt Lantern.epub', 2.1 * mb]], 'the ebook'),
	release('lantern-scene', 'Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP', [7020], '2015-04-03', 18, [['Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP.epub', 2.1 * mb]], 'scene dot-separated ebook'),
	release('lantern-underscore', 'Mara_Ellwood_-_The_Salt_Lantern_(epub)', [7020], '2015-04-04', 12, [['Mara_Ellwood_-_The_Salt_Lantern.epub', 2.0 * mb]], 'underscore-separated ebook'),
	release('lantern-by', 'The Salt Lantern by Mara Ellwood [EPUB]', [7020], '2015-04-05', 15, [['The Salt Lantern by Mara Ellwood.epub', 2.1 * mb]], 'title by author shape'),
	release('lantern-eng-both', 'The Salt Lantern by Mara Ellwood [ENG / EPUB MOBI]', [7020], '2015-04-06', 14, [['The Salt Lantern [ENG].epub', 2.15 * mb]], 'language and multiple ebook formats in brackets'),
	release('lantern-reversed', 'The Salt Lantern - Mara Ellwood (epub)', [7020], '2015-04-07', 10, [['The Salt Lantern - Mara Ellwood.epub', 2.0 * mb]], 'title then author'),
	release('lantern-german', 'Mara Ellwood - The Salt Lantern (German) [EPUB]', [7020], '2016-05-01', 9, [['The Salt Lantern (German).epub', 2.2 * mb]], 'another language named in parentheses'),
	release('lantern-eng-m4b', 'Mara Ellwood - The Salt Lantern [ENG / M4B]', [3030], '2016-03-01', 16, [['Mara Ellwood - The Salt Lantern [ENG].m4b', audio(128, lantern)]], 'language and audiobook format in brackets'),
	release('lantern-unabridged', 'Mara Ellwood - The Salt Lantern (The Tidewater Lamps, Book 1) - Unabridged - Read by Imogen Vale [M4B 128kbps]', [3030], '2015-10-04', 31,
		[['The Salt Lantern.m4b', audio(128, lantern)]], 'the audiobook in one file'),
	release('lantern-abridged', 'Mara Ellwood - The Salt Lantern (Abridged) - Read by Imogen Vale [M4B 128kbps]', [3030], '2015-10-05', 66,
		[['The Salt Lantern (Abridged).m4b', audio(128, 5)]], 'the same reader and more seeders, but cut short'),
	release('lantern-cast', 'Mara Ellwood - The Salt Lantern - Read by Oren Pike and Lucia Marsh [M4B 128kbps]', [3030], '2021-12-01', 18,
		[['The Salt Lantern.m4b', audio(128, castLantern)]], 'the same book read by two other narrators'),
	release('lantern-dramatized', 'Mara Ellwood - The Salt Lantern [Dramatized Adaptation] [MP3 192kbps]', [3030], '2022-03-08', 22,
		parts(6, audio(192, 6), (n) => `The Salt Lantern Episode ${n}.mp3`), 'a play made of the book'),
	release('lantern-no-narrator', 'Mara Ellwood - The Salt Lantern [MP3 320kbps]', [3030], '2016-01-19', 9,
		parts(27, audio(64, lantern), (n) => `Track ${n}.mp3`), 'names no narrator, and its size fits 64 kbps, not the 320 it says'),
	release('lantern-other-author', 'Hollis Grane - The Salt Lantern (2008) [EPUB]', [7020], '2015-05-11', 40, [['Hollis Grane - The Salt Lantern.epub', 1.4 * mb]], 'the same words by another author'),
	release('lantern-both', 'Mara Ellwood - The Salt Lantern (EPUB + M4B) - Imogen Vale', [7020, 3030], '2016-02-02', 12,
		[['The Salt Lantern.epub', 2.1 * mb], ['The Salt Lantern.m4b', audio(64, lantern)], ['cover.jpg', 300_000]], 'both forms in one download'),
	release('lantern-collection', 'Mara Ellwood - The Tidewater Lamps Collection - The Salt Lantern [MP3 64kbps]', [3030], '2017-06-20', 14,
		parts(14, audio(64, lantern), (n) => `The Salt Lantern - ${n}.mp3`), 'says Collection and holds one book'),
	release('lantern-movie', 'The.Salt.Lantern.2015.1080p.WEB-DL.H264-HOLYARRS', [2040], '2015-12-12', 90, [['The.Salt.Lantern.2015.1080p.WEB-DL.H264-HOLYARRS.mkv', 4000 * mb]], 'a movie of the same name'),
	release('tidewater-pack', 'Mara Ellwood - The Tidewater Lamps Books 1-2 - Imogen Vale [M4B 64kbps]', [3030], '2019-01-07', 27, [
		['1 - The Salt Lantern/The Salt Lantern.m4b', audio(64, lantern)], ['2 - The Drowned Observatory/The Drowned Observatory.m4b', audio(64, observatory)],
		['Harbour Notes/Harbour Notes.m4b', audio(64, 1)]
	], 'two books of a series, and one that matches no book'),
	release('observatory-80', 'Mara Ellwood - The Drowned Observatory (Tidewater Lamps 2) - Imogen Vale [MP3 64kbps]', [3030], '2018-11-03', 19,
		parts(80, audio(64, observatory), (n) => `The Drowned Observatory - Part ${n}.mp3`), 'the second volume in 80 parts'),
	release('observatory-12', 'Mara Ellwood - The Drowned Observatory (Tidewater Lamps 2) - Imogen Vale [MP3 128kbps]', [3030], '2019-02-14', 11,
		parts(12, audio(128, observatory), (n) => `The Drowned Observatory - ${n}.mp3`), 'a better copy of it in 12 parts'),
	release('observatory-epub', 'Ellwood, Mara - Tidewater Lamps 02 - The Drowned Observatory (epub)', [7020], '2018-10-20', 15, [['The Drowned Observatory.epub', 3 * mb]], 'the author written last name first'),
	release('quiet-sea-epub', 'Mara Ellwood & Tobias Renn - Cartographers of the Quiet Sea [EPUB]', [7020], '2020-07-01', 8, [['Cartographers of the Quiet Sea.epub', 2.4 * mb]], 'two authors, the other way round'),
	release('storms-m4b', 'Quillon - A Small Collection of Storms - Sefa Holt [M4B 64kbps]', [3030], '2013-08-08', 7, [['A Small Collection of Storms.m4b', audio(64, 7.5)]], 'one book with Collection in its title, by an author of one word')
];

/** The folder or file a test gave a Release. @type {Map<string, string>} */
const given = new Map();

/** setBookFiles makes a Release's .torrent list what is really in a folder, or one file ('' takes that back). @param {string} id @param {string} from */
export function setBookFiles(id, from) {
	if (from) given.set(id, from);
	else given.delete(id);
}

/** The Release's .torrent, its info hash and the folder (or the one file) it downloads as. @param {BookRelease} r */
export function bookTorrent(r) {
	const from = given.get(r.id);
	const files = from ? filesIn(from) : r.files;
	const single = from ? !statSync(from).isDirectory() : files.length === 1;
	const name = single ? files[0][0] : r.title.replace(/[/:]/g, ' ');
	return { name, files, ...makeTorrent(name, files) };
}

/** Lower-case words without accents. @param {string} s */
const wordsOf = (s) => s.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? [];

/**
 * findBooks answers a search as such sites do: every word asked for is in the
 * name, and one of the categories fits (7000 means all of 7xxx).
 * @param {string} words @param {number[]} categories
 */
export function findBooks(words, categories) {
	const asked = wordsOf(words);
	if (!asked.length) return [];
	return bookReleases.filter((r) => {
		const has = wordsOf(r.title);
		return asked.every((w) => has.includes(w)) && (!categories.length || r.categories.some((c) => categories.some((a) => a === c || (a % 1000 === 0 && Math.floor(c / 1000) * 1000 === a))));
	});
}

const text = (/** @type {string} */ s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;');

/** The Release as a row of the Source's feed. @param {BookRelease} r */
export function bookItem(r) {
	const { hash, files } = bookTorrent(r);
	const at = `http://127.0.0.1:${indexerPort}`;
	return `<item><title>${text(r.title)}</title><guid>${at}/details/${r.id}</guid><pubDate>${new Date(`${r.posted}T08:00:00Z`).toUTCString().replace('GMT', '+0000')}</pubDate><size>${r.size}</size>` +
		r.categories.map((c) => `<category>${c}</category>`).join('') + `<enclosure url="${at}/books/${r.id}.torrent" length="${r.size}" type="application/x-bittorrent"/>` +
		r.categories.map((c) => `<torznab:attr name="category" value="${c}"/>`).join('') + `<torznab:attr name="files" value="${files.length}"/>` +
		`<torznab:attr name="seeders" value="${r.seeders}"/><torznab:attr name="peers" value="${r.seeders + 3}"/><torznab:attr name="infohash" value="${hash}"/></item>`;
}
