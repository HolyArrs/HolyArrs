<script lang="ts">
	// One game: its details, what it sent to a Downloader, and the Releases its last search kept, best first, to send by hand.
	import { onDestroy } from 'svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import { message } from '#lib/core/api.ts';
	import { bytes, ago } from '#lib/core/format.ts';
	import { to } from '#lib/core/paths.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { goto } from '$app/navigation';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { gamesApi, PICK_AT, type GameRelease, type GameView } from './api.ts';
	import { downloadState, gameState } from './words.ts';
	import GameCover from './GameCover.svelte';
	import StatePill from './StatePill.svelte';

	let { id }: { id: number } = $props();

	let game = $state<GameView | null>(null);
	let error = $state('');
	let busy = $state('');
	let skipped = $state<string[]>([]);
	let note = $state('');
	let confirmRemove = $state(false);
	let showRefused = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	const st = $derived(game ? gameState({ ...game, download: game.downloads[0] }) : null);
	const fits = $derived(game ? game.releases.filter((r) => !r.refused && !r.turned_down) : []);
	const others = $derived(game ? game.releases.filter((r) => r.refused || r.turned_down) : []);

	async function load() {
		clearTimeout(timer);
		try {
			game = await gamesApi.view(id);
			error = '';
		} catch (e) {
			error = message(e);
		}
		if (game && (game.state === 'downloading' || game.searching)) timer = setTimeout(load, 5000);
	}
	$effect(() => {
		void id;
		game = null;
		void load();
	});
	onDestroy(() => clearTimeout(timer));

	async function act(name: string, fn: () => Promise<unknown>, ok?: string) {
		busy = name;
		try {
			await fn();
			if (ok) toasts.push(ok, 'ok');
			await load();
		} catch (e) {
			toasts.push(message(e), 'fail');
		} finally {
			busy = '';
		}
	}

	async function search(pick: boolean) {
		busy = pick ? 'pick' : 'search';
		try {
			const out = await gamesApi.search(id, pick);
			skipped = out.skipped;
			note = out.note;
			if (out.sent) toasts.push(t('games.page.sent', { name: out.sent.release_name }), 'ok');
			await load();
		} catch (e) {
			toasts.push(message(e), 'fail');
		} finally {
			busy = '';
		}
	}

	async function remove() {
		busy = 'remove';
		try {
			await gamesApi.remove(id);
			toasts.push(t('games.page.removed', { name: game?.name ?? '' }), 'ok');
			await goto(to('/games'));
		} catch (e) {
			toasts.push(message(e), 'fail');
			busy = '';
		}
	}

	const seeders = (r: GameRelease) => (r.protocol === 'torrent' && r.seeders != null ? String(r.seeders) : '');
</script>

<svelte:head><title>{game?.name ?? t('games.title')} · HolyArrs</title></svelte:head>

<p class="back small"><a href={to('/games')}><Icon name="chevronLeft" size={14} /> {t('games.title')}</a></p>

{#if error && !game}
	<LoadError hasData={false} message={error} onretry={load} />
{:else if !game}
	<p class="muted">{t('games.loading')}</p>
{:else}
	<header class="hero">
		<div class="art"><GameCover src={game.cover_url} name={game.name} /></div>
		<div class="info">
			<h1>{game.name}{#if game.year}<span class="muted"> ({game.year})</span>{/if}</h1>
			<p class="meta small muted">{game.platform_label}{#if game.genres.length} · {game.genres.slice(0, 3).join(', ')}{/if}{#if game.released} · {t('games.page.released', { date: game.released })}{/if}</p>
			{#if st}<StatePill label={st.label} tone={st.tone} />{/if}
			{#if game.note}<p class="note small">{game.note}</p>{/if}
			{#if game.state === 'have' && game.folder}<p class="small"><span class="muted">{t('games.page.folder')}</span> <code class="mono">{game.folder}</code></p>{/if}
			{#if game.summary}<p class="sum fit-clamp" style="--fit-lines: 5">{game.summary}</p>{/if}
			<div class="actions">
				{#if game.state === 'wanted'}
					<Button variant="primary" icon="download" busy={busy === 'pick'} disabled={!!busy || game.searching} onclick={() => search(true)} data-testid="game-search-pick">{t('games.page.searchPick')}</Button>
				{/if}
				<Button icon="search" busy={busy === 'search'} disabled={!!busy || game.searching} onclick={() => search(false)} data-testid="game-search">{t('games.page.search')}</Button>
				{#if game.state === 'have'}
					<Button icon="replay" busy={busy === 'again'} disabled={!!busy} onclick={() => act('again', () => gamesApi.lookAgain(id), t('games.page.lookingAgain'))}>{t('games.page.lookAgain')}</Button>
				{/if}
				<Button icon="refresh" busy={busy === 'refresh'} disabled={!!busy} onclick={() => act('refresh', () => gamesApi.refresh(id))}>{t('games.page.refresh')}</Button>
				<label class="checkline small auto">
					<input type="checkbox" checked={game.auto_search} disabled={!!busy} onchange={(e) => act('auto', () => gamesApi.setAutoSearch(id, e.currentTarget.checked))} />
					{t('games.page.autoSearch')}
				</label>
			</div>
		</div>
	</header>

	{#if game.downloads.length}
		<section class="block" aria-labelledby="dl-head">
			<h2 id="dl-head">{t('games.page.downloads')}</h2>
			<ul class="rows">
				{#each game.downloads as d (d.id)}
					<li class="row-item">
						<div class="grow">
							<p class="rname mono fit-one" title={d.release_name}>{d.release_name}</p>
							<p class="xs muted">{downloadState(d)} · {d.downloader ?? ''} {bytes(d.size)} · {ago(d.sent_at)}</p>
							{#if d.detail}<p class="xs" class:bad={d.state === 'failed'}>{d.detail}</p>{/if}
						</div>
						{#if d.state === 'downloading' || d.state === 'sent'}
							<div class="bar-wrap"><ProgressBar value={Math.round(d.progress * 100)} label={downloadState(d)} size="sm" tone="info" showValue /></div>
						{/if}
					</li>
				{/each}
			</ul>
		</section>
	{/if}

	<section class="block" aria-labelledby="rel-head">
		<h2 id="rel-head">{t('games.page.releases')}</h2>
		{#if game.searching}<p class="small muted" role="status">{t('games.page.searching')}</p>{/if}
		{#if note}<p class="small">{note}</p>{/if}
		{#if skipped.length}<p class="xs muted">{t('games.page.skipped', { list: skipped.join('; ') })}</p>{/if}
		{#if !game.releases.length}
			<p class="muted small">{game.last_search_at ? t('games.page.noReleases') : t('games.page.notSearched')}</p>
		{:else}
			<p class="xs muted">{t('games.page.pickAt', { n: PICK_AT })}</p>
			{#snippet list(rows: GameRelease[])}
				<ul class="rows">
					{#each rows as r (r.id)}
						<li class="row-item" class:dim={!!r.refused || r.turned_down}>
							<div class="grow">
								<p class="rname mono fit-one" title={r.name}>{#if r.info_url}<a href={r.info_url} target="_blank" rel="noreferrer noopener">{r.name}</a>{:else}{r.name}{/if}</p>
								<p class="xs muted">
									<Icon name={r.protocol === 'usenet' ? 'usenet' : 'torrent'} size={12} />
									{r.source_name} · {bytes(r.size)}{#if seeders(r)} · {t('games.page.seeders', { n: seeders(r) })}{/if}{#if r.published} · {ago(r.published)}{/if}
								</p>
								<p class="xs reasons">
									{#if r.turned_down}<span class="bad">{t('games.page.turnedDown')}</span>{:else if r.refused}<span class="bad">{t('games.page.refused', { why: r.refused })}</span>{:else}{r.reasons.join(' · ')}{/if}
								</p>
							</div>
							<span class="score" class:good={r.score >= PICK_AT && !r.refused} title={r.reasons.join('\n')}>{r.score}</span>
							<div class="ra">
								<Button size="sm" variant={!r.refused && !r.turned_down ? 'primary' : 'secondary'} icon="download" busy={busy === 'pick' + r.id} disabled={!!busy || game.state === 'downloading'} onclick={() => act('pick' + r.id, () => gamesApi.pick(r.id), t('games.page.sent', { name: r.name }))}>{t('games.page.send')}</Button>
								{#if !r.turned_down}
									<Button size="sm" variant="plain" icon="x" disabled={!!busy} onclick={() => act('down' + r.id, () => gamesApi.turnDown(r.id))}>{t('games.page.turnDown')}</Button>
								{/if}
							</div>
						</li>
					{/each}
				</ul>
			{/snippet}
			{@render list(fits)}
			{#if others.length}
				<button type="button" class="more small" onclick={() => (showRefused = !showRefused)} aria-expanded={showRefused}>
					<Icon name={showRefused ? 'chevronUp' : 'chevronDown'} size={14} /> {t('games.page.others', { n: others.length })}
				</button>
				{#if showRefused}{@render list(others)}{/if}
			{/if}
		{/if}
	</section>

	<section class="block danger">
		{#if confirmRemove}
			<p class="small">{t('games.page.removeSure')}</p>
			<div class="actions">
				<Button variant="destructive" icon="trash" busy={busy === 'remove'} onclick={remove}>{t('games.page.remove')}</Button>
				<Button variant="plain" onclick={() => (confirmRemove = false)}>{t('games.page.keep')}</Button>
			</div>
		{:else}
			<Button variant="plain" icon="trash" onclick={() => (confirmRemove = true)}>{t('games.page.remove')}</Button>
		{/if}
	</section>
{/if}

<style>
	.back a {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		color: var(--text-muted);
		text-decoration: none;
	}
	.back a:hover {
		color: var(--text);
	}
	.hero {
		display: grid;
		grid-template-columns: 200px 1fr;
		gap: 24px;
		margin: 8px 0 28px;
	}
	h1 {
		margin: 0 0 6px;
		font: 700 var(--t-title1, 28px) / 1.15 var(--font-display, var(--font-ui));
	}
	.meta {
		margin: 0 0 10px;
	}
	.note {
		margin: 10px 0 0;
	}
	.sum {
		margin: 12px 0 0;
		color: var(--text-muted);
		max-width: 70ch;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		align-items: center;
		margin-top: 16px;
	}
	.auto {
		margin-left: 4px;
	}
	.block {
		margin: 0 0 28px;
	}
	h2 {
		font: 600 var(--t-title3, 18px) / 1.3 var(--font-ui);
		margin: 0 0 10px;
	}
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.row-item {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px 12px;
		border-radius: var(--r-panel);
		background: var(--surface-1);
		border: 1px solid var(--line);
	}
	.row-item.dim {
		opacity: 0.72;
	}
	.row-item p {
		margin: 0;
	}
	.rname {
		font-size: 13px;
	}
	.rname a {
		color: inherit;
	}
	.reasons {
		color: var(--text-muted);
		margin-top: 2px !important;
	}
	.bad {
		color: var(--fail-text);
	}
	.score {
		flex: none;
		min-width: 40px;
		text-align: center;
		font: 600 13px/1 var(--font-mono);
		padding: 5px 6px;
		border-radius: var(--r-sm);
		background: color-mix(in srgb, var(--text) 8%, transparent);
	}
	.score.good {
		background: color-mix(in srgb, var(--ok) 18%, transparent);
		color: var(--ok-text);
	}
	.ra {
		flex: none;
		display: flex;
		gap: 4px;
	}
	.bar-wrap {
		flex: none;
		width: 180px;
	}
	.more {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		margin: 10px 0 6px;
		padding: 4px 0;
		border: 0;
		background: none;
		color: var(--text-muted);
		cursor: pointer;
	}
	.more:hover {
		color: var(--text);
	}
	.danger {
		border-top: 1px solid var(--line);
		padding-top: 16px;
	}
	@media (max-width: 720px) {
		.hero {
			grid-template-columns: 1fr;
		}
		.art {
			max-width: 180px;
		}
		.row-item {
			flex-wrap: wrap;
		}
		.bar-wrap {
			width: 100%;
		}
	}
</style>
