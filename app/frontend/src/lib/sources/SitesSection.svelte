<script lang="ts">
	// Every built-in site, the added ones marked: one press adds a site, and one that asks for an account opens the add form with it filled in.
	import { onMount, tick } from 'svelte';
	import { AddOnHub } from '../plugins/index.ts';
	import Icon from '../ui/Icon.svelte';
	import LoadError from '../ui/LoadError.svelte';
	import { SkSettings } from '../ui/sk/index.ts';
	import { api } from '../core/api.ts';
	import { t } from '../core/i18n/i18n.svelte.ts';
	import { to } from '../core/paths.ts';
	import { plainMessage } from '../core/settings.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { addSite, siteFacts } from './add-site.ts';
	import { allSites, siteFits, siteTaken, type SiteFilter } from './api.ts';
	import type { SourceView } from './types.ts';

	// null until the Sources are read, so an added site never shows Add first.
	let have = $state<SourceView[] | null>(null);
	let error = $state('');
	let adding = $state('');
	const sites = allSites();
	const items = $derived(
		sites.map((s) => {
			const mine = have ? siteTaken(s, have) : undefined;
			return { key: s.id, name: s.name, about: siteFacts(s), mark: s.name.replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase(), group: t(mine ? 'migrate.added' : 'sources.suggest.notAdded'), fact: host(s.url), installed: !!mine, site: s, mine };
		})
	);
	const filters = $derived<{ id: SiteFilter; label: string }[]>([
		{ id: 'movie', label: t('settings.sources.movies') },
		{ id: 'tv', label: t('settings.sources.tvShows') },
		{ id: 'music', label: t('settings.sources.music') },
		{ id: 'anime', label: t('sources.suggest.anime') }
	]);
	function host(url: string) {
		return url ? new URL(url).hostname.replace(/^www\d*\./, '') : '';
	}
	async function refresh() {
		const before = JSON.stringify(have);
		await load();
		if (error) return void toasts.push(error, 'fail');
		const changed = JSON.stringify(have) !== before;
		toasts.push(t(changed ? 'plugins.listUpdated' : 'plugins.listSame'), changed ? 'ok' : 'info');
	}

	async function load() {
		try {
			have = (await api.get<{ sources: SourceView[] }>('/sources')).sources;
			error = '';
		} catch (err) {
			error = plainMessage(err);
		}
	}
	onMount(load);

	async function add(id: string) {
		if (adding) return;
		adding = id;
		const saved = await addSite(id);
		if (saved) have = [...(have ?? []), saved];
		adding = '';
		// The pressed button is replaced; focus stays on the same site.
		await tick();
		document.querySelector<HTMLElement>(`[data-testid="site-row"][data-id="${id}"] .st :is(a, button)`)?.focus();
	}
</script>

{#snippet action(i: (typeof items)[number])}
	{#if i.mine}<a class="get step" href={to(`/settings/sources/${i.mine.id}`)} aria-label="{i.name}: {t('migrate.added')}"><Icon name="check" size={14} />{t('migrate.added')}</a>
	{:else if i.site.key}<a class="get" href={to(`/settings/sources?add=${i.key}`)} aria-label="{t('plugins.add')} {i.name}"><Icon name="plus" size={14} />{t('plugins.add')}</a>
	{:else}<button type="button" class="get" aria-disabled={!!adding} onclick={() => add(i.key)} aria-label="{t('plugins.add')} {i.name}">{#if adding === i.key}<span class="spin" aria-hidden="true"></span>{:else}<Icon name="plus" size={14} />{/if}{t('plugins.add')}</button>{/if}
{/snippet}

{#if have}
	<AddOnHub
		{items}
		{action}
		chips={filters}
		fits={(i, f) => siteFits(i.site, f as SiteFilter)}
		match={(i, term) => `${i.name} ${i.site.url}`.toLowerCase().includes(term.toLowerCase())}
		firstSort={t('sources.suggest.title')}
		groupLabel={t('downloads.fact.status')}
		factLabel={t('settings.sources.address')}
		search={t('plugins.searchIndexers')}
		rowid="site-row"
		testid="indexers"
		onrefresh={refresh}
		add={{ label: t('settings.sources.add'), href: to('/settings/sources?add=own') }}
	/>
{:else if error}
	<LoadError hasData={false} message={error} onretry={load} />
{:else}
	<SkSettings rows={2} />
{/if}
