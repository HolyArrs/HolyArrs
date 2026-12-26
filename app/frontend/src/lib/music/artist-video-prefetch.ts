// Every link to an artist page (rows, cards, similar artists, credits) gets the trailers' two moments: on screen for a while, the artist is named in the in-view batch; at hover start, its video is asked for.
import { prefetchArtistVideo, watchArtistVideo } from '../core/trailer/autoplay.svelte.ts';
import { minimalLook } from '../core/look.svelte.ts';

const ARTIST = /\/music\/artist\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:[/?#]|$)/i;

/** The MusicBrainz id an artist page link names; null when it is not one. */
export function artistOfHref(href: string | null | undefined): string | null {
	const m = href?.match(ARTIST);
	return m ? m[1].toLowerCase() : null;
}

/** Watches artist links in view and on hover. Returns the cleanup. */
export function installArtistVideoPrefetch(): () => void {
	if (typeof window === 'undefined' || typeof MutationObserver === 'undefined') return () => {};
	const stops = new Map<Element, () => void>();
	const scanLink = (a: Element) => {
		if (stops.has(a)) return;
		const mbid = artistOfHref(a.getAttribute('href'));
		if (mbid) stops.set(a, watchArtistVideo(a, mbid));
	};
	const scan = (root: ParentNode) => {
		// The minimal look plays no videos, so it asks for none.
		if (minimalLook()) return;
		for (const a of root.querySelectorAll?.('a[href*="/music/artist/"]') ?? []) scanLink(a);
	};
	const sweep = () => {
		for (const [a, stop] of stops) {
			if (!a.isConnected) {
				stop();
				stops.delete(a);
			}
		}
	};
	const pending = new Set<Element>();
	let needSweep = false;
	let raf = 0;
	const flush = () => {
		raf = 0;
		if (needSweep) {
			needSweep = false;
			sweep();
		}
		if (!minimalLook()) {
			for (const el of pending) {
				if (!el.isConnected) continue;
				if (el.tagName === 'A' && el.getAttribute('href')?.includes('/music/artist/')) scanLink(el);
				if (el.childElementCount > 0) scan(el);
			}
		}
		pending.clear();
	};
	const mo = new MutationObserver((records) => {
		if (minimalLook()) return;
		for (const r of records) {
			for (const n of r.addedNodes) {
				if (n.nodeType !== 1) continue;
				const el = n as Element;
				if (el.tagName === 'A' || el.childElementCount > 0) pending.add(el);
			}
			for (const n of r.removedNodes) {
				if (n.nodeType === 1) {
					needSweep = true;
					break;
				}
			}
		}
		if ((pending.size || needSweep) && !raf) raf = requestAnimationFrame(flush);
	});
	mo.observe(document.body, { childList: true, subtree: true });
	scan(document);
	const over = (e: PointerEvent) => {
		if (e.pointerType !== 'mouse' || minimalLook()) return;
		const mbid = artistOfHref((e.target as Element | null)?.closest?.('a[href]')?.getAttribute('href'));
		if (mbid) prefetchArtistVideo(mbid);
	};
	window.addEventListener('pointerover', over, { capture: true, passive: true });
	return () => {
		if (raf) cancelAnimationFrame(raf);
		pending.clear();
		mo.disconnect();
		window.removeEventListener('pointerover', over, { capture: true });
		for (const stop of stops.values()) stop();
		stops.clear();
	};
}
