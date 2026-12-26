import { afterEach, describe, expect, it, vi } from 'vitest';

afterEach(() => {
	vi.unstubAllGlobals();
	vi.resetModules();
});

describe('ensureScope', () => {
	it('ignores title/text mutations in document.head and scopes added style elements', async () => {
		let moCb: ((records: MutationRecord[]) => void) | null = null;
		let sheetReads = 0;
		const doc = {
			adoptedStyleSheets: [] as unknown[],
			head: {},
			get styleSheets() {
				sheetReads++;
				return [];
			}
		};
		vi.stubGlobal('document', doc);
		vi.stubGlobal('CSSStyleSheet', class { cssRules = []; insertRule() {} });
		vi.stubGlobal('MutationObserver', class {
			constructor(cb: (records: MutationRecord[]) => void) { moCb = cb; }
			observe() {}
			disconnect() {}
		});
		const { ensureScope } = await import('./mini-scope.ts');
		ensureScope();
		expect(sheetReads).toBe(1);
		// Title text change should not trigger a stylesheet rescan.
		moCb!([{ addedNodes: [{ nodeType: 3 }] } as unknown as MutationRecord]);
		await Promise.resolve();
		expect(sheetReads).toBe(1);
		// Added <style> element should trigger a microtask-coalesced rescan.
		moCb!([{ addedNodes: [{ nodeType: 1, tagName: 'STYLE' }] } as unknown as MutationRecord]);
		moCb!([{ addedNodes: [{ nodeType: 1, tagName: 'STYLE' }] } as unknown as MutationRecord]);
		await Promise.resolve();
		expect(sheetReads).toBe(2);
	});
});
