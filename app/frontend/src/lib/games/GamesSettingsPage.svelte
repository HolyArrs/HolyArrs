<script lang="ts">
	// Settings > Games: the lookup keys (IGDB first, RAWG when only its key is set), where finished games go, and how Releases are searched and picked.
	import { onMount } from 'svelte';
	import Field from '#lib/ui/Field.svelte';
	import FolderField from '#lib/ui/FolderField.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PageHeader from '#lib/ui/PageHeader.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import SettingsCard from '#lib/ui/SettingsCard.svelte';
	import TagInput from '#lib/ui/TagInput.svelte';
	import { api, message } from '#lib/core/api.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { gamesApi, type GamesSettings, type Platform } from './api.ts';

	type SourceRow = { id: number; name: string; format: string; protocol: string };

	let s = $state<GamesSettings | null>(null);
	let saved = $state('');
	let platforms = $state<Platform[]>([]);
	let sources = $state<SourceRow[]>([]);
	let loadError = $state('');
	let error = $state('');
	let busy = $state(false);
	let secret = $state('');
	let rawg = $state('');

	// The keys are written only, so a typed key makes the form changed too.
	const dirty = $derived(!!s && (JSON.stringify(s) !== saved || !!secret.trim() || !!rawg.trim()));
	const usable = $derived(sources.filter((x) => x.format !== 'rss' && x.format !== 'site'));

	async function load() {
		loadError = '';
		try {
			const [got, p, src] = await Promise.all([gamesApi.settings(), gamesApi.platforms(), api.get<{ sources: SourceRow[] }>('/sources').catch(() => ({ sources: [] }))]);
			s = got;
			saved = JSON.stringify(got);
			platforms = p;
			sources = src.sources ?? [];
		} catch (e) {
			loadError = message(e);
		}
	}
	onMount(load);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!s) return;
		busy = true;
		error = '';
		try {
			const body: GamesSettings = { ...s, igdb_client_secret: secret.trim(), rawg_key: rawg.trim(), search_hours: Number(s.search_hours), min_seeders: Number(s.min_seeders), min_size_mb: Number(s.min_size_mb), max_size_gb: Number(s.max_size_gb) };
			s = await gamesApi.saveSettings(body);
			saved = JSON.stringify(s);
			secret = '';
			rawg = '';
			toasts.push(t('games.set.saved'), 'ok');
		} catch (err) {
			error = message(err);
		} finally {
			busy = false;
		}
	}

	function forget(which: 'igdb' | 'rawg') {
		if (which === 'igdb') secret = '-';
		else rawg = '-';
	}

	function toggleSource(id: number, on: boolean) {
		if (!s) return;
		const all = s.sources.length ? s.sources : usable.map((x) => x.id);
		s.sources = on ? [...new Set([...all, id])] : all.filter((x) => x !== id);
		if (s.sources.length === usable.length) s.sources = [];
	}
</script>

<svelte:head><title>{t('games.set.title')} · HolyArrs</title></svelte:head>

<PageHeader title={t('games.set.title')} />

{#if loadError}
	<LoadError hasData={false} message={loadError} onretry={load} />
{:else if !s}
	<p class="muted">{t('games.loading')}</p>
{:else}
	<form class="sc-form" id="games-form" onsubmit={save} aria-label={t('games.set.title')}>
		<SettingsCard id="lookups" icon="key" title={t('games.set.lookups')} description={t('games.set.lookupsDesc')}>
			<p class="small" role="status">
				{#if s.lookup === 'igdb'}{t('games.set.usingIGDB')}{:else if s.lookup === 'rawg'}{t('games.set.usingRAWG')}{:else}<span class="bad">{t('games.set.usingNone')}</span>{/if}
			</p>
			<Field id="g-igdb-id" label={t('games.set.igdbID')} hint={t('games.set.igdbHint')}>
				<input id="g-igdb-id" class="input mono" bind:value={s.igdb_client_id} autocomplete="off" spellcheck="false" />
			</Field>
			<Field id="g-igdb-secret" label={t('games.set.igdbSecret')} hint={s.igdb_client_secret_set ? t('games.set.keySet') : ''}>
				<div class="keyrow">
					<input id="g-igdb-secret" class="input mono" type="password" bind:value={secret} placeholder={s.igdb_client_secret_set ? '••••••••' : ''} autocomplete="new-password" spellcheck="false" />
					{#if s.igdb_client_secret_set}<button type="button" class="link small" onclick={() => forget('igdb')}>{t('games.set.forget')}</button>{/if}
				</div>
			</Field>
			<Field id="g-rawg" label={t('games.set.rawgKey')} hint={s.rawg_key_set ? t('games.set.keySet') : t('games.set.rawgHint')}>
				<div class="keyrow">
					<input id="g-rawg" class="input mono" type="password" bind:value={rawg} placeholder={s.rawg_key_set ? '••••••••' : ''} autocomplete="new-password" spellcheck="false" />
					{#if s.rawg_key_set}<button type="button" class="link small" onclick={() => forget('rawg')}>{t('games.set.forget')}</button>{/if}
				</div>
			</Field>
		</SettingsCard>

		<SettingsCard id="folder" icon="folder" title={t('games.set.folderTitle')} description={t('games.set.folderDesc')}>
			<FolderField id="g-folder" label={t('games.set.folder')} hint="/data/games" bind:value={s.folder} />
			<Field id="g-place" label={t('games.set.place')} hint={t('games.set.placeHint')}>
				<select id="g-place" class="input" bind:value={s.place}>
					<option value="link">{t('games.set.placeLink')}</option>
					<option value="copy">{t('games.set.placeCopy')}</option>
					<option value="move">{t('games.set.placeMove')}</option>
				</select>
			</Field>
			<Field id="g-cat" label={t('games.set.category')} hint={t('games.set.categoryHint')}>
				<input id="g-cat" class="input narrow" bind:value={s.category} autocomplete="off" spellcheck="false" />
			</Field>
		</SettingsCard>

		<SettingsCard id="searching" icon="search" title={t('games.set.searching')} description={t('games.set.searchingDesc')}>
			<label class="checkline"><input type="checkbox" bind:checked={s.auto_search} /> {t('games.set.autoSearch')}</label>
			<Field id="g-hours" label={t('games.set.hours')}>
				<input id="g-hours" class="input narrow" type="number" min="1" max="336" bind:value={s.search_hours} />
			</Field>
			<Field id="g-platform" label={t('games.set.platform')}>
				<select id="g-platform" class="input" bind:value={s.platform}>
					{#each platforms as p (p.slug)}<option value={p.slug}>{p.label}</option>{/each}
				</select>
			</Field>
			{#if usable.length}
				<fieldset class="srcs">
					<legend class="small"><b>{t('games.set.sources')}</b> <span class="hint">{t('games.set.sourcesHint')}</span></legend>
					{#each usable as x (x.id)}
						<label class="checkline small"><input type="checkbox" checked={!s.sources.length || s.sources.includes(x.id)} onchange={(e) => toggleSource(x.id, e.currentTarget.checked)} /> {x.name}</label>
					{/each}
				</fieldset>
			{:else}
				<p class="small muted">{t('games.set.noSources')}</p>
			{/if}
		</SettingsCard>

		<SettingsCard id="picking" icon="star" title={t('games.set.picking')} description={t('games.set.pickingDesc')}>
			<Field id="g-prefer" label={t('games.set.prefer')}>
				<select id="g-prefer" class="input" bind:value={s.prefer}>
					<option value="">{t('games.set.preferNone')}</option>
					<option value="torrent">Torrent</option>
					<option value="usenet">Usenet</option>
				</select>
			</Field>
			<Field id="g-seeders" label={t('games.set.minSeeders')}>
				<input id="g-seeders" class="input narrow" type="number" min="0" max="1000" bind:value={s.min_seeders} />
			</Field>
			<div class="pair">
				<Field id="g-min" label={t('games.set.minSize')}>
					<input id="g-min" class="input narrow" type="number" min="0" bind:value={s.min_size_mb} />
				</Field>
				<Field id="g-max" label={t('games.set.maxSize')} hint={t('games.set.maxSizeHint')}>
					<input id="g-max" class="input narrow" type="number" min="0" bind:value={s.max_size_gb} />
				</Field>
			</div>
			<Field id="g-preferred" label={t('games.set.preferred')} hint={t('games.set.preferredHint')}>
				<TagInput id="g-preferred" bind:value={s.preferred_words} testid="games-preferred" />
			</Field>
			<Field id="g-blocked" label={t('games.set.blocked')} hint={t('games.set.blockedHint')}>
				<TagInput id="g-blocked" bind:value={s.blocked_words} testid="games-blocked" />
			</Field>
		</SettingsCard>
		{#if error}<p class="form-error" role="alert">{error}</p>{/if}
	</form>
	<SaveBar {dirty} form="games-form" saving={busy} ondiscard={() => { s = JSON.parse(saved); secret = ''; rawg = ''; }} />
{/if}

<style>
	.narrow {
		max-width: 160px;
	}
	.keyrow {
		display: flex;
		gap: 10px;
		align-items: center;
	}
	.keyrow .input {
		flex: 1;
	}
	.link {
		border: 0;
		background: none;
		padding: 0;
		color: var(--accent-text);
		cursor: pointer;
	}
	.bad {
		color: var(--fail-text);
	}
	.pair {
		display: flex;
		flex-wrap: wrap;
		gap: 16px;
	}
	.srcs {
		border: 0;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
</style>
