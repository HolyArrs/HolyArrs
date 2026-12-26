import { afterEach, describe, expect, it, vi } from 'vitest';
import { heightAction } from './library-view.ts';

afterEach(() => vi.unstubAllGlobals());

describe('heightAction', () => {
	it('uses ResizeObserver borderBoxSize without reading offsetHeight', () => {
		let roCb: ((entries: ResizeObserverEntry[]) => void) | null = null;
		vi.stubGlobal('ResizeObserver', class {
			constructor(cb: (entries: ResizeObserverEntry[]) => void) { roCb = cb; }
			observe() {}
			unobserve() {}
			disconnect() {}
		});
		const heights = new Map<string, number>();
		const action = heightAction(heights);
		const offsetGetter = vi.fn(() => 999);
		const node = Object.defineProperty({}, 'offsetHeight', { get: offsetGetter }) as HTMLElement;
		const handle = action(node, 'row-1');
		roCb!([{ target: node, borderBoxSize: [{ blockSize: 72.4, inlineSize: 400 }], contentRect: { height: 70 } } as unknown as ResizeObserverEntry]);
		expect(heights.get('row-1')).toBe(72);
		expect(offsetGetter).not.toHaveBeenCalled();
		handle.destroy();
	});
});
