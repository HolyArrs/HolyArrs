import { expect, test, type Browser, type Page } from '@playwright/test';
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, rmSync, statSync } from 'node:fs';
import { basename, join } from 'node:path';
import { noSidewaysScroll, openLibraryTab, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { filesIn, writeBookFiles } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';
import { discordPort, indexerKey, indexerPort, qbitPort, sabKey, sabPort } from '../fakes/index.mjs';

// End-to-end PR 7: Downloaders with books category, sending book releases from Choose a release,
// queue rows (book, author, form), single-file ebook & 80-part audiobook import (including pending
// parts waiting until all 80 arrive), History (form, Books filter, grouped Deleted row), single
// Discord alert for an 80-part audiobook, and SABnzbd usenet book download.
test.describe.configure({ mode: 'default' });

const sourceURL = `http://127.0.0.1:${indexerPort}`;
const qbitURL = `http://127.0.0.1:${qbitPort}`;
const sabURL = `http://127.0.0.1:${sabPort}`;
const discordURL = `http://127.0.0.1:${discordPort}`;

const control = async (address: string, q: Record<string, string>) => {
	const r = await fetch(`${address}?${new URLSearchParams(q)}`);
	expect(r.ok, await r.clone().text()).toBe(true);
	return r.json();
};

const sha256 = (file: string) => createHash('sha256').update(readFileSync(file)).digest('hex');

async function open(browser: Browser, size: 'desktop' | 'phone' = 'desktop', scheme: 'dark' | 'light' = 'dark'): Promise<Page> {
	const viewport = size === 'phone' ? { width: 390, height: 844 } : { width: 1440, height: 1000 };
	const ctx = await browser.newContext({ viewport, colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	await signIn(page, owner());
	return page;
}

test('send, queue, import single ebook and 80-part audiobook, History and single Discord alert', async ({ browser }) => {
	test.setTimeout(240_000);
	const page = await open(browser, 'desktop', 'dark');
	const call = await api(page);

	const libDir = join(tmp, 'books-getting-lib');
	const madeDir = join(tmp, 'books-getting-made');
	const saveDir = join(tmp, 'books-getting-torrents');
	const usenetDir = join(tmp, 'books-getting-usenet');
	for (const d of [libDir, madeDir, saveDir, usenetDir]) rmSync(d, { recursive: true, force: true });
	mkdirSync(libDir, { recursive: true });
	mkdirSync(saveDir, { recursive: true });
	mkdirSync(usenetDir, { recursive: true });

	// Build real tagged ebook and 80-part audiobook files.
	writeBookFiles(madeDir, 'both-forms', 'eighty-parts');
	const epubSrc = filesIn(join(madeDir, 'both-forms')).find((f) => f.endsWith('.epub'))!;
	expect(epubSrc).toBeTruthy();
	const epubHash = sha256(epubSrc);
	const obsSrcDir = join(madeDir, 'eighty-parts', 'Mara Ellwood', 'The Tidewater Lamps', '2 - The Drowned Observatory');
	const obsSrcParts = filesIn(obsSrcDir)
		.filter((f) => f.endsWith('.mp3'))
		.sort((a, b) => a.localeCompare(b, undefined, { numeric: true }));
	expect(obsSrcParts).toHaveLength(80);
	const obsSrcHashes = obsSrcParts.map(sha256);

	// Use a dedicated fresh books Library folder so disk verification is exact.
	const lfRes = await call('POST', '/library-folders', { path: libDir, kind: 'book', label: 'Getting Books' });
	expect(lfRes.status(), await lfRes.text()).toBe(201);
	const { id: lfId } = (await lfRes.json()) as { id: number };

	// Remove any existing Salt Lantern / Drowned Observatory copies from earlier specs.
	const existingBooks = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	for (const b of existingBooks.titles) {
		if (b.name === 'The Salt Lantern' || b.name === 'The Drowned Observatory') {
			await call('POST', `/titles/${b.id}/delete`, { delete_files: false, apply: true });
		}
	}

	// Point fake Source & fake qBittorrent at our real files.
	const epubRel = (await control(`${sourceURL}/set`, { release: 'lantern-epub', files: epubSrc })) as { hash: string; title: string };
	const obsRel = (await control(`${sourceURL}/set`, { release: 'observatory-80', files: obsSrcDir })) as { hash: string; title: string };
	await control(`${qbitURL}/content`, { hash: epubRel.hash, from: epubSrc });
	await control(`${qbitURL}/content`, { hash: obsRel.hash, from: obsSrcDir });
	await control(`${qbitURL}/set`, { save: saveDir });

	// 1. Add qBittorrent with category_books='books', then inspect Settings > Downloaders UI.
	const qbitAdd = await call('POST', '/downloaders', {
		name: 'Getting Books qBit',
		kind: 'qbittorrent',
		url: qbitURL,
		secret: ['e2e', 'any', 'key'].join('-'),
		category: 'holyarrs',
		category_books: 'books',
		path_map: [{ theirs: saveDir, ours: saveDir }],
		allow_local_network: true
	});
	expect(qbitAdd.status(), await qbitAdd.text()).toBe(201);
	const qbitDr = (await qbitAdd.json()) as { id: number; category_books: string };
	expect(qbitDr.category_books).toBe('books');

	await page.goto('/settings/downloaders');
	const qbitCard = page.getByTestId('downloader').filter({ hasText: 'Getting Books qBit' });
	await expect(qbitCard).toBeVisible();
	await qbitCard.getByRole('button', { name: 'Change' }).click();
	await page.locator('details.more summary').first().click();
	await expect(page.locator('#dl-cat-books')).toBeVisible();
	await expect(page.locator('#dl-cat-books')).toHaveValue('books');
	await axe(page, 'downloaders with books category desktop dark');
	await noSidewaysScroll(page);
	await page.getByRole('button', { name: 'Cancel' }).click();

	// Add Book Torznab Source + Discord Alert.
	const srcRes = await call('POST', '/sources', {
		name: 'Getting Books Source',
		format: 'torznab',
		url: `${sourceURL}/api`,
		api_key: indexerKey,
		allow_local_network: true,
		kinds: ['book']
	});
	expect(srcRes.status(), await srcRes.text()).toBe(201);
	const { id: srcId } = (await srcRes.json()) as { id: number };

	const alertRes = await call('POST', '/alerts', {
		name: 'Getting Books Discord',
		kind: 'discord',
		url: `${discordURL}/api/webhooks/1/books`,
		allow_local_network: true,
		moments: ['grab', 'import', 'download_failed', 'needs_decision']
	});
	expect(alertRes.status(), await alertRes.text()).toBe(201);
	const { id: alertId } = (await alertRes.json()) as { id: number };

	const beforeDiscord = ((await (await fetch(`${discordURL}/posts`)).json()) as unknown[]).length;

	let saltId = 0;
	let obsId = 0;
	try {
		// 2. Add The Salt Lantern (ebook) and The Drowned Observatory (audiobook) with keep_up_to_date=false so we drive Choose a release deterministically.
		const addSalt = await call('POST', '/books', {
			id: 'holyarrs:bk-salt-lantern',
			library_folder_id: lfId,
			keep_up_to_date: false,
			forms: [{ format: 'ebook', library_folder_id: lfId }]
		});
		expect(addSalt.status(), await addSalt.text()).toBe(201);
		saltId = ((await addSalt.json()) as { title: { id: number } }).title.id;

		const addObs = await call('POST', '/books', {
			id: 'holyarrs:bk-drowned-observatory',
			library_folder_id: lfId,
			keep_up_to_date: false,
			forms: [{ format: 'audiobook', library_folder_id: lfId }]
		});
		expect(addObs.status(), await addObs.text()).toBe(201);
		obsId = ((await addObs.json()) as { title: { id: number } }).title.id;

		// 3. Choose a release on The Salt Lantern > send lantern-epub to qBittorrent.
		await page.goto(`/library/${saltId}`);
		await openLibraryTab(page);
		await page.getByTestId('book-copy').first().getByTestId('book-copy-pick').click();
		const sheet = page.getByTestId('release-sheet');
		await expect(sheet).toBeVisible();
		await sheet.getByTestId('release-sheet-search').click();
		const epubRow = sheet.getByTestId('release').filter({ hasText: 'Mara Ellwood - The Salt Lantern (2015) [EPUB]' }).first();
		await expect(epubRow).toBeVisible({ timeout: 30_000 });
		await epubRow.locator('.rs-choose').click();
		await expect(sheet).toBeHidden({ timeout: 15_000 });

		// Verify qBittorrent received it with category 'books'.
		const qbitState = async () => ((await control(`${qbitURL}/state`, {})) as { torrents: { hash: string; category: string }[] }).torrents;
		await expect.poll(async () => (await qbitState()).find((t) => t.hash === epubRel.hash)?.category, { timeout: 30_000 }).toBe('books');

		// Verify queue row on /downloads names book, author and form.
		await page.goto('/downloads');
		const epubQueueRow = page.getByTestId('dl-table-row').filter({ hasText: 'The Salt Lantern' }).first();
		await expect(epubQueueRow).toBeVisible({ timeout: 30_000 });
		await expect(epubQueueRow).toContainText('Mara Ellwood');
		await expect(epubQueueRow).toContainText('Ebook');
		await axe(page, 'downloads queue with book desktop dark');
		await noSidewaysScroll(page);

		// Finish ebook download -> verify imported to disk with matching sha256 & source intact.
		await control(`${qbitURL}/set`, { hash: epubRel.hash, write: 'all' });
		const mainFiles = async (titleId: number) => {
			const data = (await (await call('GET', `/titles/${titleId}/copies`)).json()) as { files: { RelativePath: string; Role: string; VersionID: number }[] };
			return (data.files ?? []).filter((f) => f.Role === 'main');
		};
		await expect.poll(async () => (await mainFiles(saltId)).length, { timeout: 60_000 }).toBe(1);
		const saltFiles = await mainFiles(saltId);
		const importedEpub = join(libDir, saltFiles[0].RelativePath);
		expect(sha256(importedEpub)).toBe(epubHash);
		// Hardlink when on same filesystem, and source stays intact.
		const seededEpub = join(saveDir, basename(epubSrc));
		expect(sha256(seededEpub)).toBe(epubHash);
		expect(statSync(importedEpub).ino).toBe(statSync(seededEpub).ino);

		// 4. Send 80-part audiobook (observatory-80) via Choose a release.
		await page.goto(`/library/${obsId}`);
		await openLibraryTab(page);
		await page.getByTestId('book-copy').first().getByTestId('book-copy-pick').click();
		await expect(sheet).toBeVisible();
		await sheet.getByTestId('release-sheet-search').click();
		const obsRow = sheet.getByTestId('release').filter({ hasText: '[MP3 64kbps]' }).first();
		await expect(obsRow).toBeVisible({ timeout: 30_000 });
		await obsRow.locator('.rs-choose').click();
		await expect(sheet).toBeHidden({ timeout: 15_000 });

		await expect.poll(async () => (await qbitState()).find((t) => t.hash === obsRel.hash)?.category, { timeout: 30_000 }).toBe('books');

		// Walk E1: only 47 of 80 parts on disk while client claims done -> never imported with 47!
		await control(`${qbitURL}/set`, { hash: obsRel.hash, write: '47', state: 'uploading', progress: '1' });
		await page.goto('/downloads');
		const obsQueueRow = page.getByTestId('dl-table-row').filter({ hasText: 'The Drowned Observatory' }).first();
		await expect(obsQueueRow).toBeVisible({ timeout: 30_000 });
		await expect(obsQueueRow).toContainText('Mara Ellwood');
		await expect(obsQueueRow).toContainText('Audiobook');
		expect((await mainFiles(obsId)).length).toBe(0);

		// Now write all 80 parts -> import finishes with all 80 parts!
		await control(`${qbitURL}/set`, { hash: obsRel.hash, write: 'all' });
		await expect.poll(async () => (await mainFiles(obsId)).length, { timeout: 90_000 }).toBe(80);
		const obsFiles = (await mainFiles(obsId)).sort((a, b) => a.RelativePath.localeCompare(b.RelativePath, undefined, { numeric: true }));
		expect(obsFiles).toHaveLength(80);
		expect(obsFiles.map((f) => sha256(join(libDir, f.RelativePath)))).toEqual(obsSrcHashes);

		// 5. Verify Discord received ONE imported alert for the 80-part audiobook, not 80!
		await expect.poll(async () => {
			const posts = ((await (await fetch(`${discordURL}/posts`)).json()) as { embeds?: { title?: string }[] }[]).slice(beforeDiscord);
			return posts.filter((p) => p.embeds?.[0]?.title === 'In the Library: Mara Ellwood – The Drowned Observatory (Audiobook)').length;
		}, { timeout: 30_000 }).toBe(1);
		const newPosts = ((await (await fetch(`${discordURL}/posts`)).json()) as { embeds?: { title?: string }[] }[]).slice(beforeDiscord);
		const obsImportAlerts = newPosts.filter((p) => p.embeds?.[0]?.title?.includes('The Drowned Observatory') && p.embeds?.[0]?.title?.startsWith('In the Library:'));
		expect(obsImportAlerts).toHaveLength(1);

		// 6. Delete the 80-part Audiobook copy and verify History groups it into 1 Deleted row + Books filter works.
		const delVer = await call('POST', `/titles/${obsId}/delete`, { version_id: obsFiles[0].VersionID, delete_files: true, apply: true });
		expect(delVer.status(), await delVer.text()).toBe(200);
		const heldEvents = (await (await call('GET', `/events?title=${obsId}&kind=file_held`)).json()) as { events: { Data?: { count?: number } }[] };
		expect(heldEvents.events).toHaveLength(1);
		expect(heldEvents.events[0].Data?.count).toBeGreaterThanOrEqual(80);

		await page.goto('/downloads/history');
		await expect(page.getByText('The Salt Lantern').first()).toBeVisible({ timeout: 30_000 });
		await expect(page.getByText('The Drowned Observatory').first()).toBeVisible();
		await axe(page, 'history with books desktop dark');
		await noSidewaysScroll(page);

		// Phone light check on Downloads & History.
		const phone = await open(browser, 'phone', 'light');
		await phone.goto('/downloads/history?type=books');
		await expect(phone.getByText('The Salt Lantern').first()).toBeVisible({ timeout: 30_000 });
		await axe(phone, 'history filtered by books phone light');
		await noSidewaysScroll(phone);
		await phone.context().close();

		// 7. SABnzbd usenet book download (Walk D12): books category + import.
		const nzbName = 'Mara Ellwood - The Salt Lantern (2015) [EPUB]';
		await control(`${sabURL}/set`, { complete: usenetDir });
		await control(`${sabURL}/api`, { mode: 'set_config', section: 'categories', name: 'books', dir: 'books', apikey: sabKey });
		await control(`${sabURL}/content`, { job: nzbName, from: epubSrc });
		const usenetSrc = await call('POST', '/sources', {
			name: 'Getting Books Usenet',
			format: 'newznab',
			url: `${sourceURL}/usenet/api`,
			api_key: indexerKey,
			allow_local_network: true,
			kinds: ['book']
		});
		expect(usenetSrc.status(), await usenetSrc.text()).toBe(201);
		const { id: usenetSrcId } = (await usenetSrc.json()) as { id: number };
		const sabDrRes = await call('POST', '/downloaders', {
			name: 'Getting Books SABnzbd',
			kind: 'sabnzbd',
			url: sabURL,
			secret: sabKey,
			category: 'holyarrs',
			category_books: 'books',
			path_map: [{ theirs: usenetDir, ours: usenetDir }],
			allow_local_network: true
		});
		expect(sabDrRes.status(), await sabDrRes.text()).toBe(201);
		const { id: sabDrId } = (await sabDrRes.json()) as { id: number };
		try {
			// Delete Salt Lantern and re-add fresh for Usenet download.
			await call('POST', `/titles/${saltId}/delete`, { delete_files: true, apply: true });
			saltId = 0;
			const addUsenet = await call('POST', '/books', {
				id: 'holyarrs:bk-salt-lantern',
				library_folder_id: lfId,
				keep_up_to_date: false,
				forms: [{ format: 'ebook', library_folder_id: lfId }]
			});
			expect(addUsenet.status(), await addUsenet.text()).toBe(201);
			saltId = ((await addUsenet.json()) as { title: { id: number } }).title.id;

			// Temporarily remove qBittorrent Source so Choose a release searches Usenet Source.
			await call('DELETE', `/sources/${srcId}`);
			const pageU = await open(browser, 'desktop', 'dark');
			await pageU.goto(`/library/${saltId}`);
			await openLibraryTab(pageU);
			await pageU.getByTestId('book-copy').first().getByTestId('book-copy-pick').click();
			const sheetU = pageU.getByTestId('release-sheet');
			await sheetU.getByTestId('release-sheet-search').click();
			const nzbRow = sheetU.getByTestId('release').filter({ hasText: nzbName }).first();
			await expect(nzbRow).toBeVisible({ timeout: 30_000 });
			await nzbRow.locator('.rs-choose').click();
			await expect(sheetU).toBeHidden({ timeout: 15_000 });

			const sabJobs = async () => ((await control(`${sabURL}/state`, {})) as { jobs: { name: string; category: string }[] }).jobs;
			await expect.poll(async () => (await sabJobs()).find((j) => j.name === nzbName)?.category, { timeout: 30_000 }).toBe('books');

			await control(`${sabURL}/set`, { job: nzbName, status: 'Completed' });
			await expect.poll(async () => (await mainFiles(saltId)).length, { timeout: 60_000 }).toBe(1);
			await pageU.context().close();
		} finally {
			await call('DELETE', `/downloaders/${sabDrId}`);
			await call('DELETE', `/sources/${usenetSrcId}`);
		}
	} finally {
		if (saltId) await call('POST', `/titles/${saltId}/delete`, { delete_files: true, apply: true });
		if (obsId) await call('POST', `/titles/${obsId}/delete`, { delete_files: true, apply: true });
		await call('DELETE', `/alerts/${alertId}`);
		await call('DELETE', `/sources/${srcId}`);
		await call('DELETE', `/downloaders/${qbitDr.id}`);
		await call('DELETE', `/library-folders/${lfId}`);
		await control(`${sourceURL}/set`, { release: 'lantern-epub', files: '' });
		await control(`${sourceURL}/set`, { release: 'observatory-80', files: '' });
		await page.context().close();
	}
});
