<script lang="ts">
	// Looks a game up on IGDB or RAWG by name and keeps it for one platform; "Look for it now" searches the Sources at once.
	import Button from '#lib/ui/Button.svelte';
	import { message } from '#lib/core/api.ts';
	import { to } from '#lib/core/paths.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { gamesApi, type Found, type Game, type Platform } from './api.ts';
	import GameCover from './GameCover.svelte';

	let { platforms, defaultPlatform, onadded }: { platforms: Platform[]; defaultPlatform: string; onadded: (g: Game) => void } = $props();

	let q = $state('');
	let busy = $state(false);
	let error = $state('');
	let found = $state<Found[] | null>(null);
	let picks = $state<Record<string, string>>({});
	let adding = $state('');
	let searchNow = $state(true);

	const label = (slug: string) => platforms.find((p) => p.slug === slug)?.label ?? slug;
	const key = (f: Found) => f.source + ':' + f.source_id;

	async function look(e: SubmitEvent) {
		e.preventDefault();
		const name = q.trim();
		if (!name) return;
		busy = true;
		error = '';
		try {
			found = await gamesApi.lookup(name);
			const next: Record<string, string> = {};
			for (const f of found) next[key(f)] = f.platforms.includes(defaultPlatform) ? defaultPlatform : (f.platforms[0] ?? defaultPlatform);
			picks = next;
		} catch (err) {
			error = message(err);
			found = null;
		} finally {
			busy = false;
		}
	}

	async function add(f: Found) {
		const platform = picks[key(f)] ?? defaultPlatform;
		adding = key(f);
		error = '';
		try {
			const g = await gamesApi.add(f, platform, searchNow);
			toasts.push(t('games.add.added', { name: g.name, platform: label(platform) }), 'ok');
			f.kept = { ...(f.kept ?? {}), [platform]: g.id };
			onadded(g);
		} catch (err) {
			error = message(err);
		} finally {
			adding = '';
		}
	}
</script>

<section class="add card" aria-label={t('games.add.title')}>
	<form class="bar" onsubmit={look}>
		<input class="input" type="search" bind:value={q} placeholder={t('games.add.placeholder')} aria-label={t('games.add.placeholder')} autocomplete="off" spellcheck="false" data-testid="game-lookup" />
		<Button type="submit" variant="primary" icon="search" {busy} disabled={!q.trim()}>{t('games.add.look')}</Button>
	</form>
	<label class="checkline small"><input type="checkbox" bind:checked={searchNow} /> {t('games.add.searchNow')}</label>
	{#if error}<p class="form-error" role="alert">{error}</p>{/if}
	{#if found && !found.length}
		<p class="muted small">{t('games.add.none')}</p>
	{:else if found}
		<ul class="found">
			{#each found as f (key(f))}
				{@const kept = f.kept?.[picks[key(f)]]}
				<li>
					<div class="art"><GameCover src={f.cover_url} name={f.name} /></div>
					<div class="about">
						<p class="name">{f.name}{#if f.year}<span class="muted"> ({f.year})</span>{/if}</p>
						{#if f.genres.length}<p class="xs muted">{f.genres.slice(0, 3).join(' · ')}</p>{/if}
						{#if f.summary}<p class="xs sum fit-clamp" style="--fit-lines: 2">{f.summary}</p>{/if}
					</div>
					<div class="act">
						<select class="input" bind:value={picks[key(f)]} aria-label={t('games.add.platform')}>
							{#each f.platforms.length ? f.platforms : platforms.map((p) => p.slug) as slug (slug)}<option value={slug}>{label(slug)}</option>{/each}
						</select>
						{#if kept}
							<Button size="sm" href={to('/games/' + kept)} icon="check">{t('games.add.kept')}</Button>
						{:else}
							<Button size="sm" variant="primary" icon="plus" busy={adding === key(f)} disabled={!!adding} onclick={() => add(f)}>{t('games.add.add')}</Button>
						{/if}
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</section>

<style>
	.add {
		display: flex;
		flex-direction: column;
		gap: 10px;
		margin-bottom: 20px;
	}
	.bar {
		display: flex;
		gap: 8px;
	}
	.bar .input {
		flex: 1;
		min-width: 0;
	}
	.found {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 10px;
	}
	.found li {
		display: grid;
		grid-template-columns: 56px 1fr auto;
		gap: 12px;
		align-items: center;
		padding: 8px;
		border-radius: var(--r-panel);
		background: var(--surface-1);
	}
	.about {
		min-width: 0;
	}
	.name {
		margin: 0;
		font-weight: 600;
	}
	.sum {
		margin: 4px 0 0;
		color: var(--text-muted);
	}
	.act {
		display: flex;
		gap: 8px;
		align-items: center;
	}
	.act select {
		max-width: 180px;
	}
	@media (max-width: 640px) {
		.found li {
			grid-template-columns: 48px 1fr;
		}
		.act {
			grid-column: 1 / -1;
			justify-content: flex-end;
		}
	}
</style>
