import { createServer } from 'node:http';
import { statSync } from 'node:fs';
import { join } from 'node:path';
import { qbitPort } from './ports.mjs';
import { send, upload } from './http.mjs';
import { copyFiles, removeFiles } from './download-folder.mjs';
import { filesIn, readTorrent } from './torrents.mjs';

/** Starts the fake qBittorrent. */
export function startQbittorrentFake() {
	// Fake qBittorrent: every torrent it is given downloads at 40% for
	// ever (GET /set?progress= moves them on); GET /state shows what was
	// added and deleted.
	/** @type {Map<string, Record<string, unknown>>} */
	const torrents = new Map();
	/** @type {string[]} */
	const deleted = [];
	/** @type {string[]} */
	const added = [];
	/** @type {Record<string, string>[]} */
	const shareLimits = [];
	let mainRid = 0;
	// Stand-in mode (GET /set?standin=1, off with standin=0) answers like
	// Decypharr or zurg: no sync/maindata (404), torrents/info rows carry
	// content_path (save_path/<first file's name without its extension>; with
	// standin=ext the folder keeps the extension, as Decypharr names a
	// one-file download), and torrents/files gives bare file names.
	let standin = '0';
	/** @param {Record<string, any>} t */
	const contentPath = (t) => {
		const first = t.files?.[0]?.name.split('/').pop() ?? String(t.name);
		return `${t.save_path}/${standin === 'ext' ? first : first.replace(/\.[^.]+$/, '')}`;
	};
	// Real files: a .torrent sent as a file is read, and once a test names the folder (or the one file) its content
	// comes from (GET /content?hash=&from=, before or after the add), GET /set?hash=&write=N writes the first N files
	// to the save path (all of them with write=all, half of the next one too with half=1). The progress and state
	// follow from that, unless the same call sets them: a client that says done too early is
	// write=47&progress=1&state=stalledUP. GET /set?save=PATH is where downloads without a folder of their own go.
	/** @type {Map<string, string>} */
	const contents = new Map();
	/** @type {Map<string, { name: string, savePath: string }>} */
	const categories = new Map(['tv', 'movies'].map((name) => [name, { name, savePath: '' }]));
	let saveFolder = '/downloads';
	/** Where each file of a torrent comes from and goes to. @param {Record<string, any>} t */
	const copies = (t) => {
		const from = contents.get(t.hash);
		if (!from) return [];
		const folder = statSync(from).isDirectory();
		return filesIn(from).map(([path, size]) => {
			const name = folder ? `${t.name}/${path}` : path;
			return { from: folder ? join(from, path) : from, to: join(t.save_path, name), name, size };
		});
	};
	/** @param {string} name @param {number} size @param {number} index @param {number} progress */
	const fileRow = (name, size, index, progress) => ({ index, name, size, progress, priority: 1, is_seed: progress === 1, availability: 1 });
	/** @param {Record<string, any>} t @param {string} write @param {boolean} half */
	const writeFiles = (t, write, half) => {
		const files = copies(t);
		const count = write === 'all' ? files.length : Number(write);
		copyFiles(files, count, half);
		const part = (/** @type {number} */ i) => (i < count ? 1 : half && i === count ? 0.5 : 0);
		t.files = files.map((f, i) => fileRow(f.name, f.size, i, part(i)));
		t.size = files.reduce((n, f) => n + f.size, 0);
		t.content_path = join(t.save_path, files.length === 1 ? files[0].name : t.name);
		if (count >= files.length) Object.assign(t, { progress: 1, state: 'stalledUP', dlspeed: 0, eta: 8640000, completion_on: Math.floor(Date.now() / 1000) });
		else Object.assign(t, { progress: files.reduce((n, f, i) => n + f.size * part(i), 0) / t.size, state: 'downloading' });
	};
	/** A .torrent sent as a file. @param {NonNullable<ReturnType<typeof readTorrent>>} t @param {URLSearchParams} form */
	const addFile = (t, form) => {
		const category = form.get('category') ?? '';
		if (category && !categories.has(category)) categories.set(category, { name: category, savePath: '' });
		const save = form.get('savepath') || saveFolder;
		added.push(t.hash);
		torrents.set(t.hash, {
			hash: t.hash, infohash_v1: t.hash, name: t.name, category, tags: '', progress: 0, dlspeed: 1048576, eta: 600, save_path: save, content_path: join(save, t.name),
			size: t.files.reduce((n, f) => n + f[1], 0), added_on: Math.floor(Date.now() / 1000), completion_on: -1, state: form.get('stopped') === 'true' ? 'stoppedDL' : 'downloading',
			files: t.files.map(([path, size], i) => fileRow(t.single ? path : `${t.name}/${path}`, size, i, 0))
		});
	};
	const qbit = createServer(async (req, res) => {
		const url = new URL(req.url ?? '/', 'http://x');
		const sent = req.method === 'POST' ? await upload(req) : { fields: url.searchParams, files: [] };
		const form = sent.fields;
		const chosen = () => (form.get('hashes') ?? '').split('|').flatMap((h) => torrents.get(h) ?? []);
		switch (url.pathname) {
			case '/state':
				return send(res, 200, { added, deleted, shareLimits, torrents: [...torrents.values()] });
			case '/content':
				contents.set(form.get('hash') ?? '', form.get('from') ?? '');
				return send(res, 200, { ok: true });
			case '/set': {
				if (form.has('standin')) standin = form.get('standin') ?? '0';
				if (form.has('save')) saveFolder = form.get('save') ?? '';
				const write = form.get('write');
				if (write !== null) {
					const t = torrents.get(form.get('hash') ?? '');
					if (!t || !contents.has(String(t.hash))) return send(res, 400, { error: 'write needs the hash of a torrent that was added and has its content' });
					writeFiles(t, write, form.has('half'));
				}
				// Test control: outside=N adds N finished torrents of another app (category linux).
				for (let i = 0; i < Number(form.get('outside') ?? 0); i++) {
					const hash = (0xa547000 + i).toString(16).padStart(40, '0');
					torrents.set(hash, { hash, name: `Old.Outside.Job.${i + 1}`, category: 'linux', progress: 1, dlspeed: 0, eta: 0, state: 'stalledUP', save_path: '/downloads/linux', size: 1000000 });
				}
				// Test control: move every torrent on (progress, speed, eta),
				// or only the one named by hash; state, save_path and files
				// (names joined by |) finish it with files to import (filesize: their listed size).
				for (const t of torrents.values()) {
					if (form.get('hash') && form.get('hash') !== t.hash) continue;
					for (const k of ['progress', 'dlspeed', 'eta']) if (form.get(k)) t[k] = Number(form.get(k));
					for (const k of ['state', 'save_path']) if (form.get(k)) t[k] = form.get(k);
					if (form.get('files')) t.files = (form.get('files') ?? '').split('|').map((name) => ({ name, size: Number(form.get('filesize') ?? 1000), progress: 1 }));
					// A given file size is the torrent's size too, as in a real client (a stand-in reads it for a one-file download).
					if (form.get('files') && form.get('filesize')) t.size = t.files.reduce((n, f) => n + f.size, 0);
				}
				return send(res, 200, { ok: true });
			}
			// What an import reads: the sign-in, the settings and the categories.
			case '/api/v2/auth/login':
				return send(res, 200, 'Ok.', 'text/plain');
			case '/api/v2/app/preferences':
				return send(res, 200, { web_ui_username: 'admin', save_path: saveFolder });
			case '/api/v2/torrents/categories':
				return send(res, 200, Object.fromEntries(categories));
			case '/api/v2/app/version':
				return send(res, 200, 'v5.2.4', 'text/plain');
			case '/api/v2/app/webapiVersion':
				return send(res, 200, '2.11.4', 'text/plain');
			case '/api/v2/torrents/setShareLimits':
				shareLimits.push(Object.fromEntries(form));
				return send(res, 200, '', 'text/plain');
			case '/api/v2/torrents/createCategory': {
				const name = form.get('category') ?? '';
				if (!name) return send(res, 400, 'Category name is empty', 'text/plain');
				if (categories.has(name)) return send(res, 409, 'Unable to create category', 'text/plain');
				categories.set(name, { name, savePath: form.get('savePath') ?? '' });
				return send(res, 200, '', 'text/plain');
			}
			case '/api/v2/torrents/setCategory': {
				const category = form.get('category') ?? '';
				if (category && !categories.has(category)) return send(res, 409, 'Incorrect category name', 'text/plain');
				for (const t of chosen()) t.category = category;
				return send(res, 200, '', 'text/plain');
			}
			case '/api/v2/torrents/stop':
				for (const t of chosen()) t.state = Number(t.progress) >= 1 ? 'stoppedUP' : 'stoppedDL';
				return send(res, 200, '', 'text/plain');
			case '/api/v2/torrents/start':
				for (const t of chosen()) t.state = Number(t.progress) >= 1 ? 'stalledUP' : 'downloading';
				return send(res, 200, '', 'text/plain');
			case '/api/v2/torrents/add': {
				if (sent.files.length) {
					const read = sent.files.flatMap((f) => readTorrent(f.data) ?? []);
					if (read.length < sent.files.length) return send(res, 415, 'not a valid torrent file', 'text/plain');
					const fresh = read.filter((t) => !torrents.has(t.hash));
					for (const t of fresh) addFile(t, form);
					return send(res, 200, fresh.length ? 'Ok.' : 'Fails.', 'text/plain');
				}
				const link = form.get('urls') ?? '';
				const hash = (link.match(/\/dl\/([0-9a-f]+)\.torrent/) ?? [])[1];
				if (!hash) return send(res, 200, 'Fails.', 'text/plain');
				added.push(hash);
				torrents.set(hash, { hash, name: `torrent-${hash.slice(-6)}`, category: form.get('category') ?? '', progress: 0.4, dlspeed: 1048576, eta: 600,
					state: 'downloading', save_path: form.get('savepath') ?? saveFolder, size: 4000000000 });
				return send(res, 200, 'Ok.', 'text/plain');
			}
			case '/api/v2/torrents/info': {
				const hashes = form.get('hashes');
				const cat = form.get('category');
				return send(res, 200, [...torrents.values()].filter((t) => (!hashes || hashes.includes(String(t.hash))) && (!cat || t.category === cat)).map(({ files, ...t }) => (standin !== '0' ? { ...t, content_path: contentPath({ ...t, files }) } : t)));
			}
			case '/api/v2/sync/maindata': {
				if (standin !== '0') break;
				// HolyArrs follows qBittorrent through sync/maindata: always a full answer here.
				mainRid++;
				const list = Object.fromEntries([...torrents.values()].map(({ files, ...t }) => [t.hash, t]));
				return send(res, 200, { rid: mainRid, full_update: true, torrents: list, categories: Object.fromEntries(categories), server_state: { dl_info_speed: 0, up_info_speed: 0, connection_status: 'connected', free_space_on_disk: 1_000_000_000_000 } });
			}
			case '/api/v2/torrents/properties': {
				const t = torrents.get(form.get('hash') ?? '');
				if (!t) return send(res, 404, 'Not Found', 'text/plain');
				const size = Number(t.size);
				return send(res, 200, { total_size: size, total_downloaded: Math.round(size * Number(t.progress)), total_uploaded: 0, dl_speed: t.dlspeed, up_speed: 0, eta: t.eta, share_ratio: 0, seeds: 3, seeds_total: 10, peers: 1, peers_total: 4, addition_date: 1, completion_date: -1, save_path: t.save_path, is_private: false });
			}
			case '/api/v2/torrents/files': {
				const t = torrents.get(form.get('hash') ?? '');
				/** @type {{ name: string }[]} */
				const files = t?.files ?? [];
				return send(res, 200, standin !== '0' ? files.map((f) => ({ ...f, name: f.name.split('/').pop() })) : files);
			}
			case '/api/v2/torrents/delete':
				if (form.get('deleteFiles') === 'true') for (const t of chosen()) removeFiles(copies(t), String(t.save_path));
				for (const h of (form.get('hashes') ?? '').split('|')) {
					torrents.delete(h);
					deleted.push(h);
				}
				return send(res, 200, '', 'text/plain');
		}
		send(res, 404, 'Not Found', 'text/plain');
	});
	qbit.listen(qbitPort, '127.0.0.1');
	return qbit;
}
