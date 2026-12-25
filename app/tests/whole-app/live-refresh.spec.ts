import { expect, test, type Browser, type Page } from '@playwright/test';
import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { indexerKey, indexerPort, qbitPort } from '../fakes/index.mjs';
import { api, type Call } from '../helpers/api.ts';
import { tmp } from '../helpers/data-folder.ts';
import { owner, signIn } from '../helpers/helpers.ts';

// Live news replaces the record a page shows with a fresh copy of the same one. What the person
// was doing there stays: the scroll, ticks not sent yet, an open panel or question.
const phone = { width: 400, height: 800 };
const slow = { timeout: 45_000 };
let own: Page;
let call: Call;
let member: Page;
let memberCall: Call;
let flips = 0;
const ids: Record<string, number> = {};

const json = async (path: string) => (await call('GET', path)).json();

/** otherNews edits a movie no page here shows, and waits until the page has read its record again. */
async function otherNews(page: Page, reread: string | RegExp) {
	const read = page.waitForResponse((r) => r.request().method() === 'GET' && (typeof reread === 'string' ? new URL(r.url()).pathname.endsWith(reread) : reread.test(r.url())));
	expect((await call('PUT', `/titles/${ids['Ember Road']}`, { keep_up_to_date: ++flips % 2 === 1 })).ok()).toBe(true);
	await read;
	// The page draws the answer, and anything it would read again gets its time.
	await page.waitForTimeout(700);
}

/** seen notes every value fn has, frame by frame, until the returned function reads them. */
async function seen(page: Page, fn: () => string) {
	await page.evaluate((src) => {
		const read = (0, eval)(`(${src})`) as () => string;
		const list: string[] = ((window as unknown as { seen: string[] }).seen = []);
		const step = () => {
			const v = read();
			if (list.at(-1) !== v) list.push(v);
			requestAnimationFrame(step);
		};
		step();
	}, fn.toString());
	return () => page.evaluate(() => (window as unknown as { seen: string[] }).seen);
}

async function add(path: '/titles' | '/shows', name: string, tmdb: number, more: object = {}) {
	const have = ((await json('/titles')) as { titles: { id: number; name: string }[] }).titles.find((t) => t.name === name);
	if (have) return void (ids[name] = have.id);
	const r = await call('POST', path, { id: `tmdb:${tmdb}`, search_on_add: false, keep_up_to_date: false, follow: false, ...more });
	expect(r.status(), await r.text()).toBe(201);
	ids[name] = ((await r.json()) as { title: { id: number } }).title.id;
}

async function memberPage(browser: Browser): Promise<Page> {
	const inv = (await (await call('POST', '/users/invites', { role: 'member' })).json()) as { path: string };
	const page = await (await browser.newContext({ viewport: phone })).newPage();
	const r = await page.request.post(`/api/v1/auth/invites/${inv.path.split('/').pop()}`, { data: { ...owner(), name: `fresh${Date.now()}` } });
	expect(r.status(), await r.text()).toBe(201);
	return page;
}

test.beforeAll(async ({ browser }) => {
	test.setTimeout(180_000);
	own = await (await browser.newContext({ viewport: phone })).newPage();
	await signIn(own, owner());
	call = await api(own);
	const { library_folders } = (await json('/library-folders')) as { library_folders: { id: number; kind: string }[] };
	let shows = library_folders.find((f) => f.kind === 'show')?.id;
	if (!shows) {
		mkdirSync(join(tmp, 'shows'), { recursive: true });
		shows = ((await (await call('POST', '/library-folders', { path: join(tmp, 'shows'), kind: 'show', label: 'Shows' })).json()) as { id: number }).id;
	}
	await add('/titles', 'Ember Road', 900006);
	await add('/titles', 'Paper Harbour', 900002);
	await add('/titles', 'Salt Choir', 900005);
	await add('/shows', 'Harbour Lights', 800001, { library_folder_id: shows });

	// A failed test starts a new worker, which comes through here again.
	if (!((await json(`/titles/${ids['Paper Harbour']}`)) as { slots: { file?: unknown }[] }).slots.some((x) => x.file)) {
		const byHand = join(tmp, 'live-refresh');
		rmSync(byHand, { recursive: true, force: true });
		mkdirSync(byHand, { recursive: true });
		const { extra_folders = [] } = (await json('/settings/import-folders')) as { extra_folders?: string[] };
		expect((await call('PUT', '/settings/import-folders', { extra_folders: [...extra_folders.filter((f) => f !== byHand), byHand] })).ok()).toBe(true);
		const file = join(byHand, 'Paper.Harbour.2023.1080p.WEB-DL.H264-LAB.mkv');
		writeFileSync(file, 'stand-in video '.repeat(64));
		const placed = (await (await call('POST', '/manual-import', { items: [{ path: file, title_id: ids['Paper Harbour'], mode: 'move' }] })).json()) as { results: { outcome: string; error?: string }[] };
		expect(placed.results[0].outcome, placed.results[0].error).toBe('placed');
	}

	const qbit = `http://127.0.0.1:${qbitPort}`;
	if (!((await json('/downloaders')) as { downloaders: { url: string }[] }).downloaders.some((d) => d.url.startsWith(qbit))) {
		const r = await call('POST', '/downloaders', { name: 'Refresh qBit', kind: 'qbittorrent', url: qbit, username: 'fake', secret: ['stand', 'in', 'qbit'].join('-'), category: 'holyarrs', allow_local_network: true });
		expect(r.ok(), await r.text()).toBe(true);
	}
	const feed = `http://127.0.0.1:${indexerPort}/api`;
	if (!((await json('/sources')) as { sources: { url: string }[] }).sources.some((s) => s.url === feed)) {
		const r = await call('POST', '/sources', { name: 'Refresh Torznab', format: 'torznab', url: feed, api_key: indexerKey, allow_local_network: true });
		expect(r.ok(), await r.text()).toBe(true);
	}
	member = await memberPage(browser);
	memberCall = await api(member);
});

test.beforeEach(async () => {
	await own.unrouteAll({ behavior: 'ignoreErrors' });
	await own.setViewportSize(phone);
});

test('Downloads on a phone: the details sheet keeps its scroll while the download moves', async () => {
	const qbit = `http://127.0.0.1:${qbitPort}`;
	const hash = (0xa547000).toString(16).padStart(40, '0');
	await fetch(`${qbit}/set?outside=1`);
	await fetch(`${qbit}/set?hash=${hash}&progress=0.3&state=downloading&dlspeed=1000000&eta=900`);
	await own.goto('/downloads');
	const row = own.locator('[data-testid="dl-table-row"]').filter({ hasText: 'Old.Outside.Job.1' });
	await expect(row.locator('[data-col="progress"]')).toContainText('30%', slow);
	await row.getByTestId('dl-line').click();
	const sheet = own.getByTestId('dl-pane');
	await expect(sheet.getByTestId('dl-health')).toContainText('30%');
	await sheet.evaluate((el) => (el.scrollTop = 80));
	await expect.poll(() => sheet.evaluate((el) => el.scrollTop)).toBe(80);
	await fetch(`${qbit}/set?hash=${hash}&progress=0.6&dlspeed=2000000`);
	await expect(sheet.getByTestId('dl-health')).toContainText('60%', slow);
	expect(await sheet.evaluate((el) => el.scrollTop)).toBe(80);
});

test('Requests: a season left out stays left out when another request comes in', async () => {
	const made = await memberCall('POST', '/asks', { id: 'tmdb:800002', kind: 'show', seasons: [1, 2] });
	expect(made.status(), await made.text()).toBeLessThan(300);
	const { ask } = (await made.json()) as { ask: { id: number } };
	await own.goto(`/requests?ask=${ask.id}`);
	const seasons = own.getByTestId('ask-season');
	await expect(seasons).toHaveCount(2);
	const box = seasons.first().getByRole('checkbox');
	await box.uncheck();
	await expect(seasons.first()).toHaveAttribute('data-tick', 'none');
	const read = own.waitForResponse((r) => /\/api\/v1\/asks\?/.test(r.url()));
	expect((await memberCall('POST', '/asks', { id: 'tmdb:900007' })).status()).toBeLessThan(300);
	await read;
	await own.waitForTimeout(700);
	await expect(seasons.first()).toHaveAttribute('data-tick', 'none');
	// What Approve sends leaves the season out too.
	let sent = '';
	await own.route('**/api/v1/asks/*/approve', (r) => {
		sent = r.request().postData() ?? '';
		return r.fulfill({ status: 500, json: { error: 'not in this test' } });
	});
	await own.locator('.act.primary').filter({ hasText: 'Approve' }).last().click();
	await expect.poll(() => sent, { timeout: 20_000 }).not.toBe('');
	expect(JSON.parse(sent).seasons).toEqual([2]);
});

test('Episode sheet: the open subtitles panel and the scroll stay', async () => {
	await own.goto(`/library/${ids['Harbour Lights']}?tab=library`);
	const season = own.getByTestId('season').last().locator('.main');
	if ((await season.getAttribute('aria-expanded')) !== 'true') await season.click();
	await own.locator('.epr-text').first().click();
	await own.getByTestId('episode-subtitles-row').locator('.q-more button').first().click();
	await own.getByRole('menuitem').first().click();
	const panel = own.getByTestId('episode-subtitles');
	await expect(panel).toBeVisible();
	const looks = await seen(own, () => (document.querySelector('[data-testid="episode-subtitles"]') ? 'open' : 'closed'));
	await otherNews(own, `/titles/${ids['Harbour Lights']}`);
	expect(await looks()).toEqual(['open']);
});

test('History: the question before another release is searched stays open', async () => {
	await call('PUT', `/titles/${ids['Salt Choir']}`, { keep_up_to_date: true });
	expect((await call('POST', `/titles/${ids['Salt Choir']}/search`, {})).ok()).toBe(true);
	await expect.poll(async () => ((await json(`/events?title=${ids['Salt Choir']}&limit=20`)) as { events: { Kind: string }[] }).events.map((e) => e.Kind), slow).toContain('download_sent');
	await own.setViewportSize({ width: 1400, height: 900 });
	await own.goto(`/downloads/history?title=${ids['Salt Choir']}`);
	await own.getByTestId('history-row').first().click();
	await own.locator('button[data-testid="history-find"]').click();
	const ask = own.getByTestId('history-find-confirm');
	await expect(ask).toBeVisible();
	const read = own.waitForResponse((r) => /\/api\/v1\/events\?/.test(r.url()), slow);
	await call('POST', `/titles/${ids['Salt Choir']}/refresh`);
	await read;
	await own.waitForTimeout(700);
	await expect(ask).toBeVisible();
});

test('Add-ons: a folder picked but not saved stays when the plugin list is read again', async () => {
	const plugin = {
		id: 'folders', name: 'Folders', version: '1.0.0', installed: true, installed_version: '1.0.0', running: false, enabled: false,
		access: { hosts: [], actions: [], folders: [{ name: 'media', mode: 'read', required: true }] }, grants: { media: { path: '/data/old', mode: 'read' } }
	};
	await own.route('**/api/v1/plugins**', (r) => {
		if (r.request().method() === 'GET') return r.fulfill({ json: { can_run: true, key_set: true, plugins: [plugin] } });
		if (r.request().url().endsWith('/approve')) plugin.grants.media.path = '/data/saved';
		return r.fulfill({ json: { ok: true } });
	});
	await own.route('**/api/v1/library-folders', (r) => r.fulfill({ json: { library_folders: ['/data/movies', '/data/saved'].map((path) => ({ label: path, path })) } }));
	await own.goto('/add-ons#folders');
	const panel = own.getByTestId('plugin-detail');
	await panel.getByRole('tab', { name: 'Choices' }).click();
	const pick = panel.getByTestId('plugin-folder-media');
	await expect(pick).toHaveValue('/data/old');
	await pick.selectOption('/data/movies');
	const read = own.waitForResponse((r) => r.url().endsWith('/api/v1/plugins') && r.request().method() === 'GET');
	await panel.getByRole('button', { name: 'Start Folders' }).click();
	await read;
	await own.waitForTimeout(500);
	await expect(pick).toHaveValue('/data/movies');
	// What the server saved still comes in.
	await panel.getByTestId('plugin-approve-save').click();
	await expect(pick).toHaveValue('/data/saved');
});

test('Movie page: the file score and the Open in button do not blink', async () => {
	const id = ids['Paper Harbour'];
	await own.route('**/api/v1/media-servers/watch-links**', (r) => r.fulfill({ json: { links: [{ kind: 'jellyfin', server: 'Lab', url: 'http://127.0.0.1:9/x' }] } }));
	await own.goto(`/library/${id}?tab=library`);
	await expect(own.getByTestId('file-points')).toBeVisible();
	await expect(own.getByTestId('watch-link')).toBeVisible();
	const looks = await seen(own, () => ['file-points', 'watch-link'].map((k) => `${k} ${document.querySelector(`[data-testid="${k}"]`) ? 'shown' : 'gone'}`).join(', '));
	// The score is still read again: an upgrade changes it.
	const score = own.waitForRequest(/\/points\?/);
	await otherNews(own, `/titles/${id}`);
	await score;
	expect(await looks()).toEqual(['file-points shown, watch-link shown']);
});

test('Movie page: the Keep switch stays in the open menu', async () => {
	const id = ids['Paper Harbour'];
	await own.goto(`/library/${id}`);
	await own.getByRole('button', { name: 'More actions' }).first().click();
	await expect(own.getByTestId('title-keep')).toBeVisible();
	const looks = await seen(own, () => (document.querySelector('[data-testid="title-keep"]') ? 'shown' : 'gone'));
	await otherNews(own, `/titles/${id}`);
	expect(await looks()).toEqual(['shown']);
});

test('A title without a TMDB id: the cast row and the page height stay', async () => {
	const id = ids['Paper Harbour'];
	await own.route(`**/api/v1/titles/${id}`, async (r) => {
		if (r.request().method() !== 'GET') return r.continue();
		const answer = await r.fetch();
		const title = (await answer.json()) as { ids: { tmdb?: string } };
		delete title.ids.tmdb;
		return r.fulfill({ response: answer, json: title });
	});
	await own.route(`**/api/v1/titles/${id}/people`, (r) => r.fulfill({ json: { people: Array.from({ length: 14 }, (_, i) => ({ person: { id: `tmdb:${i + 1}`, name: `Person ${i + 1}` }, roles: ['actor'], characters: [] })) } }));
	await own.goto(`/library/${id}`);
	await expect(own.locator('#title-cast')).toContainText('Person 1');
	await own.waitForTimeout(2500);
	const looks = await seen(own, () => `${document.querySelector('#title-cast')?.getAttribute('aria-busy') ? 'loading' : 'shown'} ${document.documentElement.scrollHeight}`);
	await otherNews(own, `/titles/${id}`);
	expect(await looks()).toHaveLength(1);
});

test("A member's requests: the line saying nothing was found does not blink", async () => {
	const made = (await (await memberCall('POST', '/asks', { id: 'tmdb:900008' })).json()) as { ask: { id: number } };
	expect((await call('POST', `/asks/${made.ask.id}/approve`, {})).ok()).toBe(true);
	await member.route(/\/api\/v1\/asks\?/, async (r) => {
		const answer = await r.fetch();
		const list = (await answer.json()) as { asks?: { state: string; step?: unknown }[] };
		for (const a of list.asks ?? []) if (a.state === 'approved') delete a.step;
		return r.fulfill({ response: answer, json: list });
	});
	await member.route('**/search-outcome', (r) => r.fulfill({ json: { empty: true, at: new Date().toISOString(), sources: [] } }));
	await member.goto('/requests');
	await member.getByRole('button', { name: /^Approved/ }).click();
	await expect(member.getByTestId('search-outcome')).toHaveCount(1);
	const looks = await seen(member, () => String(document.querySelectorAll('[data-testid="search-outcome"]').length));
	const read = member.waitForResponse((r) => /\/api\/v1\/asks\?/.test(r.url()), slow);
	expect((await memberCall('POST', '/asks', { id: 'tmdb:900009' })).status()).toBeLessThan(300);
	await read;
	await member.waitForTimeout(700);
	expect(await looks()).toEqual(['1']);
});
