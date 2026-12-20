<!-- A title page's theme song: what is in the title's folder, Find theme song, and a sheet to play and choose candidates, open their sources or give an own MP3 file. Shown only while the theme_songs switch is on. -->
<script lang="ts">
	import { api } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { to } from '#lib/core/paths.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { plainMessage } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import PillButton from '#lib/ui/PillButton.svelte';
	import SettingRow from '#lib/ui/SettingRow.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { themeSongWords, themeSongCanFind, themeSongFollower, themeSongProvider, type ThemeSong } from './theme-song.ts';

	let { titleId }: { titleId: number } = $props();

	let theme = $state<ThemeSong | null>(null);
	let asking = $state(false);
	let open = $state(false);
	const held = $derived(session.held('theme_songs'));

	// Drops answers and timers of a title no longer shown and stops asking
	// once the row is gone; see themeSongFollower.
	const follower = themeSongFollower(
		(id) => api.get<ThemeSong>(`/titles/${id}/theme-song`),
		(s) => (theme = s)
	);
	const queued = (s: ThemeSong) => s.state === 'queued';

	$effect(() => {
		const id = titleId;
		open = false;
		asking = false;
		if (held) {
			follower.stop();
			theme = null;
			return;
		}
		void follower.show(id);
		return () => follower.stop();
	});

	async function act(run: () => Promise<ThemeSong>, waiting: (s: ThemeSong) => boolean, ok?: string) {
		const at = follower.current();
		asking = true;
		try {
			if ((await follower.act(run, waiting)) && ok) toasts.push(ok, 'ok');
		} catch (e) {
			if (at === follower.current()) toasts.push(t('mediafiles.themeSong.couldNot'), 'fail', { body: plainMessage(e) });
		} finally {
			if (at === follower.current()) asking = false;
		}
	}

	const find = () => act(() => api.post<ThemeSong>(`/titles/${titleId}/theme-song`), queued);
	// A choice keeps the row on choose until the file is written.
	const choose = (candidate: string) => act(() => api.post<ThemeSong>(`/titles/${titleId}/theme-song/choose`, { candidate }), (s) => s.state === 'choose', t('mediafiles.themeSong.chosen'));

	async function giveFile(e: Event & { currentTarget: HTMLInputElement }) {
		const file = e.currentTarget.files?.[0];
		e.currentTarget.value = '';
		if (!file) return;
		await act(() => api.request<ThemeSong>(`/titles/${titleId}/theme-song/file`, { method: 'PUT', raw: file }), () => false, t('mediafiles.themeSong.fileSaved'));
	}
</script>

{#if theme && !held}
	<SettingRow label={t('mediafiles.themeSong.title')} tip={themeSongWords(theme)} tipWrap testid="theme-song">
		{#if themeSongCanFind(theme)}
			<PillButton small disabled={asking || theme.state === 'queued'} onclick={find} data-testid="theme-song-find">
				{theme.state === '' ? t('mediafiles.themeSong.find') : t('mediafiles.themeSong.findAgain')}
			</PillButton>
		{/if}
		{#if theme.on && theme.can && theme.state !== 'saved' && theme.state !== 'present' && theme.state !== 'queued' && theme.state !== ''}
			<PillButton small onclick={() => (open = true)} data-testid="theme-song-review">{t('mediafiles.themeSong.review')}</PillButton>
		{/if}
	</SettingRow>
	<Sheet bind:open title={t('mediafiles.themeSong.title')} description={t('mediafiles.themeSong.sheetDesc')} size="md">
		{#if theme.candidates.length}
			<h4>{t('mediafiles.themeSong.candidates')}</h4>
			<ul class="ts-list" data-testid="theme-song-candidates">
				{#each theme.candidates as c (c.id)}
					<li>
						<div class="ts-name"><b>{c.title}{c.year ? ` (${c.year})` : ''}</b><span class="hint">{c.track} · {themeSongProvider(c.provider)}</span></div>
						<!-- Plays through HolyArrs: the provider's file, checked as MP3. -->
						<audio controls preload="none" src={to(`/api/v1/titles/${titleId}/theme-song/candidates/${encodeURIComponent(c.id)}/preview`)}></audio>
						<div class="ts-acts">
							<a href={c.page} target="_blank" rel="noopener noreferrer">{themeSongProvider(c.provider)}</a>
							<PillButton small primary disabled={asking} onclick={() => choose(c.id)}>{t('mediafiles.themeSong.use')}</PillButton>
						</div>
					</li>
				{/each}
			</ul>
		{/if}
		{#if theme.links.length}
			<h4>{t('mediafiles.themeSong.sources')}</h4>
			<ul class="ts-links" data-testid="theme-song-links">
				{#each theme.links as l (l.url)}
					<li><a href={l.url} target="_blank" rel="noopener noreferrer">{themeSongProvider(l.provider)}</a></li>
				{/each}
			</ul>
		{/if}
		<h4>{t('mediafiles.themeSong.ownFile')}</h4>
		<p class="hint">{t('mediafiles.themeSong.ownFileHint')}</p>
		<input type="file" accept=".mp3,audio/mpeg" disabled={asking} onchange={giveFile} data-testid="theme-song-file" aria-label={t('mediafiles.themeSong.ownFile')} />
	</Sheet>
{/if}

<style>
	h4 {
		margin: 14px 0 6px;
		font-size: 0.9rem;
	}
	.ts-list,
	.ts-links {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 10px;
	}
	.ts-list li {
		display: grid;
		gap: 6px;
		padding: 10px 0;
		border-bottom: 1px solid var(--line, rgba(127, 127, 127, 0.2));
	}
	.ts-name {
		display: flex;
		flex-direction: column;
	}
	.ts-acts {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
	}
	audio {
		width: 100%;
	}
</style>
