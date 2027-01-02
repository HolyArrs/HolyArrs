import { expect, test, type Browser, type Page } from '@playwright/test';
import { createHash } from 'node:crypto';
import { cpSync, mkdirSync, readFileSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { filesIn, settle, writeBookFiles } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';
import { oldKey, oldLazyLibrarianPort, oldReadarrAudioPort, oldReadarrEbookPort } from '../fakes/index.mjs';

// End-to-end PR 9: Settings (Parts, Search, API Keys /readarr), moving from two Readarr servers
// and LazyLibrarian (merge into 1 book with 2 Copies + Undo), Clean-up rules for audiobooks,
// and Library Statistics for Books (desktop + phone + axe).
test.describe.configure({ mode: 'default' });

const sha256 = (p: string) => createHash('sha256').update(readFileSync(p)).digest('hex');

async function openOwner(browser: Browser, size: 'desktop' | 'phone' = 'desktop', scheme: 'dark' | 'light' = 'dark'): Promise<Page> {
	const viewport = size === 'phone' ? { width: 390, height: 844 } : { width: 1440, height: 1000 };
	const ctx = await browser.newContext({ viewport, colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	await signIn(page, owner());
	return page;
}

async function runMigrateCheck<T>(call: Awaited<ReturnType<typeof api>>, path: string, body: unknown): Promise<T> {
	const start = await call('POST', path, body);
	expect([200, 202], await start.text()).toContain(start.status());
	let cur = (await start.json()) as { state?: string; check_id?: string; error?: string } & T;
	const deadline = Date.now() + 60_000;
	while (cur.state === 'running') {
		expect(Date.now(), `check ${path} timed out`).toBeLessThan(deadline);
		await new Promise((r) => setTimeout(r, 300));
		const poll = await call('GET', `/migrate/checks/${encodeURIComponent(cur.check_id ?? '')}`);
		expect(poll.status(), await poll.text()).toBe(200);
		cur = (await poll.json()) as { state?: string; check_id?: string; error?: string } & T;
	}
	expect(cur.error ?? '').toBe('');
	return cur;
}

async function runMoveAndUndo(call: Awaited<ReturnType<typeof api>>, snapshotIDs: number[]) {
	await runMigrateCheck<{ plan?: unknown }>(call, '/migrate/plan', { snapshots: snapshotIDs, path_rules: [], skip: [] });
	const dry = await runMigrateCheck<{ plan_hash?: string; report?: { counts: Record<string, number> } }>(call, '/migrate/dry-run', { snapshots: snapshotIDs, path_rules: [], skip: [] });
	expect(dry.report?.counts.failed ?? 0).toBe(0);
	const planHash = dry.plan_hash ?? '';
	expect(planHash).toBeTruthy();

	const moveStart = await call('POST', '/migrate/moves', { snapshots: snapshotIDs, path_rules: [], skip: [], plan_hash: planHash });
	expect(moveStart.status(), await moveStart.text()).toBe(202);
	const { move } = (await moveStart.json()) as { move: { id: number } };
	await expect.poll(async () => {
		const r = (await (await call('GET', `/migrate/moves/${move.id}`)).json()) as { move: { state: string; report?: { counts: Record<string, number> } } };
		if (r.move.state === 'done') expect(r.move.report?.counts.failed ?? 0).toBe(0);
		return r.move.state;
	}, { timeout: 90_000 }).toBe('done');

	return {
		moveID: move.id,
		async undo() {
			const u = await call('POST', `/migrate/moves/${move.id}/undo`, {});
			expect(u.status(), await u.text()).toBe(202);
			await expect.poll(async () => {
				const r = (await (await call('GET', `/migrate/moves/${move.id}`)).json()) as { move: { state: string } };
				return r.move.state;
			}, { timeout: 90_000 }).toBe('undone');
		}
	};
}

test('Readarr v1 API key and endpoints work and refuse wrong key with 401', async ({ browser }) => {
	test.setTimeout(180_000);
	const page = await openOwner(browser, 'desktop', 'dark');
	const call = await api(page);

	// Enable Old-app API and generate Readarr key.
	const en = await call('PUT', '/settings/old-app-api', { enabled: true });
	expect(en.status(), await en.text()).toBe(200);
	const keyRes = await call('POST', '/settings/old-app-api/keys/readarr', {});
	expect(keyRes.status(), await keyRes.text()).toBe(201);
	const { key } = (await keyRes.json()) as { key: string };
	expect(key.length).toBeGreaterThan(10);

	// Settings > API Keys displays the Readarr address and Books side.
	await page.goto('/settings/api');
	await expect(page.locator('body')).toContainText('/readarr');

	const hdr = { 'X-Api-Key': key };
	// Wrong key -> 401.
	const bad = await page.request.get('/readarr/api/v1/system/status', { headers: { 'X-Api-Key': 'wrong-key' } });
	expect(bad.status()).toBe(401);

	// Status, root folders, profiles, author & book lists, lookup.
	const st = await page.request.get('/readarr/api/v1/system/status', { headers: hdr });
	expect(st.status()).toBe(200);
	expect(await st.json()).toMatchObject({ appName: 'Readarr' });

	const rf = await page.request.get('/readarr/api/v1/rootfolder', { headers: hdr });
	expect(rf.status()).toBe(200);
	const rootFolders = (await rf.json()) as { id: number; path: string }[];
	expect(rootFolders.length).toBeGreaterThan(0);

	const qp = await page.request.get('/readarr/api/v1/qualityprofile', { headers: hdr });
	expect(qp.status()).toBe(200);
	const profiles = (await qp.json()) as { id: number; name: string }[];
	expect(profiles.length).toBeGreaterThan(0);

	const lookup = await page.request.get('/readarr/api/v1/book/lookup?term=Ferryman', { headers: hdr });
	expect(lookup.status()).toBe(200);
	const hits = (await lookup.json()) as { foreignBookId: string; title: string }[];
	expect(hits.some((b) => b.title.includes('Ferryman'))).toBe(true);

	// Add a book via Readarr API, verify on book list and HolyArrs page, run command/queue/history/wanted, then delete.
	const add = await page.request.post('/readarr/api/v1/book', {
		headers: hdr,
		data: {
			foreignBookId: 'bk-ferrymans-ledger',
			title: "The Ferryman's Ledger",
			monitored: true,
			author: { foreignAuthorId: 'au-mara-ellwood', qualityProfileId: profiles[0].id, rootFolderPath: rootFolders[0].path, monitored: true }
		}
	});
	expect([200, 201]).toContain(add.status());
	const added = (await add.json()) as { id: number; title: string };
	expect(added.id).toBeGreaterThan(0);

	await page.goto(`/library/${added.id}`);
	await expect(page.locator('body')).toContainText("The Ferryman's Ledger");

	const cmd = await page.request.post('/readarr/api/v1/command', { headers: hdr, data: { name: 'BookSearch', bookIds: [added.id] } });
	expect([200, 201]).toContain(cmd.status());

	for (const p of ['/readarr/api/v1/author', '/readarr/api/v1/book', '/readarr/api/v1/queue', '/readarr/api/v1/history', '/readarr/api/v1/wanted/missing']) {
		const r = await page.request.get(p, { headers: hdr });
		expect(r.status(), p).toBe(200);
	}

	const del = await page.request.delete(`/readarr/api/v1/book/${added.id}`, { headers: hdr });
	expect([200, 204]).toContain(del.status());
	await page.context().close();
});

test('move from two Readarr servers and LazyLibrarian merges copies and undoes without touching disk', async ({ browser }) => {
	test.setTimeout(240_000);
	const page = await openOwner(browser, 'desktop', 'dark');
	const call = await api(page);

	// Verify Settings > Move shows Readarr and LazyLibrarian when books is on.
	await page.goto('/settings/move');
	await page.getByRole('button', { name: 'Add an app' }).click();
	const appSelect = page.getByRole('combobox').first();
	await expect(appSelect).toContainText('Readarr');
	await expect(appSelect).toContainText('LazyLibrarian');

	// Clean up any pre-existing Corin Falk books so the move starts clean.
	const existing = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	for (const b of existing.titles) {
		if (b.name === 'The Copper Meridian' || b.name === 'The Brass Compass') {
			await call('POST', `/titles/${b.id}/delete`, { delete_files: false, apply: true });
		}
	}

	// Prepare real settled ebook + audiobook files on disk for two Readarr servers.
	const made = join(tmp, 'pr9-move-made');
	const rootEbook = join(tmp, 'pr9-readarr-ebooks');
	const rootAudio = join(tmp, 'pr9-readarr-audio');
	for (const d of [made, rootEbook, rootAudio]) rmSync(d, { recursive: true, force: true });
	writeBookFiles(made, 'both-forms');
	const madeFiles = filesIn(made);
	const sampleEpub = madeFiles.find((f) => f.endsWith('.epub'))!;
	const sampleAudio = madeFiles.find((f) => f.endsWith('.m4b') || f.endsWith('.mp3'))!;
	const epubDest = join(rootEbook, 'Corin Falk', 'The Copper Meridian', 'The Copper Meridian.epub');
	const audioDest = join(rootAudio, 'Corin Falk', 'The Copper Meridian', 'The Copper Meridian.m4b');
	mkdirSync(join(rootEbook, 'Corin Falk', 'The Copper Meridian'), { recursive: true });
	mkdirSync(join(rootAudio, 'Corin Falk', 'The Copper Meridian'), { recursive: true });
	cpSync(sampleEpub, epubDest);
	cpSync(sampleAudio, audioDest);
	settle(rootEbook);
	settle(rootAudio);
	const epubSum = sha256(epubDest);
	const audioSum = sha256(audioDest);

	await page.request.post(`http://127.0.0.1:${oldReadarrEbookPort}/_config`, { data: { rootDir: rootEbook, bookFilePath: epubDest } });
	await page.request.post(`http://127.0.0.1:${oldReadarrAudioPort}/_config`, { data: { rootDir: rootAudio, bookFilePath: audioDest } });

	const r1 = await call('POST', '/migrate/read', { kind: 'readarr', url: `http://127.0.0.1:${oldReadarrEbookPort}`, key: oldKey, allow_local_network: true });
	expect(r1.status(), await r1.text()).toBe(201);
	const snap1 = ((await r1.json()) as { snapshot: { id: number } }).snapshot.id;

	const r2 = await call('POST', '/migrate/read', { kind: 'readarr', url: `http://127.0.0.1:${oldReadarrAudioPort}`, key: `${oldKey}-audio`, allow_local_network: true });
	expect(r2.status(), await r2.text()).toBe(201);
	const snap2 = ((await r2.json()) as { snapshot: { id: number } }).snapshot.id;

	const readarrMove = await runMoveAndUndo(call, [snap1, snap2]);
	const afterReadarr = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	const movedBook = afterReadarr.titles.find((b) => b.name === 'The Copper Meridian');
	expect(movedBook, 'merged Copper Meridian book').toBeTruthy();
	const detail = (await (await call('GET', `/titles/${movedBook!.id}`)).json()) as { versions: { book_format: string }[] };
	expect(detail.versions.map((v) => v.book_format).sort()).toEqual(['audiobook', 'ebook']);
	expect(sha256(epubDest)).toBe(epubSum);
	expect(sha256(audioDest)).toBe(audioSum);

	// Undo removes the migrated book cleanly and leaves disk files untouched.
	await readarrMove.undo();
	expect(sha256(epubDest)).toBe(epubSum);
	expect(sha256(audioDest)).toBe(audioSum);

	// Walk H3: LazyLibrarian read -> move -> verify -> undo.
	const rootLL = join(tmp, 'pr9-lazylibrarian');
	rmSync(rootLL, { recursive: true, force: true });
	const llDir = join(rootLL, 'Corin Falk', 'The Brass Compass');
	mkdirSync(llDir, { recursive: true });
	const llEpub = join(llDir, 'The Brass Compass.epub');
	const llAudio = join(llDir, 'The Brass Compass.m4b');
	cpSync(sampleEpub, llEpub);
	cpSync(sampleAudio, llAudio);
	settle(rootLL);
	const llEpubSum = sha256(llEpub);
	const llAudioSum = sha256(llAudio);

	await page.request.post(`http://127.0.0.1:${oldLazyLibrarianPort}/_config`, { data: { rootDir: rootLL, bookFile: llEpub, audioFile: llAudio } });
	const rLL = await call('POST', '/migrate/read', { kind: 'lazylibrarian', url: `http://127.0.0.1:${oldLazyLibrarianPort}`, key: oldKey, allow_local_network: true });
	expect(rLL.status(), await rLL.text()).toBe(201);
	const snapLL = ((await rLL.json()) as { snapshot: { id: number } }).snapshot.id;

	const llMove = await runMoveAndUndo(call, [snapLL]);
	const afterLL = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	expect(afterLL.titles.some((b) => b.name === 'The Brass Compass')).toBe(true);
	await llMove.undo();
	expect(sha256(llEpub)).toBe(llEpubSum);
	expect(sha256(llAudio)).toBe(llAudioSum);

	await page.context().close();
});

test('Settings parts, search, book cleanup rules, and book statistics work on desktop and phone with zero axe issues', async ({ browser }) => {
	test.setTimeout(180_000);
	for (const size of ['desktop', 'phone'] as const) {
		const page = await openOwner(browser, size, 'dark');

		// Settings > Parts shows Books.
		await page.goto('/settings/parts');
		await expect(page.locator('body')).toContainText('Books');
		if (size === 'phone') await noSidewaysScroll(page);
		await axe(page, `settings-parts-${size}`);

		// Settings > Search shows missing books search toggle.
		await page.goto('/settings/search');
		await expect(page.locator('body')).toContainText(/books/i);
		if (size === 'phone') await noSidewaysScroll(page);

		// Settings > Cleanup allows creating & previewing an Audiobook clean-up rule.
		await page.goto('/settings/cleanup');
		await expect(page.getByTestId('cleanup-rules')).toBeVisible();
		if (size === 'desktop') {
			await page.getByTestId('cleanup-add').click();
			await page.getByTestId('cleanup-name').fill('Old audiobooks');
			await page.getByTestId('cleanup-kind').selectOption('book');
			await page.getByTestId('cleanup-applies-to').selectOption('audiobooks');
			await page.getByTestId('cleanup-added-days').fill('0');
			await page.getByRole('button', { name: 'Preview' }).click();
			await expect(page.getByTestId('cleanup-preview-line')).toBeVisible();
		} else {
			await noSidewaysScroll(page);
		}
		await axe(page, `settings-cleanup-${size}`);

		// Library > Stats shows Books kind when books exist.
		await page.goto('/library/stats');
		await expect(page.locator('body')).toContainText('Books');
		if (size === 'phone') await noSidewaysScroll(page);
		await axe(page, `library-stats-${size}`);

		await page.context().close();
	}
});
