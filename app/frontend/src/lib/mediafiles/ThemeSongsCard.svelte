<!-- Settings: save theme songs in movie and show folders. Shown only while the theme_songs switch is on. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { plainMessage } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import PillButton from '#lib/ui/PillButton.svelte';
	import SettingsCard from '#lib/ui/SettingsCard.svelte';

	type Settings = { movies: boolean; shows: boolean };
	let settings = $state<Settings | null>(null);
	let busy = $state(false);
	let filling = $state(false);
	const held = $derived(session.held('theme_songs'));

	onMount(async () => {
		if (session.held('theme_songs')) return;
		try {
			settings = await api.get<Settings>('/settings/theme-songs');
		} catch {
			settings = null; // No settings permission: no card.
		}
	});

	// Sends only the value that changed, so the other one is never reset.
	async function save(change: Partial<Settings>) {
		if (!settings) return;
		const before = { ...settings };
		settings = { ...settings, ...change };
		busy = true;
		try {
			settings = await api.put<Settings>('/settings/theme-songs', change);
			toasts.push(t('settings.libraryFolders.themeSongsSaved'), 'ok');
		} catch (e) {
			settings = before;
			toasts.push(t('settings.libraryFolders.themeSongsNotSaved'), 'fail', { body: plainMessage(e) });
		} finally {
			busy = false;
		}
	}

	async function fill() {
		// A fill started while a switch is still saving would run on the old value.
		if (busy) return;
		filling = true;
		try {
			await api.post('/theme-songs/fill');
			toasts.push(t('settings.libraryFolders.themeSongsFilling'), 'ok');
		} catch (e) {
			toasts.push(t('settings.libraryFolders.themeSongsNotFilled'), 'fail', { body: plainMessage(e) });
		} finally {
			filling = false;
		}
	}
</script>

{#if settings && !held}
	<div class="sc-form" data-testid="theme-songs">
		<SettingsCard id="theme-songs" title={t('settings.libraryFolders.themeSongs')} description={t('settings.libraryFolders.themeSongsDesc')} icon="music">
			<label class="checkline">
				<input type="checkbox" checked={settings.movies} disabled={busy} onchange={(e) => save({ movies: e.currentTarget.checked })} data-testid="theme-songs-movies" />
				<span><b>{t('settings.libraryFolders.themeSongsMovies')}</b><br /><span class="hint">{t('settings.libraryFolders.themeSongsMoviesHint')}</span></span>
			</label>
			<label class="checkline">
				<input type="checkbox" checked={settings.shows} disabled={busy} onchange={(e) => save({ shows: e.currentTarget.checked })} data-testid="theme-songs-shows" />
				<span><b>{t('settings.libraryFolders.themeSongsShows')}</b><br /><span class="hint">{t('settings.libraryFolders.themeSongsShowsHint')}</span></span>
			</label>
			<p class="hint">{t('settings.libraryFolders.themeSongsKeep')}</p>
			{#if settings.movies || settings.shows}
				<p><PillButton small icon="search" disabled={filling || busy} onclick={fill} data-testid="theme-songs-fill">{t('settings.libraryFolders.themeSongsFill')}</PillButton></p>
			{/if}
		</SettingsCard>
	</div>
{/if}
