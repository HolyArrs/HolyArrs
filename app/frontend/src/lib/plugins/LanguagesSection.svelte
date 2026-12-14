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
	import { topLanguages } from '#lib/accounts/index.ts';
	import AddOnHub from './AddOnHub.svelte';
	import { englishName, languageAction, matchLanguage, nameIn, ownName, sortLanguageRows } from './languages.ts';
	import { flagSvg } from './flags.ts';


	let rows = $state<LanguageRow[]>([]);
	let loaded = $state(false);
	let error = $state('');
	let removing = $state<Locale | null>(null);
	const owner = $derived(session.s.role === 'owner');
	// The order is set when the page opens, so a card doesn't jump away from the button just pressed.
	let order = $state<Locale[]>([]);
	// How many of them were installed then (they come first in the order).
	let placed = $state(0);
	const byCode = $derived(new Map(rows.map((r) => [r.code, r])));
	const sizeOf = (r: LanguageRow) => (r.size ? t('plugins.languageSize', { n: Math.max(1, Math.round(r.size / 1024)) }) : '');
	const stateOf = (r: LanguageRow) => t(r.state === 'built_in' ? 'plugins.languageBuiltIn' : r.state === 'installed' ? 'plugins.languageInstalled' : r.state === 'failed' ? 'plugins.languageFailed' : 'plugins.stateNotInstalled');
	const items = $derived(
		order
			.map((c) => byCode.get(c))
			.filter((r): r is LanguageRow => !!r)
			.map((r) => ({ key: r.code, name: ownName(r.code), about: englishName(r.code), mark: r.code.split('-')[0].toUpperCase(), group: stateOf(r), fact: sizeOf(r), installed: r.state === 'built_in' || r.state === 'installed', lang: r.code, row: r }))
	);
	// Installed first, then what can be added; each A to Z by the name in the language on screen.
	function groups(list: typeof items, sort: 'first' | 'name') {
		const by = new Intl.Collator(lang.value);
		const named = list.map((i) => ({ ...i, local: nameIn(i.key, lang.value) }))
			.sort((a, b) => (sort === 'first' ? (b.row.downloads ?? 0) - (a.row.downloads ?? 0) || common(a.row.code) - common(b.row.code) : 0) || by.compare(a.local, b.local));
		const have = new Set(order.slice(0, placed));
		const top = named.filter((i) => have.has(i.row.code));
		return [
			{ id: 'installed', title: t('plugins.languagesInstalled', { n: top.length }), rows: top },
			{ id: 'available', title: t(sort === 'name' ? 'plugins.languagesAvailable' : 'plugins.languagesAvailableUsed'), rows: named.filter((i) => !have.has(i.row.code)) }
		].filter((g) => g.rows.length);
	}
	// Where a language sits in the widely used ones; the others come after them.
	const common = (c: Locale) => (topLanguages.indexOf(c) + 1 || topLanguages.length + 1);
	const usedBy = (r: LanguageRow) => (r.users ? t('plugins.languageUsedBy', { n: r.users }) : r.code === lang.value ? t('plugins.languageUsedByYou') : t('plugins.languageNotUsed'));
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
		if (!order.length) {
			// Installed first, then the most used, then the rest.
			const has = (r: LanguageRow) => r.state === 'built_in' || r.state === 'installed';
			const rank = (r: LanguageRow) => (has(r) ? 0 : topLanguages.includes(r.code) ? 1 : 2);
			order = sortLanguageRows(rows).sort((a, b) => rank(a) - rank(b)).map((r) => r.code);
			placed = rows.filter(has).length;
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

{#snippet list(shown: typeof items, show: (i: (typeof items)[number]) => void, sort: 'first' | 'name')}
	<div class="langs" data-testid="languages-list">
		<div class="cols head" aria-hidden="true"><span></span><span>{t('plugins.sortName')}</span><span class="c">{t('plugins.languageEnglishName')}</span><span class="c">{t('plugins.languageUsers')}</span><span class="c">{t('downloads.fact.size')}</span><span></span></div>
		{#each groups(shown, sort) as g (g.id)}
			<h3>{g.title}</h3>
			<ul>
				{#each g.rows as i (i.key)}
					<li class="cols" data-testid="language-row" data-id={i.key}>
						<button type="button" class="open" aria-label={t('plugins.openDetails', { name: i.name })} onclick={() => show(i)}></button>
						<svg class="flag" viewBox="0 0 30 20" aria-hidden="true">{@html flagSvg(i.key)}</svg>
						<span class="names"><bdi class="own" lang={i.lang}>{i.name}</bdi></span>
						<span class="c local">{i.local}</span>
						<span class="c use" class:none={!i.row.users && i.key !== lang.value}>{i.installed ? usedBy(i.row) : ''}</span>
						<span class="c size">{i.fact}{#if i.row.downloads != null}{' · ' + t('plugins.languageDownloads', { n: i.row.downloads.toLocaleString(lang.value) })}{/if}</span>
						<span class="st">{@render action(i)}</span>
					</li>
				{/each}
			</ul>
		{/each}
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
		startByName
		art={flagSvg}
		chips={[]}
		fits={() => true}
		match={(i, term) => matchLanguage(i.key, term)}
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
	h3 { margin: 10px 4px 2px; color: var(--text-muted); font: var(--t-footnote); font-weight: 600; }
	ul { display: grid; gap: 3px; margin: 0; padding: 0; list-style: none; }
	.cols { display: grid; grid-template-columns: 32px minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr) minmax(150px, 1fr) 96px; align-items: center; gap: var(--s-3); padding: 0 12px 0 14px; }
	.head { margin-top: 4px; color: var(--text-muted); font: var(--t-footnote); }
	li { position: relative; min-height: 50px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	li > .st { pointer-events: auto; display: inline-flex; justify-content: flex-end; }
	.flag { width: 32px; height: 22px; border-radius: 4px; box-shadow: 0 0 0 1px var(--line-strong); }
	.names { min-width: 0; overflow: hidden; white-space: nowrap; }
	.local, .size { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font-size: 13px; }
	.size { font-variant-numeric: tabular-nums; }
	li:hover, li:has(.open:focus-visible) { background: var(--surface-2); }
	li:has(.open:focus-visible) { outline: 2px solid var(--focus, var(--accent)); outline-offset: 2px; }
	.open { position: absolute; inset: 0; border: 0; border-radius: inherit; background: none; cursor: pointer; outline: none; }
	li > :not(.open) { position: relative; pointer-events: none; }
	.own { font: var(--t-headline); font-size: 14px; overflow: hidden; text-overflow: ellipsis; }
	.use { color: var(--ok-text, var(--ok)); font-size: 12px; font-weight: 600; white-space: nowrap; }
	.use.none { color: var(--wait); }
	.own { display: block; font-size: 15px; }
	@container (max-width: 560px) { .cols { grid-template-columns: 32px minmax(0, 1fr) auto; } .c, .head { display: none; } }
</style>
