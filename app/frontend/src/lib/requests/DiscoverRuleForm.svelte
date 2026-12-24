<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api } from '#lib/core/api.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import Field from '#lib/ui/Field.svelte';
	import Button from '#lib/ui/Button.svelte';
	import type { DiscoverRule } from './lists.ts';

	type Option = { id: number; name: string };
	type PreviewItem = { tmdb_id: string; name: string; year?: number; poster?: string; status: 'would_add' | 'already' | 'requested' | 'never_add' };

	let { titleKind = 'movie', value = $bindable('{}') }: { titleKind: 'movie' | 'show'; value: string } = $props();

	let rule = $state<DiscoverRule>({ sort: 'popularity', max_items: 20, watch_region: 'US' });
	let genres = $state<Option[]>([]);
	let providers = $state<Option[]>([]);
	let optsError = $state('');
	let preview = $state<PreviewItem[] | null>(null);
	let previewBusy = $state(false);
	let previewError = $state('');
	let syncedFrom = '';

	const monetizationChoices = ['flatrate', 'free', 'ads', 'rent', 'buy'];

	function parseRule(raw: string): DiscoverRule {
		try {
			const p = JSON.parse(raw || '{}') as DiscoverRule;
			return {
				watch_providers: Array.isArray(p.watch_providers) ? p.watch_providers : [],
				watch_region: p.watch_region || 'US',
				monetization: Array.isArray(p.monetization) ? p.monetization : [],
				language: p.language || '',
				genres: Array.isArray(p.genres) ? p.genres : [],
				without_genres: Array.isArray(p.without_genres) ? p.without_genres : [],
				min_rating: p.min_rating || 0,
				min_votes: p.min_votes || 0,
				last_days: p.last_days || 0,
				include_upcoming: !!p.include_upcoming,
				sort: p.sort === 'rating' || p.sort === 'newest' ? p.sort : 'popularity',
				max_items: p.max_items || 20
			};
		} catch {
			return { sort: 'popularity', max_items: 20, watch_region: 'US', monetization: [], watch_providers: [], genres: [], without_genres: [] };
		}
	}

	function serialize(r: DiscoverRule): string {
		const out: DiscoverRule = { sort: r.sort || 'popularity', max_items: Math.min(100, Math.max(1, Number(r.max_items) || 20)) };
		if (r.watch_providers?.length) out.watch_providers = [...r.watch_providers];
		if (r.watch_region?.trim()) out.watch_region = r.watch_region.trim().toUpperCase();
		if (r.monetization?.length) out.monetization = [...r.monetization];
		if (r.language?.trim()) out.language = r.language.trim().toLowerCase();
		if (r.genres?.length) out.genres = [...r.genres];
		if (r.without_genres?.length) out.without_genres = [...r.without_genres];
		if (r.min_rating && r.min_rating > 0) out.min_rating = Number(r.min_rating);
		if (r.min_votes && r.min_votes > 0) out.min_votes = Number(r.min_votes);
		if (r.last_days && r.last_days > 0) {
			out.last_days = Number(r.last_days);
			if (r.include_upcoming) out.include_upcoming = true;
		}
		return JSON.stringify(out);
	}

	$effect(() => {
		if (value !== syncedFrom) {
			rule = parseRule(value);
			syncedFrom = value;
		}
	});

	function commit() {
		const next = serialize(rule);
		syncedFrom = next;
		value = next;
		preview = null;
	}

	async function loadOptions() {
		optsError = '';
		try {
			const region = rule.watch_region || 'US';
			const res = await api.get<{ genres: Option[]; providers: Option[] }>(`/outside-lists/discover/options?title_kind=${encodeURIComponent(titleKind)}&region=${encodeURIComponent(region)}`);
			genres = res.genres;
			providers = res.providers.slice(0, 24);
		} catch (e) {
			optsError = message(e);
		}
	}

	$effect(() => {
		void titleKind;
		void loadOptions();
	});

	function toggleID(list: number[] | undefined, id: number): number[] {
		const cur = list ?? [];
		return cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id];
	}

	function toggleStr(list: string[] | undefined, v: string): string[] {
		const cur = list ?? [];
		return cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v];
	}

	function applyPreset(id: 'popular' | 'top' | 'scifi' | 'drama' | 'custom') {
		const genreId = (match: string) => genres.find((g) => g.name.toLowerCase().includes(match))?.id;
		const base: DiscoverRule = { watch_region: rule.watch_region || 'US', watch_providers: [], monetization: [], language: '', genres: [], without_genres: [], min_rating: 0, min_votes: 0, last_days: 0, include_upcoming: false, sort: 'popularity', max_items: 20 };
		if (id === 'popular') {
			base.monetization = ['flatrate'];
			base.last_days = 90;
			base.sort = 'popularity';
		} else if (id === 'top') {
			base.last_days = 365;
			base.min_rating = 7.5;
			base.min_votes = 200;
			base.sort = 'rating';
		} else if (id === 'scifi') {
			base.last_days = 180;
			base.genres = [genreId('sci-fi'), genreId('science fiction'), genreId('fantasy')].filter((x): x is number => !!x);
			base.sort = 'popularity';
		} else if (id === 'drama') {
			base.last_days = 365;
			base.genres = [genreId('drama')].filter((x): x is number => !!x);
			base.min_rating = 7.8;
			base.min_votes = 300;
			base.sort = 'rating';
		}
		rule = base;
		commit();
	}

	async function runPreview() {
		previewError = '';
		previewBusy = true;
		try {
			const res = await api.post<{ items: PreviewItem[] }>('/outside-lists/discover/preview', { title_kind: titleKind, ref: serialize(rule) });
			preview = res.items;
		} catch (e) {
			previewError = message(e);
			preview = null;
		} finally {
			previewBusy = false;
		}
	}

	function statusLabel(s: PreviewItem['status']): string {
		if (s === 'already') return t('requests.lists.previewAlready');
		if (s === 'requested') return t('requests.lists.previewRequested');
		if (s === 'never_add') return t('requests.lists.previewNeverAdd');
		return t('requests.lists.previewWouldAdd');
	}
</script>

<div class="discover-box">
	<div class="field-block">
		<span class="small muted">{t('requests.lists.discoverPresets')}</span>
		<div class="chip-row">
			<button type="button" class="chip pick" onclick={() => applyPreset('popular')}>{t('requests.lists.presetPopular')}</button>
			<button type="button" class="chip pick" onclick={() => applyPreset('top')}>{t('requests.lists.presetTopRecent')}</button>
			<button type="button" class="chip pick" onclick={() => applyPreset('scifi')}>{t('requests.lists.presetSciFi')}</button>
			<button type="button" class="chip pick" onclick={() => applyPreset('drama')}>{t('requests.lists.presetDrama')}</button>
			<button type="button" class="chip pick" onclick={() => applyPreset('custom')}>{t('requests.lists.presetCustom')}</button>
		</div>
	</div>

	<div class="grid2">
		<Field id="dr-region" label={t('requests.lists.discoverRegion')}>
			<input id="dr-region" class="input mono" maxlength="2" bind:value={rule.watch_region} onchange={() => { commit(); void loadOptions(); }} />
		</Field>
		<Field id="dr-lang" label={t('requests.lists.discoverLanguage')}>
			<input id="dr-lang" class="input mono" maxlength="2" placeholder="en" bind:value={rule.language} onchange={commit} />
		</Field>
		<Field id="dr-sort" label={t('requests.lists.discoverSort')}>
			<select id="dr-sort" class="input" bind:value={rule.sort} onchange={commit}>
				<option value="popularity">{t('requests.lists.sortPopularity')}</option>
				<option value="rating">{t('requests.lists.sortRating')}</option>
				<option value="newest">{t('requests.lists.sortNewest')}</option>
			</select>
		</Field>
		<Field id="dr-max" label={t('requests.lists.discoverMaxItems')}>
			<input id="dr-max" class="input" type="number" min="1" max="100" bind:value={rule.max_items} onchange={commit} />
		</Field>
		<Field id="dr-rating" label={t('requests.lists.discoverMinRating')}>
			<input id="dr-rating" class="input" type="number" min="0" max="10" step="0.1" bind:value={rule.min_rating} onchange={commit} />
		</Field>
		<Field id="dr-votes" label={t('requests.lists.discoverMinVotes')}>
			<input id="dr-votes" class="input" type="number" min="0" step="50" bind:value={rule.min_votes} onchange={commit} />
		</Field>
		<Field id="dr-days" label={t('requests.lists.discoverWindow')} hint={t('requests.lists.discoverWindowHint')}>
			<input id="dr-days" class="input" type="number" min="0" max="3650" bind:value={rule.last_days} onchange={commit} />
		</Field>
		<label class="checkline self-end">
			<input type="checkbox" bind:checked={rule.include_upcoming} onchange={commit} />
			<span>{t('requests.lists.discoverUpcoming')}</span>
		</label>
	</div>

	<div class="field-block">
		<span class="small muted">{t('requests.lists.discoverMonetization')}</span>
		<div class="chip-row">
			{#each monetizationChoices as m (m)}
				<button type="button" class="chip pick" class:active={rule.monetization?.includes(m)} onclick={() => { rule.monetization = toggleStr(rule.monetization, m); commit(); }}>{m}</button>
			{/each}
		</div>
	</div>

	{#if optsError}<p class="hint">{optsError}</p>{/if}

	{#if providers.length}
		<div class="field-block">
			<span class="small muted">{t('requests.lists.discoverProviders')}</span>
			<div class="chip-row">
				{#each providers as p (p.id)}
					<button type="button" class="chip pick" class:active={rule.watch_providers?.includes(p.id)} onclick={() => { rule.watch_providers = toggleID(rule.watch_providers, p.id); commit(); }}>{p.name}</button>
				{/each}
			</div>
		</div>
	{/if}

	{#if genres.length}
		<div class="field-block">
			<span class="small muted">{t('requests.lists.discoverGenres')}</span>
			<div class="chip-row">
				{#each genres as g (g.id)}
					<button type="button" class="chip pick" class:active={rule.genres?.includes(g.id)} onclick={() => { rule.genres = toggleID(rule.genres, g.id); commit(); }}>{g.name}</button>
				{/each}
			</div>
		</div>
		<div class="field-block">
			<span class="small muted">{t('requests.lists.discoverWithoutGenres')}</span>
			<div class="chip-row">
				{#each genres as g (g.id)}
					<button type="button" class="chip pick" class:active={rule.without_genres?.includes(g.id)} onclick={() => { rule.without_genres = toggleID(rule.without_genres, g.id); commit(); }}>{g.name}</button>
				{/each}
			</div>
		</div>
	{/if}

	<div class="preview-bar">
		<Button type="button" icon="search" onclick={runPreview} disabled={previewBusy} aria-busy={previewBusy}>{t('requests.lists.discoverPreview')}</Button>
		{#if previewError}<span class="small bad-text">{previewError}</span>{/if}
	</div>

	{#if preview}
		{#if preview.length === 0}
			<p class="small muted">{t('requests.lists.discoverPreviewEmpty')}</p>
		{:else}
			<ul class="preview-list">
				{#each preview as item (item.tmdb_id)}
					<li class="preview-row">
						<span><b>{item.name}</b>{#if item.year} <span class="muted">({item.year})</span>{/if}</span>
						<span class="chip" class:ok={item.status === 'already'} class:fail={item.status === 'never_add'}>{statusLabel(item.status)}</span>
					</li>
				{/each}
			</ul>
		{/if}
	{/if}
</div>

<style>
	.discover-box { display: grid; gap: var(--s-3); padding: var(--s-3); border: 1px solid var(--line); border-radius: var(--r-2); background: var(--bg-soft, transparent); }
	.field-block { display: grid; gap: var(--s-2); }
	.grid2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: var(--s-2) var(--s-3); }
	.chip-row { display: flex; flex-wrap: wrap; gap: var(--s-1); }
	.chip.pick { cursor: pointer; background: transparent; border: 1px solid var(--line); }
	.chip.pick.active { background: var(--accent, currentColor); border-color: var(--accent, currentColor); color: var(--bg, #fff); }
	.preview-bar { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s-2); }
	.preview-list { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--s-1); }
	.preview-row { display: flex; justify-content: space-between; align-items: center; gap: var(--s-2); padding: var(--s-1) 0; border-bottom: 1px solid var(--line); }
	.self-end { align-self: end; }
</style>
