import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { compile } from 'svelte/compiler';

// Svelte drops the whitespace at the start of an {#if} block, so " · " must be an expression to keep its space.
describe('plugin settings header separator', () => {
	it('keeps the space before the dot between version and author', () => {
		const path = './PluginSettings.svelte';
		const src = readFileSync(new URL(path, import.meta.url), 'utf8');
		const code = compile(src, { filename: path, generate: 'client' }).js.code;
		expect(code).toContain('` · ${$$props.p.author');
	});
	it('has no {#if} that opens with a bare " · " in the page code', () => {
		const src = readFileSync(new URL('./PluginSettings.svelte', import.meta.url), 'utf8');
		expect(src).not.toMatch(/\{#if [^}]*\} · /);
	});
});
