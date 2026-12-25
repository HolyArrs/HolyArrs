import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

// The shared labels take their size from the pill and tag tokens (tokens.css), so labels side by side line up.
const src = (p: string) => readFileSync(new URL(p, import.meta.url), 'utf8');

describe('small labels', () => {
	it.each([
		['./StatusPill.svelte', 'pill'],
		['./StatusLabel.svelte', 'pill'],
		['./ArtPill.svelte', 'pill'],
		['./Badge.svelte', 'tag'],
		['./VersionRows.svelte', 'tag'],
		['../mediafiles/ReleaseTags.svelte', 'tag'],
		['../subtitles/SubtitleChips.svelte', 'tag'],
		['./IconButton.svelte', 'count']
	])('%s uses the %s size', (file, kind) => {
		const css = src(file);
		for (const part of ['h', 'pad', 'r', 'font']) expect(css).toContain(`var(--${kind}-${part})`);
	});
});
