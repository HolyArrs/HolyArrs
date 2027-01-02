<script lang="ts">
	// Adds one book, or every book that is out and not in the Library, from an author's or a book series' page.
	import { tick } from 'svelte';
	import Button from '#lib/ui/Button.svelte';
	import { api, message } from '#lib/core/api.ts';
	import { t, tn } from '#lib/core/i18n/i18n.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { BookForm, BookSetBook } from '#lib/core/types-system.ts';
	import type { LibraryFolder, PickRulesView } from '#lib/core/types.ts';
	import { FORMS, formsFor } from './book-set.ts';

	let { onadded }: { /** Called when the dialog closes and something was added. */ onadded: (ids: string[]) => void | Promise<void> } = $props();

	let dialog: HTMLDialogElement | undefined = $state();
	let books = $state<BookSetBook[]>([]);
	// Asked for one book by its name; one that is left of several stays named in the list.
	let one = $state<BookSetBook | null>(null);
	let picked = $state<BookForm[]>([...FORMS]);
	let folders = $state<LibraryFolder[] | null>(null);
	let rules = $state<PickRulesView[]>([]);
	let ebookRule = $state(0);
	let audioRule = $state(0);
	let folder = $state(0);
	let folderError = $state('');
	let error = $state('');
	let failed = $state<{ name: string; why: string }[]>([]);
	let step = $state(0);
	let busy = $state(false);
	let stop = false;
	let added: string[] = [];

	const missingFolder = $derived(folders?.length === 0);
	const ebookRules = $derived(rules.filter((r) => r.kinds.includes('ebook')));
	const audioRules = $derived(rules.filter((r) => r.kinds.includes('audiobook')));

	export async function open(list: BookSetBook[], single = false) {
		one = single ? list[0] : null;
		[books, error, failed, step, added] = [list, '', [], 0, []];
		// One book starts with the forms there are (or both for Open Library / unknown forms); several start with both.
		picked = single && list[0].forms.length && !list[0].id.startsWith('openlibrary:') ? [...list[0].forms] : [...FORMS];
		dialog?.showModal();
		await loadFolders();
	}

	async function loadFolders() {
		folderError = '';
		try {
			const [lfRes, prRes] = await Promise.all([
				api.get<{ library_folders: LibraryFolder[] }>('/library-folders'),
				api.get<{ pick_rules: PickRulesView[] }>('/pick-rules').catch(() => ({ pick_rules: [] }))
			]);
			folders = lfRes.library_folders.filter((f) => f.kind === 'book');
			if (!folders.some((f) => f.id === folder)) folder = folders[0]?.id ?? 0;
			rules = prRes.pick_rules;
			const er = rules.filter((r) => r.kinds.includes('ebook'));
			const ar = rules.filter((r) => r.kinds.includes('audiobook'));
			if (!er.some((r) => r.id === ebookRule)) ebookRule = er[0]?.id ?? 0;
			if (!ar.some((r) => r.id === audioRule)) audioRule = ar[0]?.id ?? 0;
		} catch (e) {
			folderError = message(e);
		}
	}

	async function add(e: SubmitEvent) {
		e.preventDefault();
		if (!picked.length) return void (error = t('books.ask.pick'));
		[busy, stop, error, failed] = [true, false, '', []];
		const left: BookSetBook[] = [];
		for (const [i, b] of books.entries()) {
			if (stop) {
				left.push(...books.slice(i));
				break;
			}
			step = i + 1;
			try {
				await api.post('/books', {
					id: b.id,
					forms: (one ? picked : formsFor(b, picked)).map((format) => {
						const pick_rules_id = format === 'audiobook' ? audioRule : ebookRule;
						return { format, library_folder_id: folder, ...(pick_rules_id ? { pick_rules_id } : {}) };
					})
				});
				added.push(b.id);
			} catch (err) {
				failed.push({ name: b.name, why: message(err) });
				left.push(b);
			}
		}
		busy = false;
		if (failed.length) {
			// What is left can be tried again.
			books = left;
			await tick();
			dialog?.querySelector<HTMLElement>('[role="alert"]')?.focus();
			return;
		}
		if (added.length) toasts.push(one ? t('books.ask.done', { name: one.name }) : tn('books.ask.doneMany', added.length), 'ok');
		dialog?.close();
	}

	function closed() {
		stop = true;
		if (added.length) void onadded(added);
		added = [];
	}
</script>

<dialog bind:this={dialog} class="modal" aria-labelledby="book-ask-title" onclose={closed} oncancel={(e) => { if (busy) { e.preventDefault(); stop = true; } }} data-testid="book-ask">
	<form onsubmit={add}>
		<h2 id="book-ask-title" class="h2"><bdi>{one ? t('books.ask.add', { name: one.name }) : t('books.set.addAll')}</bdi></h2>
		{#if !one}<p class="small muted">{tn('books.ask.bulk', books.length)}</p>{/if}
		{#if missingFolder}
			<p class="none">{t('books.ask.noFolder')} <a href={to('/settings/library-folders?add')}>{t('books.ask.openFolders')}</a></p>
		{:else if folderError}
			<p class="form-error" role="alert">{t('books.ask.foldersFailed')}: {folderError}</p>
		{:else}
			<fieldset disabled={busy} aria-describedby={one ? undefined : 'book-ask-hint'}>
				<legend>{t(one ? 'books.ask.label' : 'books.ask.labelMany')}</legend>
				{#each FORMS as f (f)}
					<label class="form"><input type="checkbox" value={f} bind:group={picked} onchange={() => (error = '')} /> {t(`books.form.${f}`)}</label>
				{/each}
				{#if !one}<span class="hint" id="book-ask-hint">{t('books.ask.oneForm')}</span>{/if}
			</fieldset>
			{#if picked.includes('ebook') && ebookRules.length}
				<div class="field">
					<label for="book-ask-ebook-rules">{t('books.ask.ebookRules')}</label>
					<select id="book-ask-ebook-rules" class="input" bind:value={ebookRule} disabled={busy}>
						{#each ebookRules as r (r.id)}<option value={r.id}>{r.name}</option>{/each}
					</select>
				</div>
			{/if}
			{#if picked.includes('audiobook') && audioRules.length}
				<div class="field">
					<label for="book-ask-audio-rules">{t('books.ask.audioRules')}</label>
					<select id="book-ask-audio-rules" class="input" bind:value={audioRule} disabled={busy}>
						{#each audioRules as r (r.id)}<option value={r.id}>{r.name}</option>{/each}
					</select>
				</div>
			{/if}
			{#if folders && folders.length > 1}
				<div class="field">
					<label for="book-ask-folder">{t('books.ask.folder')}</label>
					<select id="book-ask-folder" class="input" bind:value={folder} disabled={busy}>
						{#each folders as f (f.id)}<option value={f.id}>{f.label || f.path} ({f.path})</option>{/each}
					</select>
				</div>
			{/if}
		{/if}
		<p class="step" role="status">{busy && books.length > 1 ? t('books.ask.progress', { n: step, total: books.length }) : ''}</p>
		{#if error}<p class="form-error" role="alert">{error}</p>{/if}
		{#if failed.length}
			<div class="form-error" role="alert" tabindex="-1">
				{#if one}{failed[0].why}{:else}{t('books.ask.someFailed')}
					<ul>{#each failed as f, i (i)}<li><bdi>{f.name}</bdi>: {f.why}</li>{/each}</ul>{/if}
			</div>
		{/if}
		<div class="row modal-actions">
			{#if busy && books.length > 1}<Button variant="plain" onclick={() => (stop = true)}>{t('books.ask.stop')}</Button>
			{:else}<Button variant="plain" disabled={busy} onclick={() => dialog?.close()}>{t('movies.versions.cancel')}</Button>{/if}
			{#if folderError}<Button variant="primary" onclick={() => void loadFolders()}>{t('ui.loadError.tryAgain')}</Button>
			{:else if !missingFolder}<Button variant="primary" type="submit" {busy} disabled={busy || !folders}>{t('books.ask.addButton')}</Button>{/if}
		</div>
	</form>
</dialog>

<style>
	.modal { width: min(480px, calc(100vw - 32px)); max-height: calc(100dvh - 32px); overflow: auto; padding: var(--s-6); border: 0; border-radius: var(--r-modal); background: var(--surface-1); color: var(--text); box-shadow: var(--shadow-modal); }
	.modal::backdrop { background: var(--scrim); }
	.h2 { overflow-wrap: anywhere; }
	fieldset { display: grid; gap: 2px; min-width: 0; margin: var(--s-5) 0; padding: 0; border: 0; }
	legend { padding: 0 0 4px; font: 600 14px/1.3 var(--font-ui); }
	.form { display: flex; align-items: center; gap: 10px; min-height: var(--tap); font: 500 15px/1.3 var(--font-ui); }
	.hint { color: var(--text-muted); font: 500 13px/1.4 var(--font-ui); }
	select { max-width: 100%; text-overflow: ellipsis; }
	.none { margin: var(--s-5) 0; }
	.none a { color: var(--accent-text); font-weight: 600; }
	.step { min-height: 1.4em; margin: var(--s-3) 0 0; color: var(--text-muted); font: 500 14px/1.4 var(--font-ui); }
	.form-error { overflow-wrap: anywhere; }
	.form-error ul { margin: 4px 0 0; padding-inline-start: 18px; }
	.modal-actions { justify-content: flex-end; margin-top: var(--s-4); }
</style>
