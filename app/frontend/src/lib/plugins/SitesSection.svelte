<script lang="ts">
	// Every built-in site, the added ones marked: one press adds a site, and one that asks for an account opens the add form with it filled in.
	import { onMount, tick } from 'svelte';
	import AddOnHub from './AddOnHub.svelte';
	import { flagSvg } from './flags.ts';
	import Icon from '../ui/Icon.svelte';
	import LoadError from '../ui/LoadError.svelte';
	import { SkSettings } from '../ui/sk/index.ts';
	import { api } from '../core/api.ts';
	import { t } from '../core/i18n/i18n.svelte.ts';
	import { to } from '../core/paths.ts';
	import { plainMessage } from '../core/settings.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { addSite, allSites, siteFacts, siteFits, siteTaken, type SiteFilter, type SourceView } from '../sources/index.ts';

	// null until the Sources are read, so an added site never shows Add first.
	let have = $state<SourceView[] | null>(null);
	let error = $state('');
	let adding = $state('');
	const sites = allSites();
	// The languages each site's releases are in, as on the website; flags use the app's own set.
	const spoken: Record<string, string[]> = { acgrip: ['zh', 'ja'], mikan: ['zh', 'ja'], bangumimoe: ['zh', 'ja'], tokyotoshokan: ['ja', 'en'], nyaa: ['en', 'ja'], subsplease: ['en', 'ja'], torrent9: ['fr'], bigfangroup: ['ru'], unit3d: [] };
	const flagOf = (c: string) => flagSvg(c === 'zh' ? 'zh-cn' : c);
	const kinds = $derived([
		{ id: 'movie', icon: 'film', label: t('settings.sources.movies') },
		{ id: 'tv', icon: 'tv', label: t('settings.sources.tvShows') },
		{ id: 'music', icon: 'music', label: t('settings.sources.music') },
		{ id: 'book', icon: 'book', label: t('sources.sites.books') },
		{ id: 'game', icon: 'gamepad', label: t('sources.sites.games') }
	] as const);
	const items = $derived(
		sites.map((s) => {
			const mine = have ? siteTaken(s, have) : undefined;
			return { key: s.id, name: s.name, about: siteFacts(s), mark: s.name.replace(/[^\p{L}\p{N}]/gu, '').slice(0, 2).toUpperCase(), group: t(mine ? 'migrate.added' : 'sources.suggest.notAdded'), fact: host(s.url), installed: !!mine, site: s, mine };
		})
	);
	const langName = (c: string) => { try { return new Intl.DisplayNames([document.documentElement.lang || 'en'], { type: 'language' }).of(c) ?? c.toUpperCase(); } catch { return c.toUpperCase(); } };
	const langsOf = (id: string) => spoken[id] ?? ['en'];
	// Category, Language and Access as on the indexers website; Books and Games only when a site has them.
	const drops = $derived([
		{ id: 'cat', label: t('sources.sites.category'), options: [
			{ id: 'movie', label: t('settings.sources.movies') },
			{ id: 'tv', label: t('settings.sources.tvShows') },
			{ id: 'music', label: t('settings.sources.music') },
			{ id: 'anime', label: t('sources.suggest.anime') },
			...(['book', 'game'] as const).filter((k) => sites.some((s) => (s.kinds as readonly string[]).includes(k))).map((k) => ({ id: k, label: t(k === 'book' ? 'sources.sites.books' : 'sources.sites.games') }))
		] },
		{ id: 'lang', label: t('sources.sites.language'), options: [...new Set(sites.flatMap((s) => langsOf(s.id)))].map((c) => ({ id: c, label: langName(c) })).sort((a, b) => a.label.localeCompare(b.label)) },
		{ id: 'access', label: t('sources.sites.access'), options: [{ id: 'open', label: t('sources.sites.open') }, { id: 'private', label: t('sources.sites.private') }] }
	]);
	function dropFits(i: (typeof items)[number], p: Record<string, string>) {
		const cat = p.cat ?? 'all', lang = p.lang ?? 'all', access = p.access ?? 'all';
		if (cat !== 'all' && !(cat === 'book' || cat === 'game' ? (i.site.kinds as readonly string[]).includes(cat) : siteFits(i.site, cat as SiteFilter))) return false;
		if (lang !== 'all' && !langsOf(i.key).includes(lang)) return false;
		return access === 'all' || (access === 'private') === !!i.site.key;
	}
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

{#snippet list(shown: typeof items, show: (i: (typeof items)[number]) => void)}
	<div class="sites" data-testid="indexers-list">
		<div class="cols head" aria-hidden="true"><span></span><span>{t('plugins.sortName')}</span><span class="c">{t('sources.sites.category')}</span><span class="c">{t('sources.sites.languages')}</span><span class="c">{t('sources.sites.access')}</span><span class="c addr">{t('settings.sources.address')}</span><span></span></div>
		<ul>
			{#each shown as i (i.key)}
				<li class="cols" data-testid="site-row" data-id={i.key}>
					<button type="button" class="open" aria-label={t('plugins.openDetails', { name: i.name })} onclick={() => show(i)}></button>
					<span class="pic" aria-hidden="true">{i.mark}</span>
					<span class="own">{i.name}</span>
					<span class="c kinds">{#each kinds as k (k.id)}{@const on = (i.site.kinds as readonly string[]).includes(k.id)}<span class:off={!on} aria-hidden="true" title={k.label}><Icon name={k.icon} size={16} /></span>{#if on}<span class="sr">{k.label}</span>{/if}{/each}</span>
					<span class="c langs">{#each langsOf(i.key) as c (c)}<span class="lg"><svg viewBox="0 0 30 20" aria-hidden="true">{@html flagOf(c)}</svg>{c.toUpperCase()}</span>{/each}</span>
					<span class="c muted"><Icon name={i.site.key ? 'key' : 'globe'} size={14} />{t(i.site.key ? 'sources.sites.private' : 'sources.sites.open')}</span>
					<span class="c muted addr">{i.fact}</span>
					<span class="st">{@render action(i)}</span>
				</li>
			{/each}
		</ul>
	</div>
{/snippet}

{#if have}
	<AddOnHub
		{items}
		{action}
		{list}
		chips={[]}
		fits={() => true}
		{drops}
		{dropFits}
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

<style>
	.sites { display: grid; gap: 4px; padding: 4px; }
	ul { display: grid; gap: 4px; margin: 0; padding: 0; list-style: none; }
	.cols { display: grid; grid-template-columns: 32px minmax(0, 1.6fr) 150px minmax(150px, 1fr) minmax(0, 1fr) minmax(0, 1fr) 96px; align-items: center; gap: var(--s-3); padding: 0 12px 0 14px; }
	.head { color: var(--text-muted); font: var(--t-footnote); }
	li { position: relative; min-height: 50px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	li:hover { background: var(--surface-2); }
	li:has(.open:focus-visible) { outline: 2px solid var(--focus, var(--accent)); outline-offset: 2px; }
	.open { position: absolute; inset: 0; border: 0; border-radius: inherit; background: none; cursor: pointer; outline: none; }
	li > :not(.open) { position: relative; pointer-events: none; }
	li > .st { pointer-events: auto; display: inline-flex; justify-content: flex-end; }
	.pic { display: grid; place-items: center; width: 32px; height: 32px; border-radius: 7px; background: var(--surface-2); color: var(--text-muted); font-size: 11px; font-weight: 600; }
	.own { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: var(--t-headline); font-size: 15px; }
	.kinds { display: flex; gap: 8px; }
	.kinds .off { opacity: 0.2; }
	.langs { display: flex; gap: 6px; }
	.lg { display: inline-flex; align-items: center; gap: 4px; padding: 1px 6px; border: 1px solid var(--line-strong); border-radius: 6px; font-size: 11px; font-weight: 600; }
	.lg svg { width: 18px; height: 12px; border-radius: 2px; }
	.muted { display: flex; align-items: center; gap: 6px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; color: var(--text-muted); font-size: 13px; }
	.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
	@container (max-width: 800px) { .cols { grid-template-columns: 32px minmax(0, 1fr) 150px 96px; } .c:not(.kinds), .addr { display: none; } }
	@container (max-width: 480px) { .cols { grid-template-columns: 32px minmax(0, 1fr) auto; } .kinds, .head { display: none; } }
</style>
