import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const src = readFileSync(new URL('./Sheet.svelte', import.meta.url), 'utf8');

describe('sheet backdrop', () => {
	it('closes only when the press started on the backdrop too, so a text selection let go outside keeps it open', () => {
		expect(src).toMatch(/onpointerdown=\{press\}\s*onclick=\{backdrop\}/);
		expect(src).toMatch(/function press\(e: PointerEvent\) \{\s*pressedBackdrop = e\.target === dialog;/);
		expect(src).toMatch(/if \(e\.target === dialog && pressedBackdrop\) open = false;/);
	});
});
