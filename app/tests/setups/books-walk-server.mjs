// A HolyArrs a test can stop, kill, start again with other switches, and swap for another version on the same
// config folder, for the walk through a whole books Library. It owns app/tests/.tmp-walk. The fakes run all the
// time. The control port takes JSON posts (helpers/walk.ts):
//   /start   { flags, program, config, env, args, wait } starts it, and answers once it is ready. What is left out stays as it was.
//            wait: 'alive' answers as soon as a page is up, for a start that ends in a refusal.
//   /stop    asks it to stop, as a container does; /kill ends it at once. Both answer when it is gone.
//   /build   { name, from, version } builds a program, from this repo or from the source folder of another version.
//   /state   what runs, and how each earlier run ended.
// A program that asks for a restart (exit 75, after a restore) is started again, as a container's restart policy does.
import { spawn, spawnSync } from 'node:child_process';
import { mkdirSync, readFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:http';
import { dirname, isAbsolute, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { deezerURL, mbPort, mdblistPort, metadataEnv, openLibraryPort, plexPort, startFakes, tmdbPort, traktPort, tvmazePort, walkPort, youtubeURL } from '../fakes/index.mjs';
import { body, send } from '../fakes/http.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const repo = resolve(here, '../../..');
// The specs reach this folder through helpers/data-folder.ts; keep both in step.
const tmp = join(here, '..', '.tmp-walk');
const port = process.env.HOLYARRS_E2E_PORT ?? '18741';
const askedRestart = 75;

rmSync(tmp, { recursive: true, force: true });
mkdirSync(tmp, { recursive: true });

/** @param {string} name */
const programFile = (name) => (isAbsolute(name) ? name : join(tmp, 'programs', name));

/** @param {{ name: string, from?: string, version?: string }} o */
function build(o) {
	const from = o.from ?? repo;
	const version = o.version ?? readFileSync(join(from, 'VERSION'), 'utf8').trim();
	const made = spawnSync('go', ['build', '-ldflags', `-X main.version=${version}`, '-o', programFile(o.name), './app/backend/cmd/holyarrs'], { cwd: from, encoding: 'utf8', env: { ...process.env, CGO_ENABLED: '0' } });
	if (made.status !== 0) throw new Error(`${o.name} was not built: ${made.stderr || made.error}`);
	return { name: o.name, version };
}

const plex = `http://127.0.0.1:${plexPort}`;
const local = {
	...metadataEnv, HOLYARRS_PLEX_URL: plex, HOLYARRS_PLEX_APP_URL: `${plex}/app`, HOLYARRS_PLEX_DISCOVER_URL: `${plex}/discover`,
	HOLYARRS_RELEASE_FEED: `http://127.0.0.1:${tmdbPort}/releases/latest`, HOLYARRS_TRAKT_URL: `http://127.0.0.1:${traktPort}`,
	HOLYARRS_MDBLIST_SITE_URL: `http://127.0.0.1:${mdblistPort}`, HOLYARRS_MDBLIST_URL: `http://127.0.0.1:${mdblistPort}/api`,
	HOLYARRS_TVMAZE_URL: `http://127.0.0.1:${tvmazePort}`, HOLYARRS_MUSICBRAINZ_URL: `http://127.0.0.1:${mbPort}`, HOLYARRS_DEEZER_URL: deezerURL, HOLYARRS_OPENLIBRARY_URL: `http://127.0.0.1:${openLibraryPort}`, HOLYARRS_YOUTUBE_URL: youtubeURL(),
	// Signed lists of real sites: nothing listens there.
	HOLYARRS_THEME_LIST_URL: 'https://127.0.0.1:9/', HOLYARRS_PLUGIN_LIST_URL: 'https://127.0.0.1:9/', HOLYARRS_CARD_LIST_URL: 'https://127.0.0.1:9/'
};

/** @typedef {{ flags: string, program: string, config: string, env: Record<string, string>, args: string[] }} Setup */
/** @type {Setup} */
let setup = { flags: process.env.HOLYARRS_FLAGS ?? '', program: 'now', config: 'config', env: {}, args: [] };
/** @type {import('node:child_process').ChildProcess | null} */
let child = null;
/** @type {{ program: string, code: number | null, signal: string | null }[]} */
const ended = [];
let closing = false;

function launch() {
	const config = isAbsolute(setup.config) ? setup.config : join(tmp, setup.config);
	mkdirSync(config, { recursive: true });
	const program = setup.program;
	const run = spawn(programFile(program), ['-config', config, '-addr', `127.0.0.1:${port}`, ...setup.args], {
		cwd: tmp, stdio: 'inherit', env: { ...process.env, ...local, ...setup.env, HOLYARRS_FLAGS: setup.flags }
	});
	child = run;
	const over = (/** @type {number | null} */ code, /** @type {string | null} */ signal) => {
		if (child !== run) return;
		child = null;
		ended.push({ program, code, signal });
		if (code === askedRestart && !closing) launch();
	};
	run.on('error', () => over(null, 'not started'));
	run.on('exit', over);
}

/** Waits until the program answers at path; throws when it ended instead. @param {string} path */
async function answers(path) {
	while (child) {
		const r = await fetch(`http://127.0.0.1:${port}${path}`).catch(() => null);
		if (r?.ok) return;
		await new Promise((done) => setTimeout(done, 100));
	}
	throw new Error(`the program ended before it was ready: ${JSON.stringify(ended.at(-1))}`);
}

/** @param {'SIGTERM' | 'SIGKILL'} signal */
async function end(signal) {
	const run = child;
	if (!run) return;
	const gone = new Promise((done) => run.once('exit', done));
	run.kill(signal);
	await gone;
}

const state = () => ({ running: child !== null, pid: child?.pid ?? 0, flags: setup.flags, program: setup.program, config: setup.config, ended });

/** @param {string} path @param {any} o */
async function control(path, o) {
	if (path === '/build') return build(o);
	if (path === '/stop') await end('SIGTERM');
	else if (path === '/kill') await end('SIGKILL');
	else if (path === '/start') {
		if (child) throw new Error('it runs already: stop or kill it first');
		const { wait, ...change } = o;
		setup = { ...setup, ...change };
		launch();
		await answers(wait === 'alive' ? '/healthz' : '/readyz');
	} else if (path !== '/state') throw new Error(`no such control: ${path}`);
	return state();
}

const stopFakes = startFakes();
const controls = createServer(async (req, res) => {
	try {
		send(res, 200, await control(req.url ?? '', JSON.parse((await body(req)) || '{}')));
	} catch (e) {
		send(res, 500, { error: String(e) });
	}
});
controls.listen(walkPort, '127.0.0.1');

const stop = () => {
	closing = true;
	child?.kill();
	stopFakes();
	controls.close();
	controls.closeAllConnections();
};
process.on('SIGINT', stop);
process.on('SIGTERM', stop);
process.on('exit', () => child?.kill('SIGKILL'));

build({ name: 'now' });
launch();
