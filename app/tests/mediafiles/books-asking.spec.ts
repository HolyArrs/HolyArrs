import { expect, test, type Browser, type Page } from '@playwright/test';
import { mkdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { axe } from '../helpers/axe.ts';
import { tmp } from '../helpers/data-folder.ts';
import { bookDay, tmdbPort } from '../fakes/index.mjs';

// End-to-end PR 8: Book requests per form, weekly books limit, approvals & declines,
// Search & Explore for members without manager controls, Kid adult-book hiding,
// user without Books hidden everywhere, user without ask seeing no Request button,
// owner author follow auto-adding unreleased book once, member series follow NOT auto-adding,
// Calendar + iCal showing ebook & audiobook on separate days, and per-form release-date open.
test.describe.configure({ mode: 'default' });

const metaURL = `http://127.0.0.1:${tmdbPort}`;

async function openOwner(browser: Browser, size: 'desktop' | 'phone' = 'desktop', scheme: 'dark' | 'light' = 'dark'): Promise<Page> {
	const viewport = size === 'phone' ? { width: 390, height: 844 } : { width: 1440, height: 1000 };
	const ctx = await browser.newContext({ viewport, colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	await signIn(page, owner());
	return page;
}

async function inviteAndSignIn(
	browser: Browser,
	ownerCall: Awaited<ReturnType<typeof api>>,
	name: string,
	opts: Record<string, unknown>,
	size: 'desktop' | 'phone' = 'desktop',
	scheme: 'dark' | 'light' = 'dark'
): Promise<{ page: Page; userID: number }> {
	const invRes = await ownerCall('POST', '/users/invites', { role: 'member', ...opts });
	expect(invRes.status(), await invRes.text()).toBe(201);
	const inv = (await invRes.json()) as { path: string };
	const viewport = size === 'phone' ? { width: 390, height: 844 } : { width: 1440, height: 1000 };
	const ctx = await browser.newContext({ viewport, colorScheme: scheme, reducedMotion: 'reduce', hasTouch: size === 'phone', isMobile: size === 'phone' });
	await ctx.addInitScript((s) => localStorage.setItem('holyarrs-theme', s), scheme);
	const page = await ctx.newPage();
	const token = inv.path.split('/').pop()!;
	const accept = await page.request.post(`/api/v1/auth/invites/${token}`, { data: { ...owner(), name } });
	expect(accept.status(), await accept.text()).toBe(201);
	const usersRes = await ownerCall('GET', '/users');
	const { users } = (await usersRes.json()) as { users: { id: number; name: string }[] };
	const u = users.find((x) => x.name === name);
	expect(u, `created user ${name}`).toBeTruthy();
	return { page, userID: u!.id };
}

test('member book requests, weekly limit of 2, approvals, declines, Explore, Search, Kid & permissions', async ({ browser }) => {
	test.setTimeout(240_000);
	const own = await openOwner(browser, 'desktop', 'dark');
	const call = await api(own);

	// Ensure a clean books Library folder exists and remove test books we want to request fresh.
	const libDir = join(tmp, 'books-asking-lib');
	rmSync(libDir, { recursive: true, force: true });
	mkdirSync(libDir, { recursive: true });
	const lfRes = await call('POST', '/library-folders', { path: libDir, kind: 'book', label: 'Asking Books' });
	expect([200, 201]).toContain(lfRes.status());

	const existing = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	for (const b of existing.titles) {
		if (['Cartographers of the Quiet Sea', 'The Orchard Wall', 'The Velvet Tide', 'The Glass Harbour'].includes(b.name)) {
			await call('POST', `/titles/${b.id}/delete`, { delete_files: false, apply: true });
		}
	}

	// Verify Settings > Requests exposes Books weekly limit, folder and Pick rules, and set weekly books limit = 2.
	await own.goto('/settings/requests');
	await expect(own.locator('body')).toContainText('Books');
	await expect(own.locator('body')).toContainText('Ebook Pick rules');
	await expect(own.locator('body')).toContainText('Audiobook Pick rules');
	const saveSet = await call('PUT', '/settings/asks', { books_per_week: 2 });
	expect(saveSet.status(), await saveSet.text()).toBe(200);

	// Create 4 accounts for Walk D1-D4 & I4.
	const suffix = String(Date.now()).slice(-6);
	const { page: member } = await inviteAndSignIn(browser, call, `reader_${suffix}`, { perms: ['ask'] }, 'desktop', 'light');
	const { page: kid } = await inviteAndSignIn(browser, call, `kid_${suffix}`, { perms: ['ask'], max_rating: 'PG' }, 'desktop', 'dark');
	const { page: noBooks } = await inviteAndSignIn(browser, call, `nobooks_${suffix}`, { perms: ['ask'], hidden_parts: ['books'] }, 'desktop', 'dark');
	const { page: noAsk } = await inviteAndSignIn(browser, call, `noask_${suffix}`, { perms: [] }, 'desktop', 'dark');

	// Member opens Explore > Books and Search > Books: sees books, NO manager controls.
	await member.goto('/explore?type=books');
	await expect(member.getByTestId('books-explore')).toBeVisible();
	await expect(member.locator('body')).not.toContainText('Settings');
	await noSidewaysScroll(member);
	await axe(member, 'Explore Books for member, light');

	await member.goto('/search?q=Cartographers&kind=book');
	await expect(member.locator('body')).toContainText('Cartographers of the Quiet Sea');
	await axe(member, 'Search Books for member, light');

	// Member opens external book page for Cartographers of the Quiet Sea and requests BOTH ebook and audiobook (2 of 2).
	await member.goto('/title/book/bk-quiet-sea');
	await expect(member.getByTestId('book-external-detail')).toBeVisible();
	await expect(member.getByTestId('hero-add-book')).toHaveCount(0);
	await expect(member.getByTestId('hero-ask-book')).toBeVisible();
	await axe(member, 'External book page for member, light');

	await member.getByTestId('hero-ask-book').click();
	const askForm = member.locator('#ask-book-title');
	await expect(askForm).toBeVisible();
	await expect(askForm).toContainText('Get it as');
	await expect(askForm).toContainText('Pick as many as you like');
	// Ebook is preselected; tick Audiobook as well.
	await member.getByTestId('ask-book-audiobook').click();
	await member.getByTestId('ask-book-submit').click();
	await expect(askForm).toBeHidden({ timeout: 15_000 });

	// 3rd form request (The Orchard Wall ebook) hits weekly limit of 2 with retry date!
	const memberCall = await api(member);
	const limitRes = await memberCall('POST', '/asks', { kind: 'book', id: 'holyarrs:bk-orchard-wall', format: 'ebook' });
	expect(limitRes.status(), await limitRes.text()).toBe(429);
	const limitBody = (await limitRes.json()) as { error: string; retry_at?: string };
	expect(limitBody.error).toContain('2');
	expect(limitBody.retry_at).toBeTruthy();

	// Owner opens Requests board, approves audiobook of Cartographers (creates audiobook Copy only!) and declines ebook with a note.
	await own.goto('/requests');
	await expect(own.locator('body')).toContainText('Cartographers of the Quiet Sea');
	const asksList = (await (await call('GET', '/asks?state=asked')).json()) as { asks: { id: number; name: string; kind: string; book_format?: string }[] };
	const audioAsk = asksList.asks.find((a) => a.name === 'Cartographers of the Quiet Sea' && a.book_format === 'audiobook');
	const ebookAsk = asksList.asks.find((a) => a.name === 'Cartographers of the Quiet Sea' && a.book_format === 'ebook');
	expect(audioAsk, 'audiobook ask present').toBeTruthy();
	expect(ebookAsk, 'ebook ask present').toBeTruthy();

	const approveRes = await call('POST', `/asks/${audioAsk!.id}/approve`, {});
	expect(approveRes.status(), await approveRes.text()).toBe(200);
	const declineRes = await call('POST', `/asks/${ebookAsk!.id}/turn-down`, { note: 'We already have the hardcover.' });
	expect(declineRes.status(), await declineRes.text()).toBe(200);

	// Verify Cartographers was added with audiobook Copy ONLY!
	const afterApprove = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
	const carto = afterApprove.titles.find((t) => t.name === 'Cartographers of the Quiet Sea');
	expect(carto, 'Cartographers added on approve').toBeTruthy();
	const cartoPage = (await (await call('GET', `/titles/${carto!.id}/book`)).json()) as { copies: { format: string }[] };
	expect(cartoPage.copies.map((c) => c.format)).toEqual(['audiobook']);

	// Member sees weekly book limit, approved Audiobook form, and the decline note on Declined tab.
	await member.goto('/requests');
	// Declining the ebook refunded one slot, leaving 1 of 2 book requests this week.
	await expect(member.getByTestId('ask-limit')).toContainText('1 book request left this week');
	await expect(member.getByTestId('ask-book-form')).toContainText('Audiobook');
	await member.getByRole('button', { name: /Declined/i }).click();
	await expect(member.locator('body')).toContainText('We already have the hardcover.');
	await expect(member.getByTestId('ask-book-form')).toContainText('Ebook');

	// Kid account: adult book (The Velvet Tide) hidden in Search, Explore, and refused (403) on details & ask!
	const kidCall = await api(kid);
	const kidSearch = (await (await kidCall('GET', '/books/search?q=Velvet')).json()) as { books: { title: string }[] };
	expect(kidSearch.books.some((b) => b.title === 'The Velvet Tide')).toBe(false);
	const kidDetails = await kidCall('GET', '/books/details/bk-velvet-tide');
	expect(kidDetails.status()).toBe(403);
	const kidAsk = await kidCall('POST', '/asks', { kind: 'book', id: 'holyarrs:bk-velvet-tide', format: 'ebook' });
	expect(kidAsk.status()).toBe(403);

	// User without Books: Books hidden everywhere (Search, Explore, Calendar, feed, API)!
	const nbCall = await api(noBooks);
	expect((await nbCall('GET', '/books/search?q=Salt')).status()).toBe(404);
	expect((await nbCall('GET', '/explore/books')).status()).toBe(404);
	expect((await nbCall('GET', '/books/details/bk-orchard-wall')).status()).toBe(404);
	expect((await nbCall('POST', '/asks', { kind: 'book', id: 'holyarrs:bk-orchard-wall', format: 'ebook' })).status()).toBe(403);
	await noBooks.goto('/explore');
	await expect(noBooks.locator('body')).not.toContainText('Books');

	// User without ask permission: opens external book page and sees NO Request button!
	await noAsk.goto('/title/book/bk-orchard-wall');
	await expect(noAsk.getByTestId('book-external-detail')).toBeVisible();
	await expect(noAsk.getByTestId('hero-ask-book')).toHaveCount(0);

	// Reset weekly limit so other tests aren't affected.
	await call('PUT', '/settings/asks', { books_per_week: 0 });
	for (const p of [own, member, kid, noBooks, noAsk]) await p.context().close();
});

test('author & series follows, Calendar & iCal separate book days, and per-form release-date open (desktop & phone)', async ({ browser }) => {
	test.setTimeout(240_000);
	const own = await openOwner(browser, 'desktop', 'dark');
	const call = await api(own);

	const suffix = String(Date.now()).slice(-6);
	const { page: memberPhone } = await inviteAndSignIn(browser, call, `follower_${suffix}`, { perms: ['ask'] }, 'phone', 'dark');

	try {
		// Walk F1 part 1: Member follows Tidewater Lamps series on phone (one-click, no manager dialog, adds nothing).
		await memberPhone.goto('/library/bookseries/holyarrs:se-tidewater-lamps');
		await expect(memberPhone.getByTestId('bookset')).toBeVisible();
		await memberPhone.getByTestId('bookset-follow').click();
		await expect(memberPhone.getByTestId('bookset-follow')).toHaveAttribute('aria-pressed', 'true');
		await expect(memberPhone.getByTestId('bookset-follow-dialog')).toHaveCount(0);
		await noSidewaysScroll(memberPhone);
		await axe(memberPhone, 'Book series page for member, phone');

		const booksBeforeOwner = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { name: string }[] };
		expect(booksBeforeOwner.titles.some((t) => t.name === 'The Glass Harbour')).toBe(false);

		// Walk F1 part 2: Owner follows Mara Ellwood choosing both Ebook + Audiobook -> adds The Glass Harbour ONCE!
		await own.goto('/library/authors/holyarrs:au-mara-ellwood');
		await expect(own.getByTestId('bookset')).toBeVisible();
		await own.getByTestId('bookset-follow').click();
		await expect(own.getByTestId('bookset-follow-dialog')).toBeVisible();
		await axe(own, 'Author follow dialog, desktop', { include: 'dialog[open]' });
		await own.getByTestId('follow-save').click();
		await expect(own.getByTestId('bookset-follow-dialog')).toBeHidden({ timeout: 20_000 });
		await expect(own.getByTestId('bookset-follow')).toHaveAttribute('aria-pressed', 'true');
		await axe(own, 'Author page after follow, desktop', { include: '[data-testid="bookset"]' });

		const booksAfterOwner = (await (await call('GET', '/titles?grid=1&kind=book')).json()) as { titles: { id: number; name: string }[] };
		const glass = booksAfterOwner.titles.find((t) => t.name === 'The Glass Harbour');
		expect(glass, 'The Glass Harbour added by owner author follow').toBeTruthy();

		// Walk F2: Calendar & iCal feed show ebook (bookDay(20)) and audiobook (bookDay(50)) on their own days.
		const calRes = await call('GET', `/calendar?titles=books&from=${bookDay(-1)}&to=${bookDay(70)}`);
		expect(calRes.status()).toBe(200);
		const calBody = (await calRes.json()) as { dates: { name: string; kind: string; date: string }[] };
		const ebDate = calBody.dates.find((d) => d.name === 'The Glass Harbour' && d.kind === 'ebook');
		const auDate = calBody.dates.find((d) => d.name === 'The Glass Harbour' && d.kind === 'audiobook');
		expect(ebDate?.date.slice(0, 10)).toBe(bookDay(20));
		expect(auDate?.date.slice(0, 10)).toBe(bookDay(50));

		const icsRes = await call('GET', '/calendar.ics?titles=books');
		expect(icsRes.status()).toBe(200);
		const ics = await icsRes.text();
		expect(ics).toContain('SUMMARY:The Glass Harbour (Ebook)');
		expect(ics).toContain('SUMMARY:The Glass Harbour (Audiobook)');
		expect(ics).toContain(`DTSTART;VALUE=DATE:${bookDay(20).replaceAll('-', '')}`);
		expect(ics).toContain(`DTSTART;VALUE=DATE:${bookDay(50).replaceAll('-', '')}`);

		// Verify Calendar UI with Books tab on desktop and phone.
		await own.goto('/calendar?titles=books');
		await expect(own.getByTestId('cal-titles')).toContainText('Books');
		await axe(own, 'Calendar Books, desktop');

		// Walk F3: Move ebook release date to today while audiobook stays ahead, refresh -> ebook opens, audiobook stays closed, member told once!
		const mv = await fetch(`${metaURL}/lab/books/date?id=ed-glass-harbour-ebook&published=${bookDay(0)}`);
		expect(mv.ok).toBe(true);
		const refRes = await call('POST', `/titles/${glass!.id}/refresh`, {});
		expect([200, 202]).toContain(refRes.status());

		await expect.poll(async () => {
			const title = (await (await call('GET', `/titles/${glass!.id}`)).json()) as { versions: { id: number; book_format?: string }[]; slots: { version_id: number; state: string }[] };
			const ebVer = title.versions.find((v) => v.book_format === 'ebook')?.id;
			const auVer = title.versions.find((v) => v.book_format === 'audiobook')?.id;
			const eb = title.slots.find((s) => s.version_id === ebVer)?.state;
			const au = title.slots.find((s) => s.version_id === auVer)?.state;
			return `${eb}:${au}`;
		}, { timeout: 30_000 }).toMatch(/^(wanted|searching|in_library):not_out_yet$/);

		// Member receives exactly 1 message for The Glass Harbour ebook opening.
		const memberCall = await api(memberPhone);
		await expect.poll(async () => {
			const msgs = (await (await memberCall('GET', '/messages')).json()) as { messages: { text: string; title_id?: number }[] };
			return msgs.messages.filter((m) => m.title_id === glass!.id && m.text.includes('ebook')).length;
		}, { timeout: 20_000 }).toBe(1);
	} finally {
		await fetch(`${metaURL}/lab/books/date?id=ed-glass-harbour-ebook&published=${bookDay(20)}`);
		await call('DELETE', '/books/authors/holyarrs:au-mara-ellwood/follow');
		await own.context().close();
		await memberPhone.context().close();
	}
});
