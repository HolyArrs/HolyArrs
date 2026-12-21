<script lang="ts" module>
	import { api as warmApi } from '../core/api.ts';
	import { sized as warmSized } from '../core/tmdb-image.ts';
	import { richMetadata as warmMeta } from './TitleHero.svelte';

	const warmed = new Set<string>();

	// Starts the card's details, and its picture while the pointer still rests, during the hover pause, so the card opens with them instead of growing empty.
	export function warmPreview(kind: 'movie' | 'show', tmdb: string, resting: () => boolean = () => true) {
		void warmMeta(warmApi.get, kind, tmdb).then((m) => {
			const url = m?.backdrop ? warmSized(m.backdrop, 'backdrop') : '';
			if (!url || warmed.has(url) || !resting()) return;
			warmed.add(url);
			const img = new Image();
			img.decoding = 'async';
			img.src = url;
		});
	}
</script>

<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	// Hover card that grows out of a poster or tile and plays a trailer after a pause.
	import IconButton from './IconButton.svelte';
	import Icon, { type IconName } from './Icon.svelte';
	import TrailerPlayer from './TrailerPlayer.svelte';
	import { richMetadata, type RichMeta } from './TitleHero.svelte';
	import type { CardOwned } from './CardBadges.svelte';
	import { followHint, followLabel, followPath, movieFollowHint, setFollow, type FollowTarget } from './follow.ts';
	import { fitTags, growFacts } from './grow-lines.ts';
	import { clearOfArrows, flipTransform, growPlacement, GROW_MS, GROW_WIDTH, nearArrow, rowArrows, rowCut, SHRINK_MS, TRAILER_AFTER, type Growth, type Rect } from './grow.ts';
	import { onDestroy, onMount, type Snippet } from 'svelte';
	import { api, message } from '../core/api.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { proxied, sized } from '../core/tmdb-image.ts';
	import { minimalLook } from '../core/look.svelte.ts';
	import { autoplayHere, loadUISettings, trailerSources, type TrailerSource } from '../core/trailer/autoplay.svelte.ts';
	import { fromHandoff, openTheater } from '../core/trailer/theater.svelte.ts';
	import { THEATER_GROW_MS, reducedMotion, viewTransitionName } from '../core/motion.ts';
	import { whenLoaded } from './lazy-art.ts';

	// How long the trailer stays faded out so the card can settle first.
	const HOLD_MS = 1200;
	// The grow glides out and settles without a snap at the start. The shrink moves at once and slows into the tile, but lands with a little
	// speed left: a curve that ends flat crawls through its last few px and reads as stopping short of the tile.
	const GROW_EASE = 'cubic-bezier(.32, .72, 0, 1)';
	const SHRINK_EASE = 'cubic-bezier(.2, .6, .4, .9)';
	// Reduced motion keeps only a short fade in and out.
	const CALM_MS = 150;
	// A tile already wider than the card still rises a little, so opening never reads as the panel just dropping out.
	const BIG_LIFT = 1.06;
	const STATE_ICON: Partial<Record<CardOwned['state'], IconName>> = { available: 'check', partial: 'dash', downloading: 'download', requested: 'clock' };

	let {
		anchor,
		kind,
		tmdb,
		title,
		href,
		year,
		image,
		logo,
		lifted = false,
		vtName,
		leaving = false,
		badge,
		action,
		onenter,
		onleave,
		onclose,
		ongone,
		onmore,
		seamless = false,
		focusIn = false,
		ontab,
		returnTo,
		followId,
		followTmdb = false,
		context = null,
		service = null,
		owned = null
	}: {
		anchor: HTMLElement;
		kind: 'movie' | 'show';
		tmdb: string;
		title: string;
		href?: string;
		year?: number;
		image?: string | null;
		logo?: string | null;
		lifted?: boolean;
		/** The tile's view-transition name, worn by the card's picture while it is open, so the picture shown grows into the title page. */
		vtName?: string;
		leaving?: boolean;
		badge?: Snippet;
		action?: Snippet;
		onenter?: () => void;
		onleave?: () => void;
		onclose: (back?: boolean) => void;
		focusIn?: boolean;
		ontab?: (back: boolean) => void;
		returnTo?: HTMLElement;
		ongone: () => void;
		onmore?: (from: DOMRect) => void;
		/** The card starts on art that already looks like it (a wide tile that hides itself), so it morphs without a fade. */
		seamless?: boolean;
		followId?: number;
		followTmdb?: boolean;
		context?: { text: string; kind: 'house' | 'why' } | null;
		service?: { name: string; logo?: string } | null;
		owned?: CardOwned | null;
	} = $props();

	let following = $state(false);
	let followBusy = $state(false);
	let card = $state<HTMLElement>();
	let g = $state<Growth | null>(null);
	let meta = $state<RichMeta | null>(null);
	let sources = $state<TrailerSource[]>([]);
	let trailerOk = $state(false);
	let playing = $state(false);
	let held = $state(true);
	let shown = $state(false);
	let logoFailed = $state(false);
	let bigIn = $state(false);
	let picIn = $state(false);
	let logoIn = $state(false);
	let metaDone = $state(false);
	let sheet = $state<HTMLElement>();
	let shade = $state<HTMLElement>();
	let panelEl = $state<HTMLElement>();
	let badgeEl = $state<HTMLElement>();
	// The lead animation (the card's transform) and the ones that run beside it (clip, shadow, fade).
	let anim: Animation | null = null;
	let extra: Animation[] = [];
	// Plain flag, so the leaving effect below only follows the prop.
	let shrinking = false;
	const ctl = new AbortController();

	const followTarget = $derived<FollowTarget | null>(followId && kind === 'show' ? { titleId: followId } : followTmdb ? { tmdb, kind } : null);
	// A playing trailer fades back to the still as the card shrinks, so the tile's picture is what lands.
	const showing = $derived(playing && !held && !leaving);
	const pic = $derived(image ?? (meta?.backdrop ? sized(meta.backdrop, 'backdrop') || null : null));
	// Only TMDB sizes have a bigger variant to swap in. The minimal look keeps the card's own picture.
	const big = $derived(!minimalLook() && pic && /\/artwork\/tmdb\/w(?:300|780)\//.test(pic) ? pic.replace(/\/w(?:300|780)\//, '/w1280/') : null);
	const shownLogo = $derived(logoFailed ? null : logo ? logo : meta?.logo ? sized(meta.logo, 'poster') : null);
	const facts = $derived(growFacts({ kind, year: meta?.year ?? year, seasons: meta?.seasons, runtime: meta?.runtime, certification: meta?.certification, score: meta?.score }));
	const tags = $derived(fitTags(meta?.moods, meta?.genres));
	const bellHint = $derived(kind === 'movie' ? movieFollowHint(title, following) : followHint('show', following));
	const stateIcon = $derived(owned ? STATE_ICON[owned.state] : undefined);

	$effect(() => {
		const t = followTarget;
		if (!t) return;
		api.get<{ following: boolean }>(followPath(t)).then((r) => (following = r.following), () => {});
	});
	// While it shrinks the card lets the pointer through (see .leaving), so a click meant for a row arrow it slides over reaches the arrow.
	// It grows back only when the pointer itself moves onto it: the card sliding under a still pointer does not count, and neither does
	// a pointer on a row arrow. Without that, a card shrinking toward a tile under an arrow catches the pointer, grows away from it,
	// loses it and shrinks again, over and over.
	$effect(() => {
		if (!leaving) return;
		const back = (e: PointerEvent) => {
			if (!card || (!e.movementX && !e.movementY)) return;
			const r = card.getBoundingClientRect();
			if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) return;
			if (nearArrow(e.clientX, e.clientY, rowArrows(anchor))) return;
			onenter?.();
		};
		window.addEventListener('pointermove', back, { passive: true });
		return () => window.removeEventListener('pointermove', back);
	});
	// The pointer may come back while the card shrinks: it grows again from where it is.
	$effect(() => {
		if (leaving) shrink();
		else if (shrinking) regrow();
	});

	onMount(() => {
		const t = setTimeout(() => (held = false), HOLD_MS);
		return () => clearTimeout(t);
	});
	onMount(() => {
		grow();
		if (focusIn) requestAnimationFrame(() => focusables()[0]?.focus({ preventScroll: true }));
		const close = () => onclose();
		// The card is fixed over the page, so any scroll or resize closes it.
		window.addEventListener('scroll', close, { passive: true, capture: true });
		window.addEventListener('resize', close);
		const later = setTimeout(() => (trailerOk = true), TRAILER_AFTER);
		const metaP = richMetadata(api.get, kind, tmdb).then((m) => (meta = m));
		void metaP.finally(() => (metaDone = true));
		void (async () => {
			await loadUISettings();
			if (!autoplayHere() || ctl.signal.aborted) return;
			const first = await trailerSources(kind, tmdb, undefined, ctl.signal);
			if (ctl.signal.aborted) return;
			if (first.some((x) => x.kind !== 'embed')) return void (sources = first);
			const m = await metaP;
			if (!ctl.signal.aborted) sources = await trailerSources(kind, tmdb, m?.videos, ctl.signal);
		})();
		return () => {
			clearTimeout(later);
			window.removeEventListener('scroll', close, { capture: true });
			window.removeEventListener('resize', close);
		};
	});
	onDestroy(() => {
		ctl.abort();
		stop();
	});

	async function flipFollow() {
		const target = followTarget;
		if (!target) return;
		followBusy = true;
		try {
			following = await setFollow(api, target, !following);
		} catch (err) {
			toasts.push(t('ui.growCard.couldntUpdateFollow'), 'fail', { body: message(err) });
		} finally {
			followBusy = false;
		}
	}

	// hide: px of the panel cut off; radius: corner in the card's own px, so the corner looks the same on screen at any scale; shadow: how deep the drop shadow is;
	// scale: the card's scale, which the badge layer undoes so its fixed-size marks keep the size they have on the tile;
	// left/right: px of the card cut off at the sides, so a tile half past the row's edge grows from the part that shows.
	type Pose = { transform: string; hide: number; opacity: number; radius: number; shadow: number; scale: number; left: number; right: number };
	type Fade = { frames: Keyframe[]; ms: number; easing: string };
	type Motion = { ms: number; easing: string; clipMs?: number; clipEasing?: string; fade?: Fade | null; content?: Fade | null; chrome?: [number, number] };
	const rest = (): Pose => ({ transform: 'none', hide: 0, opacity: 1, radius: corner(), shadow: 1, scale: 1, left: 0, right: 0 });
	const clip = (p: Pose) => `inset(0 ${p.right}px ${p.hide}px ${p.left}px round ${p.radius}px)`;
	// The tile's sides past its row's edge, in the card's own px at the given scale.
	const sides = (scale: number) => {
		const c = rowCut(anchor);
		return { left: c.left / (scale || 1), right: c.right / (scale || 1) };
	};
	const corner = () => (sheet ? parseFloat(getComputedStyle(sheet).borderTopLeftRadius) || 0 : 0);

	function grow() {
		const next = measure();
		if (!next || !card) return;
		g = next;
		shown = true;
		if (reduce()) return void calm(0, 1);
		// The shadow deepens as the card rises off the row.
		const start = { transform: flipTransform(next.from), hide: hidden(next), opacity: 1, radius: corner() / (next.from.scale || 1), shadow: 0, scale: next.from.scale || 1, ...sides(next.from.scale) };
		// A poster is covered by a different picture, so the card fades in over the first part of the grow and rises out of it.
		settle(move(start, rest(), {
			ms: GROW_MS,
			easing: GROW_EASE,
			fade: seamless ? null : { frames: [{ opacity: 0 }, { opacity: 1 }], ms: GROW_MS * 0.45, easing: 'cubic-bezier(.2, 0, 0, 1)' },
			// The panel's content comes in on the reveal's own curve, so it is there as soon as it is uncovered.
			content: { frames: [{ opacity: 0, transform: 'translateY(-6px)' }, { opacity: 0, transform: 'translateY(-6px)', offset: 0.15 }, { opacity: 1, transform: 'none' }], ms: GROW_MS, easing: GROW_EASE },
			chrome: [0, 1]
		}));
	}

	// Back to full size from wherever an interrupted shrink got to.
	function regrow() {
		shrinking = false;
		if (!card || !g) return;
		const now = live();
		if (reduce()) return void calm(now.opacity, 1);
		const content = panelEl ? Number(getComputedStyle(panelEl).opacity) : 1;
		settle(move(now, rest(), {
			ms: GROW_MS * 0.7,
			easing: GROW_EASE,
			fade: now.opacity < 1 ? { frames: [{ opacity: now.opacity }, { opacity: 1 }], ms: GROW_MS * 0.3, easing: 'linear' } : null,
			content: { frames: [{ opacity: content }, { opacity: 1 }], ms: GROW_MS * 0.5, easing: 'linear' },
			chrome: [chromeNow(), 1]
		}));
	}

	// Plays the grow in reverse onto the anchor, then tells the parent to drop the card.
	function shrink() {
		if (card?.style.visibility === 'hidden') return ongone();
		if (!card || !g) return ongone();
		shrinking = true;
		// Start from the live pose so a shrink mid-grow does not jump.
		const now = live();
		// The tile settles back while the card shrinks, so the card aims at the tile's resting box and both land together.
		const a = from(true);
		const back = { x: a.left - g.left, y: a.top - g.top, scale: a.width / g.width };
		const content = panelEl ? Number(getComputedStyle(panelEl).opacity) : 1;
		const end = reduce()
			? calm(now.opacity, 0)
			: move(now, { transform: flipTransform(back), hide: hidden(g), opacity: 0, radius: corner() / (back.scale || 1), shadow: 0, scale: back.scale || 1, ...sides(back.scale) }, {
					ms: SHRINK_MS,
					easing: SHRINK_EASE,
					// The panel closes ahead of the shrink, so no empty strip is left after its content has gone.
					clipMs: SHRINK_MS * 0.65,
					clipEasing: 'cubic-bezier(.4, 0, .2, 1)',
					// Holds while the panel content goes, then fades, so the card is gone as it settles back into the poster.
					fade: seamless ? null : { frames: [{ opacity: now.opacity }, { opacity: now.opacity, offset: 0.25 }, { opacity: 0 }], ms: SHRINK_MS, easing: 'linear' },
					content: { frames: [{ opacity: content }, { opacity: 0 }], ms: SHRINK_MS * 0.3, easing: 'cubic-bezier(.4, 0, 1, 1)' },
					chrome: [chromeNow(), 0]
				});
		end.onfinish = () => {
			if (!shrinking) return;
			shrinking = false;
			ongone();
		};
	}

	// Moves the card, its clip and its shadow together, so the shadow follows the shape the card shows instead of popping in at the end.
	function move(a: Pose, b: Pose, m: Motion): Animation {
		stop();
		const el = card as HTMLElement;
		const both = (f: Fade): KeyframeAnimationOptions => ({ duration: f.ms, easing: f.easing, fill: 'both' });
		const cut = both({ frames: [], ms: m.clipMs ?? m.ms, easing: m.clipEasing ?? m.easing });
		el.style.willChange = 'transform, opacity';
		const lead = el.animate([{ transform: a.transform }, { transform: b.transform }], { duration: m.ms, easing: m.easing, fill: 'both' });
		anim = lead;
		if (sheet) extra.push(sheet.animate([{ clipPath: clip(a) }, { clipPath: clip(b) }], cut));
		if (shade) {
			const box = (p: Pose) => ({ bottom: `${p.hide}px`, left: `${p.left}px`, right: `${p.right}px`, borderRadius: `${p.radius}px` });
			extra.push(shade.animate([box(a), box(b)], cut));
			extra.push(shade.animate([{ opacity: a.shadow }, { opacity: b.shadow }], { duration: m.ms, easing: m.easing, fill: 'both' }));
		}
		if (m.fade) extra.push(el.animate(m.fade.frames, both(m.fade)));
		if (m.content && panelEl) extra.push(panelEl.animate(m.content.frames, both(m.content)));
		if (badgeEl && (a.scale !== 1 || b.scale !== 1)) {
			const lay = (k: number) => ({ width: `${100 * k}%`, height: `${100 * k}%`, transform: `scale(${1 / k})` });
			extra.push(badgeEl.animate([lay(a.scale), lay(b.scale)], { duration: m.ms, easing: m.easing, fill: 'both' }));
		}
		if (m.chrome) for (const c of chrome()) extra.push(c.animate([{ opacity: m.chrome[0] }, { opacity: m.chrome[1] }], { duration: m.ms, easing: m.easing, fill: 'both' }));
		return lead;
	}

	// A wide tile without a logo draws no scrim or name on its art, so the card's own fade in and out with the morph instead of blinking at the hand-over.
	function chrome(): HTMLElement[] {
		if (!seamless || !card || anchor.querySelector(':scope > .scrim')) return [];
		return [...card.querySelectorAll<HTMLElement>('.media > .scrim, .media > .name')];
	}
	function chromeNow(): number {
		const c = chrome()[0];
		return c ? Number(getComputedStyle(c).opacity) : 1;
	}

	function calm(from: number, to: number): Animation {
		stop();
		const a = (card as HTMLElement).animate([{ opacity: from }, { opacity: to }], { duration: CALM_MS, easing: 'linear', fill: to ? 'none' : 'forwards' });
		extra.push(a);
		return a;
	}

	// The card's current pose, mid-animation included.
	function live(): Pose {
		const cs = card ? getComputedStyle(card) : null;
		const sh = shade ? getComputedStyle(shade) : null;
		const bt = badgeEl ? getComputedStyle(badgeEl).transform : 'none';
		const k = bt === 'none' ? 1 : new DOMMatrix(bt).a;
		return { transform: cs?.transform ?? 'none', hide: sh ? parseFloat(sh.bottom) || 0 : 0, opacity: cs ? Number(cs.opacity) : 1, radius: sh ? parseFloat(sh.borderTopLeftRadius) || corner() : corner(), shadow: sh ? Number(sh.opacity) : 1, scale: 1 / (k || 1), left: sh ? parseFloat(sh.left) || 0 : 0, right: sh ? parseFloat(sh.right) || 0 : 0 };
	}

	// How much of the card the panel takes, cut off while the card is small.
	function hidden(at: Growth) {
		return Math.max(0, (sheet?.offsetHeight ?? card?.offsetHeight ?? 0) - at.mediaHeight);
	}

	function stop() {
		anim?.cancel();
		for (const a of extra) a.cancel();
		anim = null;
		extra = [];
	}

	function hideNow() {
		stop();
		if (card) card.style.visibility = 'hidden';
	}

	// Arrows go to the anchor's row; Tab at either end leaves the card.
	function keydown(e: KeyboardEvent) {
		if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) {
			e.preventDefault();
			anchor.dispatchEvent(new KeyboardEvent('keydown', { key: e.key, bubbles: true, cancelable: true }));
			return;
		}
		if (e.key !== 'Tab' || !ontab) return;
		const list = focusables();
		const i = list.indexOf(document.activeElement as HTMLElement);
		if (e.shiftKey ? i <= 0 : i === list.length - 1) {
			e.preventDefault();
			ontab(e.shiftKey);
		}
	}
	function focusout(e: FocusEvent) {
		const to = e.relatedTarget as Node | null;
		if (to && (card?.contains(to) || anchor.closest('.ui-wide, .ui-poster')?.contains(to))) return;
		onleave?.();
	}

	const reduce = () => reducedMotion();
	const focusables = () => (card ? [...card.querySelectorAll<HTMLElement>('a[href]:not([tabindex="-1"]), button:not([disabled])')].filter((e) => e.getClientRects().length > 0) : []);

	// Start box for the grow. A non 16:9 anchor gets a 16:9 box of its own width, centred on it, so the card opens out of the poster and never starts wider than it.
	function from(rest = false): Rect {
		const a = rest ? restBox() : anchor.getBoundingClientRect();
		if (a.height <= 0 || Math.abs(a.width / a.height - 16 / 9) < 0.05) return a;
		const width = a.width;
		const height = (width * 9) / 16;
		return { left: a.left + a.width / 2 - width / 2, top: a.top + a.height / 2 - height / 2, width, height };
	}

	// The anchor's box without its hover lift, so the shrink aims where the tile comes to rest.
	function restBox(): Rect {
		const r = anchor.getBoundingClientRect();
		const t = getComputedStyle(anchor).transform;
		if (!t || t === 'none') return r;
		const m = new DOMMatrix(t);
		const width = r.width / (m.a || 1);
		const height = r.height / (m.d || 1);
		return { left: r.left + (r.width - width) / 2 - m.e, top: r.top + (r.height - height) / 2 - m.f, width, height };
	}

	function measure(): Growth | null {
		if (!card) return null;
		const a = from();
		const panel = card.querySelector<HTMLElement>('.panel')?.offsetHeight ?? 0;
		const row = (anchor.closest('.row') ?? anchor.closest('main'))?.getBoundingClientRect();
		return growPlacement({ left: a.left, top: a.top, width: a.width, height: a.height }, panel, { width: document.documentElement.clientWidth, height: window.innerHeight }, row ? clearOfArrows({ left: row.left, right: row.right }, rowArrows(anchor)) : undefined, { min: GROW_WIDTH, max: Math.max(GROW_WIDTH, Math.round(a.width * BIG_LIFT)) });
	}

	function settle(a: Animation) {
		a.onfinish = () => {
			if (anim !== a) return;
			stop();
			if (card) card.style.willChange = '';
		};
	}

	// Moves the card to body so page transforms and overflow cannot clip it.
	// A card in a dialog stays inside it (anything outside is inert) and goes to the top layer to escape its box.
	function portal(node: HTMLElement) {
		const dialog = anchor.closest('dialog');
		(dialog ?? document.body).appendChild(node);
		if (dialog && typeof node.showPopover === 'function') {
			node.popover = 'manual';
			node.showPopover();
		}
		return { destroy: () => node.remove() };
	}

	// With focus in the preview, Escape closes only the preview. A resting pointer would regrow it, so then Escape closes the dialog too.
	function escape(e: KeyboardEvent) {
		if (e.key !== 'Escape') return;
		const inside = !!card?.contains(document.activeElement);
		if (inside && anchor.closest('dialog')) e.preventDefault();
		onclose(inside);
	}
</script>

<svelte:window onkeydown={escape} />

<!-- svelte-ignore a11y_no_static_element_interactions, a11y_no_noninteractive_element_interactions -->
<div
	class="ui-grow"
	class:shown
	class:seamless
	class:leaving
	bind:this={card}
	use:portal
	role="group"
	aria-label={t('ui.growCard.preview', { title })}
	data-testid="grow-card"
	style:left="{g?.left ?? -9999}px"
	style:top="{g?.top ?? -9999}px"
	style:width="{g?.width ?? GROW_WIDTH}px"
	onpointerenter={onenter}
	onpointerleave={onleave}
	onfocusin={onenter}
	onfocusout={focusout}
	onkeydown={keydown}
>
	<span class="shade" bind:this={shade} aria-hidden="true"></span>
	<div class="sheet" bind:this={sheet}>
		<a class="media" href={href} use:viewTransitionName={vtName} aria-label={href ? t('ui.growCard.open', { title }) : undefined}>
			{#if pic}<img src={pic} alt="" decoding="async" class="pic" class:in={picIn || seamless} use:whenLoaded={() => (picIn = true)} />{/if}
			{#if big}<img src={big} alt="" decoding="async" class="big" class:in={bigIn} onload={() => (bigIn = true)} />{/if}
			{#if trailerOk && sources.length}
				<span class="tp" class:held={!showing}><TrailerPlayer {sources} {title} repeat corner onplaying={() => (playing = true)} onfail={() => (playing = false)} onended={() => (playing = false)} onexpand={(o) => { openTheater({ kind, tmdb, title, ...fromHandoff(o), from: 'hover', returnTo }); hideNow(); setTimeout(onclose, THEATER_GROW_MS + 50); }} /></span>
			{/if}
			<span class="scrim" class:playing={showing} aria-hidden="true"></span>
			{#if shownLogo}<span class="name" class:lifted class:playing={showing} aria-hidden="true"><img class="logo" class:in={logoIn || seamless} src={shownLogo} alt="" use:whenLoaded={() => (logoIn = true)} onerror={() => (logoFailed = true)} /></span>
			{:else}<span class="name" class:lifted class:playing={showing} aria-hidden="true"><span class="word" dir="auto">{title}</span></span>{/if}
			{#if badge && g}<span class="badge" class:playing={showing} bind:this={badgeEl}>{@render badge()}</span>{/if}
		</a>
		<div class="panel" bind:this={panelEl} use:viewTransitionName={vtName ? `${vtName}-panel` : undefined}>
			<div class="buttons">
				{#if action}{@render action()}{/if}
				{#if href && stateIcon && owned}<IconButton class="state" icon={stateIcon} label={owned.label} variant="glass" size="lg" {href} />
				{:else if href && !followTarget}<IconButton class="state" icon="arrow" label={t('ui.growCard.goTo', { title })} variant="glass" size="lg" {href} />{/if}
				{#if followTarget}<button type="button" class="more bell" class:on={following} aria-pressed={following} aria-label="{followLabel(following)} {title}" title={bellHint} disabled={followBusy} onclick={flipFollow} data-testid="grow-follow"><Icon name={following ? 'bellOn' : 'bell'} size={18} /></button>{/if}
				{#if onmore}<button type="button" class="more info" aria-label={t('ui.growCard.moreInfoAbout', { title })} title={t('ui.growCard.moreInfo')} aria-haspopup="dialog" onclick={() => card && onmore(card.getBoundingClientRect())}><Icon name="chevronDown" size={20} /></button>
				{:else if href}<a class="more info" {href} aria-label={t('ui.growCard.moreAbout', { title })} title={t('ui.growCard.moreInfo')}><Icon name="chevronDown" size={20} /></a>{/if}
			</div>
			<p class="title" title={title}>{title}</p>
			<p class="facts" class:wait={!metaDone && !meta} data-testid="grow-facts">
				{#each facts as f, i (f.part)}{#if i}<i aria-hidden="true">·</i>{/if}<span class:rating={f.part === 'rating'} class:stars={f.part === 'stars'}>{f.text}</span>{/each}
				{#if service}<span class="svc" title={t('ui.growCard.on', { name: service.name })}>{#if service.logo}<img src={proxied(service.logo)} alt="" />{/if}<span class={service.logo ? 'sr' : 'svc-word'}>{t('ui.growCard.on', { name: service.name })}</span></span>{/if}
			</p>
			<p class="tags" class:wait={!metaDone && !meta}>{#each tags as t, i (t)}{#if i}<i aria-hidden="true">·</i>{/if}<span>{t}</span>{/each}</p>
			{#if context}<p class="ctx" class:why={context.kind === 'why'} data-testid="grow-context">{context.text}</p>{/if}
		</div>
	</div>
</div>

<style>
	/* Fixed and hidden until placed so it never flashes at the wrong spot. */
	.ui-grow {
		--grow-shadow: 0 18px 48px rgb(0 0 0 / 0.42), 0 4px 14px rgb(0 0 0 / 0.28);
		position: fixed; z-index: 60;
		border-radius: var(--r-card); color: var(--text);
		transform-origin: 0 0;
		visibility: hidden;
	}
	/* Drops the browser's own popover box. */
	.ui-grow:global([popover]) { inset: auto; margin: 0; padding: 0; border: 0; }
	/* Minimal: a lighter shadow. */
	.ui-grow.leaving { pointer-events: none; }
	:global(html[data-look='minimal']) .ui-grow { --grow-shadow: 0 8px 24px rgb(0 0 0 / 0.22); }
	.ui-grow.shown { visibility: visible; }
	/* The shadow sits on its own layer outside the clip, and its bottom edge follows the clipped shape while the card grows. */
	.shade { position: absolute; inset: 0; border-radius: var(--r-card); box-shadow: var(--grow-shadow), 0 0 0 1px var(--line); pointer-events: none; }
	.sheet { position: relative; border-radius: var(--r-card); overflow: hidden; background: var(--surface-1); }
	.media { position: relative; display: block; container-type: inline-size; aspect-ratio: var(--wide-ratio, 16 / 9); background: var(--surface-2); overflow: hidden; }
	.media > img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
	/* Pictures fade in when they arrive instead of snapping in over the grey box. */
	.media > img.pic, .media > img.big { opacity: 0; transition: opacity var(--dur) var(--ease-out); }
	.media > img.pic.in, .media > img.big.in { opacity: 1; }
	.scrim { position: absolute; inset: auto 0 0; height: 55%; background: linear-gradient(to top, rgb(0 0 0 / 0.62), transparent); pointer-events: none; transition: opacity var(--dur-slow) var(--ease-out); }
	/* Logo box height tracks card width through container units. */
	.name { position: absolute; left: 6%; bottom: 9%; z-index: 2; width: 40%; height: 13cqw; display: flex; align-items: flex-end; justify-content: flex-start; pointer-events: none; transform-origin: left bottom; transition: opacity var(--dur) var(--ease-out), transform var(--dur-slow) var(--ease-out); }
	/* Same place as on the wide tile (WideCard .name.lifted), so the logo does not jump when the card takes over. */
	.name.lifted { bottom: 20%; }
	.name.playing { transform: scale(.8); }
	.badge.playing { opacity: 0; }
	.tp { position: absolute; inset: 0; transition: opacity var(--dur-slow) var(--ease-out); }
	.tp.held { opacity: 0; }
	.ui-grow.leaving .tp, .ui-grow.leaving .scrim, .ui-grow.leaving .name { transition-duration: var(--dur-fast); }
	.ui-grow :global(.corner) { opacity: 0; transition: opacity var(--dur-fast) var(--ease-out); }
	.ui-grow:hover :global(.corner), .ui-grow:focus-within :global(.corner) { opacity: 1; }
	.word { font: 700 clamp(14px, 4.4cqw, 26px)/1.05 var(--font-display); letter-spacing: -0.02em; color: #fff; text-shadow: 0 2px 10px rgb(0 0 0 / 0.55); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
	.badge { transition: opacity var(--dur) var(--ease-out); }
	.scrim.playing { opacity: 0.5; }
	/* The wide tile's own scrim, so the card matches it where it takes over. */
	/* The wide tile's mark and strip sizes (WideCard .cover .art). The badge layer is laid out at the tile's screen width while the card moves,
	   so these land on the tile's exact sizes and the marks do not pop at the hand-over. */
	.seamless .badge :global(.mark) { width: 22px; height: 22px; }
	.seamless .badge :global(.mark svg) { width: 13px; height: 13px; }
	.seamless .badge :global(.mark.downloading svg) { width: 18px; height: 18px; }
	.seamless .badge :global(.fresh) { height: 14px; font-size: 10px; }
	@container art (min-width: 280px) {
		.seamless .badge :global(.mark) { width: 26px; height: 26px; }
		.seamless .badge :global(.mark svg) { width: 15px; height: 15px; }
		.seamless .badge :global(.mark.downloading svg) { width: 21px; height: 21px; }
		.seamless .badge :global(.fresh) { height: 16px; font-size: 10px; }
	}
	.seamless .scrim { height: 60%; background: linear-gradient(to top, rgb(0 0 0 / 0.66), rgb(0 0 0 / 0.18) 55%, transparent); }
	.logo { opacity: 0; transition: opacity var(--dur) var(--ease-out); }
	.logo.in { opacity: 1; }
	.logo { display: block; max-width: 100%; max-height: 100%; width: auto; height: auto; object-fit: contain; object-position: left bottom; filter: drop-shadow(0 2px 8px rgb(0 0 0 / 0.5)); }
	.badge { position: absolute; inset: 0 auto auto 0; width: 100%; height: 100%; transform-origin: 0 0; z-index: 3; container: art / inline-size; pointer-events: none; }
	/* The info panel's content is moved in step with the grow's reveal (move() in the script), so it is visible at rest and with reduced motion. */
	.panel { display: flex; flex-direction: column; gap: 8px; padding: 12px 14px 14px; }
	/* Details that come with the metadata fade in when it lands. */
	.facts, .tags { transition: opacity var(--dur) var(--ease-out); }
	.facts.wait, .tags.wait { opacity: 0; }
	.buttons { display: flex; align-items: center; gap: 8px; min-width: 0; }
	.buttons :global(.ui-ibtn.glass) { background: var(--text); color: var(--surface-1); box-shadow: none; }
	.buttons :global(.ui-ibtn.glass:hover) { background: color-mix(in srgb, var(--text) 85%, var(--surface-1)); }
	.more { flex: none; width: 36px; height: 36px; display: grid; place-items: center; border-radius: 50%; color: var(--text); box-shadow: inset 0 0 0 2px color-mix(in srgb, var(--text) 40%, transparent); transition: box-shadow var(--dur-fast) var(--ease-out), background-color var(--dur-fast) var(--ease-out); }
	.more:hover { box-shadow: inset 0 0 0 2px var(--text); background: var(--surface-2); }
	.more:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.more.bell.on { background: var(--text); color: var(--bg); box-shadow: none; }
	.more.info { margin-left: auto; }
	/* Only one state button shows even if the action slot adds its own. */
	.buttons :global(.state:not(:first-child)) { display: none; }
	.buttons :global(.ui-ibtn) { width: 36px; height: 36px; flex: none; }
	.buttons :global(.ui-ibtn:focus-visible) { outline: none; box-shadow: var(--focus-ring); }
	.title { margin: 2px 0 -4px; font: var(--t-headline); letter-spacing: -0.01em; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.facts, .tags, .ctx { min-height: 18px; }
	.ctx { margin: 0; font: var(--t-footnote); color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.ctx.why { color: var(--text-muted); }
	.svc { display: inline-flex; align-items: center; margin-left: 4px; flex: none; }
	.svc img { display: block; width: 18px; height: 18px; border-radius: calc(4px * var(--radius-scale, 1)); object-fit: cover; box-shadow: 0 0 0 1px var(--line); }
	.svc-word { color: var(--text); }
	/* Visually hidden but still read by screen readers. */
	.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
	.facts { display: flex; align-items: center; gap: 6px; margin: 0; white-space: nowrap; overflow: hidden; font: var(--t-footnote); color: var(--text-muted); font-variant-numeric: tabular-nums; }
	.rating { padding: 0 5px; border: 1px solid color-mix(in srgb, var(--text) 45%, transparent); border-radius: calc(3px * var(--radius-scale, 1)); color: var(--text); font-size: 11px; line-height: 16px; }
	.stars { color: var(--text); font-weight: 600; font-variant-numeric: tabular-nums; }
	.tags { display: flex; flex-wrap: nowrap; overflow: hidden; white-space: nowrap; align-items: center; gap: 6px; font: var(--t-footnote); color: var(--text); }
	.tags i { color: var(--text-muted); font-style: normal; font-size: 9px; }
	@media (prefers-reduced-motion: reduce) {
		.name, .scrim { transition: opacity var(--dur-fast) linear; }
			}
</style>
