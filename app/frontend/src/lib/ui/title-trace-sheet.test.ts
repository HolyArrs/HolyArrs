import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const sheet = readFileSync(new URL('./TitleTraceSheet.svelte', import.meta.url), 'utf8');
const menu = readFileSync(new URL('./TitleInfoMenu.svelte', import.meta.url), 'utf8');

describe('TitleTraceSheet', () => {
	it('loads trace lazily only when opened', () => {
		expect(sheet).toContain('if (!open || !titleId) return;');
		expect(sheet).toContain('/titles/${titleId}/trace');
		expect(menu).toContain('{#if traceOpen}');
	});

	it('gates admin-only fields and actions behind trace.admin', () => {
		expect(sheet).toContain('trace.admin && trace.actions?.length');
		expect(sheet).toContain('trace.admin && step.sources?.length');
		expect(sheet).toContain('trace.admin && step.reject_summary?.length');
		expect(sheet).toContain('trace.admin && step.candidates?.length');
		expect(sheet).toContain('trace.admin && step.note');
	});

	it('covers all seven lifecycle stages', () => {
		for (const stage of ['request', 'search', 'scoring', 'download', 'import', 'subtitles', 'media_server']) {
			expect(sheet).toContain(`${stage}:`);
		}
	});
});
