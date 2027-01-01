import { expect, test } from '@playwright/test';
import { sabKey, sabPort } from '../fakes/index.mjs';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';

// SABnzbd keeps a job it gave up on as Queued until its turn to be processed comes.
test('a job SABnzbd gave up on is a problem, and its other steps are not an import', async ({ page }) => {
	test.setTimeout(180_000);
	const sab = `http://127.0.0.1:${sabPort}`;
	await signIn(page, owner());
	const { csrf } = (await (await page.request.get('/api/v1/auth/me')).json()) as { csrf: string };
	const headers = { 'X-CSRF-Token': csrf };
	await fetch(`${sab}/set?steps=queued`);
	const made = await page.request.post('/api/v1/downloaders', { headers, data: { name: 'Steps SABnzbd', kind: 'sabnzbd', url: sab, secret: sabKey, category: 'movies', priority: 1, allow_local_network: true, writable: true } });
	expect(made.ok(), await made.text()).toBe(true);
	const row = (name: string) => page.getByTestId('dl-table-row').filter({ hasText: new RegExp(`Step\\W${name}`) });
	try {
		for (const width of [1280, 390]) {
			await page.setViewportSize({ width, height: 844 });
			await page.goto('/downloads');
			await expect(row('Aborted')).toBeVisible({ timeout: 60_000 });
			await expect(row('Aborted')).toContainText('Failed');
			await expect(row('Aborted')).toContainText('Missing articles');
			await expect(row('Aborted')).not.toContainText(/Importing|Unpacking|100%|sabnzbd\.org/);
			for (const [name, step] of [['Waiting', 'Waiting its turn'], ['Verifying', 'Verifying'], ['Extracting', 'Unpacking']]) {
				await expect(row(name)).toContainText('Processing');
				await expect(row(name)).toContainText(step);
				await expect(row(name)).not.toContainText('Importing');
			}
			await noSidewaysScroll(page);
			await page.screenshot({ path: test.info().outputPath(`steps-${width}.png`) });
		}
		await page.setViewportSize({ width: 1280, height: 844 });
		await page.goto('/downloads?show=problems.failed');
		await expect(row('Aborted')).toBeVisible();
		await expect(row('Waiting')).toHaveCount(0);
		await page.goto('/downloads?show=progress.importing');
		await expect(row('Waiting')).toBeVisible();
		await expect(row('Aborted')).toHaveCount(0);

		// Once SABnzbd calls it Failed it stays one row under Problems.
		await fetch(`${sab}/set?steps=failed`);
		await page.goto('/downloads?show=problems.failed');
		await expect(row('Aborted')).toContainText('Aborted, cannot be completed', { timeout: 60_000 });
		await expect(row('Aborted')).toHaveCount(1);
	} finally {
		await fetch(`${sab}/set`);
		const { downloaders } = (await (await page.request.get('/api/v1/downloaders')).json()) as { downloaders: { id: number; name: string }[] };
		const id = downloaders.find((d) => d.name === 'Steps SABnzbd')?.id;
		if (id) await page.request.delete(`/api/v1/downloaders/${id}`, { headers });
	}
});
