<script lang="ts">
	// A few built-in sites to add with one press, for someone who has no Sources yet or is adding one.
	import Button from '../ui/Button.svelte';
	import { api } from '../core/api.ts';
	import { t } from '../core/i18n/i18n.svelte.ts';
	import { serverWords } from '../core/i18n/server-words.ts';
	import { plainMessage } from '../core/settings.ts';
	import { toasts } from '../core/toasts.svelte.ts';
	import { onMount } from 'svelte';
	import { emptyForm, formBody, pickSite, suggestedSites } from './api.ts';
	import type { SourceView } from './types.ts';

	// compact shows names alone on one wrapping row, for the setup card that fits without scrolling.
	let { onadded, compact = false }: { onadded: () => void | Promise<void>; compact?: boolean } = $props();

	// null until the Sources are read, so a site already added never flashes up.
	let have = $state<(string | undefined)[] | null>(null);
	let adding = $state('');
	const sites = $derived(have ? suggestedSites(have) : []);
	const kindWords = $derived<Record<string, string>>({ movie: t('settings.sources.movies'), tv: t('settings.sources.tvShows'), music: t('settings.sources.music') });

	onMount(async () => {
		try {
			have = (await api.get<{ sources: SourceView[] }>('/sources')).sources.map((s) => s.site);
		} catch {
			have = null;
		}
	});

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
		have = [...(have ?? []), id];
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
	}
</script>

{#if sites.length}
	<section class="suggest" class:compact data-testid="suggested-sites">
		<h2>{t('sources.suggest.title')}</h2>
		<p class="hint">{t('sources.suggest.hint')}</p>
		<ul>
			{#each sites as s (s.id)}
				<li>
					<Button icon="plus" size={compact ? 'sm' : 'md'} full disabled={!!adding} busy={adding === s.id} onclick={() => add(s.id)} data-testid="suggest-{s.id}">
						<b>{s.name}</b>
						{#if !compact}<small>{s.anime ? t('sources.suggest.anime') : s.kinds.map((k) => kindWords[k]).join(' · ')}</small>{/if}
					</Button>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<style>
	.suggest { margin: var(--s-4) 0; }
	h2 { margin: 0; font: 600 15px/1.3 var(--font-ui); }
	.hint { margin: 2px 0 var(--s-3); }
	ul { display: flex; flex-wrap: wrap; gap: var(--s-2); margin: 0; padding: 0; list-style: none; }
	li :global(.ui-btn) { height: 100%; text-align: start; }
	.compact { margin: var(--s-3) 0 0; }
	.compact ul { justify-content: center; }
	.compact h2, .compact .hint { text-align: center; }
	.compact .hint { margin-bottom: var(--s-2); }
	b, small { display: block; }
	small { color: var(--text-muted); font-weight: 400; }
</style>
