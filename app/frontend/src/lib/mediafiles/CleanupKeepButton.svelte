<!-- HolyArrsDev: the title page's clean-up Keep, a round hero button beside the kept bell (it replaced the "Keep: no
clean-up rule picks this title" tick box under the hero). Kept (no clean-up rule picks the title): a green outlined shield
with a tick. Not kept (clean-up rules may pick it): a soft white filled broom with two sparkles. For owners and admins
(the people who could tick it). -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import ActionButton from '#lib/ui/ActionButton.svelte';
	import { cleanupKeep, loadCleanupKeep, setCleanupKeep } from './cleanup-keep.svelte.ts';

	let { titleId }: { titleId: number } = $props();

	const canKeep = $derived(session.can('users'));
	$effect(() => {
		if (canKeep) loadCleanupKeep(titleId);
	});
	const info = $derived(cleanupKeep.id === titleId ? cleanupKeep.info : null);
	const kept = $derived(!!info?.keep);
</script>

{#if canKeep && info}
	<ActionButton icon="trash" label={t(kept ? 'mediafiles.cleanup.heroKept' : 'mediafiles.cleanup.heroOpen')} tipAt="above-start" busy={cleanupKeep.busy} onclick={() => setCleanupKeep(titleId, !kept)} data-testid="hero-cleanup-keep" data-kept={kept}>
		{#snippet glyph()}
			<span class="broom" class:kept>
				<svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true">
					{#if kept}
						<path d="M12 2.6 L19.2 5.3 V11.3 C19.2 16 16.1 19.6 12 21.4 C7.9 19.6 4.8 16 4.8 11.3 V5.3 Z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
						<path d="M8.7 12.1 l2.2 2.2 4.4-4.6" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
					{:else}
						<g transform="translate(1.6 1.4)">
							<g transform="rotate(38 12 12)">
								<path d="M12 2.2 V9.5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
								<path d="M9.9 9.5 H14.1 L14.5 11.8 H9.5 Z" fill="currentColor" />
								<path d="M9.3 11.8 L14.7 11.8 L18.6 20.2 Q12 22.6 5.4 20.2 Z M10.2 15 L10.9 15 L9.9 20.9 L9.2 20.7 Z M11.65 15.2 H12.35 V21.4 H11.65 Z M13.1 15 L13.8 15 L14.8 20.7 L14.1 20.9 Z" fill="currentColor" fill-rule="evenodd" />
							</g>
						</g>
						<path d="M4.6 2.6 L5.33 4.472 L7.2 5.2 L5.33 5.928 L4.6 7.8 L3.87 5.928 L2 5.2 L3.87 4.472 Z" fill="currentColor" />
						<path d="M8.8 1.1 L9.16 2.036 L10.1 2.4 L9.16 2.764 L8.8 3.7 L8.436 2.764 L7.5 2.4 L8.436 2.036 Z" fill="currentColor" />
					{/if}
				</svg>
			</span>
		{/snippet}
	</ActionButton>
{/if}

<style>
	.broom { display: grid; place-items: center; color: rgb(255 255 255 / 78%); }
	.broom.kept { color: #5fd38d; }
</style>
