<!-- The Languages and Indexers tabs, built like Plugins and Themes: the top bar's search, refresh and filter menu (view, sort, show), chips, and every item as a row, card or large card that opens its own window. -->
<script lang="ts" generics="T extends HubItem">
	import { onMount, tick, type Snippet } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { barLead, barTools, pluginScope } from '#lib/core/search-field.svelte.ts';
	import { DlFind } from '#lib/downloads/index.ts';
	import Chip from '#lib/ui/Chip.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Menu, { type MenuItem } from '#lib/ui/Menu.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { arrowKeys } from './actions.ts';
	import type { HubItem } from './hub-items.ts';
	import LargeCard from './LargeCard.svelte';
	import ListRow from './ListRow.svelte';
	import ScrollRow from './ScrollRow.svelte';
	import TileCard from './TileCard.svelte';
	import { readPluginsLook, savePluginsLook, type PluginsLook } from './view.ts';

	let {
		items,
		chips,
		fits,
		match,
		firstSort,
		groupLabel,
		factLabel,
		search,
		rowid,
		testid,
		onrefresh,
		add,
		action,
		art,
		list,
		sortBy = $bindable('first'),
		presorted = false,
		showMenu = true,
		drops,
		dropFits
	}: {
		/** Labelled dropdowns shown instead of the chips; each starts at 'all'. `seg` draws it as a row of buttons. */
		drops?: { id: string; label: string; seg?: boolean; options: { id: string; label: string }[] }[];
		dropFits?: (item: T, picked: Record<string, string>) => boolean;
		/** The Sort menu's pick: 'first', 'name', or anything else when the page sorts some other way. */
		sortBy?: string;
		/** The items already come in the order to show; the hub never reorders them. */
		presorted?: boolean;
		/** Whether the filter menu has its Show (All / Installed) part. */
		showMenu?: boolean;
		/** Picture for the icon square instead of the letters (inner SVG, viewBox 0 0 30 20). */
		art?: (key: string) => string;
		/** The page's own list view. */
		list?: Snippet<[T[], (i: T) => void, string]>;
		/** In their first order; Sort by Name reorders them. */
		items: T[];
		chips: { id: string; label: string }[];
		fits: (item: T, chip: string) => boolean;
		match: (item: T, term: string) => boolean;
		/** What the first order is called in the Sort menu. */
		firstSort: string;
		groupLabel: string;
		factLabel: string;
		search: string;
		rowid: string;
		testid: string;
		onrefresh: () => Promise<void>;
		/** The + button, when there is something to add by hand. */
		add?: { label: string; href: string };
		/** The main button of one item; big in its window. */
		action: Snippet<[T]>;
	} = $props();

	let view = $state<PluginsLook>(readPluginsLook());
	let showOnly = $state<'all' | 'installed'>('all');
	let chip = $state('all');
	let picked = $state<Record<string, string>>({});
	let vw = $state(1200);
	let width = $state(1200);
	const phone = $derived(width < 640);
	let refreshing = $state(false);
	let open = $state(false);
	let openKey = $state('');
	const sel = $derived(items.find((i) => i.key === openKey));
	const shown = $derived.by(() => {
		const out = items.filter((i) => (chip === 'all' || fits(i, chip)) && (!dropFits || dropFits(i, picked)) && (showOnly === 'all' || i.installed) && match(i, pluginScope.term.trim()));
		return sortBy === 'name' && !presorted ? out.sort((a, b) => a.name.localeCompare(b.name)) : out;
	});

	function setView(v: PluginsLook) {
		view = v;
		savePluginsLook(v);
	}
	const filterItems = $derived<MenuItem[]>([
		{ kind: 'heading', label: t('plugins.viewLabel') },
		{ label: t('plugins.viewList'), checked: view === 'list', onselect: () => setView('list') },
		{ label: t('plugins.viewCards'), checked: view === 'cards', onselect: () => setView('cards') },
		{ label: t('plugins.viewLarge'), checked: view === 'large', onselect: () => setView('large') },
		{ kind: 'separator' },
		{ kind: 'heading', label: t('plugins.sortBy') },
		{ label: firstSort, checked: sortBy === 'first', onselect: () => (sortBy = 'first') },
		{ label: t('plugins.sortName'), checked: sortBy === 'name', onselect: () => (sortBy = 'name') },
		...(showMenu
			? ([
					{ kind: 'separator' },
					{ kind: 'heading', label: t('plugins.show') },
					{ label: t('plugins.showAll'), checked: showOnly === 'all', onselect: () => (showOnly = 'all') },
					{ label: t('plugins.showInstalled'), checked: showOnly === 'installed', onselect: () => (showOnly = 'installed') }
				] satisfies MenuItem[])
			: [])
	]);

	async function refresh() {
		if (refreshing) return;
		refreshing = true;
		try {
			await onrefresh();
		} finally {
			refreshing = false;
		}
	}
	function show(i: T) {
		openKey = i.key;
		open = true;
	}
	async function closed() {
		await tick();
		document.querySelector<HTMLElement>(`[data-testid="${rowid}"][data-id="${CSS.escape(openKey)}"] .open`)?.focus();
	}

	onMount(() => {
		pluginScope.on = true;
		pluginScope.term = '';
		return () => {
			barTools.snippet = null;
			barLead.snippet = null;
			pluginScope.on = false;
			pluginScope.term = '';
			pluginScope.placeholder = '';
		};
	});
	$effect(() => {
		pluginScope.placeholder = search;
	});
	$effect(() => {
		barTools.snippet = vw >= 768 ? tools : null;
		barLead.snippet = vw >= 768 && add ? addBtn : null;
	});
</script>

<svelte:window bind:innerWidth={vw} />

{#snippet addBtn()}
	{#if add}<span class="cap" data-testid="{testid}-add"><IconButton icon="plus" label={add.label} href={add.href} /></span>{/if}
{/snippet}

{#snippet tools()}
	<span class="cap" data-testid="{testid}-refresh"><IconButton icon="refresh" label={t('plugins.refreshList')} class="hrefresh" disabled={refreshing} aria-busy={refreshing || undefined} onclick={refresh} /></span>
	<span class="cap" data-testid="{testid}-filter"><Menu label={t('plugins.filter')} variant="icon" icon="sliders" items={filterItems} width={220} align="end" /></span>
{/snippet}

{#snippet mark(i: T, size: number)}<span class="pic" aria-hidden="true" style:--pic="{size}px">{#if art}<svg class="art" viewBox="0 0 30 20">{@html art(i.key)}</svg>{:else}{i.mark}{/if}</span>{/snippet}
{#snippet own(i: T)}<span lang={i.lang}>{i.name}</span>{/snippet}

<div class="settings-content hub" bind:clientWidth={width} data-testid={testid}>
	<div class="ptools" class:phone role="toolbar" aria-label={t('plugins.filter')}>
		<DlFind bind:term={pluginScope.term} shown={shown.length} total={items.length} searchKey="" placeholder={search} testid="{testid}-find" />
		{#if vw < 768}{@render addBtn()}{@render tools()}{/if}
	</div>
	{#if drops}
		<div class="drops" data-testid="{testid}-drops">
			{#each drops as d (d.id)}
				{@const now = picked[d.id] ?? 'all'}
				{#if d.seg}
					<span class="drop seg-drop"><span class="dlabel" aria-hidden="true">{d.label}</span><span class="seg" role="group" aria-label={d.label}>{#each [{ id: 'all', label: t('plugins.tabAll') }, ...d.options] as o (o.id)}<button type="button" class:on={now === o.id} aria-pressed={now === o.id} onclick={() => (picked = { ...picked, [d.id]: o.id })}>{o.label}</button>{/each}</span></span>
				{:else}
				<span class="drop"><span class="dlabel" aria-hidden="true">{d.label}</span><Menu label={d.label} variant="button" align="start" width={200} text={[{ id: 'all', label: t('plugins.tabAll') }, ...d.options].find((o) => o.id === now)?.label} items={[{ id: 'all', label: t('plugins.tabAll') }, ...d.options].map((o) => ({ label: o.label, checked: now === o.id, onselect: () => (picked = { ...picked, [d.id]: o.id }) }))} /></span>
				{/if}
			{/each}
		</div>
	{:else if chips.length}
		<ScrollRow class="tabs" label={t('plugins.filter')} testid="{testid}-tabs">
			<Chip label={t('plugins.tabAll')} selected={chip === 'all'} onclick={() => (chip = 'all')} />
			{#each chips as c (c.id)}<Chip label={c.label} selected={chip === c.id} onclick={() => (chip = c.id)} />{/each}
		</ScrollRow>
	{/if}
	<div class="plist">
		{#if !shown.length}
			<EmptyState icon="search" title={t('discover.catalog.nothingMatches')} action={{ label: t('plugins.resetFilters'), onclick: () => ((pluginScope.term = ''), (chip = 'all'), (picked = {}), (showOnly = 'all')) }} />
		{:else if view === 'list' && list}
			{@render list(shown, show, sortBy)}
		{:else if view === 'list'}
			<ul class="lrows" data-testid="{testid}-list" use:arrowKeys>
				<li class="lhead xs muted" aria-hidden="true"><span></span><span>{t('plugins.sortName')}</span><span></span><span>{groupLabel}</span><span>{factLabel}</span><span></span></li>
				{#each shown as i (i.key)}
					<ListRow label={t('plugins.openDetails', { name: i.name })} onopen={() => show(i)} picked={open && openKey === i.key} testid={rowid} id={i.key}>
						{#snippet icon()}{@render mark(i, 32)}{/snippet}
						{#snippet name()}{@render own(i)}{/snippet}
						{#snippet about()}{i.about}{/snippet}
						{#snippet by()}{i.group}{/snippet}
						{#snippet ver()}{i.fact}{/snippet}
						{#snippet actions()}{@render action(i)}{/snippet}
					</ListRow>
				{/each}
			</ul>
		{:else}
			<ul class="tiles" class:large={view === 'large'} data-testid="{testid}-grid" use:arrowKeys>
				{#each shown as i (i.key)}
					{#if view === 'large'}
						<LargeCard label={t('plugins.openDetails', { name: i.name })} onopen={() => show(i)} picked={open && openKey === i.key} testid={rowid} id={i.key}>
							{#snippet media()}<span class="big" aria-hidden="true">{#if art}<svg class="art" viewBox="0 0 30 20">{@html art(i.key)}</svg>{:else}{i.mark}{/if}</span>{/snippet}
							{#snippet name()}{@render own(i)}{/snippet}
							{#snippet about()}{i.about}{/snippet}
							{#snippet by()}{i.group}{/snippet}
							{#snippet chips()}{#if i.fact}<span class="chips"><span class="chip">{i.fact}</span></span>{/if}{/snippet}
							{#snippet actions()}{@render action(i)}{/snippet}
						</LargeCard>
					{:else}
						<TileCard label={t('plugins.openDetails', { name: i.name })} onopen={() => show(i)} picked={open && openKey === i.key} testid={rowid} id={i.key}>
							{#snippet icon()}{@render mark(i, 64)}{/snippet}
							{#snippet name()}{@render own(i)}{/snippet}
							{#snippet about()}{i.about}{/snippet}
							{#snippet by()}{i.group}{/snippet}
							{#snippet chips()}{#if i.fact}<span class="chips"><span class="chip">{i.fact}</span></span>{/if}{/snippet}
							{#snippet actions()}{@render action(i)}{/snippet}
						</TileCard>
					{/if}
				{/each}
			</ul>
		{/if}
	</div>
</div>

<Sheet bind:open size="sm" title={sel?.name ?? ''} hideTitle onclose={closed}>
	{#if sel}
		<div class="win" data-testid="{testid}-detail" data-id={sel.key}>
			{@render mark(sel, 64)}
			<div class="who"><h2 dir="auto">{@render own(sel)}</h2><p class="small muted">{sel.about}</p></div>
			<dl>
				{#if sel.group}<div><dt>{groupLabel}</dt><dd>{sel.group}</dd></div>{/if}
				{#if sel.fact}<div><dt>{factLabel}</dt><dd>{sel.fact}</dd></div>{/if}
			</dl>
			<div class="wact">{@render action(sel)}</div>
		</div>
	{/if}
</Sheet>

<style>
	/* The same sizes as Plugins and Themes (routes/add-ons/+page.svelte, ThemeHub.svelte). */
	.hub { container-type: inline-size; }
	.ptools { position: relative; z-index: 2; grid-column: 1 / -1; display: flex; flex-wrap: nowrap; align-items: center; gap: 8px; }
	.ptools :global(.dlfind) { flex: 1 1 260px; min-width: 0; }
	/* On a phone the search and its buttons share one row. */
	.ptools.phone { gap: 6px; }
	.ptools.phone :global(.dlfind) { flex: 1 1 0; min-width: 0; }
	.ptools.phone .cap { height: 52px; padding: 3px; }
	.ptools.phone .cap :global(.ui-ibtn), .ptools.phone .cap :global(.trigger) { width: 38px; }
	.ptools.phone :global(.kb), .ptools.phone :global(.note) { display: none; }
	@media (min-width: 768px) { .ptools { display: none; } }
	.cap { display: flex; flex: none; align-items: center; height: 52px; box-sizing: border-box; padding: 3px; border: 1px solid var(--line); border-radius: calc(14px * var(--radius-scale, 1)); background: color-mix(in srgb, var(--surface-1) 72%, transparent); box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.06), 0 6px 20px -10px rgb(0 0 0 / 0.35); }
	.cap :global(.ui-ibtn), .cap :global(.trigger) { width: 44px; height: 44px; border-radius: var(--r-btn); }
	:global(:is(.btools, .blead)) .cap { height: 44px; padding: 0; border: 1px solid transparent; border-radius: var(--r-pill); background: color-mix(in srgb, var(--surface-2) 70%, transparent); -webkit-backdrop-filter: saturate(180%) blur(20px); backdrop-filter: saturate(180%) blur(20px); box-shadow: 0 8px 24px rgb(0 0 0 / 0.18), 0 0 0 0.5px color-mix(in srgb, var(--text) 14%, transparent); }
	:global(:is(.btools, .blead)) .cap :global(.ui-ibtn), :global(:is(.btools, .blead)) .cap :global(.trigger) { border-radius: var(--r-pill); }
	:global(.ui-srow.tabs) { grid-column: 1 / -1; margin-block: calc(var(--s-1) * -1); }
	.drops { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: var(--s-2) var(--s-3); }
	.drop { display: grid; gap: 4px; min-width: 0; }
	.dlabel { color: var(--text-muted); font: 600 11px/1.2 var(--font-ui); letter-spacing: 0.06em; text-transform: uppercase; }
	.seg { display: inline-flex; height: 36px; padding: 2px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	.seg button { padding: 0 10px; border: 0; border-radius: calc(var(--r-btn) - 2px); background: none; color: var(--text-muted); font: inherit; font-size: 13px; white-space: nowrap; cursor: pointer; }
	.seg button.on { background: var(--surface-3, var(--surface-2)); color: var(--text); }
	.seg button:focus-visible { outline: 2px solid var(--focus, var(--accent)); outline-offset: 1px; }
	@container (max-width: 480px) { .drops .seg-drop { grid-column: 1 / -1; } .seg { display: flex; } .seg button { flex: 1 1 0; } }
	@container (max-width: 480px) { .drops { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--s-2); } .drop :global(.trigger) { width: 100%; justify-content: space-between; } }
	.plist { grid-column: 1 / -1; container-type: inline-size; }
	.tiles { list-style: none; margin: 0 -8px; padding: 12px 8px 16px; display: grid; gap: var(--s-3); grid-template-columns: repeat(auto-fill, minmax(min(270px, 100%), 1fr)); align-items: stretch; }
	.tiles.large { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--s-4); }
	@container (max-width: 640px) { .tiles.large { grid-template-columns: minmax(0, 1fr); } }
	.lrows { list-style: none; margin: 0; padding: 4px; display: grid; gap: 6px; }
	.lhead { display: grid; gap: var(--s-3); padding: 0 14px; grid-template-columns: 32px minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr) minmax(150px, 1fr) 96px; }
	@container (max-width: 560px) { .lhead { display: none; } }
	.pic { flex: none; display: grid; place-items: center; width: var(--pic); height: var(--pic); border-radius: calc(var(--pic) * 0.23); background: var(--surface-2); color: var(--text-muted); font-size: calc(var(--pic) * 0.34); font-weight: 600; letter-spacing: normal; }
	.art { width: 72%; aspect-ratio: 3 / 2; border-radius: 3px; }
	.big .art { width: 96px; border-radius: 8px; }
	.big { font-size: clamp(40px, 12cqi, 72px); font-weight: 650; color: var(--text); letter-spacing: normal; }
	.chips { display: flex; gap: 4px; min-width: 0; overflow: hidden; }
	.chips .chip { flex: none; padding: 0 8px; border-radius: var(--r-pill); background: var(--surface-2); color: var(--text-muted); white-space: nowrap; }
	.chips .chip::before { display: none; }
	/* The main button, as on Plugins and Themes; the pages' buttons carry these classes. */
	.hub :global(.get), .win :global(.get) { display: inline-flex; align-items: center; justify-content: center; gap: 5px; height: 32px; padding: 0 14px; border: 0; border-radius: var(--r-pill); background: var(--surface-1); color: var(--text); box-shadow: 0 0 0 1px var(--line-strong); font: inherit; font-size: 13px; font-weight: 600; text-decoration: none; white-space: nowrap; cursor: pointer; }
	.win :global(.get) { height: 44px; padding: 0 var(--s-5, 20px); }
	.hub :global(.get:hover), .win :global(.get:hover) { filter: brightness(1.08); }
	.hub :global(.get:focus-visible), .win :global(.get:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
	.hub :global(.get[aria-disabled='true']), .win :global(.get[aria-disabled='true']) { opacity: 0.6; cursor: default; }
	.hub :global(.get.step), .win :global(.get.step) { background: transparent; color: var(--ok-text, var(--text)); box-shadow: inset 0 0 0 1px var(--line); }
	@media (max-width: 767px), (pointer: coarse) { .hub :global(.get) { height: 44px; } }
	.hub :global(.spin), .win :global(.spin) { width: 12px; height: 12px; border-radius: 50%; border: 2px solid currentColor; border-right-color: transparent; animation: hspin 0.8s linear infinite; }
	:global(.hrefresh[aria-busy='true'] svg) { animation: hspin 0.9s linear infinite; }
	@keyframes hspin { to { transform: rotate(1turn); } }
	@media (prefers-reduced-motion: reduce) { .hub :global(.spin), .win :global(.spin), :global(.hrefresh[aria-busy='true'] svg) { animation: none; } }
	.win { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--s-4); align-items: center; }
	.who h2 { margin: 0; font-size: 22px; font-weight: 650; letter-spacing: normal; overflow-wrap: anywhere; }
	.who p { margin: 4px 0 0; }
	dl { grid-column: 1 / -1; display: grid; gap: 8px; margin: 0; }
	dl div { display: flex; justify-content: space-between; gap: var(--s-4); }
	dt { color: var(--text-muted); }
	dd { margin: 0; text-align: right; }
	.wact { grid-column: 1 / -1; display: flex; justify-content: flex-end; }
</style>
