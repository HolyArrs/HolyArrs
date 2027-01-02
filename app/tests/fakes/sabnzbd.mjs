import { createServer } from 'node:http';
import { statSync } from 'node:fs';
import { basename, join } from 'node:path';
import { sabKey, sabPort } from './ports.mjs';
import { send, upload } from './http.mjs';
import { copyFiles } from './download-folder.mjs';
import { filesIn } from './torrents.mjs';

/** @typedef {{ nzo_id: string, name: string, category: string, progress: number, status: string, storage: string, fail: string, bytes: number, added: number, completed: number }} SabJob */

/** Starts the fake SABnzbd. */
export function startSabnzbdFake() {
	// Fake SABnzbd: answers the version, the key check and the categories, takes jobs and finishes them.
	// Test control: /set?history=N lists N finished jobs, /state says how many history calls asked to delete, and the jobs.
	// A job stays in the queue until a test moves it, by its name: /set?job=NAME&progress=0.5, then
	// /set?job=NAME&status=Completed, or status=Failed&fail=REASON, or status=Extracting (in the history, not done).
	// A completed job has the files of the folder or file named by /content?job=NAME&from=PATH, in the completed folder
	// (/set?complete=PATH) under its category.
	let history = 0, deletes = 0, count = 0, complete = '', changed = 1;
	/** Each category and its folder. @type {Map<string, string>} */
	const categories = new Map([['*', ''], ['movies', 'movies'], ['tv', 'tv']]);
	/** @type {SabJob[]} */
	let jobs = [];
	/** @type {Map<string, string>} */
	const contents = new Map();
	const waiting = (/** @type {SabJob} */ j) => ['Queued', 'Downloading', 'Paused'].includes(j.status);

	/** @param {SabJob} j */
	const unpack = (j) => {
		const folder = join(complete, categories.get(j.category) ?? '', j.name);
		const from = contents.get(j.name);
		j.storage = folder;
		if (!from) return;
		const whole = statSync(from).isDirectory();
		const files = filesIn(from).map(([path, size]) => ({ from: whole ? join(from, path) : from, to: join(folder, path), size }));
		copyFiles(files, files.length);
		j.bytes = files.reduce((n, f) => n + f.size, 0);
		// SABnzbd names the file itself when the job is one file.
		if (files.length === 1) j.storage = files[0].to;
	};
	/** @param {string} name @param {string} category */
	const add = (name, category) => {
		const id = `SABnzbd_nzo_book${++count}`;
		jobs.push({ nzo_id: id, name, category: categories.has(category) ? category : '*', progress: 0, status: 'Downloading', storage: '', fail: '', bytes: 100 << 20, added: Math.floor(Date.now() / 1000), completed: 0 });
		return { status: true, nzo_ids: [id] };
	};
	/** @param {SabJob} j @param {number} index */
	const queueSlot = (j, index) => {
		const mb = j.bytes / (1 << 20);
		return { index, nzo_id: j.nzo_id, filename: j.name, cat: j.category, mb: mb.toFixed(2), mbleft: (mb * (1 - j.progress)).toFixed(2), percentage: String(Math.floor(j.progress * 100)), status: j.status, priority: 'Normal', timeleft: '0:10:00', avg_age: '3d', time_added: j.added };
	};
	/** @param {SabJob} j */
	const historySlot = (j) => ({ nzo_id: j.nzo_id, name: j.name, nzb_name: `${j.name}.nzb`, category: j.category, status: j.status, bytes: j.bytes, completed: j.completed, time_added: j.added, storage: j.storage, fail_message: j.fail, stage_log: [] });

	const sab = createServer(async (req, res) => {
		const url = new URL(req.url ?? '/', 'http://x');
		const q = url.searchParams;
		if (url.pathname === '/content') return contents.set(q.get('job') ?? '', q.get('from') ?? ''), send(res, 200, { ok: true });
		if (url.pathname === '/set') {
			if (q.has('history')) history = Number(q.get('history'));
			if (q.has('complete')) complete = q.get('complete') ?? '';
			const j = jobs.findLast((x) => x.name === q.get('job'));
			if (q.has('job') && !j) return send(res, 404, { error: 'no such job' });
			if (j) {
				if (q.has('progress')) j.progress = Number(q.get('progress'));
				if (q.has('status')) j.status = q.get('status') ?? '';
				if (!waiting(j)) j.progress = 1;
				if (j.status === 'Completed') unpack(j);
				if (j.status === 'Failed') j.fail = q.get('fail') ?? 'Aborted, cannot be completed';
				if (j.status === 'Completed' || j.status === 'Failed') j.completed = Math.floor(Date.now() / 1000);
			}
			changed++;
			return send(res, 200, { history });
		}
		if (url.pathname === '/state') return send(res, 200, { deletes, jobs });
		if (url.pathname !== '/api') return send(res, 404, 'Not Found', 'text/plain');
		const mode = q.get('mode');
		if (mode === 'version') return send(res, 200, { version: '5.1.3' });
		if (q.get('apikey') !== sabKey) return send(res, 403, 'API Key Incorrect', 'text/plain');
		if (mode === 'get_cats') return send(res, 200, { categories: [...categories.keys()] });
		// A category is made only for a test that gave the folder; without it a Downloader's missing category stays missing.
		if (mode === 'set_config' && complete && q.get('section') === 'categories' && q.get('name')) {
			const name = String(q.get('name'));
			categories.set(name, q.get('dir') ?? '');
			return send(res, 200, { config: { categories: [{ name, dir: categories.get(name) }] } });
		}
		if (mode === 'get_config' && complete) return send(res, 200, { config: { categories: [...categories].map(([name, dir]) => ({ name, dir })) } });
		if (mode === 'fullstatus' && complete) return send(res, 200, { status: { completedir: complete } });
		if (mode === 'addurl') return send(res, 200, add(q.get('nzbname') || basename(q.get('name') ?? '').replace(/\.nzb.*$/, ''), q.get('cat') ?? '*'));
		if (mode === 'addfile') {
			const { files } = await upload(req);
			if (!files.length || !String(files[0].data).includes('<nzb')) return send(res, 200, { status: false, nzo_ids: [] });
			return send(res, 200, add(q.get('nzbname') || files[0].name.replace(/\.nzb$/, ''), q.get('cat') ?? '*'));
		}
		const mine = (/** @type {SabJob} */ j) => (!q.get('category') || q.get('category') === j.category) && (!q.get('nzo_ids') || String(q.get('nzo_ids')).split(',').includes(j.nzo_id));
		if (q.get('name') === 'delete') {
			deletes++;
			const ids = String(q.get('value')).split(',');
			const gone = jobs.filter((j) => ids.includes(j.nzo_id) && waiting(j) === (mode === 'queue'));
			jobs = jobs.filter((j) => !gone.includes(j));
			changed++;
			// The files of a completed job stay: SABnzbd deletes only what is unfinished or failed.
			return send(res, 200, mode === 'queue' ? { status: gone.length > 0, nzo_ids: gone.map((j) => j.nzo_id) } : { status: true });
		}
		if (mode === 'queue') {
			const all = jobs.filter(waiting);
			const slots = all.map(queueSlot).filter((_, i) => mine(all[i]));
			const busy = all.some((j) => j.status === 'Downloading');
			return send(res, 200, { queue: { status: busy ? 'Downloading' : 'Idle', kbpersec: busy ? '1024.00' : '0.00', noofslots: slots.length, noofslots_total: all.length, slots } });
		}
		if (mode === 'history') {
			if (Number(q.get('last_history_update')) === changed) return send(res, 200, { history: false });
			const old = Array.from({ length: history }, (_, i) => ({ nzo_id: `SABnzbd_nzo_old${i + 1}`, name: `Old.Usenet.Job.${i + 1}`, category: 'movies', status: 'Completed', bytes: 1000000, completed: 1700000000 + i, storage: `/downloads/movies/Old.Usenet.Job.${i + 1}` }));
			const done = jobs.filter((j) => !waiting(j) && mine(j)).reverse().map(historySlot);
			const slots = [...done, ...old];
			const start = Number(q.get('start') ?? 0);
			return send(res, 200, { history: { slots: slots.slice(start, start + (Number(q.get('limit')) || slots.length)), noofslots: slots.length, last_history_update: changed } });
		}
		send(res, 200, { status: false, error: 'not implemented' });
	});
	sab.listen(sabPort, '127.0.0.1');
	return sab;
}
