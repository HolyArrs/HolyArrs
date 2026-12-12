<script lang="ts" module>
	import type { ThemeFile as TF } from './theme-file.ts';
	/** One pack as GET /theme-packs lists it. */
	interface PackRow { id: string; name: string; author?: string; updated?: string; state: 'installed' | 'available' | 'needs_app'; version?: string; installed?: string; update?: boolean; size?: number; needs_app?: string; source?: string; asset_base?: string }
	/** An installed pack as GET /my/themes lists it. */
	interface PackTheme { id: string; version: string; source: string; asset_base: string; assets: string[] | null; theme: TF }
	type Kind = 'builtin' | 'pack' | 'mine' | 'plugin';
	/** One theme as the page shows it, whatever it came from. */
	interface Item { key: string; kind: Kind; id: string; name: string; author: string; version: string; size?: number; updated?: string; installed: boolean; update: boolean; needsApp?: string; file?: TF; row?: PackRow; pic: string; mine?: number; plugin?: string; repo?: boolean }
	// List errors already sent to the bell this visit.
	const toldErrors = new Set<string>();
</script>

<!-- Add-ons › Themes, built like Plugins: search, group chips, a filter menu (view, sort, show), the + window, and every theme as a row or card that opens its own window. -->
<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { copyText } from '#lib/ui/clipboard.ts';
	import { t, appLocale } from '#lib/core/i18n/i18n.svelte.ts';
	import { api } from '#lib/core/api.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { date, bytes } from '#lib/core/format.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Chip from '#lib/ui/Chip.svelte';
	import ScrollRow from '#lib/ui/ScrollRow.svelte';
	import TileCard from '#lib/ui/TileCard.svelte';
	import LargeCard from '#lib/ui/LargeCard.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import Avatar from '#lib/ui/Avatar.svelte';
	import Menu, { type MenuItem } from '#lib/ui/Menu.svelte';
	import { DlFind } from '#lib/downloads/index.ts';
	import { barTools, barLead, pluginScope } from '#lib/core/search-field.svelte.ts';
	import { wheelSideways, fitChips, arrowKeys, devPicture, isProject, shortDate, numDate, readPluginsLook, savePluginsLook, shortCount, isNew, trendingIds, type PluginsLook, type Plugin } from '#lib/plugins/index.ts';
	import ThemeEditor from './ThemeEditor.svelte';
	import ThemeSheets from './ThemeSheets.svelte';
	import ThemeAddSheet from './ThemeAddSheet.svelte';
	import ThemeMini from './ThemeMini.svelte';
	import { devLink } from '#lib/plugins/view.ts';
	import { BUILT_IN, type ThemeFile } from './theme-file.ts';
	import { activeTheme, dropOwnTheme, loadOwnThemes, ownThemes, setThemePick, switchTheme, theme } from './theme.svelte.ts';
	import { overrides, clearOverride } from './theme-overrides.svelte.ts';


	const canManage = $derived(session.s.role === 'owner' || session.s.role === 'admin');
	// MOCK (18732): the last answer is kept (memory and this device), so the cards draw at once and the server's answer, which waits
	// on the theme list server, only updates them.
	const CACHE = 'holyarrs.mock.theme-packs';
	const cached = (() => { try { return JSON.parse(localStorage.getItem(CACHE) ?? 'null') as { list: { packs: PackRow[]; error?: string } | null; packs: PackTheme[] } | null; } catch { return null; } })();
	let list = $state<{ packs: PackRow[]; error?: string } | null>(cached?.list ?? null);
	let listFailed = $state('');
	let packs = $state<PackTheme[]>(cached?.packs ?? []);
	let loaded = $state(!!cached);
	let busy = $state('');
	let editing = $state(false);
	// The editor saves a copy (Customize on a theme you did not make, or from its window) instead of changing the theme itself.
	let editCopy = $state(false);
	// Light, dark or system, one tap each in turn (the top bar's button).
	const MODES = [{ v: 'light', icon: 'sun', label: 'Light mode' }, { v: 'dark', icon: 'moon', label: 'Dark mode' }, { v: 'system', icon: 'contrast', label: 'Auto' }] as const;
	const modeNow = $derived(MODES.find((m) => m.v === theme.choice) ?? MODES[2]);
	function nextMode() {
		const i = MODES.findIndex((m) => m.v === theme.choice);
		switchTheme({ mode: MODES[(i + 1) % MODES.length].v });
	}
	let sheet = $state<'' | 'ai' | 'share'>('');
	let addBack = $state('');
	let addOpen = $state(false);
	let openKey = $state('');
	let modalOpen = $state(false);
	let removing = $state<Item | null>(null);
	let removeOpen = $state(false);
	let pageWidth = $state(1200);
	let vw = $state(1200);
	const phone = $derived(pageWidth < 640);

	async function loadPacks() {
		try {
			const [l, mine] = await Promise.all([api.get<{ packs: PackRow[]; error?: string }>('/theme-packs'), api.get<{ packs?: PackTheme[] }>('/my/themes')]);
			list = l;
			packs = mine.packs ?? [];
			listFailed = '';
			try { localStorage.setItem(CACHE, JSON.stringify({ list: l, packs: packs })); } catch { /* full or off */ }
		} catch (e) {
			listFailed = message(e);
		}
	}
	// Refresh, as on Plugins: the owner fetches the signed lists now (theme packs come from them), then the list is read again.
	let refreshing = $state(false);
	async function refresh() {
		if (refreshing) return;
		refreshing = true;
		const before = JSON.stringify(list);
		try {
			if (session.s.role === 'owner') await api.post('/plugins/refresh');
			await loadPacks();
			if (listFailed) throw new Error(listFailed);
			const changed = JSON.stringify(list) !== before;
			toasts.push(changed ? 'Theme list updated' : 'Theme list is already up to date', changed ? 'ok' : 'info');
		} catch {
			toasts.push("Couldn't reach the theme site", 'fail');
		} finally {
			refreshing = false;
		}
	}
	async function reload() {
		await Promise.all([loadPacks(), loadOwnThemes().catch(() => {})]);
		loaded = true;
	}
	onMount(() => {
		pluginScope.on = true;
		pluginScope.term = '';
		pluginScope.placeholder = 'Search themes';
		void reload();
		return () => {
			barTools.snippet = null;
			barLead.snippet = null;
			pluginScope.on = false;
			pluginScope.term = '';
			pluginScope.placeholder = '';
		};
	});
	$effect(() => {
		barTools.snippet = vw >= 768 ? pageTools : null;
		barLead.snippet = vw >= 768 ? addBtn : null;
	});

	// MOCK (18732): categories, like the Plugins page. A theme can be in several; light, dark and animated come from the file itself.
	const CATS = [
		{ id: 'animated', label: 'Animated' }, { id: 'seasonal', label: 'Seasonal' }, { id: 'retro', label: 'Retro' },
		{ id: 'minimal', label: 'Minimal' }, { id: 'colourful', label: 'Colourful' }, { id: 'nature', label: 'Nature' }, { id: 'scifi', label: 'Sci-fi' }
	] as const;
	type Cat = (typeof CATS)[number]['id'];
	const TAGS: Record<string, Cat[]> = { holyarrs: ['minimal'], retro: ['retro', 'colourful'], matrix: ['scifi', 'retro'], glass: ['colourful', 'minimal'], christmas: ['seasonal'], ocean: ['nature'] };
	function catsOf(it: Item): Cat[] {
		const f = it.file;
		const on = new Set<Cat>(TAGS[it.id] ?? []);
		const video = !!(f?.backdrop?.dark?.video || f?.backdrop?.light?.video);
		if (f && ((f.effects?.particles && f.effects.particles !== 'none') || video)) on.add('animated');
		return CATS.map((c) => c.id).filter((c) => on.has(c));
	}
	const catLabel = (c: Cat | undefined) => CATS.find((x) => x.id === c)?.label ?? '';
	// The card's category: the first that says more than light or dark.
	const mainCat = (it: Item) => catLabel(catsOf(it)[0]);
	// Light and dark are not categories: a small mode tag at the end of the badge row says which modes the theme has.
	const modeOf = (it: Item): 'both' | 'dark' | 'light' => (it.file?.dark && it.file?.light ? 'both' : it.file?.light ? 'light' : 'dark');
	const MODE_TIP = { both: 'Light and dark', dark: 'Dark only', light: 'Light only' } as const;
	// Versions always read x.y.z ("1" is 1.0.0).
	function full(v: string | undefined): string {
		const m = /^(\d+)(?:\.(\d+))?(?:\.(\d+))?(.*)$/.exec((v ?? '').trim());
		return m ? `${m[1]}.${m[2] ?? 0}.${m[3] ?? 0}${m[4]}` : v || '1.0.0';
	}
	// The built-in themes' About text and how to reach their maker (a theme file can carry its own: description, contact).
	const ABOUT: Record<string, string> = {
		holyarrs: 'The standard HolyArrs look: calm greys, a red accent and clear type, in light and dark.',
		retro: 'Bright colours, square buttons and chunky type, like a desktop from the nineties.',
		matrix: 'Green text on black with falling code behind the page.',
		glass: 'See-through panels over slowly drifting colour, in light and dark.',
		christmas: 'Warm reds and greens with gentle snow falling over the page.',
		ocean: 'Deep blues with fish swimming behind the page.'
	};
	const aboutOf = (it: Item) => it.file?.description || ABOUT[it.id] || about(it);
	const contactOf = (it: Item) => it.file?.contact || (it.author.toLowerCase() === 'holyarrs' ? 'support@holyarrs.com' : '');

	// MOCK (18732): repo themes and which are installed live only in this page's state until the theme repo exists.
	const REPO = new Set(['christmas', 'glass', 'matrix', 'ocean', 'retro']);
	let repoHave = $state(new Set(['glass', 'matrix', 'ocean']));
	const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
	// Every theme as one list: built in, packs (installed or on the list), your own, and plugins' themes.
	const items = $derived.by<Item[]>(() => {
		// MOCK (18732): only HolyArrs Default ships in the app; the rest come from the HolyArrs-Themes repo (like plugins, PR E #2033).
		const out: Item[] = BUILT_IN.map((f) => (REPO.has(f.id) ? { key: f.id, kind: 'pack' as const, repo: true, id: f.id, name: f.name, author: 'HolyArrs', version: full(f.version), installed: repoHave.has(f.id), update: false, file: f, pic: '' } : { key: f.id, kind: 'builtin' as const, id: f.id, name: f.name, author: 'HolyArrs', version: full(f.version), installed: true, update: false, file: f, pic: '' }));
		const rows: PackRow[] = list?.packs ?? packs.map((p) => ({ id: p.id, name: p.theme.name, state: 'installed' as const, installed: p.version, source: p.source }));
		for (const r of rows) {
			const pt = packs.find((x) => x.id === r.id);
			// MOCK (18732): a theme that is also built in shows once: the built-in card takes the newer version and its Update state.
			const twin = out.find((b) => (b.kind === 'builtin' || b.repo) && (b.id === r.id || b.id === r.id.replace(/^pack-/, '') || b.name.toLowerCase() === r.name.toLowerCase()));
			if (twin) {
				const v = full(r.installed ?? r.version);
				if (v.localeCompare(twin.version, undefined, { numeric: true }) > 0) twin.version = v;
				twin.update = !!r.update;
				continue;
			}
			out.push({ key: `pack-${r.id}`, kind: 'pack', id: r.id, name: r.name, author: r.author || pt?.theme.author || 'HolyArrs', version: full(r.installed ?? r.version), size: r.size, updated: r.updated, installed: r.state === 'installed', update: !!r.update, needsApp: r.state === 'needs_app' ? r.needs_app : undefined, file: pt?.theme, row: r, pic: '' });
		}
		for (const o of ownThemes.list) out.push({ key: `mine-${o.id}`, kind: 'mine', id: o.theme.id, name: o.theme.name, author: o.theme.author || session.s.name, version: full(o.theme.version), installed: true, update: false, file: o.theme, pic: '', mine: o.id });
		for (const p of ownThemes.plugins) out.push({ key: `plugin-${p.plugin}-${p.theme.id}`, kind: 'plugin', id: p.theme.id, name: p.theme.name, author: p.theme.author || p.plugin_name, version: full(p.theme.version), installed: true, update: false, file: p.theme, pic: '', plugin: p.plugin });
		return out;
	});
	const selected = $derived(theme.mine ? `mine-${theme.mine}` : theme.plugin ? `plugin-${theme.plugin}-${theme.id}` : packs.some((p) => p.id === theme.id) && !BUILT_IN.some((b) => b.id === theme.id) ? `pack-${theme.id}` : theme.id);
	const inUse = (it: Item) => it.key === selected;
	// Categories, search, sort, show and view, as Plugins has them.
	const tabs = $derived(CATS.filter((c) => items.some((i) => catsOf(i).includes(c.id))));
	let tab = $state<'all' | Cat>('all');
	let sortBy = $state<'name' | 'new'>('name');
	let showOnly = $state<'all' | 'installed' | 'updates'>('all');
	let view = $state<PluginsLook>(readPluginsLook());
	function setView(v: PluginsLook) {
		view = v;
		savePluginsLook(v);
	}
	const q = $derived(pluginScope.term.trim().toLowerCase());
	const updates = $derived(items.filter((i) => i.update));
	const shown = $derived(
		items
			.filter((i) => (tab === 'all' || catsOf(i).includes(tab)) && (showOnly === 'all' || (showOnly === 'installed' ? i.installed : i.update)) && (!q || i.name.toLowerCase().includes(q) || i.author.toLowerCase().includes(q)))
			.sort((a, b) => (sortBy === 'new' ? (b.updated ?? '').localeCompare(a.updated ?? '') : 0) || a.name.localeCompare(b.name))
	);
	// A group chip filters the same two sections in place (no jump to one untitled list); only search and the Show menu flatten them.
	const plain = $derived(showOnly === 'all' && !q);
	const sections = $derived(
		plain
			? [
					{ key: 'mine', title: '', list: shown.filter((i) => i.installed) },
					{ key: 'more', title: 'More themes', list: shown.filter((i) => !i.installed) }
				].filter((x) => x.key === 'mine' || x.list.length)
			: [{ key: 'all', title: '', list: shown }]
	);
	const filterItems = $derived<MenuItem[]>([
		{ kind: 'heading', label: t('plugins.viewLabel') },
		{ label: t('plugins.viewList'), checked: view === 'list', onselect: () => setView('list') },
		{ label: t('plugins.viewCards'), checked: view === 'cards', onselect: () => setView('cards') },
		{ label: t('plugins.viewLarge'), checked: view === 'large', onselect: () => setView('large') },
		{ kind: 'separator' },
		{ kind: 'heading', label: t('plugins.sortBy') },
		{ label: t('plugins.sortName'), checked: sortBy === 'name', onselect: () => (sortBy = 'name') },
		{ label: t('plugins.sortNew'), checked: sortBy === 'new', onselect: () => (sortBy = 'new') },
		{ kind: 'separator' },
		{ kind: 'heading', label: t('plugins.show') },
		{ label: t('plugins.showAll'), checked: showOnly === 'all', onselect: () => (showOnly = 'all') },
		{ label: t('plugins.showInstalled'), checked: showOnly === 'installed', onselect: () => (showOnly = 'installed') },
		{ label: updates.length ? t('plugins.showUpdatesN', { n: updates.length }) : t('plugins.showUpdates'), checked: showOnly === 'updates', onselect: () => (showOnly = 'updates') }
	]);

	// The words under a theme's name.
	function about(it: Item): string {
		if (it.file?.description) return it.file.description;
		const modes = it.file ? (it.file.light && it.file.dark ? t('accounts.theme.lightDark') : it.file.light ? t('accounts.theme.lightOnly') : t('accounts.theme.darkOnly')) : '';
		const from = it.kind === 'builtin' ? 'Comes with HolyArrs.' : it.kind === 'mine' ? 'A theme you made.' : it.kind === 'plugin' ? `Comes with the ${it.author} plugin.` : it.row?.source === 'unsigned' ? t('accounts.theme.packByHand') + '.' : 'From the signed HolyArrs theme list.';
		return modes ? `${modes}. ${from}` : from;
	}

	// Actions.
	function use(it: Item) {
		if (inUse(it) || !it.file) return;
		const before = switchTheme(it.kind === 'mine' ? { id: it.id, mine: it.mine, file: it.file } : it.kind === 'plugin' ? { id: it.id, mine: 0, plugin: it.plugin, file: it.file } : it.kind === 'pack' ? { id: it.id, mine: 0, plugin: '', file: it.file } : { id: it.id, mine: 0, plugin: '' });
		toasts.push(t('accounts.theme.switched', { name: it.name }), 'info', { ms: 10_000, action: { label: t('accounts.theme.undo'), run: () => switchTheme(before) } });
	}
	// The pencil: this theme's own editor. It is put in use first (the page is the preview); Save keeps the changes on this theme.
	let editBlurb = $state('');
	let editFile = $state<TF | undefined>();
	let editLive = $state(true), editKey = $state<string | undefined>(), editMine = $state<number | undefined>();
	let editInfo = $state<{ name: string; author: string; avatar?: string; bare?: boolean; contact?: string; cats: string[]; builtin: boolean; customized: boolean; version: string; downloads?: number; owned: boolean; modes?: 'both' | 'dark' | 'light' } | undefined>();
	function customize(it: Item) {
		// MOCK (18732): editing never switches the app's theme; the editor previews it on its own.
		editLive = inUse(it);
		editKey = ovKey(it);
		editMine = it.mine;
		modalOpen = false;
		editCopy = false;
		editBlurb = aboutOf(it);
		editFile = shownFile(it);
		editInfo = { name: it.name, author: it.author, avatar: devPicture(it.author), bare: isProject(it.author) || it.author.toLowerCase() === 'holyarrs', contact: contactOf(it), cats: catsOf(it).map((c) => catLabel(c)), builtin: it.kind === 'builtin', customized: customized(it), version: it.version, downloads: (it.row as { downloads?: number } | undefined)?.downloads, owned: it.kind === 'mine', modes: modeOf(it) };
		editing = true;
	}
	// The person's changes to a theme (theme-overrides), and the file shown for it with them.
	const ovKey = (it: Item) => (it.kind === 'mine' ? `mine:${it.mine}` : it.kind === 'plugin' ? `plugin:${it.plugin}:${it.id}` : it.id);
	const customized = (it: Item) => !!overrides[ovKey(it)];
	const shownFile = (it: Item) => overrides[ovKey(it)] ?? it.file ?? BUILT_IN.find((b) => b.id === it.id);
	function resetTheme(it: Item) {
		clearOverride(ovKey(it));
		if (inUse(it)) setThemePick({});
		toasts.push(`${it.name} is back to the original`, 'ok');
	}
	const canRemove = (it: Item) => (it.kind === 'pack' && canManage) || it.kind === 'mine';
	// The gear: Share, Reset to original (only with changes) and Remove (never for built-ins).
	const gearItems = (it: Item): MenuItem[] => [
		{ label: 'Customize', icon: 'pencil', disabled: !it.file, onselect: () => customize(it) },
		{ label: t('accounts.theme.share'), icon: 'arrowUpRight', disabled: !it.file, onselect: () => share(it) },
		...(customized(it) ? [{ label: 'Reset to original', icon: 'refresh' as const, onselect: () => resetTheme(it) }] : []),
		...(canRemove(it) ? [{ kind: 'separator' as const }, { label: it.kind === 'mine' ? t('accounts.theme.delete') : t('accounts.theme.packRemove'), icon: 'trash' as const, destructive: true, disabled: !!busy, onselect: () => askRemove(it) }] : [])
	];
	// A list that cannot be read goes to the bell (where it can be read and cleared), once per reason, not as a banner on the page.
	$effect(() => {
		const reason = listFailed || list?.error || '';
		if (!reason || toldErrors.has(reason)) return;
		toldErrors.add(reason);
		toasts.record("Couldn't read the theme list", 'fail', { body: reason });
	});
	// Share shows the theme it was opened from; it does not switch the page to it.
	let shareFile = $state<ThemeFile | null>(null);
	function share(it: Item) {
		shareFile = shownFile(it) ?? it.file ?? null;
		modalOpen = false;
		sheet = 'share';
	}
	async function install(it: Item) {
		if (busy) return;
		if (it.repo) {
			busy = it.key;
			await wait(900);
			repoHave = new Set([...repoHave, it.id]);
			toasts.push(t('accounts.theme.packInstalled', { name: it.name }), 'ok');
			busy = '';
			return;
		}
		if (!it.row) return;
		busy = it.key;
		try {
			await api.post(`/theme-packs/${encodeURIComponent(it.id)}`);
			toasts.push(t(it.installed ? 'accounts.theme.packUpdated' : 'accounts.theme.packInstalled', { name: it.name }), 'ok');
		} catch (e) {
			toasts.push(t('accounts.theme.packFailed', { name: it.name }), 'fail', { body: message(e) });
		} finally {
			await reload();
			busy = '';
		}
	}
	async function updateAll() {
		for (const it of [...updates]) await install(it);
	}
	function askRemove(it: Item) {
		removing = it;
		removeOpen = true;
	}
	// Removing the theme in use puts HolyArrs back.
	async function remove() {
		const it = removing;
		removeOpen = false;
		if (!it || busy) return;
		busy = it.key;
		if (it.repo) {
			await wait(700);
			if (inUse(it)) switchTheme({ id: 'holyarrs', mine: 0, plugin: '' });
			repoHave = new Set([...repoHave].filter((x) => x !== it.id));
			toasts.push(t('accounts.theme.packRemoved', { name: it.name }), 'ok');
			busy = '';
			removing = null;
			return;
		}
		try {
			if (it.kind === 'mine') await dropOwnTheme(it.mine!);
			else await api.del(`/theme-packs/${encodeURIComponent(it.id)}`);
			if (inUse(it)) switchTheme({ id: 'holyarrs', mine: 0, plugin: '' });
			toasts.push(it.kind === 'mine' ? t('accounts.theme.deleted') : t('accounts.theme.packRemoved', { name: it.name }), 'ok');
		} catch (e) {
			toasts.push(t('accounts.theme.packRemoveFailed', { name: it.name }), 'fail', { body: message(e) });
		} finally {
			await reload();
			busy = '';
			removing = null;
			modalOpen = false;
		}
	}

	// The theme window: the Plugins window, fed a theme.
	const sel = $derived(items.find((i) => i.key === openKey) ?? null);
	function show(it: Item) {
		openKey = it.key;
		modalOpen = true;
	}
	async function focusTile(key: string) {
		await tick();
		document.querySelector<HTMLElement>(`[data-testid="theme-row"][data-id="${CSS.escape(key)}"] .open`)?.focus();
	}
	let copied = $state(false);
	async function copyContact(email: string) {
		try {
			if (!(await copyText(email))) throw new Error('copy');
			copied = true;
			setTimeout(() => (copied = false), 1600);
		} catch {
			toasts.push(email, 'ok');
		}
	}
	// MOCK (18732): themes.json has no downloads field yet (backend TODO, PR D), so a stable made-up count per theme stands in.
	function dlOf(it: Item): number {
		const real = (it.row as { downloads?: number } | undefined)?.downloads;
		if (real != null) return real;
		let h = 0;
		for (const c of it.key) h = (h * 31 + c.charCodeAt(0)) >>> 0;
		return 120 + (h % 9800);
	}
	// MOCK (18732): themes.json has no listed date or weekly count yet (backend TODO, PR D: add stats.listed and stats.week like plugins),
	// so each theme gets stable made-up values; New and Trending then follow the exact Plugins rules.
	function statsOf(it: Item): { listed: string; week: number } {
		const n = dlOf(it);
		const ago = n % 7 === 0 ? 3 : 30 + (n % 200);
		return { listed: new Date(Date.now() - ago * 864e5).toISOString().slice(0, 10), week: n % 97 };
	}
	const hotThemes = $derived(trendingIds(items.map((i) => ({ id: i.key, stats: statsOf(i) }) as unknown as Plugin)));
	const day = (d?: string) => (d ? shortDate(d, appLocale()) : '');
</script>

<svelte:window bind:innerWidth={vw} />

{#snippet thumb(it: Item, big = false)}
	<span class="thumb" class:big><ThemeMini k={it.key} file={shownFile(it)} {big} label={`${it.name} preview`} /></span>
{/snippet}

{#snippet by(it: Item)}
	<span class="by xs"><Avatar name={it.author} src={devPicture(it.author)} bare={isProject(it.author)} size={16} /><span class="bn" dir="auto">{it.author}</span></span>
{/snippet}

{#snippet stTags(it: Item, down = false)}
	<!-- One highlight at most: Trending wins over New (the Plugins rule). -->
	{#if isNew({ stats: statsOf(it) }) && !hotThemes.has(it.key)}<span class="tag new" data-testid={down ? 'theme-new-down' : 'theme-new'}>{t('plugins.tagNew')}</span>{/if}
	{#if hotThemes.has(it.key)}<span class="tag hot" data-testid={down ? 'theme-trending-down' : 'theme-trending'}>{t('plugins.tagTrending')}</span>{/if}
{/snippet}

{#snippet catChips(it: Item)}
	{#if mainCat(it)}<span class="cat">{mainCat(it)}</span>{/if}{#if it.kind === 'builtin'}<span class="bi">Built in</span>{/if}{#if customized(it)}<span class="bi cz">Customized</span>{/if}{@render modeTag(modeOf(it))}
{/snippet}

{#snippet modeTag(m: 'both' | 'dark' | 'light')}
	<span class="mtag" title={MODE_TIP[m]} aria-label={MODE_TIP[m]} role="img" data-testid="theme-mode-{m}">{#if m !== 'dark'}<Icon name="sun" size={12} />{/if}{#if m !== 'light'}<Icon name="moon" size={12} />{/if}</span>
{/snippet}

{#snippet dlChip(it: Item)}
	{@const dl = shortCount(dlOf(it), appLocale())}
	<span class="chip xs dlc" data-drop="1" title={t('plugins.downloads', { n: dl })} data-testid="theme-downloads"><span class="sr-only">{t('plugins.downloads', { n: dl })}</span><span class="dnum" aria-hidden="true"><Icon name="download" size={11} />{dl}</span></span>
{/snippet}

{#snippet footChips(it: Item)}
	<span class="chips" use:fitChips>
		<span class="chip xs mono vchip">{it.version}</span>
		{@render dlChip(it)}
		{#if it.size}<span class="chip xs" data-drop="1">{bytes(it.size)}</span>{/if}
		{#if it.updated}<span class="chip xs dchip" title="{t('plugins.factUpdated')} {date(it.updated + 'T12:00:00Z')}"><span class="dlong">{day(it.updated)}</span><span class="dshort">{numDate(it.updated, appLocale())}</span></span>{/if}
	</span>
{/snippet}

{#snippet cardAct(it: Item)}
	{#if busy === it.key}<span class="get step" role="status"><span class="spin" aria-hidden="true"></span>{t('accounts.theme.packInstall')}</span>
	{:else if it.needsApp}<span class="xs muted need nchip">{t('accounts.theme.packNeedsApp', { version: it.needsApp })}</span>
	{:else if !it.installed}<button type="button" class="get" aria-label={t('accounts.theme.packInstallName', { name: it.name })} disabled={!canManage || !!busy} onclick={() => install(it)} data-testid="theme-card-install"><Icon name="plus" size={14} />{t('accounts.theme.packInstall')}</button>
	{:else if it.update}<button type="button" class="get" aria-label={t('accounts.theme.packUpdateName', { name: it.name })} disabled={!canManage || !!busy} onclick={() => install(it)} data-testid="theme-card-update"><Icon name="download" size={14} />{t('accounts.theme.packUpdate')}</button>
	{:else if inUse(it)}<span class="get step" role="status" aria-label={`${it.name}: ${t('accounts.theme.inUse')}`} data-testid="theme-card-inuse"><Icon name="check" size={14} />{t('accounts.theme.inUse')}</span>
	{:else}<button type="button" class="get" aria-label={t('accounts.theme.packUseName', { name: it.name })} disabled={!it.file} onclick={() => use(it)} data-testid="theme-card-use"><Icon name="check" size={14} />{t('accounts.theme.packUse')}</button>{/if}
{/snippet}

{#snippet cardTile(it: Item)}
	<li class="tile card c9 s3 s4" class:picked={modalOpen && openKey === it.key} data-testid="theme-row" data-id={it.key}>
		<button type="button" class="open" aria-label={t('plugins.openDetails', { name: it.name })} onclick={() => show(it)}></button>
		{@render thumb(it)}
		<span class="cats">{@render catChips(it)}</span>
		<h2 class="pname" dir="auto">{it.name}</h2>
		<p class="one small" dir="auto">{about(it)}</p>
		{@render by(it)}
		{#if it.update}<span class="udot" role="img" aria-label={t('accounts.theme.packUpdate')}></span>{/if}
		<div class="ft">{@render footChips(it)}<span class="st">{@render cardAct(it)}{@render tools(it)}</span></div>
	</li>
{/snippet}

{#snippet largeTile(it: Item)}
	{@const who = it.kind === 'builtin' ? 'HolyArrs' : it.author}
	{@const desc = about(it)}
	<LargeCard label={t('plugins.openDetails', { name: it.name })} onopen={() => show(it)} picked={modalOpen && openKey === it.key} testid="theme-row" id={it.key}>
		{#snippet media()}<span class="lmedia"><ThemeMini k={it.key} file={shownFile(it)} big label={`${it.name} preview`} /></span>{/snippet}
		{#snippet name()}{it.name}{@render stTags(it)}{/snippet}
		{#snippet about()}{desc}{/snippet}
		{#snippet by()}<Avatar name={who} src={devPicture(who)} bare={isProject(who)} size={16} /><span class="bn" dir="auto">{who}</span>{/snippet}
		{#snippet chips()}{@render footChips(it)}{/snippet}
		{#snippet actions()}{@render cardAct(it)}{@render tools(it)}{/snippet}
		{#snippet extra()}{#if it.update}<span class="udot" role="img" aria-label={t('accounts.theme.packUpdate')}></span>{/if}{/snippet}
	</LargeCard>
{/snippet}

{#snippet miniTile(it: Item)}
	{@const who = it.kind === 'builtin' ? 'HolyArrs' : it.author}
	{@const desc = about(it)}
	<TileCard label={t('plugins.openDetails', { name: it.name })} onopen={() => show(it)} picked={modalOpen && openKey === it.key} testid="theme-row" id={it.key}>
		{#snippet icon()}<span class="pic tpic" style:--pic="64px"><ThemeMini k={it.key} file={shownFile(it)} label={`${it.name} preview`} /></span>{/snippet}
		{#snippet name()}{it.name}<span class="tin">{@render stTags(it)}</span>{/snippet}
		{#snippet about()}<span class="tdown" aria-hidden="true">{@render stTags(it, true)}</span><span class="otext">{desc}</span>{/snippet}
		{#snippet by()}<Avatar name={who} src={devPicture(who)} bare={isProject(who)} size={16} /><span class="bn" dir="auto">{who}</span>{/snippet}
		{#snippet chips()}<span class="chips" use:fitChips><span class="chip xs mono vchip">{it.version}</span>{@render dlChip(it)}</span>{/snippet}
		{#snippet actions()}{@render cardAct(it)}{@render tools(it)}{/snippet}
		{#snippet extra()}{#if it.update}<span class="udot" role="img" aria-label={t('accounts.theme.packUpdate')}></span>{/if}{/snippet}
	</TileCard>
{/snippet}

{#snippet bigTile(it: Item)}
	<li class="tile card big s3 s4" class:picked={modalOpen && openKey === it.key} data-testid="theme-row" data-id={it.key}>
		<button type="button" class="open" aria-label={t('plugins.openDetails', { name: it.name })} onclick={() => show(it)}></button>
		{@render thumb(it)}
		<div class="bhead"><h2 class="pname" dir="auto">{it.name}</h2><div class="bmeta">{@render by(it)}{@render catChips(it)}</div></div>
		<p class="full small" dir="auto">{about(it)}</p>
		<div class="bfoot">{@render footChips(it)}<span class="st">{@render cardAct(it)}{@render tools(it)}</span></div>
	</li>
{/snippet}

{#snippet row(it: Item)}
	{@const who = it.kind === 'builtin' ? 'HolyArrs' : it.author}
	{@const desc = about(it)}
	<ListRow label={t('plugins.openDetails', { name: it.name })} onopen={() => show(it)} picked={modalOpen && openKey === it.key} testid="theme-row" id={it.key}>
		{#snippet icon()}<span class="pic tpic" style:--pic="32px"><ThemeMini k={it.key} file={shownFile(it)} label={`${it.name} preview`} /></span>{/snippet}
		{#snippet name()}{it.name}{@render stTags(it)}{/snippet}
		{#snippet about()}{desc}{/snippet}
		{#snippet by()}<Avatar name={who} src={devPicture(who)} bare={isProject(who)} size={16} /><span class="bn" dir="auto">{who}</span>{/snippet}
		{#snippet ver()}<span class="mono">{it.version}</span><span class="dls" data-testid="theme-downloads">{t('plugins.downloads', { n: shortCount(dlOf(it), appLocale()) })}</span>{#if it.update}<span class="udot inl" role="img" aria-label={t('accounts.theme.packUpdate')}></span>{/if}{/snippet}
		{#snippet actions()}{@render cardAct(it)}{@render tools(it)}{/snippet}
	</ListRow>
{/snippet}

{#snippet tools(it: Item)}
	{#if it.installed && !it.needsApp}
		<span class="tools" data-testid="theme-customize"><Menu label={`More for ${it.name}`} variant="icon" icon="more" items={gearItems(it)} width={184} align="end" portal panelClass="tmenu" /></span>
	{/if}
{/snippet}

{#snippet acts(it: Item)}
	<span class="st">{@render cardAct(it)}{@render tools(it)}</span>
{/snippet}

<div class="settings-content hub" bind:clientWidth={pageWidth} data-testid="themes-hub">
	<div class="ptools" class:phone role="toolbar" aria-label="Theme tools">
		<span class="pfind"><DlFind bind:term={pluginScope.term} shown={shown.length} total={items.length} searchKey="" placeholder="Search themes" testid="themes-find" /></span>
		{#if vw < 768}{@render addBtn()}{@render pageTools()}{/if}
	</div>
	<ScrollRow class="tabs" label="Theme categories" testid="themes-tabs">
		<Chip label={t('plugins.tabAll')} selected={tab === 'all'} onclick={() => (tab = 'all')} />
		{#each tabs as c (c.id)}<Chip label={c.label} selected={tab === c.id} onclick={() => (tab = c.id)} />{/each}
	</ScrollRow>
	<div class="plist" role="region" aria-label="Themes">
		{#if !loaded && !shown.length}<p class="small muted">…</p>
		{:else if shown.length === 0}
			<EmptyState icon="search" title="No themes match" text={q ? `Nothing matches "${q}" by name or author.` : 'No themes in this group yet'} action={{ label: t('plugins.resetFilters'), onclick: () => ((pluginScope.term = ''), (tab = 'all'), (showOnly = 'all')) }} />
		{:else if view === 'list'}
			<ul class="lrows v1" data-testid="themes-list" use:arrowKeys>
				<li class="lhead xs muted" aria-hidden="true"><span></span><span>{t('plugins.sortName')}</span><span></span><span>Made by</span><span>{t('plugins.factVersion')}</span><span></span></li>
				{#each shown as it (it.key)}{@render row(it)}{/each}
			</ul>
		{:else}
			{#each sections as sec (sec.key)}
				{#if sec.title}<h2 class="sech">{sec.title}</h2>{/if}
				<ul class="tiles cards" class:large={view === 'large'} style:--cw={view === 'cards' ? '270px' : '320px'} data-testid="themes-grid" use:arrowKeys>
					{#each sec.list as it (it.key)}{#if view === 'large'}{@render largeTile(it)}{:else}{@render miniTile(it)}{/if}{/each}
				</ul>
				{#if !sec.list.length}<p class="none xs muted">None of yours in this group.</p>{/if}
			{/each}
		{/if}
	</div>
</div>

{#snippet addBtn()}
	<span class="cap" data-testid="themes-add"><IconButton icon="plus" label="Add a theme" onclick={() => (addOpen = true)} /></span>
{/snippet}

{#snippet pageTools()}
	<span class="cap" data-testid="themes-refresh"><IconButton icon="refresh" label="Refresh theme list" class="trefresh" disabled={refreshing} aria-busy={refreshing || undefined} onclick={refresh} /></span>
	<span class="cap" data-testid="themes-filter"><Menu label={t('plugins.filter')} variant="icon" icon="sliders" items={filterItems} width={220} align="end" /></span>
	<span class="cap" data-testid="themes-mode"><IconButton icon={modeNow.icon} label={modeNow.label} onclick={nextMode} /></span>
	{#if updates.length && canManage}<span class="cap" data-testid="themes-update-all">{#if phone}<IconButton icon="download" label={t('plugins.updateN', { n: updates.length })} disabled={!!busy} onclick={updateAll} />{:else}<Button icon="download" disabled={!!busy} onclick={updateAll}>{t('plugins.updateN', { n: updates.length })}</Button>{/if}</span>{/if}
{/snippet}

<!-- The theme window: the live preview, who made it and how to reach them, the version and About, and the actions. -->
<Sheet bind:open={modalOpen} size="lg" placement={phone ? 'full' : 'center'} title={sel?.name ?? ''} hideTitle onclose={() => void focusTile(openKey)}>
	{#if sel}
		{@const contact = contactOf(sel)}
		<div class="twin" data-testid="theme-detail" data-id={sel.key}>
			<div class="prev">{@render thumb(sel, true)}</div>
			<header class="thead">
				<div class="who">
					<h2 class="tname" dir="auto">{sel.name}</h2>
					<div class="tdevs small">
						{#if sel.author.toLowerCase() === 'holyarrs'}<a class="dev" href={devLink('HolyArrs')} target="_blank" rel="noopener noreferrer"><Avatar name="HolyArrs" src={devPicture('HolyArrs')} bare size={20} />HolyArrs</a>{:else}<span class="dev"><Avatar name={sel.author} src={devPicture(sel.author)} bare={isProject(sel.author)} size={20} />{sel.author}</span>{/if}
						{#if contact}{#if contact.startsWith('https://')}<a class="ct" href={contact} target="_blank" rel="noopener noreferrer"><Icon name="mail" size={14} />Contact</a>{:else}<button type="button" class="ct" title={contact} onclick={() => copyContact(contact)}><Icon name={copied ? 'check' : 'mail'} size={14} />{copied ? t('plugins.copied') : 'Contact'}</button>{/if}{/if}
					</div>
					<div class="xs muted tmeta">{#if mainCat(sel)}<span class="cat">{mainCat(sel)}</span>{/if}{#if sel.kind === 'builtin'}<span class="bi">Built in</span>{:else if sel.kind === 'pack' && sel.row?.source !== 'unsigned'}<span class="bi" data-testid="theme-signed">{t('plugins.signed')}</span>{/if}{#if customized(sel)}<span class="bi cz">Customized</span>{/if}{@render modeTag(modeOf(sel))}<span class="mono">Version {sel.version}</span></div>
				</div>
				<div class="tacts">{@render acts(sel)}</div>
				<span class="shut"><IconButton icon="x" label={t('ui.sheet.close')} variant="tinted" size="sm" tooltip={false} onclick={() => (modalOpen = false)} /></span>
			</header>
			<section class="tabout"><h3>Description</h3><p class="small" dir="auto">{aboutOf(sel)}</p></section>
		</div>
	{/if}
</Sheet>


<Sheet bind:open={removeOpen} size="sm" title={removing ? (removing.kind === 'mine' ? t('accounts.theme.deleteAsk', { name: removing.name }) : t('accounts.theme.packRemoveTitle', { name: removing.name })) : ''} description={removing?.kind === 'mine' ? '' : t('accounts.theme.packRemoveBody')}>
	<div class="confirm-actions">
		<Button variant="plain" onclick={() => (removeOpen = false)}>{t('accounts.theme.cancel')}</Button>
		<Button variant="destructive" onclick={remove} data-testid="theme-remove-confirm">{removing?.kind === 'mine' ? t('accounts.theme.delete') : t('accounts.theme.packRemove')}</Button>
	</div>
</Sheet>

<ThemeAddSheet bind:open={addOpen} bind:back={addBack} {canManage} {reload} starts={items.filter((i) => i.installed && i.file).map((i) => ({ key: i.key, name: i.name, file: shownFile(i) ?? i.file! }))} activeKey={selected} ownNames={ownThemes.list.map((o) => o.theme.name)} onstep={() => (sheet = 'ai')} oncreated={(r) => ((editFile = r.theme), (editInfo = { name: r.theme.name, author: r.theme.author || session.s.name, cats: [], builtin: false, customized: false, version: r.theme.version, owned: true, modes: r.theme.light && r.theme.dark ? 'both' : r.theme.dark ? 'dark' : 'light' }), (editLive = false), (editKey = `mine:${r.id}`), (editMine = r.id), (editCopy = false), (editBlurb = r.theme.description ?? ''), (editing = true))} />
<ThemeEditor bind:open={editing} copy={editCopy} blurb={editBlurb} file={editFile} info={editInfo} live={editLive} key={editKey} mineId={editMine} />
<ThemeSheets bind:show={sheet} onback={() => ((sheet = ''), (addBack = 'ai'), (addOpen = true))} onimport={() => ((sheet = ''), (addBack = 'import-ai'), (addOpen = true))} sharing={sheet === 'share' ? (shareFile ?? activeTheme()) : null} />

<style>
	/* Copied from the Plugins page (routes/add-ons/+page.svelte): toolbar, chips, cards, large tiles and list rows. */
	.hub { container-type: inline-size; }
	.ptools { position: relative; z-index: 2; grid-column: 1 / -1; display: flex; flex-wrap: nowrap; align-items: center; gap: 8px; }
	.ptools :global(.dlfind) { flex: 1 1 260px; min-width: 0; }
	.ptools.phone { flex-wrap: wrap; }
	.ptools.phone :global(.dlfind) { flex: 1 1 100%; }
	.pfind { display: contents; }
	@media (min-width: 768px) { .ptools { display: none; } }
	.cap { display: flex; flex: none; align-items: center; gap: 2px; height: 52px; box-sizing: border-box; padding: 3px; border: 1px solid var(--line); border-radius: calc(14px * var(--radius-scale, 1)); background: color-mix(in srgb, var(--surface-1) 72%, transparent); -webkit-backdrop-filter: blur(18px) saturate(1.4); backdrop-filter: blur(18px) saturate(1.4); box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.06), 0 6px 20px -10px rgb(0 0 0 / 0.35); }
	.cap :global(.ui-ibtn), .cap :global(.trigger) { width: 44px; height: 44px; border-radius: var(--r-btn); }
	:global(:is(.btools, .blead)) .cap { height: 44px; padding: 0; border: 1px solid transparent; border-radius: var(--r-pill); background: color-mix(in srgb, var(--surface-2) 70%, transparent); -webkit-backdrop-filter: saturate(180%) blur(20px); backdrop-filter: saturate(180%) blur(20px); box-shadow: 0 8px 24px rgb(0 0 0 / 0.18), 0 0 0 0.5px color-mix(in srgb, var(--text) 14%, transparent); }
	:global(:is(.btools, .blead)) .cap :global(.ui-ibtn), :global(:is(.btools, .blead)) .cap :global(.trigger) { width: 44px; height: 44px; border-radius: var(--r-pill); }
	:global(:is(.btools, .blead)) .cap :global(.ui-btn) { height: 42px; padding-inline: 16px; border: 0; border-radius: var(--r-pill); background: none; box-shadow: none; }
	.ptools .cap :global(.ui-btn) { height: 44px; border-radius: var(--r-btn); }
	:global(.ui-srow.tabs) { grid-column: 1 / -1; margin-block: calc(var(--s-1) * -1); }
	.plist { grid-column: 1 / -1; outline: none; container-type: inline-size; }
	.sech { margin: var(--s-4) 0 var(--s-1); font-size: 15px; font-weight: 600; letter-spacing: normal; }
	.sech:first-child { margin-top: 0; }

	.tiles { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--s-3); }
	.tiles.cards { padding: 12px 8px 16px; margin-inline: -8px; grid-template-columns: repeat(auto-fill, minmax(min(var(--cw), 100%), 1fr)); align-items: stretch; }
	.tiles.cards.large { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--s-4); }
	@container (max-width: 640px) { .tiles.cards.large { grid-template-columns: minmax(0, 1fr); } }
	.tile { position: relative; min-width: 0; margin: 0; } /* MOCK (18732): a stray list gap pushed every card after the first down; all cards share one top. */
	.card.big .bfoot, .card.c9 .ft { margin-top: auto; }
	.open { position: absolute; inset: 0; z-index: 0; border: 0; padding: 0; background: none; border-radius: inherit; cursor: pointer; outline: none; }
	.pic { flex: none; width: var(--pic); height: var(--pic); border-radius: calc(var(--pic) * 0.23); object-fit: contain; pointer-events: none; }
	.pname { margin: 0; font: var(--t-headline); font-size: 15px; font-weight: 600; letter-spacing: normal; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.one { margin: 2px 0 0; color: var(--text-muted); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
	.by { display: inline-flex; align-items: center; gap: 6px; margin: 0; color: var(--text-muted); min-width: 0; overflow: hidden; white-space: nowrap; }
	.bn { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.cat { justify-self: start; display: inline-flex; align-items: center; height: 20px; padding: 0 8px; border-radius: var(--r-pill); background: color-mix(in srgb, var(--accent) 16%, var(--surface-2)); color: var(--text); font-size: 11px; font-weight: 600; line-height: 1; white-space: nowrap; }
	.tag { display: inline-flex; align-items: center; height: 18px; margin-left: 6px; padding: 0 7px; border-radius: var(--r-pill); font-size: 11px; font-weight: 600; vertical-align: 2px; background: color-mix(in srgb, var(--accent) 16%, var(--surface-2)); color: var(--text); }
	.dls { color: var(--text-muted); white-space: nowrap; }

	.card { display: grid; align-items: center; align-content: start; gap: 4px var(--s-2); padding: var(--s-3); overflow: hidden; }
	.card > :not(.open) { position: relative; pointer-events: none; min-width: 0; }
	.card .st { pointer-events: auto; z-index: 1; justify-self: end; display: inline-flex; }
	.card .pname { grid-area: nm; white-space: normal; overflow-wrap: anywhere; line-height: 20px; height: 40px; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; }
	.card .one { grid-area: ds; margin: 0; line-height: 18px; height: 36px; }
	.card .cats { grid-area: ct; display: flex; align-items: center; gap: 6px; min-width: 0; } .card .by { grid-area: by; }
	/* The large tile: the name on its own line, then the author and the badges in one row that wraps, so nothing overlaps. */
	.card.big .bhead .pname, .card.big .bhead .by, .card.big .bhead .cat { grid-area: auto; }
	.bmeta { display: flex; flex-wrap: wrap; align-items: center; gap: 6px var(--s-2); min-width: 0; }
	.tools { display: inline-flex; align-items: center; gap: 8px; }
	.st { display: inline-flex; align-items: center; gap: 8px; }
	.tools :global(.ui-ibtn), .tools :global(.trigger) { width: 32px; height: 32px; border-radius: 50%; background: var(--surface-2); color: var(--text); }
	.tools :global(.ui-ibtn:hover), .tools :global(.trigger:hover) { background: var(--surface-3, var(--line)); }
	.tools :global(.ui-ibtn:focus-visible), .tools :global(.trigger:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
	@media (max-width: 767px), (pointer: coarse) { .tools :global(.ui-ibtn), .tools :global(.trigger) { width: 44px; height: 44px; } .st .get { height: 44px; } }
	.bi.cz { box-shadow: none; background: color-mix(in srgb, var(--accent) 18%, transparent); color: var(--text); }
	.bi { display: inline-flex; align-items: center; height: 20px; padding: 0 8px; border-radius: var(--r-pill); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); font-size: 11px; font-weight: 600; line-height: 1; white-space: nowrap; }
	.c9 { grid-template-columns: minmax(0, 1fr); grid-template-areas: 'th' 'ct' 'nm' 'ds' 'by' 'ft'; }
	/* MOCK 18732: the live mini-render on top of each card, 16:9. */
	.thumb { grid-area: th; display: block; min-width: 0; border-radius: calc(14px * var(--radius-scale, 1)); overflow: hidden; box-shadow: 0 0 0 1px var(--line), 0 8px 20px -12px rgb(0 0 0 / 0.5); }
	.card.c9 .thumb { margin-bottom: 8px; }
	.card.big .thumb { margin: 0 calc(-1 * var(--s-4)); border-radius: 0; box-shadow: none; }
	.thumb.big { border-radius: var(--r-card); }
	/* Cards view: the shared add-on card; the icon spot is a square crop of the live preview. */
	.tpic { display: block; position: relative; overflow: hidden; background: var(--surface-2); }
	.tpic :global(.tmini) { position: absolute; top: 0; left: 50%; width: calc(var(--pic) * 16 / 9); translate: -50% 0; }
	.lmedia { display: block; width: 100%; height: 100%; }
	.lmedia :global(.tmini) { width: 100%; height: 100%; }
	.chips .dlc { flex: none; text-overflow: clip; }
	.chips .dnum { display: inline-flex; align-items: center; gap: 3px; }
	.tdown { display: none; }
	:global(.card.tagdown) .tin { display: none; }
	:global(.card.tagdown) .tdown { display: flex; height: 18px; align-items: center; }
	:global(.card.tagdown) .tdown .tag:first-child { margin-left: 0; }
	:global(.card.tagdown) .otext { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 1; line-clamp: 1; overflow: hidden; }
	.card.c9 .ft { grid-area: ft; display: flex; align-items: center; justify-content: space-between; gap: 8px; min-width: 0; }
	.card.s3 { border-radius: calc(22px * var(--radius-scale, 1)); padding: 16px; background: var(--surface-1); box-shadow: inset 0 0 0 5px var(--surface-2), inset 0 0 0 6px var(--line), inset 0 7px 0 -1px rgb(255 255 255 / 0.05), 0 0 0 1px var(--line), 0 14px 32px -20px rgb(0 0 0 / 0.45); }
	.card.s4 { background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 12%, var(--surface-1)) 0%, var(--surface-1) 45%); }
	.card.s3 :global(.pic) { box-shadow: 0 0 0 1px rgb(0 0 0 / 0.08), 0 4px 10px -4px rgb(0 0 0 / 0.35); }
	.card { transition: box-shadow 200ms ease, background-color 200ms ease; }
	.card:is(:hover, :has(.open:focus-visible)) { z-index: 2; box-shadow: 0 0 0 1.5px color-mix(in srgb, var(--accent) 70%, transparent), 0 0 28px -4px color-mix(in srgb, var(--accent) 45%, transparent); }
	.card:has(.open:focus-visible) { outline: 2px solid var(--focus, var(--accent)); outline-offset: 3px; }
	.card > .udot { position: absolute; top: 12px; right: 12px; width: 9px; height: 9px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 2px var(--surface-1); }
	.udot.inl { display: inline-block; width: 7px; height: 7px; margin-left: 6px; border-radius: 50%; background: var(--accent); vertical-align: middle; }

	.card.big { display: flex; flex-direction: column; align-items: stretch; gap: var(--s-3); padding: 0 var(--s-4) var(--s-4); }
	.bhead { display: grid; grid-template-columns: minmax(0, 1fr); gap: 6px; min-width: 0; }
	.card.big .bhead .pname { grid-column: 1 / -1; font-size: 18px; line-height: 24px; }
	.card.big .full { margin: 0; color: var(--text-muted); line-height: 20px; }
	.bfoot { display: flex; flex-wrap: nowrap; align-items: center; gap: var(--s-2); min-width: 0; }
	.chips { flex: 1 1 auto; min-width: 0; display: flex; flex-wrap: nowrap; gap: 4px; height: 22px; overflow: hidden; }
	.chips .chip { flex: none; display: inline-block; height: 22px; line-height: 22px; padding: 0 6px; font-size: 11px; border-radius: var(--r-pill); background: var(--surface-2); color: var(--text-muted); white-space: nowrap; }
	.chips .dshort, .chips:global(.sdate) .dlong { display: none; }
	.chips:global(.sdate) .dshort { display: inline; }
	.chips :global(.chip[hidden]) { display: none; }
	.ft .st, .bfoot .st { flex: none; max-width: 60%; margin-inline-start: auto; }
	.st .nchip { display: inline-block; height: 22px; line-height: 22px; padding: 0 8px; border-radius: var(--r-pill); background: var(--surface-2); }

	.lrows { list-style: none; margin: 0; padding: 4px; display: grid; gap: 6px; }
	.lhead { display: grid; gap: var(--s-3); padding: 0 14px; grid-template-columns: 32px minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr) minmax(150px, 1fr) 96px; }
	@container (max-width: 560px) {
		.lhead { display: none; }
	}
	.get { display: inline-flex; align-items: center; justify-content: center; gap: 5px; height: 32px; padding: 0 14px; border: 0; border-radius: var(--r-pill); background: var(--accent-fill, var(--accent)); color: var(--on-accent, #fff); font: inherit; font-size: 13px; font-weight: 600; white-space: nowrap; cursor: pointer; }
	.get:hover:not(:disabled) { filter: brightness(1.08); }
	.get:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
	.get:disabled { opacity: 0.55; cursor: default; }
	.get.step { cursor: default; color: var(--ok-text, var(--text)); background: transparent; box-shadow: inset 0 0 0 1px var(--line); filter: none; }
	.need { color: var(--text-muted); }
	.spin { width: 12px; height: 12px; border-radius: 50%; border: 2px solid currentColor; border-right-color: transparent; animation: pspin 0.8s linear infinite; }
	@keyframes pspin { to { transform: rotate(360deg); } }
	@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
	/* The refresh arrow turns while the list is fetched, as on Plugins. */
	:global(.trefresh[aria-busy='true'] svg) { animation: tspin 0.9s linear infinite; }
	@keyframes tspin { to { transform: rotate(1turn); } }
	@media (prefers-reduced-motion: reduce) { :global(.trefresh[aria-busy='true'] svg) { animation: none; } }
	.confirm-actions { display: flex; justify-content: flex-end; gap: var(--s-2); margin-top: var(--s-4); }
	/* The theme window. */
	.twin { display: grid; gap: var(--s-4); min-width: 0; }
	.thead { display: flex; align-items: flex-start; gap: var(--s-3); min-width: 0; }
	.thead .who { display: grid; gap: 6px; min-width: 0; flex: 1; }
	.tname { margin: 0; font: var(--t-headline); font-size: 22px; font-weight: 650; overflow-wrap: anywhere; }
	.tdevs { display: flex; flex-wrap: wrap; align-items: center; gap: 6px var(--s-3); }
	.dev { display: inline-flex; align-items: center; gap: 6px; color: var(--text); text-decoration: none; }
	a.dev:hover { text-decoration: underline; }
	.ct { display: inline-flex; align-items: center; gap: 5px; height: 26px; padding: 0 10px; border: 0; border-radius: var(--r-pill); background: var(--surface-2); box-shadow: 0 0 0 1px var(--line); color: var(--text); font: inherit; font-size: 12px; text-decoration: none; cursor: pointer; }
	.tmeta { display: flex; flex-wrap: wrap; align-items: center; gap: 6px var(--s-2); }
	.shut { flex: none; }
	.thead .tacts { flex: none; margin-inline-start: auto; align-self: flex-start; }
	.tacts { display: flex; flex-wrap: wrap; gap: var(--s-2); }
	.tacts :global(.ui-btn) { height: 32px; min-height: 32px; padding: 0 14px; border-radius: var(--r-pill); font-size: 13px; font-weight: 600; }
	.tabout { display: grid; gap: var(--s-2); }
	.tabout h3 { margin: 0; font-size: 12px; font-weight: 600; color: var(--text-muted); }
	.tabout p { margin: 0; overflow-wrap: anywhere; }
	/* The theme window's extra part: the preview beside light/dark and accent. */
	/* No icon in the theme window: the live preview is the picture. */
	:global(.ui-sheet:has(.wextra .thumb.big) .dhead > .pic) { display: none; }
	:global(.ui-sheet.lg:has(.info.pv11)) { --w: 760px; }

	/* MOCK (18732) symmetry pass. Scale: 4 8 12 16 24 32. Radii: cards --r-modal, rows --r-card, thumbs = card radius − 16px padding, tags/pills --r-pill.
	   Controls: 32 (tools, Use, close), 36 (editor footer), 44 (touch). Tags 20. Icons in 32px buttons 16. */
	.card.s3 { border-radius: var(--r-modal); }
	.card.c9 .thumb { border-radius: max(4px, calc(var(--r-modal) - 16px)); }
	.card.c9 .ft { margin-top: 4px; }
	.tiles.cards:not(.large) { grid-auto-rows: 1fr; }
	.cat, .bi, .bi.cz { height: 20px; padding: 0 8px; border-radius: var(--r-pill); background: transparent; box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); font-size: 11px; font-weight: 600; line-height: 20px; }
	.chips .chip { height: 20px; line-height: 20px; }
	.tools :global(svg), .get :global(svg) { width: 16px; height: 16px; }
	.lrows { gap: var(--s-2); }
	.lhead { padding-inline: var(--s-4); column-gap: var(--s-3); }
	@container (min-width: 561px) { .lhead { grid-template-columns: 96px minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1fr) 168px; } }
	.ct { height: auto; padding: 0; background: none; box-shadow: none; color: var(--accent-text); font-weight: 600; }
	.ct:hover { text-decoration: underline; }
	:global(.ui-sheet:has(.twin)) :global(.body) { padding: 20px 9px var(--s-6); scrollbar-gutter: stable both-edges; } /* 9px + the 15px gutter on each side = 24px, both sides alike */ /* the hidden title row adds 4px on top */
	@media (max-width: 560px) { :global(.ui-sheet:has(.twin)) :global(.body) { padding: 12px var(--s-4) var(--s-4); } }
	.mtag { flex: none; display: inline-flex; align-items: center; justify-content: center; gap: 2px; height: 20px; padding: 0 6px; margin-inline-start: auto; border-radius: var(--r-pill); box-shadow: inset 0 0 0 1px var(--line-strong); color: var(--text-muted); }
	.none { margin: 0 0 var(--s-4); }
	/* The card's More menu: a compact, solid popover (portalled so the card's blur and clipping never touch it). */
	.get, .tools { user-select: none; -webkit-user-select: none; }
</style>
