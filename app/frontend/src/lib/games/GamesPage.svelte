<script lang="ts">
	// Games: every kept game as a card with its state, and the lookup that keeps new ones.
	import { onDestroy, onMount } from 'svelte';
	import Button from '#lib/ui/Button.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import PageHeader from '#lib/ui/PageHeader.svelte';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import SegmentedControl from '#lib/ui/SegmentedControl.svelte';
	import { message } from '#lib/core/api.ts';
	import { to } from '#lib/core/paths.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { gamesApi, type Game, type GamesSettings, type Platform } from './api.ts';
	import { gameState } from './words.ts';
	import AddGame from './AddGame.svelte';
	import GameCover from './GameCover.svelte';
	import StatePill from './StatePill.svelte';

	type Show = 'all' | 'wanted' | 'downloading' | 'have';

	let games = $state<Game[]>([]);
	let platforms = $state<Platform[]>([]);
	let settings = $state<GamesSettings | null>(null);
	let loaded = $state(false);
	let error = $state('');
	let adding = $state(false);
	let show = $state<Show>('all');
	let platform = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;

	const shown = $derived(games.filter((g) => (show === 'all' || g.state === show) && (!platform || g.platform === platform)));
	const onPlatforms = $derived(platforms.filter((p) => games.some((g) => g.platform === p.slug)));
	const counts = $derived({
		all: games.length,
		wanted: games.filter((g) => g.state === 'wanted').length,
		downloading: games.filter((g) => g.state === 'downloading').length,
		have: games.filter((g) => g.state === 'have').length
	});

	async function load() {
		clearTimeout(timer);
		try {
			const [g, p, s] = await Promise.all([gamesApi.list(), platforms.length ? Promise.resolve(platforms) : gamesApi.platforms(), settings ? Promise.resolve(settings) : gamesApi.settings()]);
			games = g;
			platforms = p;
			settings = s;
			error = '';
			if (!games.length && s.lookup) adding = true;
		} catch (e) {
			error = message(e);
		} finally {
			loaded = true;
		}
		// Downloads move on their own; the page follows them while any is in flight.
		if (games.some((g) => g.state === 'downloading')) timer = setTimeout(load, 10_000);
	}
	onMount(load);
	onDestroy(() => clearTimeout(timer));

	function added(g: Game) {
		games = [...games.filter((x) => x.id !== g.id), g].sort((a, b) => a.name.localeCompare(b.name));
		void load();
	}
</script>

<svelte:head><title>{t('games.title')} · HolyArrs</title></svelte:head>

<PageHeader title={t('games.title')} subtitle={t('games.subtitle')}>
	{#snippet actions()}
		{#if settings?.lookup}
			<Button variant={adding ? 'secondary' : 'primary'} icon={adding ? 'x' : 'plus'} onclick={() => (adding = !adding)}>{adding ? t('games.add.close') : t('games.add.title')}</Button>
		{/if}
		<Button href={to('/settings/games')} icon="settings">{t('games.settings')}</Button>
	{/snippet}
</PageHeader>

{#if !loaded}
	<p class="muted">{t('games.loading')}</p>
{:else if error && !games.length}
	<LoadError hasData={false} message={error} onretry={load} />
{:else}
	{#if settings && !settings.lookup}
		<EmptyState icon="key" title={t('games.noKeys.title')} text={t('games.noKeys.text')} action={{ label: t('games.noKeys.action'), href: to('/settings/games'), icon: 'settings' }} />
	{:else if settings && !settings.folder}
		<p class="notice small" role="status">{t('games.noFolder')} <a href={to('/settings/games')}>{t('games.settings')}</a></p>
	{/if}

	{#if adding && settings?.lookup}
		<AddGame {platforms} defaultPlatform={settings.platform} onadded={added} />
	{/if}

	{#if games.length}
		<div class="filters">
			<SegmentedControl
				size="sm"
				label={t('games.filter')}
				options={[
					{ value: 'all', label: t('games.show.all', { n: counts.all }) },
					{ value: 'wanted', label: t('games.show.wanted', { n: counts.wanted }) },
					{ value: 'downloading', label: t('games.show.downloading', { n: counts.downloading }) },
					{ value: 'have', label: t('games.show.have', { n: counts.have }) }
				] as { value: Show; label: string }[]}
				value={show}
				onchange={(v: Show) => (show = v)}
				testid="games-show"
			/>
			{#if onPlatforms.length > 1}
				<select class="input pick" bind:value={platform} aria-label={t('games.add.platform')}>
					<option value="">{t('games.allPlatforms')}</option>
					{#each onPlatforms as p (p.slug)}<option value={p.slug}>{p.label}</option>{/each}
				</select>
			{/if}
		</div>
		{#if shown.length}
			<ul class="grid">
				{#each shown as g (g.id)}
					{@const st = gameState(g)}
					<li>
						<a class="card-link" href={to('/games/' + g.id)} data-testid="game-card">
							<GameCover src={g.cover_url} name={g.name} />
							<span class="name fit-one">{g.name}</span>
							<span class="meta xs muted fit-one">{g.platform_label ?? g.platform}{#if g.year} · {g.year}{/if}</span>
							<StatePill label={st.label} tone={st.tone} />
							{#if g.state === 'downloading' && g.download}
								<ProgressBar value={Math.round(g.download.progress * 100)} label={st.label} size="sm" tone="info" />
							{/if}
						</a>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="muted">{t('games.noneShown')}</p>
		{/if}
	{:else if settings?.lookup && !adding}
		<EmptyState icon="plus" title={t('games.empty.title')} text={t('games.empty.text')} action={{ label: t('games.add.title'), onclick: () => (adding = true), icon: 'plus' }} />
	{/if}
{/if}

<style>
	.filters {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
		align-items: center;
		margin-bottom: 16px;
	}
	.pick {
		width: auto;
		min-width: 160px;
	}
	.grid {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
		gap: 20px 16px;
	}
	.card-link {
		display: flex;
		flex-direction: column;
		gap: 6px;
		color: inherit;
		text-decoration: none;
		border-radius: var(--r-card);
	}
	.card-link:focus-visible {
		outline: none;
		box-shadow: var(--focus-ring);
	}
	.card-link:hover .name {
		color: var(--accent-text);
	}
	.name {
		font-weight: 600;
		margin-top: 4px;
	}
	.card-link :global(.pill) {
		align-self: flex-start;
	}
</style>
