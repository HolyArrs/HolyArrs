import { expect, test } from '@playwright/test';
import { api } from '../helpers/api.ts';
import { owner, signIn } from '../helpers/helpers.ts';

// A clean-up rule can be turned on once it was previewed, also when it is
// previewed right after it was saved.
const name = 'Previewed at once';

test('a rule previewed right after saving can be turned on without a reload', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	await page.goto('/settings/cleanup');
	await page.getByTestId('cleanup-add').click();
	const form = page.getByRole('dialog').filter({ has: page.getByTestId('cleanup-name') });
	await form.getByTestId('cleanup-name').fill(name);
	await form.getByRole('checkbox', { name: 'luis' }).check();
	await form.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(form).toBeHidden();
	try {
		const rule = page.getByTestId('cleanup-rule').filter({ hasText: name });
		const turnOn = rule.getByRole('button', { name: 'Turn on', exact: true });
		await expect(turnOn).toBeDisabled();
		await rule.getByRole('button', { name: 'Preview', exact: true }).click();
		await expect(turnOn).toBeEnabled();
	} finally {
		const { rules } = (await (await call('GET', '/library/cleanup-rules')).json()) as { rules: { id: number; name: string }[] };
		for (const r of rules.filter((x) => x.name === name)) await call('DELETE', `/library/cleanup-rules/${r.id}`);
	}
});
