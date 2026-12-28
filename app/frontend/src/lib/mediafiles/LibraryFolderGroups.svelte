<script lang="ts">
	// The Library folders, grouped under Movies, Shows and Music: each kind folds away to its heading, and each folder is a card that opens its settings.
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import { dateTime } from '#lib/core/format.ts';
	import type { LibraryFolder, PickRulesView } from '#lib/core/types.ts';
	import { qualityValue } from './folder-quality.ts';
	import { freeParts, kindIcon, kindWord, sizeParts } from './folder-card.ts';
	import type { TitleDefaults } from './types.ts';

	let {
		folders,
		rules,
		titleDefaults,
		tone,
		health,
		reveal = null,
		onopen
	}: {
		folders: LibraryFolder[];
		rules: PickRulesView[];
		titleDefaults: TitleDefaults | null;
		tone: (f: LibraryFolder) => string;
		health: (f: LibraryFolder) => string;
		/** The kind of the folder whose settings are open: its group opens, so closing the settings can put focus back on the card. */
		reveal?: string | null;
		onopen: (f: LibraryFolder) => void;
	} = $props();

	const byKind = $derived(['movie', 'show', 'music'].map((k) => ({ k, items: folders.filter((f) => (f.kind || 'movie') === k) })).filter((g) => g.items.length));

	// Kinds folded away on this page, kept in this browser. Storage can be blocked, so it fails to all open.
	const closedKey = 'holyarrs.settings.libraryFolders.closed';
	let closedKinds = $state<string[]>((() => { try { return JSON.parse(localStorage.getItem(closedKey) ?? '[]'); } catch { return []; } })());
	function setClosed(k: string, closed: boolean) {
		if (closedKinds.includes(k) === closed) return;
		closedKinds = closed ? [...closedKinds, k] : closedKinds.filter((x) => x !== k);
		try { localStorage.setItem(closedKey, JSON.stringify(closedKinds)); } catch { /* remembering is optional */ }
	}
	$effect(() => {
		if (reveal) setClosed(reveal, false);
	});
</script>

{#snippet card(f: LibraryFolder)}
	{@const size = sizeParts(f.free_space)}
	{@const fp = freeParts(f.free_space)}
	<li class="folder k-{f.kind || 'movie'}" id="folder-{f.id}">
		<!-- The whole card opens the folder's settings; it reads like the Home storage tile: kind and name, the free room large, then the full path. -->
		<button type="button" class="open" onclick={() => onopen(f)} aria-haspopup="dialog" aria-labelledby="fn-{f.id}" aria-describedby="fd-{f.id}" title="{f.path}{f.health_checked_at ? ` · ${t('settings.libraryFolders.checkedAt', { when: dateTime(f.health_checked_at) })}` : ''}" data-testid="folder-open">
			<span class="top">
				<span class="ic" aria-hidden="true"><Icon name={kindIcon(f.kind || 'movie')} size={18} /></span>
				<span class="name" id="fn-{f.id}">{f.label || f.path}</span><span class="kind" data-testid="folder-kind">{f.kind === 'show' ? t('settings.libraryFolders.forShows') : f.kind === 'music' ? t('settings.libraryFolders.forMusic') : t('settings.libraryFolders.forMovies')}</span>
				<span class="go" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
			</span>
			<span class="desc" id="fd-{f.id}">
				<span class="free">{#if fp[0].trim()}<span class="fw">{fp[0].trim()}</span>{/if}<b>{size.num}</b><small>{size.unit}</small>{#if fp[1]?.trim()}<span class="fw">{fp[1].trim()}</span>{/if}</span>
				<span class="where"><bdi dir="ltr">{f.path}</bdi></span>
				{#if !f.other_drive && f.health_reason && tone(f) !== 'ok' && f.health !== 'no_hardlink'}<span class="why {tone(f)}">{f.health_reason}</span>{/if}
				<span class="foot">
					<span class="st {tone(f)}"><i></i><span>{health(f)}</span></span>
					{#if rules.length}<span class="qline"><span class="ql">{t('settings.libraryFolders.quality')}</span> <span class="qv" class:own={qualityValue(f, rules, titleDefaults).own}>{qualityValue(f, rules, titleDefaults).text}</span></span>{/if}
				</span>
			</span>
		</button>
	</li>
{/snippet}
<!-- Each kind folds away to its heading; the choice is remembered in this browser. -->
<div class="fl-groups">
	{#each byKind as g (g.k)}
		<details class="fl-group" open={!closedKinds.includes(g.k)} ontoggle={(e) => setClosed(g.k, !e.currentTarget.open)}>
			<summary><h3><span class="gi" aria-hidden="true"><Icon name={kindIcon(g.k)} size={16} /></span>{kindWord(g.k)}<span class="cnt">{g.items.length}</span></h3><span class="chev" aria-hidden="true"><Icon name="chevronDown" size={16} /></span></summary>
			<ul class="fl">{#each g.items as f (f.id)}{@render card(f)}{/each}</ul>
		</details>
	{/each}
</div>

<style>
	/* Movies, Shows and Music: a heading that folds its grid of cards away; as many cards to a row as fit. */
	.fl-groups { display: flex; flex-direction: column; gap: 20px; }
	.fl-group > summary { display: flex; align-items: center; gap: 8px; width: fit-content; max-width: 100%; margin: 0 0 10px -8px; padding: 6px 8px; border-radius: calc(8px * var(--radius-scale, 1)); list-style: none; cursor: pointer; }
	.fl-group > summary::-webkit-details-marker { display: none; }
	.fl-group > summary:hover { background: color-mix(in srgb, var(--text) 5%, transparent); }
	.fl-group > summary:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.fl-group:not([open]) > summary { margin-bottom: 0; }
	.fl-group h3 { display: flex; align-items: center; gap: 8px; margin: 0; font: 600 15px/1.3 var(--font-ui); color: var(--text); }
	.chev { display: inline-grid; color: var(--text-muted); transition: transform var(--dur) var(--ease-out); }
	.fl-group:not([open]) .chev { transform: rotate(-90deg); }
	:global([dir='rtl']) .fl-group:not([open]) .chev { transform: rotate(90deg); }
	@media (prefers-reduced-motion: reduce) { .chev { transition: none; } }
	.gi { display: inline-grid; color: var(--text-muted); }
	.cnt { padding: 2px 8px; border-radius: var(--r-pill); background: var(--surface-2); color: var(--text-muted); font: 600 11px/1.4 var(--font-ui); font-variant-numeric: tabular-nums; }
	.fl { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 300px), 1fr)); gap: 12px; }

	/* One card per folder, in the Settings card look: a hairline, the panel colour and rounded corners. The whole card is the button. */
	.folder { --kc: #1ea9be; }
	.k-show { --kc: #8b5cf6; }
	.k-music { --kc: #e0890b; }
	.folder { display: flex; min-width: 0; scroll-margin-top: calc(var(--topbar, 56px) + 16px); }
	.open {
		display: flex; flex-direction: column; width: 100%; min-width: 0; padding: 16px 18px; margin: 0;
		border: var(--sheet-edge, 1px solid var(--line)); border-radius: var(--sheet-r, calc(20px * var(--radius-scale, 1)));
		background: var(--sheet-bg, var(--surface-1)); box-shadow: var(--sheet-shadow, none);
		color: var(--text); font: inherit; text-align: start; cursor: pointer;
		transition: border-color var(--dur-fast) var(--ease-out), box-shadow var(--dur-fast) var(--ease-out);
	}
	.open:hover { border-color: var(--line-strong, var(--line)); }
	.open:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.open:hover .go { color: var(--text); transform: translateX(2px); }
	:global([dir='rtl']) .go { transform: scaleX(-1); }
	:global([dir='rtl']) .open:hover .go { transform: scaleX(-1) translateX(2px); }
	/* A link to #folder-ID marks the folder it opens on. */
	.folder:target .open { border-color: color-mix(in srgb, var(--accent, var(--kc)) 60%, transparent); }

	.top { display: flex; align-items: center; gap: 10px; min-width: 0; }
	.ic { flex: none; width: 30px; height: 30px; display: grid; place-items: center; border-radius: calc(9px * var(--radius-scale, 1)); color: color-mix(in srgb, var(--kc) 82%, var(--text)); background: color-mix(in srgb, var(--kc) 14%, transparent); }
	.name { flex: 1; min-width: 0; font: 700 16px/1.3 var(--font-ui); letter-spacing: -0.01em; overflow-wrap: anywhere; }
	.kind { display: none; }
	.go { flex: none; display: inline-grid; color: var(--text-faint, var(--text-muted)); transition: transform var(--dur) var(--ease-out), color var(--dur-fast) var(--ease-out); }
	.desc { display: flex; flex-direction: column; flex: 1; min-width: 0; }
	/* Free room: the number large, the unit small beside it, as on the Home storage tile. */
	.free { display: flex; align-items: baseline; flex-wrap: wrap; gap: 0 6px; margin-top: 14px; font-variant-numeric: tabular-nums; }
	.free b { font: 800 34px/1 var(--font-display); letter-spacing: -0.04em; color: var(--text); }
	.free small, .free .fw { font: 500 13px/1.2 var(--font-ui); color: var(--text-muted); }
	.free small { margin-inline-start: -2px; }
	/* The whole path, wrapped at any character so a long one never runs out of the card. */
	.where { display: block; margin-top: 8px; color: var(--text-muted); font: 400 13px/1.45 var(--font-ui); overflow-wrap: anywhere; }
	.why { display: block; margin-top: 6px; font: 500 13px/1.4 var(--font-ui); color: var(--fail-text, var(--fail)); overflow-wrap: anywhere; }
	.why.wait { color: var(--wait-text, var(--wait)); }
	/* The state and the quality at the card's foot; the state wraps under when space is short. */
	/* Status and quality each get their own line, whatever their length, so every card reads the same. */
	.foot { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; margin-top: auto; padding-top: 14px; min-width: 0; }
	/* Starts where the status chip's dot does, so the two lines read as one column. */
	.qline { display: inline-flex; align-items: baseline; gap: 6px; min-width: 0; max-width: 100%; padding-inline-start: 10px; font: 500 12px/1.3 var(--font-ui); }
	.qline .qv { font-size: 13px; }
	/* The state is a quiet pill; a long state in any language wraps inside it. */
	.st { flex: 0 1 auto; display: inline-flex; align-items: center; flex-wrap: wrap; gap: 4px 6px; max-width: 100%; min-width: 0; padding: 4px 10px; border-radius: var(--r-pill); background: var(--surface-2); color: var(--text-muted); font: 500 12px/1.3 var(--font-ui); }
	.st i { flex: none; width: 7px; height: 7px; border-radius: 50%; background: var(--ok); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ok) 18%, transparent); }
	.st.wait { color: var(--wait-text, var(--text)); background: color-mix(in srgb, var(--wait) 14%, transparent); }
	.st.fail { color: var(--fail-text, var(--text)); background: color-mix(in srgb, var(--fail) 12%, transparent); }
	.st.wait i { background: var(--wait); box-shadow: 0 0 0 3px color-mix(in srgb, var(--wait) 22%, transparent); }
	.st.fail i { background: var(--fail); box-shadow: 0 0 0 3px color-mix(in srgb, var(--fail) 22%, transparent); }
	.st .why-link { flex: none; color: var(--accent-text, var(--text)); text-decoration: underline; text-underline-offset: 2px; }
	.ql { flex: none; color: var(--text-muted); font: 500 12px/1.3 var(--font-ui); }
	.qv { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font: 500 14px/1.3 var(--font-ui); text-align: start; }
	.own .qv, .qv.own { color: var(--text); }
	@container settings (max-width: 600px) {
		.open { padding: 14px; }
		.free b { font-size: 30px; }
	}
</style>
