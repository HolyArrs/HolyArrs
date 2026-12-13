<script lang="ts">
	// Built-in sites to add with one press: a few suggested ones first, then every other built-in site,
	// for someone who has no Sources yet or is adding one.
	import Button from '../ui/Button.svelte';
	import SegmentedControl from '../ui/SegmentedControl.svelte';
	import { api } from '../core/api.ts';
	import { lang, t } from '../core/i18n/i18n.svelte.ts';
	import { serverWords } from '../core/i18n/server-words.ts';
	import { plainMessage } from '../core/settings.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { onMount, tick } from 'svelte';
	import { emptyForm, formBody, pickSite, siteChoices, siteFits, type SiteChoice, type SiteFilter } from './api.ts';
	import type { SourceView } from './types.ts';

	// compact shows only the suggested names on one wrapping row, for the setup card that fits without scrolling.
	// onpick takes a site that asks for an account, so its form opens with the site filled in.
	let { onadded, onpick, compact = false }: { onadded: () => void | Promise<void>; onpick?: (id: string) => void; compact?: boolean } = $props();

	// null until the Sources are read, so a site already added never flashes up.
	let have = $state<{ site?: string; name: string }[] | null>(null);
	let adding = $state('');
	let filter = $state<SiteFilter>('all');
	let heading = $state<HTMLElement>();
	const choices = $derived(have ? siteChoices(have) : []);
	const first = $derived(choices.filter((s) => s.suggested && !s.key));
	const rest = $derived(choices.filter((s) => !first.includes(s) && (!s.key || onpick)));
	const shown = $derived(rest.filter((s) => siteFits(s, filter)));
	const kindWords = $derived<Record<string, string>>({ movie: t('settings.sources.movies'), tv: t('settings.sources.tvShows'), music: t('settings.sources.music') });
	const filters = $derived<{ value: SiteFilter; label: string }[]>([
		{ value: 'all', label: t('sources.suggest.all') },
		{ value: 'movie', label: t('settings.sources.movies') },
		{ value: 'tv', label: t('settings.sources.tvShows') },
		{ value: 'music', label: t('settings.sources.music') },
		{ value: 'anime', label: t('sources.suggest.anime') }
	]);

	onMount(async () => {
		try {
			have = (await api.get<{ sources: SourceView[] }>('/sources')).sources;
		} catch {
			have = null;
		}
	});

	// facts is the small line under a name: what it serves, its language when not English, and an account when it needs one.
	function facts(s: SiteChoice): string {
		const out = [s.anime ? t('sources.suggest.anime') : s.kinds.map((k) => kindWords[k]).join(' · ')];
		if (s.language) out.push(languageName(s.language));
		if (s.key) out.push(t('sources.suggest.account'));
		return out.join(' · ');
	}

	function languageName(code: string): string {
		try {
			return new Intl.DisplayNames([lang.value], { type: 'language' }).of(code) ?? code;
		} catch {
			return code;
		}
	}

	function press(s: SiteChoice) {
		if (s.key) onpick?.(s.id);
		else void add(s.id);
	}

	async function add(id: string) {
		adding = id;
		const form = emptyForm();
		form.format = 'site';
		pickSite(form, id);
		let saved: SourceView;
		try {
			saved = await api.post<SourceView>('/sources', formBody(form));
		} catch (err) {
			toasts.push(t('sources.suggest.failed'), 'fail', { body: plainMessage(err) });
			adding = '';
			return;
		}
		have = [...(have ?? []), { site: id, name: saved.name }];
		const title = t('settings.sources.saved', { name: saved.name });
		// Tested at once, so a site that can't be reached from here says so.
		try {
			const r = await api.post<{ ok: boolean; text: string }>(`/sources/${saved.id}/test`);
			if (r.ok) toasts.push(title, 'ok');
			else toasts.push(title, 'fail', { body: serverWords(r.text) });
		} catch (err) {
			toasts.push(title, 'fail', { body: plainMessage(err) });
		}
		adding = '';
		await onadded();
		// The pressed button is gone; focus goes back to the list's heading instead of the page top.
		await tick();
		heading?.focus();
	}
</script>

{#snippet site(s: SiteChoice)}
	<li>
		<Button icon={s.key ? 'chevronRight' : 'plus'} size={compact ? 'sm' : 'md'} disabled={!!adding} busy={adding === s.id} onclick={() => press(s)} data-testid="suggest-{s.id}">
			<b>{s.name}</b>
			{#if !compact}<small>{facts(s)}</small>{/if}
		</Button>
	</li>
{/snippet}

{#if first.length || (!compact && rest.length)}
	<section class="suggest" class:compact data-testid="suggested-sites" aria-labelledby="suggest-title">
		<h2 id="suggest-title" tabindex="-1" bind:this={heading}>{t('sources.suggest.title')}</h2>
		<p class="hint">{t('sources.suggest.hint')}</p>
		{#if first.length}
			<ul>
				{#each first as s (s.id)}{@render site(s)}{/each}
			</ul>
		{/if}
		{#if !compact && rest.length}
			<details class="more" data-testid="all-sites" open={!first.length}>
				<summary>{t('sources.suggest.more', { n: rest.length })}</summary>
				<div class="filter"><SegmentedControl size="sm" wrap options={filters} bind:value={filter} label={t('sources.suggest.filter')} testid="site-filter" /></div>
				{#if shown.length}
					<ul>
						{#each shown as s (s.id)}{@render site(s)}{/each}
					</ul>
				{:else}
					<p class="hint">{t('sources.suggest.noneHere')}</p>
				{/if}
			</details>
		{/if}
	</section>
{/if}

<style>
	.suggest { margin: var(--s-4) 0; }
	h2 { margin: 0; font: 600 15px/1.3 var(--font-ui); }
	h2:focus { outline: none; }
	.hint { margin: 2px 0 var(--s-3); }
	ul { display: flex; flex-wrap: wrap; gap: var(--s-2); margin: 0; padding: 0; list-style: none; }
	li :global(.ui-btn) { height: 100%; text-align: start; }
	b, small { display: block; }
	small { color: var(--text-muted); font-weight: 400; }
	.more { margin-top: var(--s-3); }
	.more summary { cursor: pointer; font-weight: var(--weight-semibold); }
	.filter { margin: var(--s-3) 0; }
	.compact { margin: var(--s-3) 0 0; }
	.compact ul { justify-content: center; }
	.compact h2, .compact .hint { text-align: center; }
	.compact .hint { margin-bottom: var(--s-2); }
</style>
