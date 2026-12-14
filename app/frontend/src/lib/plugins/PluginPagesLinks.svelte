<script lang="ts">
	// A running plugin's own pages, opened in a sandboxed frame, and who besides the owner may open each one.
	import { api } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import { to } from '#lib/core/paths.ts';
	import { pageAudience, pluginPages, type PageAudience, type PluginPageEntry } from '#lib/ui/plugin-cards.ts';
	import { refreshPluginPages } from '#lib/ui/plugin-pages.svelte.ts';

	let { id }: { id: string } = $props();
	let pages = $state<PluginPageEntry[]>([]);
	$effect(() => {
		const want = id;
		void pluginPages().then((ps) => (pages = ps.filter((p) => p.plugin === want)));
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
	}
	async function pin(p: PluginPageEntry, on: boolean) {
		p.pinned = on;
		try {
			await api.put(`/plugins/${encodeURIComponent(p.plugin)}/pages/${encodeURIComponent(p.id)}`, { pinned: on });
			await refreshPluginPages();
		} catch {
			p.pinned = !on;
			toasts.push(t('plugins.failed'), 'fail');
		}
	}
</script>

{#if pages.length}
	<div class="pages" data-testid="plugin-pages">
		<h3>{t('plugins.ownPages')}</h3>
		{#each pages as p (p.id)}
			<div class="row">
				<Button variant="secondary" icon="arrowUpRight" href={to(`/add-ons/${encodeURIComponent(p.plugin)}/${encodeURIComponent(p.id)}`)}>{p.title}</Button>
				<select class="input" aria-label={t('plugins.pageWho', { title: p.title })} value={pageAudience(p)} onchange={(e) => void choose(p, e.currentTarget.value as PageAudience)} data-testid="plugin-page-who">
					{#each choices as c (c)}<option value={c}>{words[c]}</option>{/each}
				</select>
				<label class="switch"><input type="checkbox" role="switch" aria-label={t('plugins.pagePinLabel', { title: p.title })} checked={!!p.pinned} onchange={(e) => void pin(p, e.currentTarget.checked)} data-testid="plugin-page-pin" /><span class="sw" aria-hidden="true"></span><span>{t('plugins.pagePin')}</span></label>
			</div>
		{/each}
	</div>
{/if}

<style>
	.pages { display: flex; flex-direction: column; gap: 8px; margin-top: var(--s-3); }
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
	select { width: auto; min-width: 0; max-width: 100%; }
	/* Same small section label as About and Can access. */
	h3 { margin: 0; font-size: 12px; font-weight: 600; color: var(--text-muted); letter-spacing: normal; }
</style>
