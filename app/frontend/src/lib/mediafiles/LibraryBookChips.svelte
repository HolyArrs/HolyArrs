<!-- The active filters and grouping that only books have, as chips over the Library list. -->
<script lang="ts">
	import Chip from '#lib/ui/Chip.svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import type { BookGroup } from './book-shelf.ts';
	import type { FilterState } from './table.ts';

	let { filter, authors, group, setFilter, groupBooks }: { filter: FilterState; authors: { id: number; name: string }[]; group: BookGroup | null; setFilter: (patch: Partial<FilterState>) => void; groupBooks: (by: BookGroup | null) => void } = $props();
	const chips = $derived([
		...(filter.forms && filter.forms !== 'any' ? [{ label: t(`books.form.${filter.forms}`), off: () => setFilter({ forms: 'any' }) }] : []),
		...(filter.author ? [{ label: authors.find((a) => a.id === filter.author)?.name ?? t('books.filter.authorId', { id: filter.author }), off: () => setFilter({ author: 0 }) }] : []),
		...(group ? [{ label: t(`books.grouped.${group}`), off: () => groupBooks(null) }] : [])
	]);
</script>

{#each chips as c (c.label)}<Chip label={c.label} selected onclick={c.off} onremove={c.off} />{/each}
