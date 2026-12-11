<!-- Add-ons › Themes, drawn like Plugins: the theme in use big at the top, then four tiles that each open a window (Browse, Installed, Import, Make your own). Packs come from the signed theme list; admins install, update and remove them. -->
<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api, ApiError } from '#lib/core/api.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon, { type IconName } from '#lib/ui/Icon.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import ThemeCards from './ThemeCards.svelte';
	import ThemeOptions from './ThemeOptions.svelte';
	import ThemeEditor from './ThemeEditor.svelte';
	import ThemeSheets from './ThemeSheets.svelte';
	import { BUILT_IN, type ThemeFile } from './theme-file.ts';
	import { activeTheme, loadOwnThemes, ownThemes, switchTheme, theme } from './theme.svelte.ts';

	/** One pack as GET /theme-packs lists it. */
	interface PackRow { id: string; name: string; state: 'installed' | 'available' | 'needs_app'; version?: string; installed?: string; update?: boolean; size?: number; needs_app?: string; source?: string; asset_base?: string }
	/** An installed pack as GET /my/themes lists it. */
	interface PackTheme { id: string; version: string; source: string; asset_base: string; assets: string[] | null; theme: ThemeFile }

	type Win = '' | 'browse' | 'installed' | 'import' | 'make';
	const canManage = $derived(session.s.role === 'owner' || session.s.role === 'admin');
	let win = $state<Win>('');
	let vw = $state(1200);
	const phone = $derived(vw < 640);
	let editing = $state(false);
	let sheet = $state<'' | 'ai' | 'import' | 'share'>('');

	let list = $state<{ packs: PackRow[]; error?: string } | null>(null);
	let listFailed = $state('');
	let packs = $state<PackTheme[]>([]);
	let busy = $state('');
	let removing = $state<PackRow | null>(null);
	let removeOpen = $state(false);

	async function loadPacks() {
		try {
			const [l, mine] = await Promise.all([api.get<{ packs: PackRow[]; error?: string }>('/theme-packs'), api.get<{ packs?: PackTheme[] }>('/my/themes')]);
			list = l;
			packs = mine.packs ?? [];
			listFailed = '';
		} catch (e) {
			listFailed = message(e);
		}
	}
	async function reload() {
		await Promise.all([loadPacks(), loadOwnThemes().catch(() => {})]);
	}
	onMount(() => void reload());

	// The cards: built-ins, packs, own themes and plugin themes, keyed as the picker keys them.
	const builtIns = $derived(BUILT_IN.map((f) => ({ key: f.id, file: f })));
	const packCards = $derived(packs.map((p) => ({ key: `pack-${p.id}`, file: p.theme })));
	const mine = $derived(ownThemes.list.map((o) => ({ key: `mine-${o.id}`, file: o.theme, mine: o.id })));
	const fromPlugins = $derived(ownThemes.plugins.map((p) => ({ key: `plugin-${p.plugin}-${p.theme.id}`, file: p.theme, plugin: p.plugin, by: p.plugin_name })));
	const selected = $derived(theme.mine ? `mine-${theme.mine}` : theme.plugin ? `plugin-${theme.plugin}-${theme.id}` : packs.some((p) => p.id === theme.id) ? `pack-${theme.id}` : theme.id);
	const current = $derived(packs.find((p) => p.id === theme.id && !theme.mine && !theme.plugin)?.theme ?? (theme.mine || theme.plugin ? activeTheme() : (BUILT_IN.find((f) => f.id === theme.id) ?? activeTheme())));
	const currentCard = $derived([{ key: selected, file: current }]);
	const currentFrom = $derived(theme.mine ? t('accounts.theme.mine') : theme.plugin ? t('accounts.theme.byPlugin', { name: ownThemes.plugins.find((p) => p.plugin === theme.plugin)?.plugin_name ?? theme.plugin }) : packs.some((p) => p.id === theme.id) ? t('accounts.theme.packs') : t('accounts.theme.builtIn'));
	const updates = $derived((list?.packs ?? []).filter((p) => p.update));

	function pick(key: string) {
		if (key === selected) return;
		const own = mine.find((m) => m.key === key);
		const pl = fromPlugins.find((m) => m.key === key);
		const pk = packs.find((p) => `pack-${p.id}` === key);
		const before = own ? switchTheme({ id: own.file.id, mine: own.mine, file: own.file }) : pl ? switchTheme({ id: pl.file.id, mine: 0, plugin: pl.plugin, file: pl.file }) : pk ? switchTheme({ id: pk.id, mine: 0, plugin: '', file: pk.theme }) : switchTheme({ id: key, mine: 0, plugin: '' });
		const name = (own ?? pl ?? builtIns.find((b) => b.key === key))?.file.name ?? pk?.theme.name ?? '';
		toasts.push(t('accounts.theme.switched', { name }), 'info', { ms: 10_000, action: { label: t('accounts.theme.undo'), run: () => switchTheme(before) } });
	}

	async function install(p: PackRow) {
		if (busy) return;
		busy = p.id;
		const update = p.state === 'installed';
		try {
			await api.post(`/theme-packs/${encodeURIComponent(p.id)}`);
			toasts.push(t(update ? 'accounts.theme.packUpdated' : 'accounts.theme.packInstalled', { name: p.name }), 'ok');
		} catch (e) {
			toasts.push(t('accounts.theme.packFailed', { name: p.name }), 'fail', { body: message(e) });
		} finally {
			await reload();
			busy = '';
		}
	}
	async function updateAll() {
		for (const p of [...updates]) await install(p);
	}
	function askRemove(p: PackRow) {
		removing = p;
		removeOpen = true;
	}
	// Removing the pack in use puts HolyArrs back.
	async function remove() {
		const p = removing;
		removeOpen = false;
		if (!p || busy) return;
		busy = p.id;
		try {
			await api.del(`/theme-packs/${encodeURIComponent(p.id)}`);
			if (theme.id === p.id && !theme.mine && !theme.plugin) switchTheme({ id: 'holyarrs', mine: 0, plugin: '' });
			toasts.push(t('accounts.theme.packRemoved', { name: p.name }), 'ok');
		} catch (e) {
			toasts.push(t('accounts.theme.packRemoveFailed', { name: p.name }), 'fail', { body: message(e) });
		} finally {
			await reload();
			busy = '';
			removing = null;
		}
	}
	function usePack(p: PackRow) {
		pick(`pack-${p.id}`);
	}

	// Import: a .theme or a bundle. One the signed list doesn't name asks before it is added.
	let file = $state<File | null>(null);
	let importing = $state(false);
	let unsigned = $state(false);
	let importProblem = $state('');
	function chooseFile(e: Event) {
		file = (e.currentTarget as HTMLInputElement).files?.[0] ?? null;
		unsigned = false;
		importProblem = '';
	}
	async function importPack(anyway = false) {
		if (!file || importing) return;
		importing = true;
		importProblem = '';
		const fd = new FormData();
		fd.append('file', file);
		try {
			const r = await api.request<{ installed: string[] }>(`/theme-packs/import${anyway ? '?unsigned=1' : ''}`, { method: 'POST', raw: fd });
			await reload();
			const names = r.installed.map((id) => packs.find((p) => p.id === id)?.theme.name ?? id).join(', ');
			toasts.push(t('accounts.theme.packImported', { name: names }), 'ok');
			file = null;
			unsigned = false;
			win = 'installed';
		} catch (e) {
			if (e instanceof ApiError && e.status === 409 && /not signed/i.test(e.message) && canManage) unsigned = true;
			else importProblem = message(e);
		} finally {
			importing = false;
		}
	}

	const size = (n?: number) => (n ? (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`) : '');
	const packPic = (p: PackRow) => {
		const pt = packs.find((x) => x.id === p.id);
		const f = pt?.assets?.find((a) => a === 'assets/card-dark.webp' || a === 'assets/card-light.webp');
		return pt && f ? pt.asset_base + f : '';
	};

	const tiles = $derived<{ id: Exclude<Win, ''>; icon: IconName; title: string; text: string; count?: number }[]>([
		{ id: 'browse', icon: 'grid', title: t('accounts.theme.browse'), text: t('accounts.theme.browseDesc'), count: updates.length || undefined },
		{ id: 'installed', icon: 'appearance', title: t('accounts.theme.installedTitle'), text: t('accounts.theme.installedDesc') },
		{ id: 'import', icon: 'upload', title: t('accounts.theme.importPack'), text: t('accounts.theme.importPackDesc') },
		{ id: 'make', icon: 'pencil', title: t('accounts.theme.makeOwn'), text: t('accounts.theme.makeOwnDesc') }
	]);
	let opener: string = '';
	function open(w: Exclude<Win, ''>) {
		opener = w;
		win = w;
		if (w === 'browse' || w === 'installed') void loadPacks();
	}
	// A window closing never shuts the one opened after it.
	function shut(w: Win) {
		if (win === w) win = '';
		closed();
	}
	function closed() {
		void tick().then(() => document.querySelector<HTMLElement>(`[data-testid="themes-tile-${opener}"] .open`)?.focus());
	}
	function makeStep(next: 'edit' | 'ai' | 'share') {
		win = '';
		if (next === 'edit') editing = true;
		else sheet = next;
	}
</script>

<svelte:window bind:innerWidth={vw} />

<div class="hub" data-testid="themes-hub">
	<section class="now card s3" aria-labelledby="themes-now-name" data-testid="themes-current">
		<div class="shot"><ThemeCards themes={currentCard} selected={selected} onpick={() => open('installed')} label={t('accounts.theme.current')} /></div>
		<div class="words">
			<span class="xs muted">{t('accounts.theme.current')}</span>
			<h2 id="themes-now-name" class="nname" dir="auto">{current.name}</h2>
			<span class="cat">{currentFrom}</span>
			<div class="nacts">
				<Button variant="primary" icon="appearance" onclick={() => open('installed')} data-testid="themes-change">{t('accounts.theme.change')}</Button>
				<Button icon="pencil" onclick={() => (editing = true)} data-testid="theme-customize">{t('accounts.theme.customize')}</Button>
			</div>
		</div>
	</section>

	<ul class="tiles">
		{#each tiles as tl (tl.id)}
			<li class="tile card s3" data-testid="themes-tile-{tl.id}">
				<button type="button" class="open" aria-label={tl.title} onclick={() => open(tl.id)}></button>
				<span class="ico" aria-hidden="true"><Icon name={tl.icon} size={22} /></span>
				<h2 class="pname">{tl.title}{#if tl.count}<span class="tag">{t('accounts.theme.updatesN', { n: tl.count })}</span>{/if}</h2>
				<p class="one small">{tl.text}</p>
			</li>
		{/each}
	</ul>
</div>

{#snippet packRow(p: PackRow)}
	{@const pic = packPic(p)}
	{@const inUse = p.state === 'installed' && theme.id === p.id && !theme.mine && !theme.plugin}
	<li class="lrow" data-testid="theme-pack-row" data-id={p.id}>
		<span class="lg">{#if pic}<img class="pic" src={pic} alt="" width="40" height="40" />{:else}<span class="pic none" aria-hidden="true">{p.name.slice(0, 1)}</span>{/if}</span>
		<h3 class="pname" dir="auto">{p.name}</h3>
		<span class="one xs muted"><span class="mono">{p.installed ?? p.version}</span>{#if p.update}<span> → <span class="mono">{p.version}</span></span>{/if}{#if p.size}<span> · {size(p.size)}</span>{/if}{#if p.source === 'unsigned'}<span> · {t('accounts.theme.packByHand')}</span>{/if}</span>
		<span class="st">
			{#if p.state === 'needs_app'}<span class="xs muted">{t('accounts.theme.packNeedsApp', { version: p.needs_app ?? '' })}</span>
			{:else if p.state === 'available'}<button type="button" class="get" aria-label={t('accounts.theme.packInstallName', { name: p.name })} disabled={!canManage || !!busy} onclick={() => install(p)} data-testid="theme-pack-install">{#if busy === p.id}<span class="spin" aria-hidden="true"></span>{:else}<Icon name="plus" size={14} />{/if}{t('accounts.theme.packInstall')}</button>
			{:else}
				{#if p.update}<button type="button" class="get" aria-label={t('accounts.theme.packUpdateName', { name: p.name })} disabled={!canManage || !!busy} onclick={() => install(p)} data-testid="theme-pack-update">{#if busy === p.id}<span class="spin" aria-hidden="true"></span>{:else}<Icon name="download" size={14} />{/if}{t('accounts.theme.packUpdate')}</button>{/if}
				{#if inUse}<span class="get step"><Icon name="check" size={14} />{t('accounts.theme.inUse')}</span>
				{:else}<button type="button" class="get" aria-label={t('accounts.theme.packUseName', { name: p.name })} disabled={!packs.some((x) => x.id === p.id)} onclick={() => usePack(p)} data-testid="theme-pack-use"><Icon name="check" size={14} />{t('accounts.theme.packUse')}</button>{/if}
				{#if canManage}<button type="button" class="get" aria-label={t('accounts.theme.packRemoveName', { name: p.name })} disabled={!!busy} onclick={() => askRemove(p)} data-testid="theme-pack-remove"><Icon name="trash" size={14} /><span class="sr-only">{t('accounts.theme.packRemove')}</span></button>{/if}
			{/if}
		</span>
	</li>
{/snippet}

<Sheet open={win === 'browse'} size="lg" placement={phone ? 'full' : 'center'} title={t('accounts.theme.browse')} onclose={() => shut('browse')}>
	<div class="win" data-testid="themes-browse">
		<p class="small muted">{t('accounts.theme.browseDesc')}</p>
		{#if !canManage}<p class="notice small" role="status"><Icon name="info" size={16} /><span>{t('accounts.theme.packAdminOnly')}</span></p>{/if}
		{#if listFailed || list?.error}<p class="notice warn small" role="status" data-testid="themes-list-error"><Icon name="alert" size={16} /><span>{t('accounts.theme.packListError', { reason: listFailed || list?.error || '' })}</span></p>{/if}
		{#if updates.length && canManage}<div><Button icon="download" disabled={!!busy} onclick={updateAll} data-testid="themes-update-all">{t('accounts.theme.updatesN', { n: updates.length })}</Button></div>{/if}
		{#if !list && !listFailed}<p class="small muted">…</p>
		{:else if !(list?.packs.length)}<EmptyState compact icon="grid" title={t('accounts.theme.packNone')} text={t('accounts.theme.packNoneText')} />
		{:else}<ul class="lrows" data-testid="themes-pack-list">{#each list.packs as p (p.id)}{@render packRow(p)}{/each}</ul>{/if}
	</div>
</Sheet>

<Sheet open={win === 'installed'} size="lg" placement={phone ? 'full' : 'center'} title={t('accounts.theme.installedTitle')} onclose={() => shut('installed')}>
	<div class="win picker" data-testid="themes-installed">
		<ThemeOptions />
		<h3 class="grp">{t('accounts.theme.builtIn')}</h3>
		<ThemeCards themes={builtIns} {selected} onpick={pick} label={t('accounts.theme.builtIn')} />
		{#if packCards.length}
			<h3 class="grp">{t('accounts.theme.packs')}</h3>
			<ThemeCards themes={packCards} {selected} onpick={pick} label={t('accounts.theme.packs')} />
			{@const rows = (list?.packs ?? []).filter((p) => p.state === 'installed')}
			{#if rows.length}<ul class="lrows" data-testid="themes-installed-packs">{#each rows as p (p.id)}{@render packRow(p)}{/each}</ul>{/if}
		{/if}
		<h3 class="grp">{t('accounts.theme.mine')}</h3>
		{#if mine.length}<ThemeCards themes={mine} {selected} onpick={pick} label={t('accounts.theme.mine')} />
		{:else if ownThemes.loaded}<p class="small muted">{t('accounts.theme.mineEmpty')}</p>{/if}
		{#if fromPlugins.length}
			<h3 class="grp">{t('accounts.theme.fromPlugins')}</h3>
			<ThemeCards themes={fromPlugins} {selected} onpick={pick} label={t('accounts.theme.fromPlugins')} />
		{/if}
	</div>
</Sheet>

<Sheet open={win === 'import'} size="md" placement={phone ? 'full' : 'center'} title={t('accounts.theme.importPack')} onclose={() => ((unsigned = false), (importProblem = ''), shut('import'))}>
	<div class="win" data-testid="themes-import">
		<p class="small muted">{t('accounts.theme.importPackBody')}</p>
		<label class="file">
			<Icon name="upload" size={16} /><span dir="auto">{file ? file.name : t('accounts.theme.packFile')}</span>
			<input type="file" accept=".theme,.zip" onchange={chooseFile} disabled={!canManage} data-testid="themes-import-file" />
		</label>
		{#if !canManage}<p class="notice small" role="status"><Icon name="info" size={16} /><span>{t('accounts.theme.packAdminOnly')}</span></p>{/if}
		{#if unsigned}<p class="notice warn small" role="alert" data-testid="themes-import-unsigned"><Icon name="alert" size={16} /><span>{t('accounts.theme.packUnsigned')}</span></p>{/if}
		{#if importProblem}<p class="bad small" role="alert">{importProblem}</p>{/if}
		<div class="acts">
			{#if unsigned}<Button variant="destructive" busy={importing} disabled={importing} onclick={() => importPack(true)} data-testid="themes-import-anyway">{t('accounts.theme.packAddAnyway')}</Button>
			{:else}<Button variant="primary" busy={importing} disabled={!file || importing || !canManage} onclick={() => importPack()} data-testid="themes-import-go">{t('accounts.theme.packAdd')}</Button>{/if}
			<Button variant="plain" onclick={() => ((win = ''), (sheet = 'import'))} data-testid="themes-import-code">{t('accounts.theme.pasteCode')}</Button>
		</div>
	</div>
</Sheet>

<Sheet open={win === 'make'} size="md" placement={phone ? 'full' : 'center'} title={t('accounts.theme.makeOwn')} onclose={() => shut('make')}>
	<div class="win" data-testid="themes-make">
		<p class="small muted">{t('accounts.theme.makeOwnDesc')}</p>
		<ul class="lrows">
			{#each [{ id: 'edit', icon: 'pencil', title: t('accounts.theme.customize'), text: t('accounts.theme.customizeDesc', { name: current.name }) }, { id: 'ai', icon: 'sparkle', title: t('accounts.theme.buildAi'), text: t('accounts.theme.buildAiBody') }, { id: 'share', icon: 'arrowUpRight', title: t('accounts.theme.share'), text: t('accounts.theme.shareBody') }] as const as m (m.id)}
				<li class="lrow pick" data-testid="themes-make-{m.id}">
					<button type="button" class="open" aria-label={m.title} onclick={() => makeStep(m.id)}></button>
					<span class="lg"><span class="pic none" aria-hidden="true"><Icon name={m.icon} size={18} /></span></span>
					<h3 class="pname">{m.title}</h3>
					<span class="one xs muted">{m.text}</span>
					<span class="st" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
				</li>
			{/each}
		</ul>
	</div>
</Sheet>

<Sheet bind:open={removeOpen} size="sm" title={removing ? t('accounts.theme.packRemoveTitle', { name: removing.name }) : t('accounts.theme.packRemove')} description={t('accounts.theme.packRemoveBody')}>
	<div class="confirm-actions">
		<Button variant="plain" onclick={() => (removeOpen = false)}>{t('accounts.theme.cancel')}</Button>
		<Button variant="destructive" onclick={remove} data-testid="theme-pack-remove-confirm">{t('accounts.theme.packRemove')}</Button>
	</div>
</Sheet>

<ThemeEditor bind:open={editing} />
<ThemeSheets bind:show={sheet} sharing={sheet === 'share' ? activeTheme() : null} />

<style>
	/* The same tray cards, list rows and pill buttons as Plugins (routes/add-ons/+page.svelte). */
	.hub { display: grid; gap: var(--s-4); container-type: inline-size; }
	.card.s3 { position: relative; border-radius: calc(22px * var(--radius-scale, 1)); padding: 16px; background: var(--surface-1); box-shadow: inset 0 0 0 5px var(--surface-2), inset 0 0 0 6px var(--line), inset 0 7px 0 -1px rgb(255 255 255 / 0.05), 0 0 0 1px var(--line), 0 14px 32px -20px rgb(0 0 0 / 0.45); }
	.card.s3 { background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 12%, var(--surface-1)) 0%, var(--surface-1) 45%); }
	/* The theme in use: its miniature beside its name, stacked on a phone. */
	.now { display: grid; grid-template-columns: minmax(0, 300px) minmax(0, 1fr); gap: var(--s-4); align-items: center; padding: 20px; }
	.now .shot { min-width: 0; }
	.now .shot :global(.cards) { grid-template-columns: minmax(0, 1fr); }
	.words { display: grid; gap: var(--s-2); justify-items: start; min-width: 0; }
	.nname { margin: 0; font: var(--t-headline); font-size: 22px; line-height: 28px; font-weight: 600; letter-spacing: normal; overflow-wrap: anywhere; }
	.nacts { display: flex; flex-wrap: wrap; gap: var(--s-2); margin-top: var(--s-1); }
	@container (max-width: 560px) { .now { grid-template-columns: minmax(0, 1fr); padding: 16px; } }
	.cat { display: inline-flex; align-items: center; height: 20px; padding: 0 8px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--accent) 16%, var(--surface-2)); color: var(--text); font-size: 11px; font-weight: 600; line-height: 1; white-space: nowrap; }

	/* The four tiles: two across, one on a phone. */
	.tiles { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--s-3); }
	@container (max-width: 560px) { .tiles { grid-template-columns: minmax(0, 1fr); gap: var(--s-2); } }
	.tile { display: grid; grid-template-columns: auto minmax(0, 1fr); grid-template-areas: 'ic nm' 'ic ds'; align-items: center; gap: 4px var(--s-3); min-width: 0; transition: box-shadow 200ms ease; }
	.tile > :not(.open) { position: relative; pointer-events: none; min-width: 0; }
	.tile:is(:hover, :has(.open:focus-visible)), .lrow.pick:is(:hover, :has(.open:focus-visible)) { box-shadow: 0 0 0 1.5px color-mix(in srgb, var(--accent) 70%, transparent), 0 0 28px -4px color-mix(in srgb, var(--accent) 45%, transparent); }
	.tile:has(.open:focus-visible), .lrow.pick:has(.open:focus-visible) { outline: 2px solid var(--focus, var(--accent)); outline-offset: 3px; }
	.open { position: absolute; inset: 0; z-index: 0; border: 0; padding: 0; background: none; border-radius: inherit; cursor: pointer; outline: none; }
	.ico { grid-area: ic; display: grid; place-items: center; width: 44px; height: 44px; border-radius: calc(44px * 0.23); background: var(--surface-2); box-shadow: 0 0 0 1px var(--line); color: var(--accent); }
	.pname { grid-area: nm; margin: 0; font: var(--t-headline); font-size: 15px; font-weight: 600; letter-spacing: normal; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.one { grid-area: ds; margin: 0; color: var(--text-muted); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
	.tag { display: inline-flex; align-items: center; height: 18px; margin-left: 6px; padding: 0 7px; border-radius: var(--r-pill); font-size: 11px; font-weight: 600; vertical-align: 2px; background: color-mix(in srgb, var(--accent) 16%, var(--surface-2)); color: var(--text); }

	/* Windows. */
	.win { display: grid; gap: 12px; min-width: 0; }
	.win > p { margin: 0; }
	.grp { margin: 8px 0 0; color: var(--text-muted); font: 600 11px/1.2 var(--font-ui); letter-spacing: .08em; text-transform: uppercase; }
	.notice { display: flex; align-items: flex-start; gap: var(--s-2); margin: 0; }
	.notice :global(svg) { flex: none; margin-top: 1px; }
	.bad { margin: 0; color: var(--fail-text); }
	.acts, .confirm-actions { display: flex; flex-wrap: wrap; gap: var(--s-2); }
	.confirm-actions { justify-content: flex-end; flex-wrap: nowrap; margin-top: var(--s-4); }

	/* List rows, as in Plugins' List view. */
	.lrows { list-style: none; margin: 0; padding: 4px; display: grid; gap: 6px; }
	.lrow { position: relative; display: grid; align-items: center; gap: 2px var(--s-3); min-width: 0; padding: 10px 14px; border-radius: var(--r-card); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); grid-template-columns: auto minmax(0, 1fr) auto; grid-template-areas: 'lg nm st' 'lg ds st'; transition: box-shadow 200ms ease; }
	.lrow > :not(.open) { position: relative; pointer-events: none; min-width: 0; }
	.lrow .lg { grid-area: lg; display: inline-flex; }
	.lrow .one { -webkit-line-clamp: 1; line-clamp: 1; }
	.lrow .st { grid-area: st; pointer-events: auto; z-index: 1; justify-self: end; display: inline-flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; color: var(--text-muted); }
	.pic { flex: none; width: 40px; height: 40px; border-radius: calc(40px * 0.23); object-fit: cover; }
	.pic.none { display: grid; place-items: center; background: var(--surface-2); box-shadow: 0 0 0 1px var(--line); font-weight: var(--weight-semibold); font-size: 16px; color: var(--text-muted); }
	.get { display: inline-flex; align-items: center; justify-content: center; gap: 5px; height: 32px; padding: 0 14px; border: 0; border-radius: var(--r-pill); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line-strong), 0 1px 2px rgb(0 0 0 / 0.12); color: var(--text); font: inherit; font-size: 13px; font-weight: 600; white-space: nowrap; cursor: pointer; }
	.get:hover { background: var(--surface-3, var(--line)); }
	.get:disabled { opacity: 0.55; cursor: default; }
	.get.step { cursor: default; color: var(--text-muted); box-shadow: none; background: none; padding-inline: 6px; }
	.get:has(.sr-only) { padding: 0; width: 32px; }
	.spin { width: 12px; height: 12px; border-radius: 50%; border: 2px solid currentColor; border-right-color: transparent; animation: pspin 0.8s linear infinite; }
	@keyframes pspin { to { transform: rotate(360deg); } }
	@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }

	/* Import: the file picker drawn as a button. */
	.file { position: relative; display: inline-flex; align-items: center; gap: 8px; justify-self: start; max-width: 100%; height: 40px; padding: 0 16px; border-radius: var(--r-btn); background: var(--surface-2); box-shadow: 0 0 0 1px var(--line); font-weight: 600; cursor: pointer; }
	.file span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.file:focus-within { box-shadow: var(--focus-ring); }
	.file input { position: absolute; inset: 0; opacity: 0; cursor: pointer; }
</style>
