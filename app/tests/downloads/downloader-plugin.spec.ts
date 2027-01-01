import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { noSidewaysScroll, owner, signIn } from '../helpers/helpers.ts';

// The Transmission plugin and the Test through it are answered here; the Downloader itself is saved for real.
test('a Transmission Downloader goes to its plugin and back', async ({ page }) => {
	test.setTimeout(120_000);
	await signIn(page, owner());
	const plugin = { id: 'transmission', name: 'Transmission', version: '1.0.0', installed: false, running: false, enabled: true, access: { hosts: [], folders: [], actions: ['sources.downloader'] }, owner_hosts: [] as string[] };
	const hosts: string[][] = [];
	let answer = { ok: false, text: 'Key or password refused', cause: 'auth' };
	const tested: { plugin?: string; secret?: string }[] = [];
	await page.route('**/api/v1/plugins', (r) => r.fulfill({ json: { key_set: true, blocklist_checked_at: null, blocklist_stale: false, can_run: true, plugins: [plugin] } }));
	await page.route('**/api/v1/plugins/transmission/owner-hosts', (r) => {
		plugin.owner_hosts = r.request().postDataJSON().hosts;
		hosts.push(plugin.owner_hosts);
		return r.fulfill({ json: { saved: true } });
	});
	let held: Promise<void> | undefined;
	await page.route('**/api/v1/downloaders/*/test', async (r) => {
		tested.push(r.request().postDataJSON() ?? {});
		await held;
		return r.fulfill({ json: { ...answer, health: { state: 'working', label: 'Working', text: '' } } });
	});
	const add = (name: string, url: string) => page.evaluate(async (body) => {
		const { csrf } = await (await fetch('/api/v1/auth/me')).json();
		const r = await fetch('/api/v1/downloaders', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf }, body: JSON.stringify(body) });
		return { status: r.status, id: (await r.json()).id as number };
	}, { name, kind: 'transmission', url, username: 'me', secret: 'saved-password', category: 'holyarrs' });
	const byName = await add('Plugin Transmission', 'http://transmission.test:9091');
	const byIP = await add('Address Transmission', 'http://192.0.2.10:9091');
	expect([byName.status, byIP.status]).toEqual([201, 201]);
	const row = page.getByTestId('downloader').filter({ hasText: 'Plugin Transmission' });
	const use = row.getByTestId('downloader-use-plugin');
	const form = page.getByTestId('downloader-plugin-form');
	const shot = (name: string) => page.screenshot({ path: test.info().outputPath(`${name}.png`), fullPage: true });

	try {
		// Not installed: the button opens the plugin in Add-ons and installs nothing.
		await page.goto('/settings/downloaders');
		await row.getByRole('link', { name: 'Use the plugin' }).click();
		await expect(page).toHaveURL(/\/add-ons/);
		await expect(page.getByRole('dialog')).toContainText('Transmission');

		// Installed: a wrong password saves nothing and takes the host back.
		Object.assign(plugin, { installed: true, running: true });
		await page.goto('/settings/downloaders');
		await expect(page.getByTestId('from-plugin-downloader')).toHaveCount(0);
		await use.click();
		await expect(form).toContainText('transmission.test:9091');
		await page.getByTestId('downloader-plugin-secret').fill('wrong');
		await form.getByRole('button', { name: 'Use the plugin' }).click();
		await expect(form.getByRole('alert')).toContainText('Key or password refused');
		expect(hosts).toEqual([['transmission.test:9091'], []]);
		await shot('refused');

		// Closed during the test: the refusal is still told, and a form opened since keeps what is typed in it.
		let release = () => {};
		held = new Promise<void>((done) => (release = done));
		await page.getByTestId('downloader-plugin-secret').fill('wrong');
		await form.getByRole('button', { name: 'Use the plugin' }).click();
		await expect.poll(() => tested.filter((x) => x.plugin).length).toBe(2);
		await form.getByRole('button', { name: 'Cancel' }).click();
		await expect(form).toHaveCount(0);
		await use.click();
		await page.getByTestId('downloader-plugin-secret').fill('typed');
		release();
		await expect(page.getByText('Key or password refused')).toBeVisible();
		await expect(form.getByRole('alert')).toHaveCount(0);
		await expect(page.getByTestId('downloader-plugin-secret')).toHaveValue('typed');

		answer = { ok: true, text: 'It answered: transmission 4.1.5.', cause: '' };
		await page.getByTestId('downloader-plugin-secret').fill('typed');
		await form.getByRole('button', { name: 'Use the plugin' }).click();
		await expect(row.getByTestId('downloader-served')).toHaveText('Served by the Transmission plugin.');
		expect(plugin.owner_hosts).toEqual(['transmission.test:9091']);
		expect(tested.filter((x) => x.plugin).map((x) => x.secret)).toEqual(['wrong', 'wrong', 'typed']);

		// A stopped plugin is said on the card.
		plugin.running = false;
		await page.reload();
		await expect(row.getByTestId('downloader-served')).toContainText('which is not running');
		plugin.running = true;

		// An address the plugin may not reach yet, one press away.
		plugin.owner_hosts = [];
		await page.reload();
		await row.getByTestId('downloader-let-reach').click();
		await expect(row.getByTestId('downloader-served')).toHaveText('Served by the Transmission plugin.');
		expect(plugin.owner_hosts).toEqual(['transmission.test:9091']);

		for (const width of [1280, 390]) {
			await page.setViewportSize({ width, height: 844 });
			await noSidewaysScroll(page);
			await shot(`served-${width}`);
		}
		const scan = await new AxeBuilder({ page }).include('[data-testid="downloader"]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze();
		expect(scan.violations.map((v) => v.id)).toEqual([]);

		await row.getByTestId('downloader-use-builtin').click();
		await expect(use).toBeVisible();
		await expect(row.getByTestId('downloader-served')).toHaveCount(0);

		// An IP address is never given to a plugin: the sheet says so and offers no switch.
		await page.getByTestId('downloader').filter({ hasText: 'Address Transmission' }).getByTestId('downloader-use-plugin').click();
		await expect(form).toContainText('by name only');
		await expect(form.getByRole('button', { name: 'Use the plugin' })).toHaveCount(0);
		await shot('address-390');
	} finally {
		await page.evaluate(async (ids) => {
			const { csrf } = await (await fetch('/api/v1/auth/me')).json();
			for (const id of ids) await fetch(`/api/v1/downloaders/${id}`, { method: 'DELETE', headers: { 'X-CSRF-Token': csrf } });
		}, [byName.id, byIP.id]);
	}
});
