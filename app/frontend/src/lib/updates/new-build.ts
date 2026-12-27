// A page left open over an update is older than the server. It reloads by itself, but never while someone is in the middle of something.

const AGAIN = 'holyarrs-new-build';
const TOLD = 'holyarrs-updated';
// A browser or proxy that keeps handing out the old page must not make it reload over and over.
export const NOT_AGAIN_MS = 10 * 60_000;

function store(): Storage | undefined {
	try {
		return sessionStorage;
	} catch {
		return undefined;
	}
}

/** Typing, a dialog, unsaved changes, a page of a plugin or something playing. */
export function inTheMiddle(doc: Document = document): boolean {
	const at = doc.activeElement as (HTMLElement & { value?: string }) | null;
	if (at?.isContentEditable || at?.tagName === 'IFRAME' || (/^(INPUT|TEXTAREA)$/.test(at?.tagName ?? '') && !!at?.value)) return true;
	if (doc.fullscreenElement || doc.querySelector('dialog[open], [data-testid="savebar"]')) return true;
	return [...doc.querySelectorAll<HTMLMediaElement>('video, audio')].some((m) => !m.paused && !m.muted);
}

/** Reloads for a new build, at most once in a while. */
export function reloadForNewBuild(now = Date.now(), reload = () => location.reload()): boolean {
	const s = store();
	const last = Number(s?.getItem(AGAIN)) || 0;
	if (!s || now - last < NOT_AGAIN_MS) return false;
	s.setItem(AGAIN, String(now));
	reload();
	return true;
}

/** Waits for a free moment, then reloads. Returns the stop function. */
export function reloadWhenFree(skip: () => boolean): () => void {
	const go = () => {
		if (!skip() && !inTheMiddle()) reloadForNewBuild();
	};
	const first = setTimeout(go, 1000);
	const timer = setInterval(go, 15_000);
	return () => {
		clearTimeout(first);
		clearInterval(timer);
	};
}

export type Told = { version: string; back: boolean };

/** Leaves word for the page after the reload. */
export function leaveWord(t: Told): void {
	try {
		store()?.setItem(TOLD, JSON.stringify(t));
	} catch {
		// Full or blocked: the new page opens without the note.
	}
}

export function takeWord(): Told | null {
	const s = store();
	const raw = s?.getItem(TOLD);
	if (!raw) return null;
	s?.removeItem(TOLD);
	try {
		const t = JSON.parse(raw) as Told;
		return typeof t.version === 'string' && t.version ? { version: t.version, back: !!t.back } : null;
	} catch {
		return null;
	}
}
