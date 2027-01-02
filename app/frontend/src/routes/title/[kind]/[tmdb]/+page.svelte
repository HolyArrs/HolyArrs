<script lang="ts">
	import { BookExternalPage, TitlePage } from '#lib/discover/index.ts';
	import { page } from '$app/state';

	// Every movie and show opens the one title page (lib/discover TitlePage), whether it is in the Library or not; /library/<id> renders it too. Books not in the Library open BookExternalPage.
	const kind = $derived(page.params.kind ?? '');
	const tmdb = $derived(page.params.tmdb ?? '');
</script>

{#if kind === 'book'}
	{#key tmdb}<BookExternalPage id={tmdb} />{/key}
{:else}
	{#key `${kind}/${tmdb}`}<TitlePage {kind} {tmdb} />{/key}
{/if}
