<!-- Saved artwork and NFO files beside Library media. Every control saves on its own and sends only what it changed, so the rest of the Naming page and other tabs never overwrite these choices. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api, message } from '#lib/core/api.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { LibraryFolder } from '#lib/core/types.ts';
	import SettingsCard from '#lib/ui/SettingsCard.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Button from '#lib/ui/Button.svelte';
	import { artLabel, fillLocalFiles, languageName, readLocalFiles, refreshLocalFiles, saveLocalFiles, skipKind, skipReason, skippedLocalFiles, toggleArt, type ArtKind, type LocalFiles, type LocalFilesChange, type LocalSkip } from './local-files.ts';

	let c = $state<LocalFiles | null>(null);
	let folders = $state<LibraryFolder[]>([]);
	let skipped = $state<LocalSkip[]>([]);
	let saving = $state(false);
	let busy = $state('');
	let error = $state('');
	const canEdit = $derived(session.can('settings'));
	const canRun = $derived(session.can('manage_library') && !session.s.handsOff);
	const showKinds = $derived(folders.filter((f) => (f.kind === 'movie' || f.kind === 'show') && !f.look_only));

	async function load() {
		try {
			c = await readLocalFiles();
			error = '';
		} catch (e) {
			error = message(e);
			return;
		}
		void api.get<{ library_folders: LibraryFolder[] }>('/library-folders').then((r) => (folders = r.library_folders ?? [])).catch(() => {});
		void loadSkipped();
	}
	async function loadSkipped() {
		try {
			skipped = await skippedLocalFiles();
		} catch {
			skipped = [];
		}
	}
	onMount(load);

	async function save(change: LocalFilesChange) {
		saving = true;
		try {
			c = await saveLocalFiles(change);
			error = '';
		} catch (e) {
			error = message(e);
			toasts.push(t('settings.localFiles.saveFailed'), 'fail', { body: message(e) });
		} finally {
			saving = false;
		}
	}

	function folderChoice(id: number) {
		return c?.folders[String(id)];
	}
	function setFolder(id: number, own: boolean) {
		void save({ folders: { [String(id)]: own ? {} : null } });
	}
	function setFolderNFO(id: number, on: boolean) {
		void save({ folders: { [String(id)]: { nfo: on } } });
	}
	function setFolderArt(id: number, kind: ArtKind, on: boolean) {
		const f = folderChoice(id);
		if (f && c) void save({ folders: { [String(id)]: { artwork: toggleArt(f.artwork, kind, on, c.artwork_kinds) } } });
	}

	async function run(kind: 'fill' | 'refresh', titleId?: number) {
		busy = kind + (titleId ?? '');
		try {
			await (kind === 'fill' ? fillLocalFiles(titleId) : refreshLocalFiles(titleId));
			toasts.push(kind === 'fill' ? t('settings.localFiles.filling') : t('settings.localFiles.refreshing'), 'info');
		} catch (e) {
			toasts.push(t('settings.localFiles.runFailed'), 'fail', { body: message(e) });
		} finally {
			busy = '';
		}
	}
</script>

{#if c || error}
	<SettingsCard id="saved-files" title={t('settings.localFiles.title')} description={t('settings.localFiles.about')}>
		{#if error && !c}
			<p class="form-error" role="alert">{error}</p>
		{:else if c}
			{@const lf = c}
			<label class="checkline">
				<input type="checkbox" checked={lf.enabled} disabled={!canEdit || saving} onchange={(e) => save({ enabled: e.currentTarget.checked })} data-testid="local-files-enabled" />
				<span><b>{t('settings.localFiles.enabled')}</b><br /><span class="hint">{t('settings.localFiles.enabledHint')}</span></span>
			</label>
			<fieldset class="lf-set" disabled={!canEdit || saving}>
				<legend>{t('settings.localFiles.whichFiles')}</legend>
				<label class="checkline">
					<input type="checkbox" checked={lf.nfo} onchange={(e) => save({ nfo: e.currentTarget.checked })} data-testid="local-files-nfo" />
					<span><b>{t('settings.localFiles.nfo')}</b><br /><span class="hint">{t('settings.localFiles.nfoHint')}</span></span>
				</label>
				<div class="lf-art">
					{#each lf.artwork_kinds as kind (kind)}
						<label class="checkline"><input type="checkbox" checked={lf.artwork.includes(kind)} onchange={(e) => save({ artwork: toggleArt(lf.artwork, kind, e.currentTarget.checked, lf.artwork_kinds) })} data-testid="local-files-art-{kind}" /><span>{artLabel(kind)}</span></label>
					{/each}
				</div>
				<p class="hint">{t('settings.localFiles.keepHint')}</p>
			</fieldset>
			<Field id="local-files-language" label={t('settings.localFiles.language')} hint={t('settings.localFiles.languageHint')}>
				<select id="local-files-language" class="input" value={lf.language} disabled={!canEdit || saving} onchange={(e) => save({ language: e.currentTarget.value })}>
					{#each lf.languages as code (code)}<option value={code}>{languageName(code)}</option>{/each}
				</select>
			</Field>
			<Field id="local-files-fallback" label={t('settings.localFiles.fallback')} hint={t('settings.localFiles.fallbackHint')}>
				<select id="local-files-fallback" class="input" value={lf.fallback_language} disabled={!canEdit || saving} onchange={(e) => save({ fallback_language: e.currentTarget.value })}>
					<option value="">{t('settings.localFiles.noFallback')}</option>
					{#each lf.languages as code (code)}<option value={code}>{languageName(code)}</option>{/each}
				</select>
			</Field>
			{#if showKinds.length}
				<fieldset class="lf-set" disabled={!canEdit || saving} data-testid="local-files-folders">
					<legend>{t('settings.localFiles.perFolder')}</legend>
					{#each showKinds as f (f.id)}
						{@const own = folderChoice(f.id)}
						<div class="lf-folder">
							<label class="checkline"><input type="checkbox" checked={!!own} onchange={(e) => setFolder(f.id, e.currentTarget.checked)} /><span><b>{f.label}</b> <span class="hint mono">{f.path}</span><br /><span class="hint">{own ? t('settings.localFiles.ownChoice') : t('settings.localFiles.generalChoice')}</span></span></label>
							{#if own}
								<div class="lf-art">
									<label class="checkline"><input type="checkbox" checked={own.nfo} onchange={(e) => setFolderNFO(f.id, e.currentTarget.checked)} /><span>{t('settings.localFiles.nfoShort')}</span></label>
									{#each lf.artwork_kinds as kind (kind)}
										<label class="checkline"><input type="checkbox" checked={own.artwork.includes(kind)} onchange={(e) => setFolderArt(f.id, kind, e.currentTarget.checked)} /><span>{artLabel(kind)}</span></label>
									{/each}
								</div>
							{/if}
						</div>
					{/each}
				</fieldset>
			{/if}
			{#if error}<p class="form-error" role="alert">{error}</p>{/if}
			{#if lf.enabled && canRun}
				<div class="lf-actions">
					<Button variant="secondary" type="button" disabled={!!busy} onclick={() => run('fill')} data-testid="local-files-fill">{t('settings.localFiles.fill')}</Button>
					<Button variant="secondary" type="button" disabled={!!busy} onclick={() => run('refresh')} data-testid="local-files-refresh">{t('settings.localFiles.refresh')}</Button>
				</div>
				<p class="hint">{t('settings.localFiles.actionsHint')}</p>
			{/if}
			{#if skipped.length}
				<div class="lf-skipped" data-testid="local-files-skipped">
					<p><b>{t('settings.localFiles.skipped', { n: skipped.length })}</b></p>
					<ul>
						{#each skipped as s (s.title_id + s.kind + s.name)}
							<li>
								<span><b>{s.title_name}</b> · {skipKind(s.kind)} <span class="hint">{skipReason(s.reason)}</span></span>
								{#if lf.enabled && canRun}<Button size="sm" variant="secondary" type="button" disabled={!!busy} onclick={() => run(s.refresh ? 'refresh' : 'fill', s.title_id)}>{t('settings.localFiles.retry')}</Button>{/if}
							</li>
						{/each}
					</ul>
					<Button size="sm" variant="plain" type="button" onclick={loadSkipped}>{t('settings.localFiles.reload')}</Button>
				</div>
			{/if}
		{/if}
	</SettingsCard>
{/if}

<style>
	.lf-set {
		border: 0;
		padding: 0;
		margin: 0;
		min-width: 0;
	}
	.lf-set legend {
		font-weight: 600;
		margin-bottom: var(--s-2);
	}
	.lf-art {
		display: flex;
		flex-wrap: wrap;
		gap: var(--s-1) var(--s-4);
		margin: var(--s-2) 0;
	}
	.lf-folder {
		margin-top: var(--s-2);
	}
	.lf-folder .lf-art {
		margin-left: var(--s-5);
	}
	.lf-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		margin-top: var(--s-3);
	}
	.lf-skipped ul {
		list-style: none;
		padding: 0;
		margin: var(--s-2) 0;
	}
	.lf-skipped li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: var(--s-2);
		padding: var(--s-1) 0;
	}
</style>
