<script lang="ts">
	// A cell of the Library's lists. Who wrote a book and its book series open their pages.
	import PersonText from '#lib/ui/PersonText.svelte';
	import { to } from '../core/paths.ts';
	import type { TitleView } from '../core/types.ts';

	let { t, column, text, tabindex }: { t: TitleView; column: string; text: string; tabindex: number } = $props();
	const authors = $derived(column === 'author' ? (t.book?.authors ?? []) : []);
	const set = $derived(column === 'bookset' ? t.book?.series : undefined);
</script>

{#if authors.length}{#each authors as a, i (a.id)}{i ? ', ' : ''}<a href={to(`/library/authors/${a.id}`)} {tabindex}><bdi>{a.name}</bdi></a>{/each}
{:else if set}<a href={to(`/library/bookseries/${set.id}`)} {tabindex}><bdi>{text}</bdi></a>
{:else}<PersonText {text} />{/if}

<style>
	a { color: inherit; }
	a:hover { text-decoration: underline; text-underline-offset: 3px; }
</style>
