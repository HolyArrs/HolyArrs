<!-- Who gets the emails plugins write, such as a newsletter: people with an account, then other addresses. Only the owner sees it. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/core/api.ts';
	import { to } from '#lib/core/paths.ts';
	import { date } from '#lib/core/format.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage as message } from '#lib/core/settings.ts';
	import Button from '#lib/ui/Button.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import SettingsCard from '#lib/ui/SettingsCard.svelte';
	import { SkSettings } from '#lib/ui/sk/index.ts';

	/** One line of the owner's list of who gets emails from plugins. */
	interface PluginReader {
		id: number;
		/** 0 for an address without an account. */
		user_id: number;
		name: string;
		address: string;
		on: boolean;
		/** They switched it off themselves. */
		left_at: string | null;
		age_limit: boolean;
	}
	type Answer = { readers: PluginReader[]; most: number };
	let readers = $state<PluginReader[] | null>(null);
	let most = $state(50);
	let error = $state('');
	let busy = $state(false);
	let address = $state('');
	const over = $derived(!!readers && readers.filter((r) => r.on).length > most);

	async function run(call: () => Promise<Answer>): Promise<boolean> {
		busy = true;
		error = '';
		try {
			({ readers, most } = await call());
			return true;
		} catch (e) {
			error = message(e);
			return false;
		} finally {
			busy = false;
		}
	}
	const load = () => run(() => api.get<Answer>('/plugin-readers'));
	onMount(load);

	const key = (r: PluginReader) => (r.user_id ? `u${r.user_id}` : `a${r.id}`);
	async function change(r: PluginReader, box: HTMLInputElement) {
		const who = r.user_id ? { user_id: r.user_id } : { id: r.id };
		// After a refusal the box shows what is stored again. Svelte won't, as nothing changed there.
		if (!(await run(() => api.put<Answer>('/plugin-readers', { ...who, on: box.checked })))) box.checked = r.on;
	}
	async function add(e: SubmitEvent) {
		e.preventDefault();
		if (await run(() => api.put<Answer>('/plugin-readers', { address }))) address = '';
	}
	function about(r: PluginReader): string {
		return [
			r.user_id ? r.address : '',
			r.left_at ? t('settings.alerts.readersLeft', { date: date(r.left_at) }) : '',
			r.age_limit ? t('settings.alerts.readersAge') : ''
		].filter(Boolean).join(' · ');
	}
</script>

<div data-testid="plugin-readers">
<SettingsCard id="plugin-readers" title={t('settings.alerts.readers')} description={t('settings.alerts.readersNote')}>
	{#if !readers}
		{#if error}
			<LoadError hasData={false} message={error} onretry={load} {busy} />
		{:else}
			<SkSettings rows={3} />
		{/if}
	{:else}
		{#each readers as r (key(r))}
			<div class="srow">
				<div class="txt"><span class="label">{r.name || r.address}</span><span class="hint">{#if !r.address}<a href={to('/settings/users')}>{t('settings.alerts.readersNoEmail')}</a>{about(r) && ' · '}{/if}{about(r)}</span></div>
				<div class="ctl">
					{#if !r.user_id}
						<Button variant="secondary" disabled={busy} onclick={() => run(() => api.del<Answer>(`/plugin-readers/${r.id}`))}>{t('settings.alerts.readersRemove')}</Button>
					{/if}
					<label class="switch">
						<input type="checkbox" checked={r.on} disabled={busy || (!r.address && !r.on)} onchange={(e) => change(r, e.currentTarget)} />
						<span class="sw" aria-hidden="true"></span><span class="sr-only">{t('settings.alerts.readersSr', { name: r.name || r.address })}</span>
					</label>
				</div>
			</div>
		{/each}
		<form onsubmit={add} novalidate>
			<div class="srow">
				<div class="txt"><label for="reader-add">{t('settings.alerts.readersOther')}</label><span class="hint">{t('settings.alerts.readersOtherHint')}</span></div>
				<div class="ctl">
					<input id="reader-add" class="input" type="email" bind:value={address} autocomplete="off" placeholder="friend@example.com" />
					<Button type="submit" variant="secondary" disabled={busy || !address.trim()}>{t('settings.alerts.readersAdd')}</Button>
				</div>
			</div>
		</form>
		{#if over}<p class="hint">{t('settings.alerts.readersOver', { n: most })}</p>{/if}
		{#if error}<p class="form-error" role="alert">{error}</p>{/if}
	{/if}
</SettingsCard>
</div>
