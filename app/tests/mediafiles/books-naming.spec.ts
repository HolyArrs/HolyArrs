import { expect, test, type Browser, type Page } from '@playwright/test';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { bringInBooks } from '../helpers/book-files.ts';
import { tmp } from '../helpers/data-folder.ts';

// Book naming patterns, live preview, and renaming a single book and the whole Library.
// Run with tests/setups/books.config.ts; books-off.spec.ts proves Settings > Naming hides books while off.
test.describe.configure({ mode: 'default' });

const folder = join(tmp, 'books-naming');
const sha = (p: string) => createHash('sha256').update(readFileSync(p)).digest('hex');

async function open(browser: Browser, size: 'desktop' | 'phone' = 'desktop', scheme: 'dark' | 'light' = 'dark'): Promise<Page> {
	const viewport = size === 'phone' ? { width: 390, height: 844 } : { width: 1440, height: 1000 };
	const ctx = await browser.newContext({ viewport, colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	await signIn(page, owner());
	return page;
}

test('book naming settings preview, save, and rename single and multipart books', async ({ browser }) => {
	test.setTimeout(180_000);
	const page = await open(browser, 'desktop', 'dark');
	const call = await api(page);

	// Remove any prior book titles from earlier specs in this suite so the Library rename tests only our fresh files.
	const existing = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	for (const t of existing.titles) {
		await call('POST', `/titles/${t.id}/delete`, { delete_files: false, apply: true });
	}
	rmSync(folder, { recursive: true, force: true });
	mkdirSync(folder, { recursive: true });
	expect([201, 400, 409]).toContain((await call('POST', '/library-folders', { path: folder, kind: 'book' })).status());

	try {
		await bringInBooks(call, folder, 'both-forms', { 'Mara Ellwood/The Salt Lantern': 'bk-salt-lantern' });
		await bringInBooks(call, folder, 'eighty-parts', { 'Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory': 'bk-drowned-observatory' });
		const { titles } = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
		const saltID = titles.find((t) => t.name === 'The Salt Lantern')?.id ?? 0;
		const obsID = titles.find((t) => t.name === 'The Drowned Observatory')?.id ?? 0;
		expect(saltID).toBeGreaterThan(0);
		expect(obsID).toBeGreaterThan(0);

		const saltCoverPath = join(folder, 'Mara Ellwood/The Salt Lantern/cover.jpg');
		const obsCoverPath = join(folder, 'Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory/cover.jpg');
		writeFileSync(saltCoverPath, 'salt-cover');
		writeFileSync(obsCoverPath, 'obs-cover');
		const epubBefore = sha(join(folder, 'Mara Ellwood/The Salt Lantern/The Salt Lantern.epub'));
		const saltCoverBefore = sha(saltCoverPath);
		const part1Before = sha(join(folder, 'Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory/The Drowned Observatory - 1.mp3'));
		const part80Before = sha(join(folder, 'Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory/The Drowned Observatory - 80.mp3'));
		const obsCoverBefore = sha(obsCoverPath);

		// Open Settings > Naming and verify book naming card, live preview, and accessibility.
		await page.goto('/settings/naming');
		const card = page.getByTestId('book-naming');
		await expect(card).toBeVisible();
		await expect(card.locator('#book-file-pattern-example')).toContainText('Mara Ellwood/The Salt Lantern (2015)/Mara Ellwood - The Salt Lantern.epub');
		await expect(card.locator('#book-part-pattern-example')).toContainText('The Drowned Observatory - Part 07.mp3');
		await axe(page, 'settings naming with books, desktop, dark');

		// Change patterns, enable book series folders, check live preview updates, then save.
		await card.locator('#book-author-folder-pattern').fill('{author_sort}');
		await card.locator('#book-folder-pattern').fill('{bookseries_number} - {book_title} ({year})');
		await card.locator('#book-file-pattern').fill('{book_title} - {author}');
		await card.locator('#book-part-pattern').fill('{part} - {book_title}');
		await card.locator('summary', { hasText: 'Book series folders' }).click();
		await card.locator('#book-series-folders').check();

		await expect(card.locator('#book-file-pattern-example')).toContainText('Ellwood, Mara/The Tidewater Lamps/1 - The Salt Lantern (2015)/The Salt Lantern - Mara Ellwood.epub');
		await expect(card.locator('#book-part-pattern-example')).toContainText('Ellwood, Mara/The Tidewater Lamps/2 - The Drowned Observatory (2018)/07 - The Drowned Observatory.mp3');

		await page.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByText('Naming settings saved')).toBeVisible();

		// Open The Salt Lantern, preview rename from More > Rename files, and apply to this one book.
		await page.goto(`/library/${saltID}`);
		await page.getByRole('button', { name: 'More actions' }).first().click();
		await page.getByRole('menuitem', { name: 'Rename files' }).click();
		const preview = page.getByTestId('rename-preview');
		await expect(preview.getByTestId('rename-step').first()).toBeVisible();
		await expect(preview).toContainText('The Salt Lantern - Mara Ellwood.epub');
		await preview.getByRole('button', { name: /Rename \d+ files/ }).click();
		await expect(preview).toBeHidden();

		const newSaltDir = join(folder, 'Ellwood, Mara/The Tidewater Lamps/1 - The Salt Lantern (2015)');
		expect(sha(join(newSaltDir, 'The Salt Lantern - Mara Ellwood.epub'))).toBe(epubBefore);
		expect(sha(join(newSaltDir, 'cover.jpg'))).toBe(saltCoverBefore);

		// Open Library > Rename for the remaining book (80-part audiobook) and apply.
		await page.goto('/library/rename');
		const libPreview = page.getByTestId('rename-preview');
		await expect(libPreview.getByTestId('rename-step')).toHaveCount(80);
		await expect(libPreview).toContainText('01 - The Drowned Observatory.mp3');
		await expect(libPreview).toContainText('80 - The Drowned Observatory.mp3');
		await libPreview.getByRole('button', { name: 'Rename 80 files' }).click();
		await expect(libPreview.getByTestId('rename-none')).toBeVisible();

		const newObsDir = join(folder, 'Ellwood, Mara/The Tidewater Lamps/2 - The Drowned Observatory (2018)');
		expect(sha(join(newObsDir, '01 - The Drowned Observatory.mp3'))).toBe(part1Before);
		expect(sha(join(newObsDir, '80 - The Drowned Observatory.mp3'))).toBe(part80Before);
		expect(sha(join(newObsDir, 'cover.jpg'))).toBe(obsCoverBefore);
		expect(existsSync(join(folder, 'Mara Ellwood'))).toBe(false);

		// Phone width check on Settings > Naming with books on.
		const phone = await open(browser, 'phone', 'light');
		await phone.goto('/settings/naming');
		await expect(phone.getByTestId('book-naming')).toBeVisible();
		await noSidewaysScroll(phone);
		await axe(phone, 'settings naming with books, phone, light');
		await phone.context().close();
	} finally {
		await call('PUT', '/settings/naming', {
			book_author_folder_pattern: '{author}',
			book_series_folders: false,
			book_series_folder_pattern: '{bookseries}',
			book_folder_pattern: '{book_title} ({year})',
			book_file_pattern: '{author} - {book_title}',
			book_part_pattern: '{book_title} - Part {part}'
		});
		await page.context().close();
	}
});
