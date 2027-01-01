import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const root = join(import.meta.dirname, '..', '..');
const read = (rel: string) => readFileSync(join(root, rel), 'utf8');

describe('saved credential fields show dots placeholder', () => {
	const cases: [string, string[]][] = [
		['routes/settings/subtitles/+page.svelte', [
			`id="st-acct-{a}" class="input" bind:value={form.username} autocomplete="off" placeholder={!isNew && editing.has_account ? '••••••••' : undefined}`,
			`id="st-acct-{a}" class="input" type="password" bind:value={form.password} autocomplete="new-password" placeholder={!isNew && editing.has_account ? '••••••••' : undefined}`,
			`id="st-acct-{a}" class="input mono" type="password" bind:value={form.api_key} autocomplete="new-password" spellcheck="false" placeholder={!isNew && editing.has_account ? '••••••••' : undefined}`
		]],
		['routes/settings/media-servers/+page.svelte', [
			`id="ms-token" class="input mono" type="password" bind:value={form.token} autocomplete="new-password" placeholder={!isNew && editing.token ? '••••••••' : undefined}`
		]],
		['routes/settings/alerts/+page.svelte', [
			`id="al-secret" class="input mono" type="password" bind:value={form.secret} autocomplete="new-password" placeholder={!isNew && editing?.secret ? '••••••••' : undefined}`,
			`id="al-pw" class="input" type="password" bind:value={form.smtp_pass} autocomplete="new-password" placeholder={!isNew && editing?.smtp_pass ? '••••••••' : undefined}`
		]],
		['lib/health/ProxyCard.svelte', [
			`id="proxy-pass" class="input mono" type="password" bind:value={form.password} autocomplete="new-password" spellcheck="false" maxlength="255" placeholder={passwordSaved ? '••••••••' : undefined}`
		]],
		['lib/accounts/SsoCard.svelte', [
			`id="sso-secret" class="input mono" type="password" bind:value={typedCred} disabled={publicClient} maxlength="4096" autocomplete="off" spellcheck="false" placeholder={view.secret_set && !moving && !publicClient ? '••••••••' : undefined}`
		]],
		['lib/requests/WetrakrAppCard.svelte', [
			`id="wetrakr-secret" class="input mono" type="password" bind:value={typed} autocomplete="off" spellcheck="false" maxlength="512" placeholder={app.has_secret ? '••••••••' : undefined}`
		]],
		['routes/settings/outside-lists/+page.svelte', [
			`id="trakt" class="input mono" type="password" bind:value={traktKey} autocomplete="off" spellcheck="false" placeholder={traktMasked ? '••••••••' : undefined}`,
			`id="trakt-secret" class="input mono" type="password" bind:value={traktSecretInput} autocomplete="off" spellcheck="false" placeholder={trakt?.client_secret ? '••••••••' : undefined}`,
			`id="mdblist" class="input mono" type="password" bind:value={mdblistKey} autocomplete="off" spellcheck="false" placeholder={mdblistMasked ? '••••••••' : undefined}`
		]],
		['lib/requests/SimklKeyCard.svelte', [
			`id="simkl" class="input mono" type="password" bind:value={key} autocomplete="off" spellcheck="false" placeholder={masked ? '••••••••' : undefined}`
		]],
		['lib/setup/ConnectServer.svelte', [
			`id="cs-key" class="input mono" type="password" bind:value={key} autocomplete="new-password" placeholder={server ? '••••••••' : ''}`
		]]
	];

	for (const [file, snippets] of cases) {
		it(file, () => {
			const src = read(file);
			for (const s of snippets) {
				expect(src).toContain(s);
			}
		});
	}
});
