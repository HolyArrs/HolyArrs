import { expect, test, type Page, type TestInfo } from '@playwright/test';
import { createHash } from 'node:crypto';
import { cpSync, mkdirSync, readdirSync, readFileSync, renameSync, rmSync, statSync, utimesSync, writeFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api, type Call } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { writeBookFiles } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';

// Import a library for a books folder: real made-up files in the layouts people have, matched against the fake
// metadata server, put right by hand and brought in without a byte changed on disk; then the folder changes.
// Run with tests/setups/books.config.ts.

/** The files in a folder, without the mark HolyArrs keeps to know a drive again. */
const files = (dir: string) => readdirSync(dir, { recursive: true, withFileTypes: true }).filter((e) => e.isFile() && !e.name.startsWith('.holyarrs-folder-')).map((e) => join(e.parentPath, e.name)).sort();
const sums = (dir: string) => files(dir).map((f) => `${relative(dir, f)} ${createHash('sha256').update(readFileSync(f)).digest('hex')}`);

/** settle dates the files an hour back, as files that are done being copied. */
function settle(dir: string) {
	const then = new Date(Date.now() - 3_600_000);
	for (const f of files(dir)) utimesSync(f, then, then);
}

/** shelve writes the folder a person already has. */
function shelve(dir: string) {
	const made = `${dir}-made`;
	for (const d of [dir, made]) rmSync(d, { recursive: true, force: true });
	writeBookFiles(made, 'both-forms', 'eighty-parts', 'no-tags', 'refused', 'several-books');
	mkdirSync(dir, { recursive: true });
	for (const set of ['both-forms', 'eighty-parts']) cpSync(join(made, set), dir, { recursive: true });
	mkdirSync(join(dir, 'Old recordings/tape 9'), { recursive: true });
	const loose = files(join(made, 'no-tags'));
	loose.forEach((f, i) => cpSync(f, join(dir, `Old recordings/tape 9/0${i + 1}.mp3`)));
	mkdirSync(join(dir, 'Locked'), { recursive: true });
	cpSync(join(made, 'refused/locked/a.epub'), join(dir, 'Locked/a.epub'));
	writeFileSync(join(dir, 'to read.txt'), 'a note');
	settle(dir);
	return { made };
}

async function shot(page: Page, info: TestInfo, name: string) {
	await page.evaluate(() => scrollTo(0, 0));
	await page.screenshot({ path: info.outputPath(`${name}.png`), fullPage: true });
}

/** untilJob waits for a Job to end and returns it. */
async function untilJob(call: Call, id: number) {
	let job: { state: string; result?: unknown } = { state: '' };
	await expect(async () => {
		job = ((await (await call('GET', `/jobs/${id}`)).json()) as { job?: typeof job }).job ?? ((await (await call('GET', `/jobs/${id}`)).json()) as typeof job);
		expect(['done', 'failed']).toContain((job as { State?: string }).State ?? job.state);
	}).toPass({ timeout: 60_000 });
	return job;
}

for (const [name, width] of [['desktop', 1280], ['phone', 390]] as const) {
	test(`bring in the books of a folder, ${name}`, async ({ browser }, info) => {
		test.setTimeout(240_000);
		const dir = join(tmp, `my-books-${name}`);
		const { made } = shelve(dir);
		const before = sums(dir);
		const page = await (await browser.newContext({ viewport: { width, height: 900 }, hasTouch: name === 'phone' })).newPage();
		const errors: string[] = [];
		page.on('pageerror', (e) => errors.push(String(e)));
		page.on('response', (r) => r.status() >= 500 && errors.push(`${r.status()} ${r.url()}`));
		await signIn(page, owner());
		const call = await api(page);
		await call('PUT', '/settings/metadata', { mode: 'full', extras: false });
		const added = await call('POST', '/library-folders', { path: dir, kind: 'book', label: `My books ${name}` });
		expect(added.status(), await added.text()).toBe(201);

		const scan = async () => {
			await page.goto('/library/import');
			await page.getByLabel('Library folder').selectOption({ label: `Books: My books ${name} (${dir})` });
			await page.getByRole('button', { name: 'Scan', exact: true }).click();
			await expect(page.getByTestId('adopt-plan')).toBeVisible({ timeout: 60_000 });
		};
		const item = (folder: string) => page.getByTestId('import-item').filter({ has: page.locator(`[title="${folder}"]`) });
		const lantern = item('Mara Ellwood/The Salt Lantern');
		const observatory = item('Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory');
		const tape = item('Old recordings/tape 9');

		// B1: both layouts are found, the 80 parts are one audiobook and the note is not offered.
		await scan();
		await shot(page, info, '1-scanned');
		await expect(page.getByTestId('import-item')).toHaveCount(4);
		await expect(page.getByTestId('adopt-plan')).not.toContainText('to read');
		await expect(lantern.getByTestId('book-form')).toHaveCount(2);
		await expect(lantern.locator('[data-format="ebook"]')).toContainText(/epub, mobi|mobi, epub/);
		await expect(lantern.locator('[data-format="audiobook"]')).toContainText('Read by Imogen Vale');
		await expect(observatory.getByTestId('book-form')).toHaveCount(1);
		await expect(observatory.getByTestId('book-form')).toContainText('80 parts');
		await expect(observatory.getByTestId('import-pick')).toHaveValue('holyarrs:bk-drowned-observatory');
		await expect(tape).toHaveAttribute('data-status', 'unmatched');
		await expect(tape).toContainText('no book fits these files; pick one by hand');
		await expect(item('Locked/a.epub')).toHaveAttribute('data-status', 'no_video');
		await expect(item('Locked/a.epub').getByTestId('book-refused')).toContainText('copy protected');

		// Held with the reason and what it rests on: these recordings are far shorter than the edition.
		await expect(observatory).toHaveAttribute('data-status', 'unsure');
		await expect(observatory.getByTestId('book-why')).toContainText('running time');
		await observatory.getByText('How it compares').click();
		await expect(observatory.locator('[data-what="length"]')).toHaveAttribute('data-result', 'differs');
		await expect(observatory.locator('[data-what="length"]')).toContainText('16h 45m');
		await expect(observatory.locator('[data-what="narrator"]')).toHaveAttribute('data-result', 'fits');
		await observatory.getByText('Files in order').click();
		await expect(observatory.locator('ol li').nth(9)).toContainText('Observatory - 10.mp3');
		await noSidewaysScroll(page);
		// At the top, so the bar that stays in view does not lie over a row.
		await page.evaluate(() => scrollTo(0, 0));
		await axe(page, `books scan, ${name}`, { include: '[data-testid="adopt-plan"]' });
		await shot(page, info, '2-compared');

		// B2: the odd one is looked up by hand, first as a wrong book.
		await tape.scrollIntoViewIfNeeded();
		await tape.getByTestId('import-pick').selectOption({ label: 'Not this one? Look up' });
		const sheet = page.locator('dialog[open]');
		await sheet.getByRole('textbox').fill('nothing like this');
		await sheet.getByRole('button', { name: 'Look up' }).click();
		await expect(sheet.getByRole('alert')).toContainText('isbn:<number>');
		await sheet.getByRole('textbox').fill('Quiet Sea');
		await sheet.getByRole('button', { name: 'Look up' }).click();
		await expect(sheet.getByRole('listitem').first()).toContainText('Tobias Renn');
		await shot(page, info, '3-looked-up');
		await axe(page, `look a book up, ${name}`, { include: 'dialog[open]' });
		await sheet.getByRole('button', { name: 'Use this' }).first().click();
		await expect(tape.getByTestId('import-pick')).toHaveValue('holyarrs:bk-quiet-sea');
		await tape.getByTestId('book-edition').selectOption({ label: 'Read by Oren Pike · 11h 0m · Longshore Audio · 2020' });

		// The editions by hand, and a form left out for later.
		await observatory.getByRole('checkbox', { name: /^Adopt / }).check();
		await observatory.getByTestId('book-edition').selectOption({ label: 'Read by Imogen Vale · 16h 45m · Finch Audio · 2018' });
		await lantern.getByRole('checkbox', { name: /^Adopt / }).check();
		await lantern.getByRole('checkbox', { name: 'Audiobook' }).uncheck();
		await shot(page, info, '4-picked');
		await page.getByRole('button', { name: 'Adopt 3 books' }).click();
		await expect(page.getByTestId('adopt-results')).toBeVisible({ timeout: 60_000 });
		await expect(page.getByTestId('adopt-not-count')).toHaveCount(0);
		await shot(page, info, '5-brought-in');
		expect(sums(dir), 'the disk').toEqual(before);

		/** The ids behind the links of the results, by folder. */
		const opened = async () => Object.fromEntries(await page.getByTestId('adopt-results').getByRole('listitem').evaluateAll((all) => all.map((li) => [li.querySelector('bdi')?.textContent ?? '', Number(li.querySelector('a')?.getAttribute('href')?.split('/').pop())]))) as Record<string, number>;
		const seen = async (id: number) => {
			const got = await call('GET', `/titles/${id}`);
			const text = await got.text();
			expect(got.ok(), text).toBe(true);
			const b = JSON.parse(text) as { name: string; size_bytes: number; slots: { version: string; state: string }[] };
			return { name: b.name, size: b.size_bytes, copies: b.slots.map((x) => `${x.version} ${x.state}`).sort() };
		};
		const mine = await opened();
		const [lanternID, observatoryID, tapeID] = ['Mara Ellwood/The Salt Lantern', 'Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory', 'Old recordings/tape 9'].map((f) => mine[f] ?? 0);
		const size = (re: RegExp) => files(dir).filter((f) => re.test(f)).reduce((n, f) => n + statSync(f).size, 0);
		expect(await seen(lanternID)).toEqual({ name: 'The Salt Lantern', size: size(/Salt Lantern\.(epub|mobi)$/), copies: ['Ebook in_library'] });
		expect(await seen(observatoryID)).toEqual({ name: 'The Drowned Observatory', size: size(/Drowned Observatory - \d+\.mp3$|\.cue$/), copies: ['Audiobook in_library'] });
		expect((await seen(tapeID)).name).toBe('Cartographers of the Quiet Sea');

		// The form left out goes to the same book, and what is in is not offered again.
		await scan();
		await expect(observatory).toHaveAttribute('data-status', 'in_library');
		await expect(tape).toHaveAttribute('data-status', 'in_library');
		await expect(lantern.locator('[data-format="ebook"]')).toContainText('Already in the Library');
		await lantern.getByRole('checkbox', { name: /^Adopt / }).check();
		await page.getByRole('button', { name: 'Adopt 1 book' }).click();
		await expect(page.getByTestId('adopt-results')).toBeVisible({ timeout: 60_000 });
		expect(await opened(), 'the same book').toEqual({ 'Mara Ellwood/The Salt Lantern': lanternID });
		expect((await seen(lanternID)).copies).toEqual(['Audiobook in_library', 'Ebook in_library']);

		// B4: the hand-picked book was wrong. Its files go to the right one.
		const changed = await call('POST', `/titles/${tapeID}/match`, { id: 'holyarrs:bk-night-trains' });
		expect(changed.ok(), await changed.text()).toBe(true);
		expect(await seen(tapeID)).toMatchObject({ name: 'Night Trains, Short Nights', copies: ['Audiobook in_library'] });

		// B5: a scan again offers nothing.
		await scan();
		for (const it of [lantern, observatory, tape]) await expect(it).toHaveAttribute('data-status', 'in_library');
		await expect(page.getByRole('button', { name: 'Adopt 0 books' })).toBeDisabled();
		await shot(page, info, '6-scanned-again');
		expect(sums(dir), 'the disk').toEqual(before);

		// G1: a part renamed, the last part gone, a book's folder moved, and an epub put beside the audiobook.
		const parts = join(dir, 'Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory');
		renameSync(join(parts, 'The Drowned Observatory - 7.mp3'), join(parts, 'seventh.mp3'));
		rmSync(join(parts, 'The Drowned Observatory - 80.mp3'));
		mkdirSync(join(dir, 'Ellwood'), { recursive: true });
		renameSync(join(dir, 'Mara Ellwood/The Salt Lantern'), join(dir, 'Ellwood/The Salt Lantern'));
		const folders = ((await (await call('GET', '/library-folders')).json()) as { library_folders: { id: number; path: string }[] }).library_folders;
		const lf = folders.find((f) => f.path === dir)!.id;
		await page.goto('/settings/library-folders');
		await page.locator('.folder').filter({ hasText: `My books ${name}` }).getByTestId('folder-open').click();
		await page.getByTestId('folder-settings').getByRole('button', { name: 'Check files against disk' }).click();
		await expect(page.locator('dialog[open]').last()).toContainText('Not on the disk');
		await shot(page, info, '7-check-files');
		const run = await call('POST', '/schedules/rescan_library/run');
		expect(run.ok(), await run.text()).toBe(true);
		await untilJob(call, ((await run.json()) as { job_id: number }).job_id);
		expect(await seen(observatoryID), 'part 7 is found under its new name, part 80 is gone').toMatchObject({ size: size(/Drowned Observatory - \d+\.mp3$|seventh\.mp3$|\.cue$/), copies: ['Audiobook in_library'] });
		await scan();
		await shot(page, info, '8-after-changes');
		await expect(item('Ellwood/The Salt Lantern')).toHaveAttribute('data-status', 'in_library');
		await expect(item('Ellwood/The Salt Lantern').getByRole('link', { name: 'Open the book' })).toHaveAttribute('href', `/library/${lanternID}`);

		expect(errors).toEqual([]);
		for (const id of [lanternID, observatoryID, tapeID]) {
			const gone = await call('POST', `/titles/${id}/delete`, { delete_files: false, never_add: false, apply: true });
			expect(gone.ok(), await gone.text()).toBe(true);
		}
		expect((await call('DELETE', `/library-folders/${lf}`)).status()).toBe(204);
		rmSync(made, { recursive: true, force: true });
		await page.context().close();
	});
}
