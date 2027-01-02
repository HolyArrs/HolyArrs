<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api } from '#lib/core/api.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import type { DownloaderForm } from './downloaders.ts';
	let { id, form = $bindable() }: { id: number; form: DownloaderForm } = $props();
	type AfterKind = 'movies' | 'shows' | 'music' | 'books';
	const afterKinds = $derived<AfterKind[]>(session.held('books') ? ['movies', 'shows', 'music'] : ['movies', 'shows', 'music', 'books']);
	let afterCategories = $state<string[]>([]);
	let afterCategoriesListed = $state(false);
	const afterCategoryClient = $derived(id || undefined);
	$effect(() => {
		const id = afterCategoryClient;
		let active = true;
		afterCategories = [];
		afterCategoriesListed = false;
		if (id) {
			api.get<{ listed: boolean; categories: string[] }>(`/downloaders/${id}/categories`)
				.then((r) => {
					if (!active) return;
					afterCategories = r.categories ?? [];
					afterCategoriesListed = r.listed;
				})
				.catch(() => { if (active) afterCategoriesListed = false; });
		}
		return () => { active = false; };
	});
	function afterCategoryOptions(current: string): string[] {
		const main = [form.category, form.category_movies, form.category_shows, form.category_music, ...(session.held('books') ? [] : [form.category_books ?? ''])].map((c) => c.trim().toLowerCase());
		const choices = afterCategories.filter((c) => !main.includes(c.toLowerCase()));
		return current && !choices.includes(current) ? [current, ...choices] : choices;
	}
	function getAfter(k: AfterKind): string {
		return k === 'books' ? (form.category_after_import_books ?? '') : form[`category_after_import_${k}`];
	}
	function setAfter(k: AfterKind, v: string) {
		if (k === 'books') form.category_after_import_books = v;
		else form[`category_after_import_${k}`] = v;
	}
	const afterLabel = (k: AfterKind) => t(k === 'movies' ? 'settings.downloaders.categoryMovies' : k === 'shows' ? 'settings.downloaders.categoryShows' : k === 'music' ? 'settings.downloaders.categoryMusic' : 'settings.downloaders.categoryBooks');
</script>

<Field id="dl-cat-after-mode" label={t('settings.downloaders.categoryAfterImport')}>
	<select id="dl-cat-after-mode" class="input" bind:value={form.after_import_mode} data-testid="dl-cat-after-mode">
		<option value="off">{t('settings.downloaders.afterImportOff')}</option>
		<option value="single">{t('settings.downloaders.afterImportSingle')}</option>
		<option value="type">{t('settings.downloaders.afterImportType')}</option>
	</select>
</Field>
{#if form.after_import_mode === 'single'}
	<Field id="dl-cat-after" label={t('settings.downloaders.categoryAfterImport')} hint={t('settings.downloaders.categoryAfterImportHint')}>
		{#if afterCategoriesListed}
			<select id="dl-cat-after" class="input" bind:value={form.category_after_import} aria-describedby="dl-cat-after-hint" data-testid="dl-cat-after">
				<option value="">{t('settings.downloaders.afterImportOff')}</option>
				{#each afterCategoryOptions(form.category_after_import) as category (category)}<option value={category}>{category}</option>{/each}
			</select>
		{:else}
			<input id="dl-cat-after" class="input" bind:value={form.category_after_import} maxlength="64" aria-describedby="dl-cat-after-hint" data-testid="dl-cat-after" />
		{/if}
	</Field>
{:else if form.after_import_mode === 'type'}
	<p class="hint">{t('settings.downloaders.afterImportTypeHint')}</p>
	{#each afterKinds as kind (kind)}
		<Field id="dl-cat-after-{kind}" label={afterLabel(kind)}>
			{#if afterCategoriesListed}
				<select id="dl-cat-after-{kind}" class="input" value={getAfter(kind)} onchange={(e) => setAfter(kind, e.currentTarget.value)} data-testid="dl-cat-after-{kind}">
					<option value="">{t('settings.downloaders.afterImportOff')}</option>
					{#each afterCategoryOptions(getAfter(kind)) as category (category)}<option value={category}>{category}</option>{/each}
				</select>
			{:else}
				<input id="dl-cat-after-{kind}" class="input" value={getAfter(kind)} oninput={(e) => setAfter(kind, e.currentTarget.value)} maxlength="64" data-testid="dl-cat-after-{kind}" />
			{/if}
		</Field>
	{/each}
{/if}
<Field id="dl-cat-replaced" label={t('settings.downloaders.categoryAfterReplace')} hint={t('settings.downloaders.categoryAfterReplaceHint')}>
	{#if afterCategoriesListed}
		<select id="dl-cat-replaced" class="input" bind:value={form.category_after_replace} aria-describedby="dl-cat-replaced-hint" data-testid="dl-cat-replaced">
			<option value="">{t('settings.downloaders.afterImportOff')}</option>
			{#each afterCategoryOptions(form.category_after_replace) as category (category)}<option value={category}>{category}</option>{/each}
		</select>
	{:else}
		<input id="dl-cat-replaced" class="input" bind:value={form.category_after_replace} maxlength="64" aria-describedby="dl-cat-replaced-hint" data-testid="dl-cat-replaced" />
	{/if}
</Field>
