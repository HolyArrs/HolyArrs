<script lang="ts">
	import { ask } from '#lib/ui/ask.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { folderExample } from '#lib/setup/index.ts';
	import { SkSettings } from '#lib/ui/sk/index.ts';
	import Field from '#lib/ui/Field.svelte';
	import SettingsCard from '#lib/ui/SettingsCard.svelte';
	import PageHeader from '#lib/ui/PageHeader.svelte';
	import Button from '#lib/ui/Button.svelte';
	import FormActions from '#lib/ui/FormActions.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import Menu from '#lib/ui/Menu.svelte';
	import TagInput from '#lib/ui/TagInput.svelte';
	import { forgetTags, switchDropped } from '#lib/ui/tags.ts';
	import Sheet from '#lib/ui/Sheet.svelte';
	import './library-folders-extras.css';
	import { onMount, tick } from 'svelte';
	import { api, ApiError } from '#lib/core/api.ts';
	import { recheckSettingsStatus } from '#lib/alerts/index.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { FileCheck, FolderOtherDrive, FolderProcess, LibraryFolderGroups, SavedTrailersCard, StorageGroups, freeParts, kindWord, sizeParts, folderMissing, qualityFor, qualityBody, qualityValue, qualityChoices, defaultChoice, savedDefaults } from '#lib/mediafiles/index.ts';
	import type { TitleDefaults } from '#lib/mediafiles/index.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { bytes, dateTime, folderHealth, tone } from '#lib/core/format.ts';
	import type { LibraryFolder, PickRulesView } from '#lib/core/types.ts';

	let folders = $state<LibraryFolder[]>([]);
	let loaded = $state(false);
	// Quality sets, for each folder's own quality. Left empty (and the choice hidden) when they cannot be read.
	let rules = $state<PickRulesView[]>([]);
	// The saved Movies and TV defaults name the set a folder with no quality of its own hands on.
	let titleDefaults = $state<TitleDefaults | null>(null);
	const canEdit = $derived(session.can('settings'));
	let error = $state('');

	// "+ Add library" on the Libraries page opens the form straight away.
	let adding = $state(typeof location !== 'undefined' && new URLSearchParams(location.search).has('add'));
	let path = $state('');
	let label = $state('');
	let kind = $state<'movie' | 'show' | 'music'>('movie');
	let quality = $state('');
	let newTags = $state<string[]>([]);
	let onlyTagged = $state(false);
	// Look only: set when adding, so a read-only share never shows as broken first.
	let addLookOnly = $state(false);
	// Taking the last tag away turns "only these tags" off; the form and the row say so until a tag is there again or the form is done.
	let addDropped = $state(false);
	let rowDropped = $state<number[]>([]);
	function setNewTags(v: string[]) {
		if (switchDropped({ tags: newTags, only: onlyTagged }, v)) (addDropped = true), (onlyTagged = false);
		else if (v.length) addDropped = false;
		newTags = v;
	}
	let formError = $state('');
	let saving = $state(false);
	let addButton = $state<HTMLElement | null>(null);
	// Cancel, Escape, the close button and a click outside all end here. The dialog puts focus back on the button that opened it;
	// when that button is gone (the empty page's button, once the first folder is added), the one above the list takes it.
	function addClosed() {
		formError = '';
		addDropped = false;
		if (document.activeElement && document.activeElement !== document.body) return;
		void tick().then(() => addButton?.querySelector('button')?.focus());
	}

	// The folder whose settings are open. It stays set while the sheet plays its closing animation.
	let folderOpen = $state(false);
	let shownId = $state<number | null>(null);
	const shown = $derived(folders.find((f) => f.id === shownId) ?? null);
	function openFolder(f: LibraryFolder) {
		if (shownId !== f.id) (editing = null), (moving = null), (moveError = '');
		shownId = f.id;
		folderOpen = true;
	}
	// The dialog puts focus back on the card that opened it; opened from a link (or the folder was removed) the card or the add button takes it.
	function folderClosed() {
		editing = null;
		moving = null;
		moveError = '';
		if (document.activeElement && document.activeElement !== document.body) return;
		const id = shownId;
		void tick().then(() => ((id !== null && document.querySelector<HTMLElement>(`#folder-${id} .open`)) || addButton?.querySelector('button'))?.focus());
	}

	let editing = $state<number | null>(null);
	let editLabel = $state('');
	let busyId = $state<number | null>(null);

	// Change path: the files were already moved; the server checks each one and moves nothing.
	let moving = $state<number | null>(null);
	let movePath = $state('');
	let moveError = $state('');
	let moveBusy = $state(false);
	function openMove(f: LibraryFolder) {
		moving = moving === f.id ? null : f.id;
		movePath = f.path;
		moveError = '';
	}
	async function changePath(f: LibraryFolder) {
		moveError = '';
		const p = movePath.trim();
		if (!p) {
			moveError = t('settings.libraryFolders.pathNeeded');
			return;
		}
		if (p === f.path) {
			moving = null;
			return;
		}
		moveBusy = true;
		busyId = f.id;
		try {
			const n = await api.put<LibraryFolder>(`/library-folders/${f.id}/path`, { path: p });
			took(n);
			moving = null;
			toasts.push(t('settings.libraryFolders.pathChanged'), n.health === 'ok' ? 'ok' : 'info', { body: n.health === 'ok' ? undefined : folderHealth(n.health) });
		} catch (err) {
			moveError = folderMissing(err, p, f.kind) ?? message(err);
		} finally {
			moveBusy = false;
			busyId = null;
		}
	}

	// Extra import folders: where Import files by hand may also read.
	let extraText = $state('');
	// Watched folders: new files there are imported on their own.
	let watchText = $state('');
	let extraLoaded = $state(false);
	let extraError = $state('');
	let extraSaving = $state(false);
	const canSaveExtra = $derived(session.can('users'));
	// Subtitle files brought along on import: off with srt until turned on.
	let side = $state<{ on: boolean; types: string[] } | null>(null);
	let sideTypes = $state('srt');
	let sideError = $state('');
	let sideSaving = $state(false);
	const canSaveSide = $derived(session.can('settings'));
	async function loadSide() {
		try {
			side = await api.get<{ on: boolean; types: string[] }>('/settings/side-files');
			sideTypes = side.types.join(', ');
		} catch {
			side = null; // No settings permission: the card stays hidden.
		}
	}
	async function saveSide(e: SubmitEvent) {
		e.preventDefault();
		if (!side) return;
		sideError = '';
		sideSaving = true;
		try {
			const types = sideTypes.split(/[\s,]+/).map((x) => x.trim()).filter(Boolean);
			side = await api.put<{ on: boolean; types: string[] }>('/settings/side-files', { on: side.on, types });
			sideTypes = side.types.join(', ');
			toasts.push(t('settings.libraryFolders.importSaved'), 'ok');
		} catch (err) {
			sideError = message(err);
		} finally {
			sideSaving = false;
		}
	}

	async function load() {
		try {
			folders = (await api.get<{ library_folders: LibraryFolder[] }>('/library-folders')).library_folders;
			error = '';
			// A link to #folder-ID (from a Library card) opens that folder's settings.
			const linked = !loaded && /^#folder-(\d+)$/.exec(location.hash);
			const f = linked ? folders.find((x) => x.id === Number(linked[1])) : undefined;
			if (f) openFolder(f);
		} catch (e) {
			error = message(e);
		} finally {
			loaded = true;
		}
	}
	async function loadRules() {
		try {
			rules = (await api.get<{ pick_rules: PickRulesView[] }>('/pick-rules')).pick_rules;
		} catch {
			rules = [];
		}
	}
	async function loadExtra() {
		try {
			const f = await api.get<{ extra_folders: string[]; watch_folders?: string[] }>('/settings/import-folders');
			extraText = f.extra_folders.join('\n');
			watchText = (f.watch_folders ?? []).join('\n');
			extraLoaded = true;
		} catch {
			extraLoaded = false; // No settings permission: the card stays hidden.
		}
	}
	onMount(() => {
		void load();
		void loadRules();
		void savedDefaults.load().then((d) => (titleDefaults = d));
		void loadExtra();
		void loadSide();
	});

	async function saveExtra(e: SubmitEvent) {
		e.preventDefault();
		extraError = '';
		extraSaving = true;
		try {
			const lines = (v: string) => v.split('\n').map((l) => l.trim()).filter(Boolean);
			const f = await api.put<{ extra_folders: string[]; watch_folders?: string[] }>('/settings/import-folders', { extra_folders: lines(extraText), watch_folders: lines(watchText) });
			extraText = f.extra_folders.join('\n');
			watchText = (f.watch_folders ?? []).join('\n');
			toasts.push(t('settings.libraryFolders.importSaved'), 'ok');
		} catch (err) {
			extraError = message(err);
		} finally {
			extraSaving = false;
		}
	}

	async function add(e: SubmitEvent) {
		e.preventDefault();
		formError = '';
		if (!path.trim()) {
			formError = t('settings.libraryFolders.pathNeeded');
			return;
		}
		saving = true;
		try {
			const f = await api.post<LibraryFolder>('/library-folders', { path: path.trim(), kind, label: label.trim(), new_title_tags: newTags, only_tagged_sources: newTags.length > 0 && onlyTagged, look_only: addLookOnly, ...(quality ? qualityBody(quality) : {}) });
			folders = [...folders, f];
			path = '';
			label = '';
			kind = 'movie';
			quality = '';
			newTags = [];
			onlyTagged = false;
			addLookOnly = false;
			addDropped = false;
			forgetTags();
			adding = false;
			void recheckSettingsStatus('library_folder');
			toasts.push(t('settings.libraryFolders.added'), f.health === 'ok' ? 'ok' : 'info', { body: f.health === 'ok' ? undefined : folderHealth(f.health) });
		} catch (err) {
			formError = folderMissing(err, path, kind) ?? message(err);
		} finally {
			saving = false;
		}
	}

	// Takes a row the server sent back after another kind of save. The tag choices on screen stay: their own saves look after them, and one may still be on its way.
	let checking = $state<LibraryFolder | null>(null);
	const took = (n: LibraryFolder) => (folders = folders.map((x) => (x.id === n.id ? { ...n, new_title_tags: x.new_title_tags, only_tagged_sources: x.only_tagged_sources } : x)));

	async function recheck(f: LibraryFolder) {
		busyId = f.id;
		try {
			const n = await api.post<LibraryFolder>(`/library-folders/${f.id}/check`);
			took(n);
			toasts.push(t('settings.libraryFolders.checked'), n.health === 'ok' ? 'ok' : 'info', { body: folderHealth(n.health) });
			void recheckSettingsStatus('library_folder');
		} catch (err) {
			toasts.push(t('settings.libraryFolders.checkFailed'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	async function saveLabel(f: LibraryFolder) {
		busyId = f.id;
		try {
			const n = await api.put<LibraryFolder>(`/library-folders/${f.id}`, { label: editLabel.trim() });
			took(n);
			editing = null;
		} catch (err) {
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	// Shows the choice at once and puts the old one back when the save fails.
	async function setQuality(f: LibraryFolder, id: number) {
		const was = f.default_pick_rules_id;
		if ((was ?? 0) === id) return;
		const put = (v: number | null) => (folders = folders.map((x) => (x.id === f.id ? { ...x, default_pick_rules_id: v } : x)));
		put(id || null);
		busyId = f.id;
		try {
			const n = await api.put<LibraryFolder>(`/library-folders/${f.id}`, qualityBody(id));
			took(n);
		} catch (err) {
			put(was);
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	// Audio languages for new titles: saved when the field is left; a refused list puts the saved one back.
	async function saveAudio(f: LibraryFolder, el: HTMLInputElement) {
		const codes = el.value.split(/[\s,;]+/).map((c) => c.trim().toLowerCase()).filter(Boolean);
		busyId = f.id;
		try {
			const n = await api.put<LibraryFolder>(`/library-folders/${f.id}`, { new_title_audio: codes });
			took(n);
			el.value = (n.new_title_audio ?? []).join(', ');
		} catch (err) {
			el.value = (f.new_title_audio ?? []).join(', ');
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	// Each change is saved at once. A folder's saves go one after another and each sends the newest choices, so the last one made is the one kept; when the newest one fails, the row shows what the server has.
	const tagSeq = new Map<number, number>();
	const tagQueue = new Map<number, Promise<void>>();
	function saveFolderTags(f: LibraryFolder, patch: { new_title_tags?: string[]; only_tagged_sources?: boolean }) {
		const id = f.id;
		const mine = (tagSeq.get(id) ?? 0) + 1;
		tagSeq.set(id, mine);
		const typed = patch.new_title_tags;
		if (typed) {
			const dropped = switchDropped({ tags: f.new_title_tags ?? [], only: !!f.only_tagged_sources }, typed);
			if (dropped) patch = { ...patch, only_tagged_sources: false };
			if (dropped || typed.length) rowDropped = dropped ? [...rowDropped, id] : rowDropped.filter((x) => x !== id);
		}
		folders = folders.map((x) => (x.id === id ? { ...x, ...patch } : x));
		const run = async () => {
			const cur = folders.find((x) => x.id === id);
			if (!cur) return;
			try {
				const n = await api.put<LibraryFolder>(`/library-folders/${id}`, { new_title_tags: cur.new_title_tags ?? [], only_tagged_sources: !!cur.only_tagged_sources });
				if (mine === tagSeq.get(id)) folders = folders.map((x) => (x.id === id ? { ...x, new_title_tags: n.new_title_tags ?? [], only_tagged_sources: !!n.only_tagged_sources } : x));
				forgetTags();
			} catch (err) {
				if (mine === tagSeq.get(id)) {
					try {
						const all = (await api.get<{ library_folders: LibraryFolder[] }>('/library-folders')).library_folders;
						const real = all.find((x) => x.id === id);
						if (real && mine === tagSeq.get(id)) {
							folders = folders.map((x) => (x.id === id ? { ...x, new_title_tags: real.new_title_tags ?? [], only_tagged_sources: !!real.only_tagged_sources } : x));
							// The row shows what the server holds again, so the line about the switch no longer applies.
							rowDropped = rowDropped.filter((x) => x !== id);
						}
					} catch {
						// The error below already tells the person the save failed.
					}
				}
				toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
			}
		};
		tagQueue.set(id, (tagQueue.get(id) ?? Promise.resolve()).then(run));
	}

	// Copying on purpose (downloads and media on separate disks): the folder then counts as fine.
	const copiesOk = (f: LibraryFolder) => f.health === 'no_hardlink' && !!f.copies_expected;
	// Look only: nothing is written there, so writes and hardlinks do not matter.
	const lookOk = (f: LibraryFolder) => !!f.look_only && f.health !== 'missing';
	const rowTone = (f: LibraryFolder) => (copiesOk(f) || lookOk(f) ? 'ok' : tone(f.health));
	const rowHealth = (f: LibraryFolder) => (f.other_drive ? t('settings.libraryFolders.otherDriveState') : lookOk(f) ? t('settings.libraryFolders.lookOnlyState') : copiesOk(f) ? t('settings.libraryFolders.copiesExpectedState') : f.health === 'ok' ? t('settings.libraryFolders.stateInstant') : folderHealth(f.health));
	// The one /data folder layout that makes imports instant.
	const copiesDoc = 'https://docs.holyarrs.com/start/folders/';
	async function setCopies(f: LibraryFolder, on: boolean) {
		busyId = f.id;
		try {
			const n = await api.put<LibraryFolder>(`/library-folders/${f.id}`, { copies_expected: on });
			took(n);
			// The folder checks run again, so the warning and the menu dot follow at once.
			void recheckSettingsStatus('library_folder');
		} catch (err) {
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	async function setLookOnly(f: LibraryFolder, on: boolean) {
		busyId = f.id;
		try {
			let n = await api.put<LibraryFolder>(`/library-folders/${f.id}`, { look_only: on });
			// Check the folder again either way: off tests writes and hardlinks, on reads the free space back.
			n = await api.post<LibraryFolder>(`/library-folders/${f.id}/check`);
			took(n);
			void recheckSettingsStatus('library_folder');
		} catch (err) {
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	// Flat changes only the setting: no file moves either way.
	async function setFlat(f: LibraryFolder, on: boolean) {
		busyId = f.id;
		try {
			took(await api.put<LibraryFolder>(`/library-folders/${f.id}`, { flat: on }));
		} catch (err) {
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}

	// Hands-off mode: HolyArrs only sends to the Downloader and never needs a Library folder. Owner only; a browser confirms the password first (the Settings frame asks for it).
	let handsBusy = $state(false);
	async function flipHandsOff() {
		const on = !session.s.handsOff;
		handsBusy = true;
		try {
			const r = await api.put<{ on: boolean }>('/settings/hands-off', { on });
			session.setHandsOff(!!r.on);
			toasts.push(t(r.on ? 'settings.libraryFolders.handsOffOn' : 'settings.libraryFolders.handsOffOff'), 'ok');
			void recheckSettingsStatus('library_folder');
		} catch (err) {
			if (!(err instanceof ApiError && err.body.code === 'reauth')) toasts.push(t('settings.libraryFolders.handsOffFailed'), 'fail', { body: message(err) });
		} finally {
			handsBusy = false;
		}
	}

	async function remove(f: LibraryFolder) {
		if (!(await ask(t('settings.libraryFolders.confirmRemove', { path: f.path }), { yes: t('ui.ask.remove'), danger: true }))) return;
		busyId = f.id;
		try {
			await api.del(`/library-folders/${f.id}`);
			if (shownId === f.id) folderOpen = false;
			folders = folders.filter((x) => x.id !== f.id);
			toasts.push(t('settings.libraryFolders.removed'), 'ok');
			void recheckSettingsStatus('library_folder');
		} catch (err) {
			toasts.push(t('settings.libraryFolders.removeFailed'), 'fail', { body: message(err) });
		} finally {
			busyId = null;
		}
	}
</script>

<svelte:head><title>{t('core.settings.libraryFolders.label')} · HolyArrs</title></svelte:head>

<PageHeader title={t('core.settings.libraryFolders.label')} />

<!-- Two rows: hands-off mode first, as it decides whether folders are needed at all; then Add a folder, right above the folders it adds to. -->
{#if session.can('owner') || (loaded && !error && folders.length)}
	<div class="fl-bar">
		{#if session.can('owner')}
			<label class="checkline ho" class:on={session.s.handsOff} id="hands-off" title={t('settings.libraryFolders.handsOffDesc')} data-testid="hands-off">
				<input type="checkbox" checked={session.s.handsOff} disabled={handsBusy} aria-label={t('settings.libraryFolders.handsOffOnLabel')} aria-describedby="hands-off-hint" onchange={(e) => { e.currentTarget.checked = session.s.handsOff; void flipHandsOff(); }} data-testid="hands-off-on" />
				<span class="ho-txt"><b>{t('settings.libraryFolders.handsOff')}</b><span class="hint" id="hands-off-hint">{t('settings.libraryFolders.handsOffHint')}</span></span>
			</label>
		{/if}
		{#if loaded && !error && folders.length}
			<!-- The button stays on the page while the form is open, so closing the form puts focus back on it. -->
			<div class="fl-add" bind:this={addButton}><Button variant="primary" icon="plus" type="button" onclick={() => (adding = true)} aria-haspopup="dialog" data-testid="lf-add">{t('settings.libraryFolders.add')}</Button></div>
		{/if}
	</div>
{/if}

<!-- Centred on every screen size and wider on large screens: the form is long, so its body scrolls while the buttons stay in reach. -->
<Sheet bind:open={adding} title={t('settings.libraryFolders.addFolder')} placement="center" size="lg" onclose={addClosed}>
	<form id="lf-add-form" class="add-form" onsubmit={add} aria-label={t('settings.libraryFolders.addFolder')}>
		<Field id="lf-kind" label={t('settings.libraryFolders.holds')} hint={t('settings.libraryFolders.holdsHint')}>
			<select id="lf-kind" class="input" bind:value={kind} onchange={() => (quality = '')}>
				<option value="movie">{t('settings.libraryFolders.movies')}</option>
				<option value="show">{t('settings.libraryFolders.shows')}</option>
				<option value="music">{t('settings.libraryFolders.music')}</option>
			</select>
		</Field>
		<Field id="lf-path" label={t('settings.libraryFolders.path')}>
			<input id="lf-path" class="input mono" bind:value={path} placeholder={folderExample[kind]} autocomplete="off" spellcheck="false" />
		</Field>
		<div class="field">
			<label for="lf-label">{t('settings.libraryFolders.name')} <span class="muted">{t('settings.libraryFolders.optional')}</span></label>
			<input id="lf-label" class="input" bind:value={label} placeholder={kindWord(kind)} maxlength="64" />
		</div>
		{#if rules.length}
			<Field id="lf-quality" label={t('settings.libraryFolders.quality')} hint={t('settings.libraryFolders.qualityHint')}>
				<select id="lf-quality" class="input" bind:value={quality} disabled={!canEdit}>
					<option value="">{defaultChoice(rules, kind, titleDefaults)}</option>
					{#each qualityFor(rules, kind) as r (r.id)}<option value={String(r.id)}>{r.name}</option>{/each}
				</select>
			</Field>
		{/if}
		<Field id="lf-tags" label={t('settings.libraryFolders.newTags')} hint={t('settings.libraryFolders.newTagsHint')}>
			<TagInput id="lf-tags" bind:value={() => newTags, setNewTags} describedby="lf-tags-hint" testid="lf-tags" />
		</Field>
		{#if newTags.length}
			<label class="only"><input type="checkbox" bind:checked={onlyTagged} aria-describedby="lf-only-hint" data-testid="lf-only" /><span>{t('settings.libraryFolders.onlyTagged')}</span></label>
			<p class="hint only-hint" id="lf-only-hint">{t('settings.libraryFolders.onlyTaggedHint')}</p>
		{:else if addDropped}
			<p class="hint only-off" role="status" data-testid="lf-only-off">{t('settings.libraryFolders.onlyTaggedOff', { label: t('settings.libraryFolders.onlyTagged') })}</p>
		{/if}
		<label class="only"><input type="checkbox" bind:checked={addLookOnly} aria-describedby="lf-look-hint" data-testid="lf-look-only" /><span>{t('settings.libraryFolders.lookOnly')}</span></label>
		<p class="hint only-hint" id="lf-look-hint">{t('settings.libraryFolders.lookOnlyHint')}{#if kind !== 'music'}{' '}{t('settings.libraryFolders.lookOnlyOneFile', { label: t('mediafiles.copy.protect') })}{/if}</p>
		{#if formError}<p class="form-error" role="alert">{formError}</p>{/if}
	</form>
	{#snippet footer()}<FormActions save={t('settings.libraryFolders.addButton')} form="lf-add-form" busy={saving} oncancel={() => (adding = false)} cancelLabel={t('settings.libraryFolders.cancel')} />{/snippet}
</Sheet>

{#if !loaded}
	<SkSettings rows={2} />
{:else if error}
	<LoadError hasData={false} message={error} onretry={load} />
{:else if folders.length === 0}
	<EmptyState icon="folder" title={t('settings.libraryFolders.none')} text={t('settings.libraryFolders.noneText')} action={{ label: t('settings.libraryFolders.add'), icon: 'plus', onclick: () => (adding = true) }} />
{:else}
	<LibraryFolderGroups {folders} {rules} {titleDefaults} tone={rowTone} health={rowHealth} reveal={folderOpen ? shown?.kind || 'movie' : null} onopen={openFolder} />
{/if}

<!-- One folder's settings, opened from its card: centred on every screen size, wider on large screens; the body scrolls. -->
<Sheet bind:open={folderOpen} title={shown ? shown.label || shown.path : ''} description={shown ? (shown.kind === 'show' ? t('settings.libraryFolders.forShows') : shown.kind === 'music' ? t('settings.libraryFolders.forMusic') : t('settings.libraryFolders.forMovies')) : undefined} placement="center" size="lg" onclose={folderClosed}>
	{#if shown}
		{@const f = shown}
		{@const size = sizeParts(f.free_space)}
		{@const fp = freeParts(f.free_space)}
		<div class="fs k-{f.kind || 'movie'}" data-testid="folder-settings" data-id={f.id}>
			<div class="sum">
				<div class="free">{#if fp[0].trim()}<span class="fw">{fp[0].trim()}</span>{/if}<b>{size.num}</b><small>{size.unit}</small>{#if fp[1]?.trim()}<span class="fw">{fp[1].trim()}</span>{/if}</div>
				<div class="where"><bdi dir="ltr">{f.path}</bdi></div>
				<div class="foot"><span class="st {rowTone(f)}"><i></i><span>{rowHealth(f)}</span>{#if f.health === 'no_hardlink' && !f.look_only}<a class="why-link" href={copiesDoc} target="_blank" rel="noopener noreferrer">{t('settings.libraryFolders.whyCopies')}</a>{/if}</span></div>
				{#if !f.other_drive && f.health_reason && rowTone(f) !== 'ok' && f.health !== 'no_hardlink'}<div class="why {rowTone(f)}">{f.health_reason}</div>{/if}
			</div>
			<div class="ctl">
				{#if editing === f.id}
					<form class="ed" onsubmit={(e) => (e.preventDefault(), saveLabel(f))}>
						<label class="sr-only" for="ed-{f.id}">{t('settings.libraryFolders.name')}</label>
						<input id="ed-{f.id}" class="input" bind:value={editLabel} maxlength="64" />
						<Button variant="primary" type="submit" disabled={busyId === f.id}>{t('settings.libraryFolders.save')}</Button>
						<Button type="button" onclick={() => (editing = null)}>{t('settings.libraryFolders.cancel')}</Button>
					</form>
				{/if}
				{#if rules.length}
					{@const q = qualityValue(f, rules, titleDefaults)}
					<!-- A settings row: the name, then the value; the menu opens only on a tap. -->
					<div class="qpick" class:own={q.own} data-testid="folder-quality">
						{#if canEdit}
							<Menu label={t('settings.libraryFolders.qualityFor', { name: f.label || f.path, value: q.text })} variant="row" align="start" width={240} portal items={qualityChoices(rules, f.kind, f.default_pick_rules_id, titleDefaults).map((c) => ({ label: c.label, checked: c.checked, onselect: () => void setQuality(f, c.id) }))}>
								{#snippet trigger()}<span class="ql">{t('settings.libraryFolders.quality')}</span><span class="qv" title={q.text}>{q.text}</span><span class="qc" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>{/snippet}
							</Menu>
						{:else}
							<div class="qro"><span class="ql">{t('settings.libraryFolders.quality')}</span><span class="qv">{q.text}</span></div>
						{/if}
					</div>
				{/if}
				<div class="acts">
					<IconButton icon="refresh" label={t('settings.libraryFolders.checkAgain', { path: f.path })} type="button" tooltip={false} disabled={busyId === f.id} onclick={() => recheck(f)} />
					{#if canEdit}<IconButton icon="tools" label={t('settings.libraryFolders.checkFiles', { path: f.path })} type="button" tooltip={false} disabled={busyId === f.id} onclick={() => (checking = f)} />{/if}
					{#if f.health === 'no_hardlink' && !f.look_only}<Button type="button" disabled={busyId === f.id} onclick={() => setCopies(f, !f.copies_expected)}>{f.copies_expected ? t('settings.libraryFolders.warnAgain') : t('settings.libraryFolders.copiesExpected')}</Button>{/if}
					<IconButton icon="pencil" label={t('settings.libraryFolders.renameOf', { path: f.path })} type="button" tooltip={false} disabled={busyId === f.id} aria-expanded={editing === f.id} onclick={() => ((editing = f.id), (editLabel = f.label))} />
					<IconButton icon="folderMove" label={t('settings.libraryFolders.changePathOf', { path: f.path })} type="button" tooltip={false} disabled={busyId === f.id} aria-expanded={moving === f.id} onclick={() => openMove(f)} />
					<IconButton icon="trash" label={t('settings.libraryFolders.removePath', { path: f.path })} type="button" tooltip={false} disabled={busyId === f.id} onclick={() => remove(f)} />
				</div>
			</div>
		{#if moving === f.id}
			<form class="mv" onsubmit={(e) => (e.preventDefault(), changePath(f))} aria-label={t('settings.libraryFolders.changePath')}>
				<label for="mv-{f.id}">{t('settings.libraryFolders.newPath')}</label>
				<div class="mv-row">
					<input id="mv-{f.id}" class="input mono" dir="ltr" bind:value={movePath} autocomplete="off" spellcheck="false" disabled={moveBusy} aria-describedby="mv-{f.id}-hint" />
					<Button variant="primary" type="submit" busy={moveBusy} disabled={moveBusy}>{moveBusy ? t('settings.libraryFolders.checkingFiles') : t('settings.libraryFolders.changePath')}</Button>
					<Button type="button" disabled={moveBusy} onclick={() => (moving = null)}>{t('settings.libraryFolders.cancel')}</Button>
				</div>
				<p class="hint" id="mv-{f.id}-hint">{t('settings.libraryFolders.changePathHint')}</p>
				{#if moveError}<p class="form-error" role="alert">{moveError}</p>{/if}
			</form>
		{/if}
		<div class="more">
			{#if f.other_drive}<div class="nt lo"><span class="ql" aria-hidden="true"></span><div class="nv"><FolderOtherDrive folder={f} {canEdit} onsaved={(n) => (took(n), void recheckSettingsStatus('library_folder'))} /></div></div>{/if}
			{#if canEdit || f.new_title_tags?.length}
				<div class="nt" data-testid="folder-tags">
					<label class="ql" for="nt-{f.id}">{t('settings.libraryFolders.newTags')}</label>
					<div class="nv">
						<TagInput id="nt-{f.id}" bind:value={() => f.new_title_tags ?? [], (v) => saveFolderTags(f, { new_title_tags: v })} disabled={!canEdit} describedby="nt-{f.id}-hint" testid="nt-{f.id}" />
						<p class="hint" id="nt-{f.id}-hint">{t('settings.libraryFolders.newTagsHint')}</p>
						{#if f.new_title_tags?.length}
							<label class="only"><input type="checkbox" checked={!!f.only_tagged_sources} disabled={!canEdit} onchange={(e) => saveFolderTags(f, { only_tagged_sources: e.currentTarget.checked })} aria-describedby="nt-only-{f.id}-hint" data-testid="nt-only-{f.id}" /><span>{t('settings.libraryFolders.onlyTagged')}</span></label>
							<p class="hint only-hint" id="nt-only-{f.id}-hint">{t('settings.libraryFolders.onlyTaggedHint')}</p>
						{:else if rowDropped.includes(f.id)}
							<p class="hint only-off" role="status" data-testid="nt-only-off-{f.id}">{t('settings.libraryFolders.onlyTaggedOff', { label: t('settings.libraryFolders.onlyTagged') })}</p>
						{/if}
					</div>
				</div>
			{/if}
			{#if f.kind !== 'music' && (canEdit || f.new_title_audio?.length)}
				<div class="nt na" data-testid="folder-audio">
					<label class="ql" for="na-{f.id}">{t('settings.libraryFolders.newAudio')}</label>
					<div class="nv">
						<input id="na-{f.id}" class="input mono" dir="ltr" value={(f.new_title_audio ?? []).join(', ')} placeholder="it" disabled={!canEdit} autocomplete="off" spellcheck="false" aria-describedby="na-{f.id}-hint" data-testid="na-{f.id}" onchange={(e) => void saveAudio(f, e.currentTarget)} />
						<p class="hint" id="na-{f.id}-hint">{t('settings.libraryFolders.newAudioHint')}</p>
					</div>
				</div>
			{/if}
			{#if f.kind !== 'music' && !f.look_only && !session.held('process_files') && (canEdit || f.process_recipe?.default_audio || f.process_recipe?.keep_audio)}
				<div class="nt np" data-testid="folder-process">
					<label class="ql" for="pd-{f.id}">{t('settings.libraryFolders.processDefault')}</label>
					<div class="nv"><FolderProcess folder={f} {canEdit} onsaved={took} /></div>
				</div>
			{/if}
			{#if canEdit || f.look_only}
				<div class="nt lo" data-testid="folder-look-only">
					<span class="ql" aria-hidden="true"></span>
					<div class="nv">
						<label class="only"><input type="checkbox" checked={!!f.look_only} disabled={!canEdit || busyId === f.id} onchange={(e) => setLookOnly(f, e.currentTarget.checked)} aria-describedby="lo-{f.id}-hint" data-testid="look-only-{f.id}" /><span>{t('settings.libraryFolders.lookOnly')}</span></label>
						<p class="hint only-hint" id="lo-{f.id}-hint">{t('settings.libraryFolders.lookOnlyHint')}{#if f.kind !== 'music'}{' '}{t('settings.libraryFolders.lookOnlyOneFile', { label: t('mediafiles.copy.protect') })}{/if}</p>
					</div>
				</div>
			{/if}
			{#if f.kind === 'movie' && (canEdit || f.flat)}
				<div class="nt lo flt" data-testid="folder-flat">
					<span class="ql" aria-hidden="true"></span>
					<div class="nv">
						<label class="only"><input type="checkbox" checked={!!f.flat} disabled={!canEdit || busyId === f.id} onchange={(e) => setFlat(f, e.currentTarget.checked)} aria-describedby="fl-{f.id}-hint" data-testid="flat-{f.id}" /><span>{t('settings.libraryFolders.flat')}</span></label>
						<p class="hint only-hint" id="fl-{f.id}-hint">{t('settings.libraryFolders.flatHint')}</p>
					</div>
				</div>
			{/if}
		</div>
		</div>
	{/if}
</Sheet>

<!-- The settings that apply to every folder: each its own framed card, so they read apart from the folder list above. -->
<div class="lf-extras">
<SavedTrailersCard />

{#if folders.length}
	<div class="sc-form">
		<SettingsCard id="storage-groups" title={t('mediafiles.storage.title')} description={t('mediafiles.storage.desc')}>
			<StorageGroups {folders} {canEdit} placement="center" />
		</SettingsCard>
	</div>
{/if}

{#if extraLoaded}
	<form class="sc-form" onsubmit={saveExtra} aria-label={t('settings.libraryFolders.extra')}>
		<SettingsCard id="import-folders" title={t('settings.libraryFolders.extra')} description={t('settings.libraryFolders.extraDesc')}>
			<Field id="if-paths" label={t('settings.libraryFolders.folders')} hint={t('settings.libraryFolders.foldersHint')} error={extraError}>
				<textarea id="if-paths" class="input mono" rows="3" bind:value={extraText} placeholder="/data/imports" autocomplete="off" spellcheck="false" readonly={!canSaveExtra}></textarea>
			</Field>
			<Field id="if-watch" label={t('settings.libraryFolders.watch')} hint={t('settings.libraryFolders.watchHint')}>
				<textarea id="if-watch" class="input mono" rows="2" bind:value={watchText} placeholder="/data/drop" autocomplete="off" spellcheck="false" readonly={!canSaveExtra}></textarea>
			</Field>
			{#if canSaveExtra}
				<div class="row" style="margin-top: var(--s-5)">
					<Button variant="primary" type="submit" disabled={extraSaving} aria-busy={extraSaving}>{t('settings.libraryFolders.save')}</Button>
				</div>
			{:else}
				<p class="hint">{t('settings.libraryFolders.ownerOnly')}</p>
			{/if}
		</SettingsCard>
	</form>
{/if}

{#if side}
	<form class="sc-form" onsubmit={saveSide} aria-label={t('settings.libraryFolders.sideFiles')} data-testid="side-files">
		<SettingsCard id="side-files" title={t('settings.libraryFolders.sideFiles')} description={t('settings.libraryFolders.sideFilesDesc')}>
			<label class="checkline">
				<input type="checkbox" bind:checked={side.on} disabled={!canSaveSide} data-testid="side-files-on" />
				<span><b>{t('settings.libraryFolders.sideOn')}</b><br /><span class="hint">{t('settings.libraryFolders.sideOnHint')}</span></span>
			</label>
			<Field id="side-types" label={t('settings.libraryFolders.sideTypes')} hint={t('settings.libraryFolders.sideTypesHint')} error={sideError}>
				<input id="side-types" class="input mono" bind:value={sideTypes} placeholder="srt" autocomplete="off" spellcheck="false" readonly={!canSaveSide} />
			</Field>
			{#if canSaveSide}
				<div class="row" style="margin-top: var(--s-5)">
					<Button variant="primary" type="submit" disabled={sideSaving} aria-busy={sideSaving}>{t('settings.libraryFolders.save')}</Button>
				</div>
			{:else}
				<p class="hint">{t('settings.libraryFolders.ownerOnly')}</p>
			{/if}
		</SettingsCard>
	</form>
{/if}

</div>

{#if checking}<FileCheck folderId={checking.id} name={checking.label || checking.path} onclose={() => (checking = null)} />{/if}

<style>
	textarea.input {
		height: auto;
		padding-top: 10px;
		width: 100%;
		min-width: 0;
	}
	/* Hands-off on its own full-width row, then Add a folder on its own row at the start, just above the groups. */
	/* Add a folder sits close to the folders it adds to; the wider space separates it from Hands-off mode above. */
	.fl-bar { display: flex; flex-direction: column; align-items: stretch; gap: 32px; margin-bottom: 12px; }
	.fl-add { display: flex; justify-content: flex-start; }
	/* Hands-off: a quiet panel with the mode's name, what it does, and its switch; tinted while it is on, as the whole page then works differently. */
	.fl-bar .ho.checkline { min-width: 0; margin: 0; padding: 12px 16px; gap: 16px; border: var(--sheet-edge, 1px solid var(--line)); border-radius: calc(14px * var(--radius-scale, 1)); background: var(--sheet-bg, var(--surface-1)); cursor: pointer; }
	.fl-bar .ho.checkline.on { border-color: color-mix(in srgb, var(--ha-red-press, var(--accent)) 45%, transparent); background: color-mix(in srgb, var(--ha-red-press, var(--accent)) 7%, var(--sheet-bg, var(--surface-1))); }
	.ho-txt { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
	.ho-txt b { font: 600 14px/1.3 var(--font-ui); color: var(--text); }
	.ho-txt .hint { color: var(--text-muted); font: 400 12px/1.4 var(--font-ui); }
	/* Free room: the number large, the unit small beside it, as on the Home storage tile. */
	.free { display: flex; align-items: baseline; flex-wrap: wrap; gap: 0 6px; margin-top: 14px; font-variant-numeric: tabular-nums; }
	.free b { font: 800 34px/1 var(--font-display); letter-spacing: -0.04em; color: var(--text); }
	.free small, .free .fw { font: 500 13px/1.2 var(--font-ui); color: var(--text-muted); }
	.free small { margin-inline-start: -2px; }
	/* The whole path, wrapped at any character so a long one never runs out of the card. */
	.where { display: block; margin-top: 8px; color: var(--text-muted); font: 400 13px/1.45 var(--font-ui); overflow-wrap: anywhere; }
	.why { display: block; margin-top: 6px; font: 500 13px/1.4 var(--font-ui); color: var(--fail-text, var(--fail)); overflow-wrap: anywhere; }
	.why.wait { color: var(--wait-text, var(--wait)); }
	/* The state and the quality at the card's foot; the state wraps under when space is short. */
	/* Status and quality each get their own line, whatever their length, so every card reads the same. */
	.foot { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; margin-top: auto; padding-top: 14px; min-width: 0; }
	/* The state is a quiet pill; a long state in any language wraps inside it. */
	.st { flex: 0 1 auto; display: inline-flex; align-items: center; flex-wrap: wrap; gap: 4px 6px; max-width: 100%; min-width: 0; padding: 4px 10px; border-radius: var(--r-pill); background: var(--surface-2); color: var(--text-muted); font: 500 12px/1.3 var(--font-ui); }
	.st i { flex: none; width: 7px; height: 7px; border-radius: 50%; background: var(--ok); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ok) 18%, transparent); }
	.st.wait { color: var(--wait-text, var(--text)); background: color-mix(in srgb, var(--wait) 14%, transparent); }
	.st.fail { color: var(--fail-text, var(--text)); background: color-mix(in srgb, var(--fail) 12%, transparent); }
	.st.wait i { background: var(--wait); box-shadow: 0 0 0 3px color-mix(in srgb, var(--wait) 22%, transparent); }
	.st.fail i { background: var(--fail); box-shadow: 0 0 0 3px color-mix(in srgb, var(--fail) 22%, transparent); }
	.st .why-link { flex: none; color: var(--accent-text, var(--text)); text-decoration: underline; text-underline-offset: 2px; }

	/* The folder's sheet: the summary, then quality and the folder's buttons, then its other settings. */
	.fs { display: flex; flex-direction: column; gap: 16px; min-width: 0; }
	.fs .sum { display: flex; flex-direction: column; min-width: 0; }
	.fs .free { margin-top: 0; }
	.fs .foot { margin-top: 0; padding-top: 10px; }
	.ctl { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 12px; min-width: 0; padding-top: 14px; border-top: 1px solid var(--line); }
	.qpick { flex: 0 1 320px; min-width: 0; }
	.qpick :global(.ui-pop) { display: flex; min-width: 0; }
	.qpick :global(.trigger.row), .qro { display: flex; align-items: center; gap: 8px; width: 100%; min-width: 0; min-height: 36px; padding: 4px 10px; border: 1px solid var(--line); border-radius: calc(10px * var(--radius-scale, 1)); }
	.ql { flex: none; color: var(--text-muted); font: 500 12px/1.3 var(--font-ui); }
	.qv { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font: 500 14px/1.3 var(--font-ui); text-align: start; }
	.own .qv, .qv.own { color: var(--text); }
	.qc { flex: none; display: inline-flex; color: var(--text-muted); transform: rotate(90deg); }
	.acts { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 2px; margin-inline-start: auto; }
	.ed { flex: 1 1 100%; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-width: 0; }
	.ed .input { flex: 1 1 180px; max-width: 360px; min-width: 0; min-height: 36px; }

	/* The folder's other settings, each a label beside its field, under a line of their own. */
	.more { display: grid; gap: 10px; min-width: 0; padding-top: 12px; border-top: 1px solid var(--line); }
	.more:not(:has(> *)) { display: none; }
	.nt { display: grid; grid-template-columns: minmax(0, 200px) minmax(0, 1fr); align-items: start; column-gap: 16px; row-gap: 4px; min-width: 0; }
	.nt .ql { padding-top: 9px; color: var(--text); font: 500 13px/1.3 var(--font-ui); }
	.nt .nv { min-width: 0; }
	.nt .hint { margin: 2px 0 0; color: var(--text-muted); font: 400 12px/1.4 var(--font-ui); }
	/* The chips and the box share one wrapping line. */
	.nt .nv :global(.ti) { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
	.nt .nv :global(.chips) { display: contents; }
	.nt .nv :global(.input) { flex: 1 1 140px; min-width: 0; min-height: 36px; height: 36px; }
	.only { display: flex; align-items: flex-start; gap: 8px; margin-top: 8px; font: 400 14px/1.4 var(--font-ui); color: var(--text); }
	.only input { margin-top: 3px; flex: none; }
	.only-hint { margin: 2px 0 0 24px; color: var(--text-muted); font: 400 12px/1.4 var(--font-ui); }
	.only-off { margin: 6px 0 0; color: var(--text-muted); font: 400 12px/1.4 var(--font-ui); }

	/* Change path: opens right under the button line. */
	.mv { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
	.mv label { color: var(--text-muted); font: 500 12px/1.3 var(--font-ui); }
	.mv-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
	.mv-row .input { flex: 1 1 220px; min-width: 0; min-height: 36px; }
	.mv .hint { margin: 0; color: var(--text-muted); font: 400 12px/1.4 var(--font-ui); }
	.mv .form-error { margin: 0; overflow-wrap: anywhere; }

	/* The add form in its sheet: the form fields, then the checkboxes and their help. */
	.add-form { display: grid; gap: 4px; min-width: 0; }
	.add-form .form-error { margin: 8px 0 0; overflow-wrap: anywhere; }

	/* On a touch screen the rows are tall enough to tap. */
	@media (pointer: coarse) {
		.qpick :global(.trigger.row) { min-height: 44px; }
		.only { align-items: center; min-height: 44px; margin-top: 4px; }
		.only input { margin-top: 0; }
		.add-form :global(.ti .input), .nt .nv :global(.input) { min-height: 44px; height: 44px; }
	}

	/* A narrow sheet (phones): labels go above their fields, quality takes the whole line and the buttons sit under it at the end. */
	@container settings (max-width: 560px) {
		.nt { grid-template-columns: minmax(0, 1fr); }
		.nt .ql { padding-top: 0; }
		.nt.lo .ql { display: none; }
		.qpick { flex: 1 1 100%; }
	}
	@container settings (max-width: 600px) {
		.free b { font-size: 30px; }
	}
</style>
