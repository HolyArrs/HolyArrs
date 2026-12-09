<!-- Search's Filters button and sheet (#1222): years, a lowest rating and kinds of titles left out. A side panel on wide screens, a bottom sheet on phones. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Button from '../ui/Button.svelte';
	import Chip from '../ui/Chip.svelte';
	import Field from '../ui/Field.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import SegmentedControl from '../ui/SegmentedControl.svelte';
	import { filterCount, LEFT_OUT, noFilters, RATINGS, type LeftOut, type SearchFilters } from './search-filters.ts';

	let { value, onchange }: { value: SearchFilters; onchange: (f: SearchFilters) => void } = $props();

	let open = $state(false);
	let draft = $state<SearchFilters>(noFilters());
	let fromText = $state('');
	let toText = $state('');
	const count = $derived(filterCount(value));
	const thisYear = new Date().getFullYear();

	function show() {
		draft = { ...value, without: [...value.without] };
		fromText = value.yearFrom ? String(value.yearFrom) : '';
		toText = value.yearTo ? String(value.yearTo) : '';
		open = true;
	}
	function year(s: string): number | null {
		const n = Number(s.trim());
		return s.trim() && Number.isInteger(n) && n >= 1870 && n <= 2100 ? n : null;
	}
	const fromBad = $derived(fromText.trim() !== '' && year(fromText) === null);
	const toBad = $derived(toText.trim() !== '' && year(toText) === null);
	function toggle(x: LeftOut) {
		draft.without = draft.without.includes(x) ? draft.without.filter((y) => y !== x) : [...draft.without, x];
	}
	function apply() {
		if (fromBad || toBad) return;
		let from = year(fromText);
		let to = year(toText);
		if (from && to && from > to) [from, to] = [to, from];
		onchange({ ...draft, yearFrom: from, yearTo: to });
		open = false;
	}
	function clear() {
		onchange(noFilters());
		open = false;
	}
	const labels: Record<LeftOut, string> = {
		get animation() { return t('discover.searchFilters.animation'); },
		get anime() { return t('discover.searchFilters.anime'); },
		get kids() { return t('discover.searchFilters.kids'); }
	};
	const ratingOptions = $derived([{ value: '0', label: t('discover.searchFilters.any') }, ...RATINGS.map((n) => ({ value: String(n), label: `${n}+` }))]);
</script>

<Button variant={count ? 'primary' : 'secondary'} size="sm" icon="sliders" onclick={show} data-testid="search-filters-open">
	{t('discover.searchFilters.button')}{#if count}<span class="n" aria-hidden="true">{count}</span><span class="sr-only">{t('discover.searchFilters.set', { n: count })}</span>{/if}
</Button>

<Sheet bind:open title={t('discover.searchFilters.title')} size="sm">
	<form class="filters" onsubmit={(e) => { e.preventDefault(); apply(); }} data-testid="search-filters">
		<fieldset>
			<legend class="h3">{t('discover.searchFilters.years')}</legend>
			<div class="years">
				<Field id="sf-from" label={t('discover.searchFilters.from')} error={fromBad ? t('discover.searchFilters.badYear') : undefined}>
					<input id="sf-from" class="input" inputmode="numeric" autocomplete="off" placeholder="1970" maxlength="4" bind:value={fromText} aria-invalid={fromBad} data-testid="search-filters-from" />
				</Field>
				<Field id="sf-to" label={t('discover.searchFilters.to')} error={toBad ? t('discover.searchFilters.badYear') : undefined}>
					<input id="sf-to" class="input" inputmode="numeric" autocomplete="off" placeholder={String(thisYear)} maxlength="4" bind:value={toText} aria-invalid={toBad} data-testid="search-filters-to" />
				</Field>
			</div>
		</fieldset>
		<fieldset>
			<legend class="h3">{t('discover.searchFilters.rating')}</legend>
			<SegmentedControl options={ratingOptions} value={String(draft.minRating ?? 0)} label={t('discover.searchFilters.rating')} testid="search-filters-rating" onchange={(v) => (draft.minRating = Number(v) || null)} />
			<p class="muted note">{t('discover.searchFilters.ratingNote')}</p>
		</fieldset>
		<fieldset>
			<legend class="h3">{t('discover.searchFilters.leaveOut')}</legend>
			<div class="chips">
				{#each LEFT_OUT as x (x)}<Chip label={labels[x]} selected={draft.without.includes(x)} onclick={() => toggle(x)} />{/each}
			</div>
		</fieldset>
		<div class="actions">
			<Button variant="secondary" onclick={clear} data-testid="search-filters-clear">{t('discover.searchFilters.clear')}</Button>
			<Button variant="primary" type="submit" data-testid="search-filters-apply">{t('discover.searchFilters.show')}</Button>
		</div>
	</form>
</Sheet>

<style>
	.n { margin-inline-start: 6px; font-variant-numeric: tabular-nums; }
	.filters { display: grid; gap: 20px; }
	fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: 10px; min-width: 0; }
	legend { padding: 0; margin-bottom: 10px; }
	.years { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
	.years input { width: 100%; }
	.years > :global(.field) { margin: 0; }
	.note { margin: 0; font: var(--t-footnote); }
	.chips { display: flex; flex-wrap: wrap; gap: 8px; }
	.actions { display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap; }
</style>
