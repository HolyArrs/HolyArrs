<script lang="ts">
	// The copies a book is kept as: add the form that is missing or one more narration, pick another edition, and stop or remove one copy.
	import { ask } from '#lib/ui/ask.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import TitleSection from '#lib/ui/TitleSection.svelte';
	import VersionRows, { type VersionRow } from '#lib/ui/VersionRows.svelte';
	import { shortFolder } from '#lib/ui/TitleHero.svelte';
	import { canRemove, removeCopy, stopItems } from '#lib/mediafiles/index.ts';
	import { api, message } from '#lib/core/api.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import type { BookForm, BookPageView } from '#lib/core/types-system.ts';
	import type { LibraryFolder, PickRulesView, TitleView, VersionView } from '#lib/core/types.ts';
	import { copyLabel, editionLine, editionOf, firstChoice, freeEdition, taken } from './book-page.ts';

	let { title, page, folders, rules = [], onchange }: { title: TitleView; page: BookPageView | null; folders: LibraryFolder[]; rules?: PickRulesView[]; onchange: () => void | Promise<void> } = $props();

	let dialog: HTMLDialogElement | undefined = $state();
	let editing = $state<VersionView | null>(null);
	let form = $state<BookForm>('ebook');
	let edition = $state(0);
	let pickRulesId = $state(0);
	let label = $state('');
	let folder = $state(0);
	let error = $state('');
	let busy = $state(false);

	const bookFolders = $derived(folders.filter((f) => f.kind === 'book'));
	const formRules = $derived(rules.filter((r) => r.kinds.includes(form)));
	const defaultRulesId = (f: BookForm) => rules.find((r) => r.kinds.includes(f))?.id ?? 0;
	const used = $derived(taken(page, form, editing?.id));
	const anyWords = (f?: BookForm) => t(f === 'audiobook' ? 'books.edition.anyReader' : 'books.edition.any');
	// An edition the metadata server dropped stays only where it is picked already.
	const choices = $derived((page?.editions ?? []).filter((e) => e.format === form && (!e.dropped || e.id === edition)));
	const hasFile = $derived(!!editing && !!page?.copies.find((c) => c.version_id === editing?.id)?.files.length);

	export async function openAdd() {
		error = '';
		editing = null;
		({ form, edition } = firstChoice(page));
		pickRulesId = defaultRulesId(form);
		label = '';
		folder = title.library_folder_id ?? bookFolders[0]?.id ?? 0;
		dialog?.showModal();
	}

	function openEdit(v: VersionView) {
		error = '';
		editing = v;
		form = v.book_format ?? 'ebook';
		edition = page?.copies.find((c) => c.version_id === v.id)?.picked_id ?? 0;
		pickRulesId = v.pick_rules_id || defaultRulesId(form);
		label = v.label;
		dialog?.showModal();
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (used.has(edition)) return void (error = t('books.add.allThere'));
		busy = true;
		error = '';
		const name = label.trim();
		try {
			let saved = { label: name };
			if (editing) await api.put(`/titles/${title.id}/versions/${editing.id}`, { ...(name === editing.label ? {} : { label: name }), book_edition_id: edition, ...(pickRulesId ? { pick_rules_id: pickRulesId } : {}) });
			else saved = await api.post<VersionView>(`/titles/${title.id}/versions`, { label: name, book_format: form, book_edition_id: edition, library_folder_id: folder, ...(pickRulesId ? { pick_rules_id: pickRulesId } : {}) });
			toasts.push(t(editing ? 'shows.versions.saved' : 'books.add.done', { label: copyLabel(saved) }), 'ok');
			dialog?.close();
			await onchange();
		} catch (err) {
			error = message(err);
		} finally {
			busy = false;
		}
	}

	async function remove(v: VersionView) {
		if (!(await ask(t('books.remove.confirm', { label: copyLabel(v) }), { yes: t('ui.ask.remove'), danger: true }))) return;
		try {
			if (await removeCopy(title.id, v)) await onchange();
		} catch (e) {
			toasts.push(t('movies.versions.removeFailed'), 'fail', { body: message(e) });
		}
	}

	const rows = $derived<VersionRow[]>(title.versions.map((v) => {
		const copy = page?.copies.find((c) => c.version_id === v.id);
		const picked = editionOf(page, copy?.picked_id);
		const name = copyLabel(v);
		const hasFiles = !!copy?.files.some((f) => f.state !== 'missing');
		const ruleName = rules.find((r) => r.id === v.pick_rules_id)?.name ?? '';
		const facts: [string, string][] = [
			[t('books.add.form'), t(`books.form.${v.book_format ?? 'ebook'}`)],
			[t(v.book_format === 'audiobook' ? 'books.edition.pickReader' : 'books.edition.pick'), picked ? editionLine(picked) : anyWords(v.book_format)],
			...(ruleName ? [[t('discover.titleLibrary.quality'), ruleName] as [string, string]] : []),
			[t('ui.versions.folder'), shortFolder(v.folder_path)]
		];
		if (!v.keep_up_to_date) facts.push([t('ui.versions.updates'), t('ui.versions.notKept')]);
		return {
			id: v.id, name, facts, chip: picked ? (picked.narrators.length ? picked.narrators.join(', ') : editionLine(picked)) : anyWords(v.book_format),
			more: v.folder_path ? [[t('ui.versions.fullFolder'), v.folder_path]] : [],
			menu: [
				...stopItems(title.id, { ...v, label: name }, { hasFiles }, onchange),
				...(title.versions.length > 1 && !hasFiles && canRemove(v) ? [{ label: t('movies.versions.remove', { label: name }), icon: 'trash' as const, destructive: true, onselect: () => void remove(v) }] : [])
			],
			onchange: page ? () => openEdit(v) : undefined
		};
	}));
</script>

<TitleSection id="h-versions" title={t('movies.versions.title')} testid="book-versions" primary>
	{#snippet head()}
		<div class="tp-head-end"><Button icon="plus" disabled={!page} onclick={() => void openAdd()}>{t('ui.versions.add')}</Button></div>
	{/snippet}
	<VersionRows id="book-versions-list" {rows} changeLabel={(r) => t('books.change.title', { label: r.name })} menuLabel={(r) => t('movies.versions.actionsFor', { label: r.name })} />
</TitleSection>

<dialog bind:this={dialog} aria-labelledby="book-version-title" class="modal">
	<form onsubmit={save}>
		<h2 id="book-version-title" class="h2"><bdi>{editing ? t('books.change.title', { label: copyLabel(editing) }) : t('books.add.title', { name: title.name })}</bdi></h2>
		{#if !editing}
			<p class="small muted">{t('books.add.intro')}</p>
			<div class="field first">
				<label for="bv-form">{t('books.add.form')}</label>
				<select id="bv-form" class="input" bind:value={form} onchange={() => { edition = freeEdition(page, form); pickRulesId = defaultRulesId(form); error = ''; }}>
					<option value="ebook">{t('books.form.ebook')}</option>
					<option value="audiobook">{t('books.form.audiobook')}</option>
				</select>
			</div>
		{/if}
		{#if formRules.length}
			<div class="field" class:first={editing}>
				<label for="bv-rules">{t('discover.titleLibrary.quality')}</label>
				<select id="bv-rules" class="input" bind:value={pickRulesId}>
					{#each formRules as r (r.id)}<option value={r.id}>{r.name}</option>{/each}
				</select>
			</div>
		{/if}
		<div class="field" class:first={editing && !formRules.length}>
			<label for="bv-edition">{t(form === 'audiobook' ? 'books.edition.pickReader' : 'books.edition.pick')}</label>
			<select id="bv-edition" class="input" bind:value={edition} aria-describedby="bv-edition-hint" onchange={() => (error = '')}>
				<option value={0} disabled={used.has(0)}>{anyWords(form)}{used.has(0) ? ` (${t('books.edition.taken')})` : ''}</option>
				{#each choices as e (e.id)}<option value={e.id} disabled={used.has(e.id)}>{editionLine(e)}{used.has(e.id) ? ` (${t('books.edition.taken')})` : ''}</option>{/each}
			</select>
			<span class="hint" id="bv-edition-hint">{t(form === 'audiobook' ? 'books.edition.hintReader' : 'books.edition.hint')}{#if hasFile}{' '}{t('books.edition.hintFile')}{/if}</span>
		</div>
		<div class="field">
			<label for="bv-label">{t('books.add.name')}</label>
			<input id="bv-label" class="input" dir="auto" bind:value={label} maxlength="40" required={!!editing} />
			{#if !editing}<span class="hint">{t('books.add.nameHint')}</span>{/if}
		</div>
		{#if !editing && bookFolders.length > 1}
			<div class="field">
				<label for="bv-folder">{t('books.add.folder')}</label>
				<select id="bv-folder" class="input" bind:value={folder}>
					{#each bookFolders as f (f.id)}<option value={f.id}>{f.label || f.path} ({f.path})</option>{/each}
				</select>
			</div>
		{/if}
		{#if error}<p class="form-error" role="alert">{error}</p>{/if}
		<div class="row modal-actions">
			<Button variant="plain" onclick={() => dialog?.close()}>{t('movies.versions.cancel')}</Button>
			<Button variant="primary" type="submit" disabled={busy || used.has(edition) || (!!editing && !label.trim())} {busy}>{t(editing ? 'shows.versions.save' : 'movies.versions.addButton')}</Button>
		</div>
	</form>
</dialog>

<style>
	.modal { width: min(480px, calc(100vw - 32px)); max-height: calc(100dvh - 32px); overflow: auto; padding: var(--s-6); border: 0; border-radius: var(--r-modal); background: var(--surface-1); color: var(--text); box-shadow: var(--shadow-modal); }
	.modal::backdrop { background: var(--scrim); }
	.h2 { overflow-wrap: anywhere; }
	.first { margin-top: var(--s-5); }
	select { max-width: 100%; text-overflow: ellipsis; }
	.modal-actions { justify-content: flex-end; margin-top: var(--s-6); }
</style>
