<script lang="ts">
	// On a Downloader's card: hand it to its official plugin, or take it back. A plugin that is not installed opens in Add-ons, where its access shows first.
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormActions from '#lib/ui/FormActions.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { to } from '#lib/core/paths.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { DownloaderView } from '#lib/downloads/index.ts';
	import type { Plugin } from './types.ts';
	import { pluginState } from './view.ts';
	import { letReach, pluginHost, pluginIdFor, servedLine, testOnceBack, useBuiltIn, usePlugin } from './plugin-serve.ts';

	let { d, plugins, onswitched }: { d: DownloaderView; plugins: Plugin[] | null; onswitched: (saved: DownloaderView) => void } = $props();
	const p = $derived(plugins?.find((x) => x.id === pluginIdFor(d)));
	const name = $derived(p?.name ?? '');
	const host = $derived(pluginHost(d.url));
	const blocked = $derived(d.plugin ? servedLine(d, plugins).host : undefined);
	const refusal = $derived(!host ? t('settings.downloaders.pluginNeedsName') : p && pluginState(p) !== 'running' ? t('settings.downloaders.pluginStopped', { plugin: name }) : '');
	let open = $state(false);
	let asked = $state(false); // the sheet is on the page only while asked, not once per card
	let secret = $state('');
	let busy = $state(false);
	let error = $state('');

	function ask() {
		secret = error = '';
		asked = open = true;
	}
	async function use(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !p || !host) return;
		busy = true;
		error = '';
		try {
			const saved = await usePlugin(d, p, host, secret);
			asked = open = false;
			toasts.push(t('settings.downloaders.pluginOn', { name: d.name, plugin: name }), 'ok');
			onswitched(saved);
		} catch (err) {
			error = serverWords(message(err));
		} finally {
			busy = false;
			secret = '';
		}
	}
	// Back to the built-in, or the plugin let to a changed address: no question, both can be undone here.
	async function run(job: () => Promise<DownloaderView>, done?: string) {
		busy = true;
		try {
			const saved = await job();
			if (done) toasts.push(done, 'ok');
			onswitched(saved);
		} catch (err) {
			toasts.push(t('settings.downloaders.pluginFailed', { name: d.name }), 'fail', { body: message(err) });
		} finally {
			busy = false;
		}
	}
</script>

{#if d.plugin}
	{#if p && blocked}<Button variant="secondary" size="sm" type="button" disabled={busy} onclick={() => run(async () => (await letReach(p, blocked), await testOnceBack(d), d))} data-testid="downloader-let-reach">{t('settings.downloaders.letReach', { host: blocked })}</Button>{/if}
	<Button variant="secondary" size="sm" type="button" disabled={busy} aria-busy={busy} onclick={() => run(() => useBuiltIn(d), t('settings.downloaders.pluginOff', { name: d.name }))} data-testid="downloader-use-builtin">{t('settings.downloaders.useBuiltIn')}</Button>
{:else if p?.installed}
	<Button variant="secondary" size="sm" type="button" onclick={ask} data-testid="downloader-use-plugin">{t('settings.downloaders.usePlugin')}</Button>
	{#if asked}<Sheet bind:open title={t('settings.downloaders.pluginTitle', { plugin: name })} placement="center" size="md" onclose={() => (asked = false)}>
		<form onsubmit={use} data-testid="downloader-plugin-form">
			{#if refusal}
				<p class="small" role="status">{refusal}</p>
			{:else}
				<p class="small">{t('settings.downloaders.pluginAbout', { plugin: name, name: d.name, host: host! })}</p>
				{#if d.secret}
					<Field id="dl-plugin-secret-{d.id}" label={t('settings.downloaders.passwordLabel')} hint={t('settings.downloaders.pluginPassword')}>
						<input id="dl-plugin-secret-{d.id}" class="input" type="password" bind:value={secret} autocomplete="new-password" required data-testid="downloader-plugin-secret" />
					</Field>
				{/if}
			{/if}
			{#if error}<p class="form-error" role="alert">{error}</p>{/if}
			<FormActions save={refusal ? undefined : t('settings.downloaders.usePlugin')} {busy} oncancel={() => (open = false)} cancelLabel={t('settings.downloaders.cancel')} />
		</form>
	</Sheet>{/if}
{:else if p}
	<Button variant="secondary" size="sm" href={to(`/add-ons#${encodeURIComponent(p.id)}`)}>{t('settings.downloaders.usePlugin')}</Button>
{/if}

<style>
	form { display: grid; gap: var(--s-4); }
	p { margin: 0; }
</style>
