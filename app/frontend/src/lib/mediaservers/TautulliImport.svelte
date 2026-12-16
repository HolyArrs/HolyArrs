<script lang="ts">
	// Brings a Plex server's old plays over from Tautulli, one page per request. Leaving the page stops it; the key is never saved.
	import { onDestroy } from 'svelte';
	import { api } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage } from '#lib/core/settings.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';

	let { server }: { server: number } = $props();
	const uid = $props.id();
	let open = $state(false);
	let url = $state('');
	let key = $state('');
	let busy = $state(false);
	let error = $state('');
	let note = $state('');
	let gone = false;
	onDestroy(() => (gone = true));

	async function run(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		error = note = '';
		let added = 0;
		try {
			for (let start = 0; !gone; ) {
				const page = await api.post<{ next: number; total: number; added: number; done: boolean }>(`/media-servers/${server}/playback/tautulli`, { url: url.trim(), api_key: key.trim(), start });
				added += page.added;
				if (page.done) {
					note = t('settings.mediaServers.playback.tautulli.done', { added });
					key = '';
					break;
				}
				start = page.next;
				note = t('settings.mediaServers.playback.tautulli.progress', { done: page.next, total: page.total });
			}
		} catch (e) {
			error = plainMessage(e);
		} finally {
			busy = false;
		}
	}
</script>

<div data-testid="tautulli-import">
	<Button variant="secondary" size="sm" type="button" icon={open ? 'chevronUp' : 'chevronDown'} aria-expanded={open} onclick={() => (open = !open)}>{t('settings.mediaServers.playback.tautulli.title')}</Button>
	{#if open}
		<form onsubmit={run}>
			<p class="hint">{t('settings.mediaServers.playback.tautulli.hint')}</p>
			<Field id="{uid}-url" label={t('settings.mediaServers.playback.tautulli.url')}>
				<input id="{uid}-url" class="input" type="url" bind:value={url} placeholder="http://192.168.1.10:8181" required disabled={busy} autocomplete="off" spellcheck="false" />
			</Field>
			<Field id="{uid}-key" label={t('settings.mediaServers.playback.tautulli.key')}>
				<input id="{uid}-key" class="input" type="password" bind:value={key} required disabled={busy} autocomplete="off" />
			</Field>
			<div class="row">
				<Button variant="primary" type="submit" disabled={busy} aria-busy={busy}>{t('settings.mediaServers.playback.tautulli.start')}</Button>
				<p class="small muted" role="status">{note}</p>
			</div>
			{#if error}<p class="small bad-text" role="alert">{error}</p>{/if}
		</form>
	{/if}
</div>
