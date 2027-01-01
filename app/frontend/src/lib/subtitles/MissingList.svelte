<script lang="ts">
	// Missing subtitles on a phone: one row for each movie or episode, artwork and name only.
	// A tap opens a card with the languages it misses, Search and the way to its page.
	import Poster from '#lib/ui/Poster.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { to } from '#lib/core/paths.ts';
	import { dateTime } from '#lib/core/format.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { missingByFile, missingCode, missingName, missingWords, wantLabel, type Language, type MissingRow } from './api.ts';

	let { rows, art, langs, onsearch }: {
		rows: MissingRow[];
		/** Posters by title id. */
		art: Map<number, string>;
		langs: Language[];
		onsearch: (r: MissingRow) => void;
	} = $props();

	const files = $derived(missingByFile(rows));
	let open = $state(false);
	// What the card shows follows the list; once its last language is found it closes, with its content kept for the way out.
	let card = $state.raw<MissingRow[]>([]);
	$effect(() => {
		if (!open) return;
		const now = files.find((f) => f[0].file_id === card[0]?.file_id);
		if (now) card = now;
		else open = false;
	});
	function show(f: MissingRow[]) {
		card = f;
		open = true;
	}
	function search() {
		open = false;
		onsearch(card[0]);
	}
</script>

<ul class="tp-sheet" aria-label={t('library.missingSubs.caption')}>
	{#each files as f (f[0].file_id)}
		<li>
			<button type="button" aria-haspopup="dialog" onclick={() => show(f)} data-testid="missing-title">
				<span class="art" style="--poster-ratio: 2 / 3"><Poster src={art.get(f[0].title_id)} name={missingName(f[0])} /></span>
				<span class="tx"><span class="nm">{f[0].title}</span>{#if missingCode(f[0])}{' '}<span class="code">{missingCode(f[0])}</span>{/if}</span>
			</button>
		</li>
	{/each}
</ul>

<Sheet bind:open title={card[0]?.title ?? ''} description={card[0] && missingCode(card[0])}>
	{#if card[0]}
		<div class="mc" data-testid="missing-card">
			<span class="big" style="--poster-ratio: 2 / 3"><Poster src={art.get(card[0].title_id)} name={missingName(card[0])} /></span>
			<ul>
				{#each card as r (r.language + r.forced + r.hearing_impaired)}
					<li><b>{wantLabel({ language: r.language, hearing_impaired: r.hearing_impaired ? 'hi' : 'normal', forced: r.forced }, langs)}</b><span>{missingWords(r, dateTime)}</span></li>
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
	/* Every row has one size, whatever the name; only larger text set in the browser makes it grow. */
	button { display: flex; align-items: center; gap: 14px; width: 100%; min-height: 80px; padding: 10px 16px; border: 0; background: none; color: var(--text); font: inherit; text-align: start; cursor: pointer; }
	button:active { background: color-mix(in srgb, var(--text) 5%, transparent); }
	button:focus-visible { outline: none; box-shadow: inset 0 0 0 2px color-mix(in srgb, var(--text, #fff) 35%, transparent); }
	/* The line between two rows starts at the name. */
	.tp-sheet > li + li { background: linear-gradient(var(--line), var(--line)) no-repeat top right / calc(100% - 70px) 1px; }
	:global([dir='rtl']) .tp-sheet > li + li { background-position: top left; }
	.art { flex: none; width: 40px; border-radius: calc(6px * var(--radius-scale, 1)); overflow: hidden; box-shadow: 0 0 0 1px var(--line); }
	.tx { display: grid; gap: 2px; min-width: 0; }
	.nm { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; font: 600 15px/1.3 var(--font-ui); }
	.code { color: var(--text-muted); font: var(--t-footnote); font-variant-numeric: tabular-nums; }

	.mc { display: flex; align-items: flex-start; gap: 18px; }
	.big { flex: none; width: 104px; border-radius: calc(10px * var(--radius-scale, 1)); overflow: hidden; box-shadow: 0 0 0 1px var(--line); }
	.mc ul { display: grid; gap: 14px; min-width: 0; padding-top: 4px; }
	.mc li { display: grid; gap: 2px; }
	.mc b { font: 600 15px/1.3 var(--font-ui); }
	.mc li span { color: var(--text-muted); font: var(--t-footnote); }
	.acts { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; width: 100%; }
</style>
