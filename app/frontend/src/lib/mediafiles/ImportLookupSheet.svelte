<!-- Looks up what a scanned folder is when the scan did not find it or found the wrong one. -->
<script lang="ts">
	import { untrack } from 'svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Isolated from '#lib/ui/Isolated.svelte';
	import { message } from '../core/api.ts';
	import { ltr, t } from '#lib/core/i18n/i18n.svelte.ts';
	import { canCopy } from './import-view.ts';
	import { lookupIdHint, lookupMatches, type LookupMatch } from './title-lookup.ts';
	import type { AdoptCandidate, ImportKind } from './organise.ts';

	let { f, kind, onuse, onclose }: { f: AdoptCandidate; kind: ImportKind; onuse: (m: LookupMatch) => void; onclose: () => void } = $props();

	const of = $derived(kind === 'music' ? 'artist' : kind);
	const title = $derived(t('library.import.lookUpFor', { word: t(`library.import.word.${of}`), folder: ltr(f.folder) }));
	const placeholder = $derived(t({ movie: 'library.import.phMovie', show: 'library.import.phShow', artist: 'library.import.phMusic', book: 'library.import.phBook' }[of]));

	let term = $state(untrack(() => f.parsed_name + (f.parsed_year ? ` ${f.parsed_year}` : '')));
	let found = $state<LookupMatch[]>([]);
	let looking = $state(false);
	let error = $state('');

	async function lookup(e?: SubmitEvent) {
		e?.preventDefault();
		if (!term.trim()) return;
		looking = true;
		error = '';
		try {
			found = (await lookupMatches(of, term)).map((m) => (of === 'movie' ? { ...m, key: m.key.replace('tmdb:', '') } : m));
			if (!found.length) error = t('library.import.nothingFound', { id: lookupIdHint[of] });
		} catch (err) {
			error = message(err);
		} finally {
			looking = false;
		}
	}
	// The folder name is already in the box: search it straight away.
	untrack(() => void lookup());
</script>

<Sheet open {title} size="md" placement="top" {onclose}>
	<form class="look" onsubmit={lookup} data-testid="import-lookup">
		<label class="sr-only" for="look-term"><Isolated text={title} /></label>
		<!-- svelte-ignore a11y_autofocus -->
		<input id="look-term" class="input" bind:value={term} {placeholder} autocomplete="off" autofocus />
		<Button type="submit" busy={looking}>{t('library.byHand.lookUp')}</Button>
	</form>
	{#if error}<p class="form-error" role="alert">{error}</p>{/if}
	{#if found.length}
		<ul class="found">
			{#each found as m (m.key)}
				<li>
					<span class="small">{m.name}{m.year ? ` (${m.year})` : ''}</span>
					{#if m.title_id}<span class="xs muted have">{t('mediafiles.adopt.inLibrary')}</span>{/if}
					{#if !m.title_id || canCopy(f, kind)}
						<Button variant="plain" onclick={() => m.key && onuse(m)}>{t('library.byHand.useThis')}</Button>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
</Sheet>

<style>
	.look { display: flex; flex-wrap: wrap; gap: var(--s-2); }
	.look .input { flex: 1 1 200px; }
	.found { list-style: none; padding: 0; margin: var(--s-2) 0 0; }
	.found li { display: flex; justify-content: space-between; align-items: center; gap: var(--s-2); min-height: 44px; padding: var(--s-1) 0; }
	.found .have { margin-inline-start: auto; text-align: end; }
	.found li + li { border-top: 1px solid var(--line); }
	@media (max-width: 600px) { .look > :global(.ui-btn) { width: 100%; } }
</style>
