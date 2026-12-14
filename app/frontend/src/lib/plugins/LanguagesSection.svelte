<!-- The Languages tab of Add-ons: every language with its own Install or Remove. Any number
     of packs can be installed or removed at any time, and installed ones show in the language picker. -->
<script lang="ts">
	import { lang, t, type Locale } from '#lib/core/i18n/i18n.svelte.ts';
	import { listLanguages, installLanguage, removeLanguage, packs, type LanguageRow } from '#lib/core/i18n/language-packs.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { api, message } from '#lib/core/api.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import { SkSettings } from '#lib/ui/sk/index.ts';
	import { onMount, tick } from 'svelte';
	import AddOnHub from './AddOnHub.svelte';
	import { englishName, languageAction, matchLanguage, nameIn, ownName, sortLanguageRows } from './languages.ts';
	import { flagSvg } from './flags.ts';


	let rows = $state<LanguageRow[]>([]);
	let loaded = $state(false);
	let error = $state('');
	let removing = $state<Locale | null>(null);
	const owner = $derived(session.s.role === 'owner');
	type Key = 'name' | 'country' | 'downloads' | 'size';
	// Most popular first; a column heading sorts by that column, again to flip it.
	let sort = $state<{ key: Key; dir: 1 | -1 }>({ key: 'downloads', dir: -1 });
	// The top bar's Sort menu shows the same order: Most popular or Name, none for the other columns.
	const menuSort = {
		get value() {
			return sort.key === 'downloads' && sort.dir === -1 ? 'first' : sort.key === 'name' && sort.dir === 1 ? 'name' : '';
		},
		set value(v: string) {
			sort = v === 'name' ? { key: 'name', dir: 1 } : { key: 'downloads', dir: -1 };
		}
	};
	function sortOn(key: Key) {
		sort = sort.key === key ? { key, dir: sort.dir === 1 ? -1 : 1 } : { key, dir: key === 'downloads' || key === 'size' ? -1 : 1 };
	}
	const sizeOf = (r: LanguageRow) => (r.size ? t('plugins.languageSize', { n: Math.max(1, Math.round(r.size / 1024)) }) : '');
	const stateOf = (r: LanguageRow) => t(r.state === 'built_in' ? 'plugins.languageBuiltIn' : r.state === 'installed' ? 'plugins.languageInstalled' : r.state === 'failed' ? 'plugins.languageFailed' : 'plugins.stateNotInstalled');
	const items = $derived.by(() => {
		const by = new Intl.Collator(lang.value);
		const list = sortLanguageRows(rows).map((r) => ({ key: r.code, name: ownName(r.code), about: englishName(r.code), mark: r.code.split('-')[0].toUpperCase(), group: stateOf(r), fact: sizeOf(r), installed: r.state === 'built_in' || r.state === 'installed', lang: r.code, row: r, local: nameIn(r.code, lang.value), country: countryOf(r.code), region: regionOf(r.code) }));
		const val = (i: (typeof list)[number]) => (sort.key === 'downloads' ? (i.row.downloads ?? -1) : sort.key === 'size' ? (i.row.size ?? 0) : sort.key === 'country' ? i.country : i.local);
		return list.sort((a, b) => {
			const x = val(a), y = val(b);
			return (typeof x === 'string' ? by.compare(x, y as string) : x - (y as number)) * sort.dir || by.compare(a.local, b.local);
		});
	});
	// The region a flag's country is in, for the Region filter.
	const REGIONS: Record<string, string[]> = {
		americas: ['US', 'CA', 'BR', 'MX', 'AR', '419'],
		asia: ['CN', 'TW', 'HK', 'JP', 'KR', 'IN', 'BD', 'ID', 'MY', 'PH', 'VN', 'TH', 'PK', 'AF', 'NP', 'LK', 'MM', 'KH', 'UZ', 'KZ', 'AZ', 'GE', 'AM', 'MN'],
		middleEast: ['IL', 'IR', 'EG', 'SA', 'TR', 'IQ', 'AE'],
		africa: ['ET', 'TZ', 'ZA', 'KE', 'NG']
	};
	function regionOf(code: string) {
		const at = flagRegion(code);
		return Object.keys(REGIONS).find((k) => REGIONS[k].includes(at)) ?? 'europe';
	}
	const drops = $derived([
		{ id: 'status', label: t('downloads.fact.status'), seg: true, options: [{ id: 'installed', label: t('plugins.showInstalled') }, { id: 'not', label: t('plugins.stateNotInstalled') }] },
		{ id: 'region', label: t('plugins.languageRegion'), options: (['europe', 'americas', 'asia', 'middleEast', 'africa'] as const).map((id) => ({ id, label: t(`plugins.region.${id}`) })) }
	]);
	function dropFits(i: (typeof items)[number], p: Record<string, string>) {
		const st = p.status ?? 'all';
		return (st === 'all' || (st === 'installed') === i.installed) && (!p.region || p.region === 'all' || p.region === i.region);
	}
	// The flag's country code: the code's own region, else the one the language is most used in.
	function flagRegion(code: string) {
		try {
			return code.split('-')[1]?.length === 2 ? code.split('-')[1].toUpperCase() : (new Intl.Locale(code).maximize().region ?? '');
		} catch {
			return '';
		}
	}
	// The country the flag stands for, named in the language on screen.
	function countryOf(code: string) {
		const at = flagRegion(code);
		try {
			return at ? (new Intl.DisplayNames([lang.value, 'en'], { type: 'region' }).of(at) ?? '') : '';
		} catch {
			return '';
		}
	}
	// The row's button is swapped (Install <-> Remove) when its state changes; put focus back on the new one.
	// Busy buttons stay focusable (aria-disabled), so focus never falls to the page meanwhile.
	async function refocus(code: Locale) {
		await tick();
		languageAction(document, code)?.focus();
	}

	async function load() {
		try {
			rows = (await listLanguages()).languages;
			error = '';
		} catch (err) {
			error = message(err);
		}
		loaded = true;
	}
	async function add(code: Locale) {
		if (packs.busy === code || rows.find((r) => r.code === code)?.state === 'installing') return;
		if (!(await installLanguage(code))) toasts.push(t('accounts.language.failed'), 'fail');
		await load();
		await refocus(code);
	}
	async function drop(code: Locale) {
		if (removing === code) return;
		removing = code;
		try {
			await removeLanguage(code);
		} catch (err) {
			toasts.push(t('plugins.languageRemoveFailed'), 'fail', { body: message(err) });
		} finally {
			removing = null;
		}
		await load();
		await refocus(code);
	}
	// The owner's Refresh fetches the signed lists now, as on Plugins.
	async function refresh() {
		const before = JSON.stringify(rows);
		try {
			if (owner) await api.post('/plugins/refresh');
			await load();
			if (error) throw new Error(error);
			const changed = JSON.stringify(rows) !== before;
			toasts.push(t(changed ? 'plugins.listUpdated' : 'plugins.listSame'), changed ? 'ok' : 'info');
		} catch {
			toasts.push(t('plugins.refreshFailed'), 'fail');
		}
	}
	onMount(load);
</script>

{#snippet action(i: (typeof items)[number])}
	{@const r = i.row}
	{@const wait = packs.busy === r.code || r.state === 'installing'}
	{#if r.state === 'built_in'}<span class="get step"><Icon name="check" size={14} />{t('plugins.languageBuiltIn')}</span>
	{:else if r.state === 'installed'}{#if owner}<button type="button" class="get" aria-label={t('plugins.removeName', { name: i.name })} aria-disabled={removing === r.code} onclick={() => drop(r.code)} data-testid="language-remove">{#if removing === r.code}<span class="spin" aria-hidden="true"></span>{:else}<Icon name="x" size={14} />{/if}{t('plugins.remove')}</button>{/if}
	{:else}<button type="button" class="get" aria-label={r.state === 'failed' ? t('accounts.language.retry') : t('plugins.installName', { name: i.name })} aria-disabled={wait} onclick={() => add(r.code)} data-testid="language-install">{#if wait}<span class="spin" aria-hidden="true"></span>{:else}<Icon name={r.state === 'failed' ? 'refresh' : 'plus'} size={14} />{/if}{t(r.state === 'failed' ? 'accounts.language.retry' : 'plugins.install')}</button>{/if}
{/snippet}

{#snippet head(key: Key, label: string, c = '')}
	<span class={c} aria-sort={sort.key === key ? (sort.dir === 1 ? 'ascending' : 'descending') : undefined}><button type="button" class="sorter" class:on={sort.key === key} onclick={() => sortOn(key)}>{label}{#if sort.key === key}<span aria-hidden="true">{sort.dir === 1 ? ' ↑' : ' ↓'}</span>{/if}</button></span>
{/snippet}

{#snippet list(shown: typeof items, show: (i: (typeof items)[number]) => void)}
	<div class="langs" data-testid="languages-list">
		<div class="cols head">
			<span></span>{@render head('name', t('plugins.sortName'))}{@render head('country', t('plugins.languageCountry'), 'c')}{@render head('downloads', t('plugins.languageDownloadsHead'), 'n dl')}{@render head('size', t('downloads.fact.size'), 'c n')}<span></span>
		</div>
		<ul>
			{#each shown as i (i.key)}
				<li class="cols" data-testid="language-row" data-id={i.key}>
					<button type="button" class="open" aria-label={t('plugins.openDetails', { name: i.name })} onclick={() => show(i)}></button>
					<span class="lead"><span class="dot" class:on={i.installed} title={i.group}></span><svg class="flag" viewBox="0 0 30 20" aria-hidden="true">{@html flagSvg(i.key)}</svg></span>
					<span class="names"><span class="own">{i.local}</span>{#if i.name !== i.local}{' '}<bdi class="native" lang={i.lang}>({i.name})</bdi>{/if}</span>
					<span class="c local">{i.country}</span>
					<span class="n dl size">{i.row.downloads != null ? i.row.downloads.toLocaleString(lang.value) : '—'}</span>
					<span class="c n size">{i.fact}</span>
					<span class="st">{@render action(i)}</span>
				</li>
			{/each}
		</ul>
	</div>
{/snippet}

{#if !loaded}
	<SkSettings rows={2} />
{:else if !rows.length}
	<LoadError hasData={false} message={error} onretry={load} />
{:else}
	<AddOnHub
		{items}
		{action}
		{list}
		art={flagSvg}
		chips={[]}
		fits={() => true}
		{drops}
		{dropFits}
		presorted
		showMenu={false}
		bind:sortBy={menuSort.value}
		match={(i, term) => matchLanguage(i.key, term) || i.country.toLocaleLowerCase().includes(term.trim().toLocaleLowerCase())}
		firstSort={t('plugins.sortPopular')}
		groupLabel={t('downloads.fact.status')}
		factLabel={t('downloads.fact.size')}
		search={t('plugins.searchLanguages')}
		rowid="language-row"
		testid="languages"
		onrefresh={refresh}
	/>
{/if}

<style>
	.langs { display: grid; gap: 4px; padding: 4px; }
	ul { display: grid; gap: 3px; margin: 0; padding: 0; list-style: none; }
	.cols { display: grid; grid-template-columns: 46px minmax(0, 2fr) minmax(0, 1fr) minmax(64px, 0.6fr) minmax(56px, 0.5fr) 110px; align-items: center; gap: var(--s-3); padding: 0 12px 0 14px; }
	.head { margin-top: 4px; color: var(--text-muted); font: var(--t-footnote); }
	.sorter { padding: 0; border: 0; background: none; color: inherit; font: inherit; white-space: nowrap; cursor: pointer; }
	.sorter.on { color: var(--text); }
	.sorter:focus-visible { outline: 2px solid var(--focus, var(--accent)); outline-offset: 2px; border-radius: 4px; }
	.n { text-align: right; }
	li { position: relative; min-height: 50px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	li > .st { pointer-events: auto; display: inline-flex; justify-content: flex-end; }
	.lead { display: inline-flex; align-items: center; gap: 6px; }
	.dot { width: 8px; height: 8px; flex: none; border-radius: 50%; background: var(--line-strong); }
	.dot.on { background: var(--ok); }
	.flag { width: 32px; height: 22px; flex: none; border-radius: 4px; box-shadow: 0 0 0 1px var(--line-strong); }
	.names { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.native { color: var(--text-muted); font-size: 13px; }
	.local, .size { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font-size: 13px; }
	.size { font-variant-numeric: tabular-nums; }
	li:hover, li:has(.open:focus-visible) { background: var(--surface-2); }
	li:has(.open:focus-visible) { outline: 2px solid var(--focus, var(--accent)); outline-offset: 2px; }
	.open { position: absolute; inset: 0; border: 0; border-radius: inherit; background: none; cursor: pointer; outline: none; }
	li > :not(.open) { position: relative; pointer-events: none; }
	.own { font: var(--t-headline); font-size: 15px; overflow: hidden; text-overflow: ellipsis; }
	@container (max-width: 560px) { .cols { grid-template-columns: 46px minmax(0, 1fr) 52px auto; gap: var(--s-2); padding: 0 8px 0 10px; } .c { display: none; } }
</style>
