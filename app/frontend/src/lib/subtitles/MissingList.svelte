<script lang="ts">
	// Missing subtitles on a phone: one row for each movie or episode, artwork and name only.
	// A tap opens a card with the languages it misses, Search and the way to its page.
	import Poster from '#lib/ui/Poster.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { to } from '#lib/core/paths.ts';
	import { dateTime } from '#lib/core/format.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { missingByItem, missingCode, missingName, missingWords, wantLabel, type Language, type MissingRow } from './api.ts';

	let { rows, art, langs, onsearch }: {
		rows: MissingRow[];
		/** Posters by title id. */
		art: Map<number, string>;
		langs: Language[];
		/** Searches every version of the movie or episode of this row. */
		onsearch: (r: MissingRow) => void;
	} = $props();

	const items = $derived(missingByItem(rows));
	let open = $state(false);
	let list = $state<HTMLElement>();
	// What the card shows follows the list; once its last language is found it closes, with its content kept for the way out.
	let card = $state.raw<MissingRow[]>([]);
	let place = 0;
	// What is missing and why; two versions with the same answer say it once.
	const lines = $derived([...new Map(card.map((r) => {
		const what = wantLabel({ language: r.language, hearing_impaired: r.hearing_impaired ? 'hi' : 'normal', forced: r.forced }, langs);
		const why = missingWords(r, dateTime);
		return [what + why, { what, why }];
	})).values()]);
	$effect(() => {
		if (!open) return;
		const at = items.findIndex((f) => f[0].item_id === card[0]?.item_id);
		if (at < 0) return void (open = false);
		card = items[at];
		place = at;
	});
	function show(f: MissingRow[]) {
		card = f;
		open = true;
	}
	function search() {
		open = false;
		onsearch(card[0]);
	}
	// The card gives the focus back to its row; when that row is gone, to the one in its place.
	function closed() {
		if (items.some((f) => f[0].item_id === card[0]?.item_id)) return;
		[...(list?.querySelectorAll('button') ?? [])].slice(0, place + 1).at(-1)?.focus({ preventScroll: true });
	}
</script>

<ul bind:this={list} class="tp-sheet" aria-label={t('library.missingSubs.caption')}>
	{#each items as f (f[0].item_id)}
		<li>
			<button type="button" aria-haspopup="dialog" onclick={() => show(f)} data-testid="missing-title">
				<span class="art" style="--poster-ratio: 2 / 3"><Poster src={art.get(f[0].title_id)} name={missingName(f[0])} /></span>
				<span class="tx"><span class="nm" dir="auto">{f[0].title}</span>{#if missingCode(f[0])}{' '}<span class="code">{missingCode(f[0])}</span>{/if}</span>
			</button>
		</li>
	{/each}
</ul>

<Sheet bind:open title={card[0]?.title ?? ''} description={card[0] && missingCode(card[0])} onclose={closed}>
	{#if card[0]}
		<div class="mc" data-testid="missing-card">
			<span class="big" style="--poster-ratio: 2 / 3"><Poster src={art.get(card[0].title_id)} name={missingName(card[0])} /></span>
			<ul>
				{#each lines as l (l.what + l.why)}
					<li><b>{l.what}</b><span>{l.why}</span></li>
				{/each}
			</ul>
		</div>
	{/if}
	{#snippet footer()}
		<div class="acts">
			<Button href={to(`/library/${card[0]?.title_id}`)}>{t(card[0]?.kind === 'movie' ? 'discover.calWindow.goToMovie' : 'discover.calWindow.goToShow')}</Button>
			<Button variant="primary" icon="search" onclick={search} data-testid="missing-search">{t('mediafiles.dialogs.search')}</Button>
		</div>
	{/snippet}
</Sheet>

<style>
	ul { margin: 0; padding: 0; list-style: none; }
	/* Every row is built the same: artwork and one line, the episode at its end. Only larger text set in the browser makes it grow. */
	button { display: flex; align-items: center; gap: 12px; width: 100%; min-height: 64px; padding: 8px 14px; border: 0; background: none; color: var(--text); font: inherit; text-align: start; cursor: pointer; }
	button:active { background: color-mix(in srgb, var(--text) 5%, transparent); }
	button:focus-visible { outline: 2px solid color-mix(in srgb, var(--text, #fff) 35%, transparent); outline-offset: -2px; box-shadow: none; }
	.tp-sheet > li + li { background: linear-gradient(var(--line), var(--line)) no-repeat top / calc(100% - 28px) 1px; }
	.art { flex: none; width: 32px; border-radius: calc(5px * var(--radius-scale, 1)); overflow: hidden; box-shadow: 0 0 0 1px var(--line); }
	/* The size follows the phone's width, so a name of some 48 letters fits on its line; the card shows a longer one whole. */
	.tx { display: flex; flex: 1; align-items: baseline; gap: 10px; min-width: 0; font: 600 clamp(11px, 3.1vw, 13px)/1.3 var(--font-ui); letter-spacing: -0.01em; }
	.nm { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.code { flex: none; margin-inline-start: auto; color: var(--text-muted); font-weight: 500; font-variant-numeric: tabular-nums; }

	.mc { display: flex; align-items: flex-start; gap: 18px; }
	.big { flex: none; width: 104px; border-radius: calc(10px * var(--radius-scale, 1)); overflow: hidden; box-shadow: 0 0 0 1px var(--line); }
	.mc ul { display: grid; gap: 14px; min-width: 0; padding-top: 4px; }
	.mc li { display: grid; gap: 2px; }
	.mc b { font: 600 15px/1.3 var(--font-ui); }
	.mc li span { color: var(--text-muted); font: var(--t-footnote); }
	.acts { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; width: 100%; }
</style>
