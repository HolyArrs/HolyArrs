import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

const settingsCss = readFileSync(new URL('../../routes/(frame)/settings-content.css', import.meta.url), 'utf8');
const settingsLayout = readFileSync(new URL('../../routes/settings/+layout.svelte', import.meta.url), 'utf8');
const seerrCard = readFileSync(new URL('../arrapi/SeerrCard.svelte', import.meta.url), 'utf8');
const account = readFileSync(new URL('../accounts/Account.svelte', import.meta.url), 'utf8');
const accountsEn = JSON.parse(readFileSync(new URL('../core/i18n/messages/en/accounts.json', import.meta.url), 'utf8')) as Record<string, string>;

describe('Settings redesign layout fixes', () => {
	it('keeps button fills and focus shadows intact inside settings sections', () => {
		expect(settingsCss).toMatch(/:is\(\.body,\s*\.ui-group,\s*\.adv-body,\s*form\)\s*>\s*:where\(:not\(\.ui-btn\)\)/);
		expect(settingsCss).not.toMatch(/:is\(\.body,\s*\.ui-group,\s*\.adv-body,\s*form\)\s*>\s*\*\s*\{/);
		expect(settingsLayout).toMatch(/\.body\s*>\s*\*\s*\+\s*:not\(\.ui-btn\)/);
		expect(settingsLayout).toMatch(/form:not\(\.ask\)\s*>\s*\*\s*\+\s*:not\(\.ui-btn\)/);
	});

	it('gives select fields --c-wide room and pads frosted glass sections', () => {
		expect(settingsCss).toMatch(/:has\(>\s*select\.input\)\s*\{\s*grid-template-columns:\s*var\(--l-w\)\s+minmax\(0,\s*var\(--c-wide\)\)\s*!important;\s*\}/);
		expect(settingsCss).toMatch(/:root\[data-frosted\]:not\(\[data-look='minimal'\]\)[\s\S]*?section\.ui-settings\s*\{[^}]*padding:\s*18px 20px/);
		expect(settingsCss).toMatch(/:root\[data-particles\]:not\(\[data-particles-off\],\s*\[data-particles-idle\],\s*\[data-motion='reduce'\]\)[\s\S]*?section\.ui-settings\s*>\s*header\s*\{[^}]*padding:\s*6px 10px 8px/);
	});

	it('stacks SeerrCard row hints inside one .hint grid item', () => {
		const txtBlock = seerrCard.match(/<div class="srow side"[\s\S]*?<div class="txt">([\s\S]*?)<\/div>/)?.[1] ?? '';
		const directHints = txtBlock.match(/class="hint(?:\s|"|$)/g) ?? [];
		expect(directHints).toHaveLength(1);
		expect(seerrCard).toMatch(/class="hint hint-stack"/);
		expect(seerrCard).toMatch(/\.hint-stack\s*\{[^}]*flex-direction:\s*column/);
	});

	it('maps api_key via/viaShort lookups to accounts.json api_keyLabel keys', () => {
		expect(account).toMatch(/api_keyLabel/);
		expect(accountsEn['accounts.account.via.api_keyLabel']).toBeTruthy();
		expect(accountsEn['accounts.account.viaShort.api_keyLabel']).toBeTruthy();
	});
});
