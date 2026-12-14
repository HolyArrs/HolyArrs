<script lang="ts">
	// A running plugin's own pages, opened in a sandboxed frame, and who besides the owner may open each one.
	import { api } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { to } from '#lib/core/paths.ts';
	import { pageAudience, type PageAudience, type PluginPageEntry } from '#lib/ui/plugin-cards.ts';
	import { pagesNow, refreshPluginPages } from '#lib/ui/plugin-pages.svelte.ts';

	let { id }: { id: string } = $props();
	// The sidebar draws the same list, so a switch shows there at once.
	const pages = $derived(pagesNow.list.filter((p) => p.plugin === id));
	$effect(() => {
		void id;
		void refreshPluginPages();
	});
	const choices: PageAudience[] = ['owner', 'admins', 'everyone', 'kids'];
	const words: Record<PageAudience, string> = {
		get owner() { return t('plugins.pageForOwner'); },
		get admins() { return t('plugins.pageForAdmins'); },
		get everyone() { return t('plugins.pageForEveryone'); },
		get kids() { return t('plugins.pageForKids'); }
	};
	async function choose(p: PluginPageEntry, v: PageAudience) {
		const was = { for: p.for, kids: p.kids };
		p.for = v === 'owner' ? undefined : v === 'kids' ? 'everyone' : v;
		p.kids = v === 'kids';
		try {
			await api.put(`/plugins/${encodeURIComponent(p.plugin)}/pages/${encodeURIComponent(p.id)}`, { for: v === 'kids' ? 'everyone' : v, kids: v === 'kids' });
		} catch {
			p.for = was.for;
			p.kids = was.kids;
			toasts.push(t('plugins.failed'), 'fail');
		}
		// Read again: an answer from before the change must not undo it on screen.
		void refreshPluginPages();
	}
	async function pin(p: PluginPageEntry, on: boolean) {
		p.pinned = on;
		try {
			await api.put(`/plugins/${encodeURIComponent(p.plugin)}/pages/${encodeURIComponent(p.id)}`, { pinned: on });
		} catch {
			p.pinned = !on;
			toasts.push(t('plugins.failed'), 'fail');
		}
		// Read again: an answer from before the change must not undo it on screen.
		void refreshPluginPages();
	}
</script>

{#if pages.length}
	<div class="pages" data-testid="plugin-pages">
		<h3>{t('plugins.ownPages')}</h3>
		{#each pages as p (p.id)}
			<div class="row" role="group" aria-label={p.title}>
				<span class="t"><Button variant="secondary" icon="arrowUpRight" href={to(`/add-ons/${encodeURIComponent(p.plugin)}/${encodeURIComponent(p.id)}`)}>{p.title}</Button></span>
				<select class="input" aria-label={t('plugins.pageWho', { title: p.title })} value={pageAudience(p)} onchange={(e) => void choose(p, e.currentTarget.value as PageAudience)} data-testid="plugin-page-who">
					{#each choices as c (c)}<option value={c}>{words[c]}</option>{/each}
				</select>
				<label class="switch"><input type="checkbox" role="switch" aria-label={t('plugins.pagePinLabel', { title: p.title })} checked={!!p.pinned} onchange={(e) => void pin(p, e.currentTarget.checked)} data-testid="plugin-page-pin" /><span class="sw" aria-hidden="true"></span><span>{t('plugins.pagePin')}</span></label>
			</div>
		{/each}
	</div>
{/if}

<style>
	/* One grid for every page, so the choices and switches line up whatever the titles' length. */
	.pages { display: grid; grid-template-columns: fit-content(50%) auto 1fr; align-items: center; gap: 8px 12px; margin-top: var(--s-3); }
	.row { display: contents; }
	.t { min-width: 0; }
	select { width: auto; min-width: 0; max-width: 100%; }
	/* Same small section label as About and Can access. */
	h3 { grid-column: 1 / -1; margin: 0; font-size: 12px; font-weight: 600; color: var(--text-muted); letter-spacing: normal; }
	/* Phone: the page on its own line with its two choices under it, and more room between pages than inside one. */
	@media (max-width: 600px) {
		.pages { grid-template-columns: minmax(0, 1fr); gap: 16px; }
		.row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
		.t { flex-basis: 100%; }
	}
</style>
