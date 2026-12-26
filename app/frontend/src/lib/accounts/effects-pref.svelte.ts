// Visual effects tier: Auto (default — switches to Lite on software renderers or sustained slow frames), Full, or Lite.
// Saved in this browser. The first paint reads the same keys in app.html and sets <html data-effects="lite"> when Lite is active;
// capable GPUs leave data-effects unset so Full visuals remain completely untouched.

export type EffectsChoice = 'auto' | 'full' | 'lite';
export type ResolvedEffects = 'full' | 'lite';

const KEY = 'holyarrs-effects';
const AUTO_KEY = 'holyarrs-effects-auto';
const SW_RENDERER = /swiftshader|llvmpipe|softpipe|software|basic render|microsoft basic|mesa offscreen|lavapipe|subzero|virgl/i;

export function isSoftwareRenderer(renderer: string | null | undefined): boolean {
	return !!renderer && SW_RENDERER.test(renderer);
}

/** One-time WebGL software-renderer probe with sessionStorage caching; releases its probe context immediately. */
export function detectSoftwareGpu(): boolean {
	if (typeof document === 'undefined') return false;
	try {
		const cached = sessionStorage.getItem(AUTO_KEY);
		if (cached === 'lite') return true;
		if (cached === 'full') return false;
	} catch {
		// Private windows may refuse sessionStorage.
	}
	let lite = false;
	try {
		const canvas = document.createElement('canvas');
		const gl = (canvas.getContext('webgl2') || canvas.getContext('webgl') || canvas.getContext('experimental-webgl')) as WebGLRenderingContext | null;
		if (!gl) {
			lite = true;
		} else {
			const ext = gl.getExtension('WEBGL_debug_renderer_info');
			const renderer = String((ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER)) ?? '');
			lite = isSoftwareRenderer(renderer);
			gl.getExtension('WEBGL_lose_context')?.loseContext();
		}
	} catch {
		// Non-browser or sandboxed environments without WebGL implementation: do not force Lite on error.
		return false;
	}
	try {
		sessionStorage.setItem(AUTO_KEY, lite ? 'lite' : 'full');
	} catch {
		// Ignore storage refusal.
	}
	return lite;
}

function readChoice(): EffectsChoice {
	try {
		const v = localStorage.getItem(KEY);
		if (v === 'full' || v === 'lite') return v;
	} catch {
		// Ignore storage refusal.
	}
	return 'auto';
}

let autoLite = $state(false);
let slowGpu = $state(false);
let choice = $state<EffectsChoice>(typeof document === 'undefined' ? 'auto' : readChoice());
let initialized = false;

export const effectsPref = {
	get choice(): EffectsChoice {
		return choice;
	},
	get autoLite(): boolean {
		return autoLite || slowGpu;
	},
	get resolved(): ResolvedEffects {
		if (choice === 'lite') return 'lite';
		if (choice === 'full') return 'full';
		return autoLite || slowGpu ? 'lite' : 'full';
	}
};

export function liteEffects(): boolean {
	return effectsPref.resolved === 'lite';
}

export function applyEffects(): void {
	if (typeof document === 'undefined') return;
	if (effectsPref.resolved === 'lite') document.documentElement.dataset.effects = 'lite';
	else delete document.documentElement.dataset.effects;
}

/** Runs once on app mount so software-GPU detection applies on every route. */
export function initEffects(): void {
	if (typeof document === 'undefined' || initialized) return;
	initialized = true;
	choice = readChoice();
	if (choice === 'auto') autoLite = detectSoftwareGpu();
	applyEffects();
}

export function setEffects(next: EffectsChoice): void {
	choice = next;
	if (next === 'auto' && !initialized && typeof document !== 'undefined') {
		autoLite = detectSoftwareGpu();
		initialized = true;
	}
	applyEffects();
	try {
		if (next === 'auto') localStorage.removeItem(KEY);
		else localStorage.setItem(KEY, next);
	} catch {
		// Private windows may refuse storage; choice lasts this visit.
	}
}

/** Escalates Auto mode to Lite after sustained slow frames; never overrides explicit Full. */
export function reportSlowGpu(): void {
	if (slowGpu) return;
	slowGpu = true;
	if (choice === 'auto') {
		applyEffects();
		try {
			sessionStorage.setItem(AUTO_KEY, 'lite');
		} catch {
			// Ignore storage refusal.
		}
	}
}

/** Test-only reset for unit tests. */
export function resetEffectsForTest(): void {
	choice = 'auto';
	autoLite = false;
	slowGpu = false;
	initialized = false;
}
