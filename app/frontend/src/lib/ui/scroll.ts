export type FrameHost = Pick<typeof globalThis, 'requestAnimationFrame' | 'cancelAnimationFrame' | 'addEventListener' | 'removeEventListener'>;
const STOP_ON = ['wheel', 'touchstart', 'keydown', 'pointerdown'];
// A modifier alone or a held key's repeat is not the person moving on (Alt is often still held from Alt+Left, going back).
const QUIET = new Set(['Shift', 'Control', 'Alt', 'AltGraph', 'Meta', 'CapsLock']);
const SIDEWAYS = new Set(['ArrowLeft', 'ArrowRight']);
/** The browser's own back and forward: Alt with an arrow, Cmd with an arrow or a bracket, the mouse's back and forward buttons. They leave the page rather than move it. */
const goesBackOrForward = (e: Event) => {
	const k = e as KeyboardEvent;
	if (e.type === 'pointerdown') return (e as PointerEvent).button > 2;
	return e.type === 'keydown' && ((k.altKey && SIDEWAYS.has(k.key)) || (k.metaKey && (SIDEWAYS.has(k.key) || k.key === '[' || k.key === ']')));
};

/** Calls `stop` at the first scroll, tap or key that moves the page on. Returns the unlisten. */
export function onMove(win: Pick<FrameHost, 'addEventListener' | 'removeEventListener'>, stop: () => void): () => void {
	const f = (e: Event) => {
		const k = e as KeyboardEvent;
		if (!(e.type === 'keydown' && (k.repeat || QUIET.has(k.key))) && !goesBackOrForward(e)) stop();
	};
	for (const e of STOP_ON) win.addEventListener(e, f, { capture: true, passive: true });
	return () => {
		for (const e of STOP_ON) win.removeEventListener(e, f, true);
	};
}

/** Runs `step` now and then once a frame until it says it is done, the time is up, or the person scrolls, taps or types. Returns a stop. */
export function untilSettled(step: () => boolean, ms: number, onEnd = () => {}, win: FrameHost = globalThis): () => void {
	const until = performance.now() + ms;
	let raf = 0;
	let over = false;
	const stop = () => {
		if (over) return;
		over = true;
		win.cancelAnimationFrame(raf);
		off();
		onEnd();
	};
	const off = onMove(win, stop);
	const run = () => {
		if (over) return;
		if (step() || performance.now() >= until) stop();
		else raf = win.requestAnimationFrame(run);
	};
	run();
	return stop;
}

type Position = { x: number; y: number };

/** Wait for the list to grow before writing its offset, then stop as soon as it lands. */
export function restoreScroll(el: HTMLElement, { x, y }: Position): () => void {
	const wait = 4000;
	const end = performance.now() + wait;
	return untilSettled(() => {
		const short = el.scrollHeight - el.clientHeight + 1 < y || el.scrollWidth - el.clientWidth + 1 < Math.abs(x);
		if (short && performance.now() < end) return false;
		if (Math.abs(el.scrollTop - y) > 1 || Math.abs(el.scrollLeft - x) > 1) {
			el.scrollTo({ left: x, top: y, behavior: 'instant' });
		}
		return true;
	}, wait);
}
