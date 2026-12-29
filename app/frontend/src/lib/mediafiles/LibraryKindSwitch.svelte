<!-- Movies / TV shows / Music, in the Library page where the tab bar replaces the side menu (#3182); the same control as on Explore. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import SegmentedControl from '#lib/ui/SegmentedControl.svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import type { Kind } from './library.ts';
	import type { ShelfKind } from './last-kind.ts';
	import { partsNow } from './parts.svelte.ts';

	let { kind, kinds }: { kind: Kind; kinds: ShelfKind[] } = $props();
	const options = $derived(kinds.map((k) => ({ value: k as Kind, label: t(`mediafiles.kinds.${k}`) })));
</script>

<!-- reset: false keeps the focus on the switch, so the arrow keys go on working. -->
<div class="kinds" class:wait={!partsNow.answer && !partsNow.failed}>
	<SegmentedControl fit {options} value={kind} label={t('mediafiles.libraryCards.types')} testid="library-kind" onchange={(k) => void goto(to(`/library?kind=${k}`), { reset: false })} />
</div>

<style>
	.kinds { display: none; }
	/* Until the app knows which parts are on, the row only holds its place: no choice shows that may not be there. */
	.wait { visibility: hidden; }
	/* Long names scroll sideways inside the row, never the page. */
	@media (max-width: 767px) {
		.kinds { display: block; overflow-x: auto; scrollbar-width: none; border-radius: var(--r-btn); }
		.kinds :global(.ui-seg) { display: flex; width: max-content; min-width: 100%; max-width: none; }
	}
	@media (max-width: 479px) { .kinds :global(.ui-seg button) { padding-inline: 6px; } }
</style>
