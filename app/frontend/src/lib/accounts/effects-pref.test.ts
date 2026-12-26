import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { detectSoftwareGpu, effectsPref, isSoftwareRenderer, liteEffects, reportSlowGpu, resetEffectsForTest, setEffects } from './effects-pref.svelte.ts';

function makeStorage() {
	const m = new Map<string, string>();
	return {
		getItem: (k: string) => m.get(k) ?? null,
		setItem: (k: string, v: string) => void m.set(k, v),
		removeItem: (k: string) => void m.delete(k)
	};
}

let dataset: Record<string, string>;
let ls: ReturnType<typeof makeStorage>;
let ss: ReturnType<typeof makeStorage>;

beforeEach(() => {
	resetEffectsForTest();
	dataset = {};
	ls = makeStorage();
	ss = makeStorage();
	vi.stubGlobal('localStorage', ls);
	vi.stubGlobal('sessionStorage', ss);
	vi.stubGlobal('document', { documentElement: { dataset }, createElement: () => ({ getContext: () => null }) });
});

afterEach(() => {
	vi.unstubAllGlobals();
	resetEffectsForTest();
});

describe('isSoftwareRenderer', () => {
	it('matches software renderers and ignores hardware GPUs', () => {
		for (const r of ['SwiftShader', 'ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero)))', 'llvmpipe (LLVM 15)', 'Microsoft Basic Render Driver', 'Mesa OffScreen', 'lavapipe']) {
			expect(isSoftwareRenderer(r), r).toBe(true);
		}
		for (const r of ['NVIDIA GeForce RTX 4090', 'Apple M3 Max', 'AMD Radeon RX 7800 XT', 'Intel Iris Xe Graphics', '', null, undefined]) {
			expect(isSoftwareRenderer(r), String(r)).toBe(false);
		}
	});
});

describe('detectSoftwareGpu', () => {
	it('returns true when WebGL context is unavailable and caches result', () => {
		expect(detectSoftwareGpu()).toBe(true);
		expect(ss.getItem('holyarrs-effects-auto')).toBe('lite');
	});

	it('detects SwiftShader, calls loseContext, and uses sessionStorage cache on repeat calls', () => {
		const loseContext = vi.fn();
		const getContext = vi.fn(() => ({
			RENDERER: 0x1f01,
			getExtension: (name: string) => (name === 'WEBGL_debug_renderer_info' ? { UNMASKED_RENDERER_WEBGL: 0x9246 } : name === 'WEBGL_lose_context' ? { loseContext } : null),
			getParameter: () => 'ANGLE (Google, SwiftShader driver)'
		}));
		vi.stubGlobal('document', { documentElement: { dataset }, createElement: () => ({ getContext }) });
		expect(detectSoftwareGpu()).toBe(true);
		expect(loseContext).toHaveBeenCalledOnce();
		expect(getContext).toHaveBeenCalledTimes(1);
		// Second call hits sessionStorage cache without probing WebGL again.
		expect(detectSoftwareGpu()).toBe(true);
		expect(getContext).toHaveBeenCalledTimes(1);
	});

	it('returns false for hardware GPUs', () => {
		const loseContext = vi.fn();
		vi.stubGlobal('document', {
			documentElement: { dataset },
			createElement: () => ({
				getContext: () => ({
					RENDERER: 0x1f01,
					getExtension: (name: string) => (name === 'WEBGL_debug_renderer_info' ? { UNMASKED_RENDERER_WEBGL: 0x9246 } : name === 'WEBGL_lose_context' ? { loseContext } : null),
					getParameter: () => 'Apple M3 Pro'
				})
			})
		});
		expect(detectSoftwareGpu()).toBe(false);
		expect(ss.getItem('holyarrs-effects-auto')).toBe('full');
	});
});

describe('setEffects and reportSlowGpu', () => {
	it('persists lite/full, removes key on auto, and toggles html[data-effects]', () => {
		setEffects('lite');
		expect(ls.getItem('holyarrs-effects')).toBe('lite');
		expect(dataset.effects).toBe('lite');
		expect(liteEffects()).toBe(true);

		setEffects('full');
		expect(ls.getItem('holyarrs-effects')).toBe('full');
		expect(dataset.effects).toBeUndefined();
		expect(liteEffects()).toBe(false);

		setEffects('auto');
		expect(ls.getItem('holyarrs-effects')).toBeNull();
	});

	it('escalates auto mode on slow GPU reports without overriding explicit full', () => {
		setEffects('full');
		reportSlowGpu();
		expect(effectsPref.resolved).toBe('full');
		expect(dataset.effects).toBeUndefined();

		setEffects('auto');
		expect(effectsPref.resolved).toBe('lite');
		expect(dataset.effects).toBe('lite');
		expect(ss.getItem('holyarrs-effects-auto')).toBe('lite');
	});
});
