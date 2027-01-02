// Real .torrent files for the fake Sources and Downloaders: made from a list
// of files, and read back with the info hash the app works out too.
import { createHash } from 'node:crypto';
import { readdirSync, statSync } from 'node:fs';
import { basename, join } from 'node:path';

/** @typedef {[path: string, size: number]} ListedFile a file's path inside its folder (with /) and its size */

const pieceLength = 1 << 20;

/** @param {unknown} v @returns {Buffer} */
function encode(v) {
	if (typeof v === 'number') return Buffer.from(`i${v}e`);
	if (typeof v === 'string') return encode(Buffer.from(v));
	if (Buffer.isBuffer(v)) return Buffer.concat([Buffer.from(`${v.length}:`), v]);
	if (Array.isArray(v)) return Buffer.concat([Buffer.from('l'), ...v.map(encode), Buffer.from('e')]);
	const entries = Object.entries(/** @type {Record<string, unknown>} */ (v)).sort(([a], [b]) => (a < b ? -1 : 1));
	return Buffer.concat([Buffer.from('d'), ...entries.flatMap(([k, x]) => [encode(k), encode(x)]), Buffer.from('e')]);
}

/**
 * makeTorrent makes a .torrent of a folder called name, or of one file when
 * that file is the only one and is called name itself. The pieces are empty
 * hashes of the right number: nothing here checks the content against them.
 * @param {string} name @param {ListedFile[]} files
 */
export function makeTorrent(name, files) {
	const size = files.reduce((n, f) => n + f[1], 0);
	const single = files.length === 1 && files[0][0] === name;
	const info = {
		name, 'piece length': pieceLength, pieces: Buffer.alloc(20 * Math.ceil(size / pieceLength)),
		...(single ? { length: size } : { files: files.map(([path, length]) => ({ length, path: path.split('/') })) })
	};
	return { data: encode({ 'created by': 'stand-in', info }), hash: createHash('sha1').update(encode(info)).digest('hex') };
}

/**
 * readTorrent reads a .torrent; null when the data is not one.
 * @param {Buffer} data @returns {{ hash: string, name: string, single: boolean, files: ListedFile[] } | null}
 */
export function readTorrent(data) {
	let at = 0;
	let info = [0, 0];
	/** @returns {any} */
	const value = () => {
		const c = String.fromCharCode(data[at]);
		if (c === 'i') {
			const end = data.indexOf('e', at);
			const n = Number(data.toString('latin1', at + 1, end));
			at = end + 1;
			return n;
		}
		if (c === 'l' || c === 'd') {
			at++;
			const list = [];
			while (data[at] !== 0x65) {
				if (at >= data.length) throw new Error('cut short');
				const from = at;
				list.push(value());
				if (c === 'd' && list.length % 2 === 0 && String(list.at(-2)) === 'info') info = [from, at];
			}
			at++;
			return c === 'l' ? list : Object.fromEntries(Array.from({ length: list.length / 2 }, (_, i) => [String(list[i * 2]), list[i * 2 + 1]]));
		}
		const colon = data.indexOf(':', at);
		const n = Number(data.toString('latin1', at, colon));
		if (colon < 0 || !Number.isInteger(n) || colon + 1 + n > data.length) throw new Error('not bencoded');
		at = colon + 1 + n;
		return data.subarray(colon + 1, at);
	};
	try {
		const x = value().info;
		const name = String(x.name);
		return {
			hash: createHash('sha1').update(data.subarray(info[0], info[1])).digest('hex'), name, single: !x.files,
			files: x.files ? x.files.map((/** @type {{ path: Buffer[], length: number }} */ f) => [f.path.map(String).join('/'), f.length]) : [[name, x.length]]
		};
	} catch {
		return null;
	}
}

/** Every file of a folder with its size, by name; a file alone gives itself. @param {string} from @returns {ListedFile[]} */
export function filesIn(from) {
	if (!statSync(from).isDirectory()) return [[basename(from), statSync(from).size]];
	/** @type {ListedFile[]} */
	const out = [];
	for (const e of readdirSync(from, { recursive: true, withFileTypes: true })) {
		if (!e.isFile()) continue;
		const full = join(e.parentPath, e.name);
		out.push([full.slice(from.length).replaceAll('\\', '/').replace(/^\/+/, ''), statSync(full).size]);
	}
	return out.sort((a, b) => (a[0] < b[0] ? -1 : 1));
}
