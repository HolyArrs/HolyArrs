<script lang="ts">
	import { tick } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Field from '#lib/ui/Field.svelte';

	// Stalled after and Try the next Release after, which may not cross: a download is never
	// acted on before it counts as stalled. The page keeps the check at save time.
	let { after = $bindable(), act = $bindable() }: { after?: number; act?: number } = $props();
	let error = $state('');
	let actInput = $state<HTMLInputElement>();

	// Run by the page as it saves. When Stalled after is above Try the next Release after and the
	// latter is still at its saved value, only Stalled after was moved, so the latter is raised to
	// match. One the person changed is theirs: it stays, and the save is refused on it. This runs at
	// save rather than as either field changes, so nothing moves while they type and nothing about
	// their edits is kept. The browser stops the save first when Stalled after is outside the
	// field's range, so such a value is never copied.
	export function settle(savedAct: number) {
		if (Number(act) < Number(after) && Number(act) === Number(savedAct)) act = Number(after);
	}

	// Says why a save was refused on the field to change and puts the cursor there. Advanced
	// opens first if it was closed, since a closed one hides both.
	export async function refuse(message: string) {
		error = message;
		const advanced = actInput?.closest('details');
		if (advanced && !advanced.open) advanced.open = true;
		await tick();
		actInput?.focus();
	}

	// Discard puts the saved values back, so a refusal of the edited ones no longer applies.
	export function clear() {
		error = '';
	}
</script>

<!-- An edit to either field takes the message away (input fires only on edits, never as the cursor leaves). -->
<Field id="st-stall" label={t('settings.downloaders.stalledAfter')} hint={t('settings.downloaders.stalledAfterHint')}>
	<input id="st-stall" class="input" type="number" min="0.1" max="168" step="any" bind:value={after} oninput={() => (error = '')} />
</Field>
<Field id="st-act" label={t('settings.downloaders.tryNext')} hint={t('settings.downloaders.tryNextHint')} {error}>
	<input
		bind:this={actInput}
		id="st-act"
		class="input"
		type="number"
		min="0.1"
		max="720"
		step="any"
		bind:value={act}
		oninput={() => (error = '')}
		aria-invalid={error ? true : undefined}
		aria-describedby={error ? 'st-act-error' : undefined}
	/>
</Field>
