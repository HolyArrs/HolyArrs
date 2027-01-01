<script lang="ts">
	// One permission switch in a "May" list (person editor, invite, New people). A switch that needs others still off is greyed out in place,
	// with what it needs under its name; one already on stays usable so it can be turned off. A part of Request titles shows ticked and greyed out while that is on. The reason is its description, not part of its name.
	import { joined, t } from '#lib/core/i18n/i18n.svelte.ts';
	import type { Perm } from '#lib/core/session.svelte.ts';
	import { permCovered, permNeeds } from './perm-ticks.ts';

	let { perms, p, permWord, testid, onchange }: { perms: readonly Perm[]; p: Perm; permWord: Record<Perm, string>; testid?: string; onchange: (on: boolean) => void } = $props();

	const uid = $props.id();
	const covered = $derived(permCovered(perms, p));
	const on = $derived(covered || perms.includes(p));
	const needs = $derived(on ? [] : permNeeds(perms, p));
	const why = $derived(covered ? t('settings.users.permAskHas', { what: permWord.ask }) : needs.length ? t('settings.users.needs', { what: listed(needs) }) : '');

	// The two kind switches are either/or; everything else is needed as well.
	function listed(list: readonly Perm[]): string {
		const words = (l: readonly Perm[], type: 'conjunction' | 'disjunction') => joined(l.map((x) => permWord[x]), type);
		const kinds: readonly Perm[] = list.filter((x) => x === 'auto_approve' || x === 'auto_approve_shows');
		if (kinds.length < 2) return words(list, 'conjunction');
		const rest = list.filter((x) => !kinds.includes(x)).map((x) => permWord[x]);
		return joined([...rest, words(kinds, 'disjunction')]);
	}
</script>

<label class="checkline" class:off={!!why}
	><input type="checkbox" data-testid={testid} checked={on} disabled={!!why} aria-label={why ? permWord[p] : undefined} aria-describedby={why ? `${uid}-need` : undefined} onchange={(e) => onchange(e.currentTarget.checked)} />
	<span>{permWord[p]}{#if why}<span class="hint" id="{uid}-need">{why}</span>{/if}</span></label
>

<style>
	.off { cursor: not-allowed; }
	.off > span { color: var(--text-muted); }
	.hint { display: block; }
</style>
