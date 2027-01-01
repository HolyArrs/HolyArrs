<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import { usenetFillOn } from './downloaders.ts';
	import type { DownloaderSettings } from './downloaders.ts';

	// Fill a short Usenet queue from slow torrents. Shows its numbers only
	// while on; off saves zeros. Kept open while on, so typing a 0 into one
	// box does not hide the boxes mid-edit.
	let { settings, show }: { settings: DownloaderSettings; show: boolean } = $props();
	let open = $state(false);
	const on = $derived(open || usenetFillOn(settings));
	function set(want: boolean) {
		open = want;
		settings.usenet_fill_below = want ? 5 : 0;
		settings.usenet_fill_kbps = want ? 20 : 0;
		settings.usenet_fill_minutes = want ? 30 : 0;
		settings.usenet_fill_max_percent = want ? 20 : 0;
		settings.usenet_fill_per_hour = want ? 6 : 0;
	}
</script>

{#if show}
<label class="checkline">
	<input id="usenet-fill" type="checkbox" checked={on} onchange={(e) => set(e.currentTarget.checked)} />
	<span><b>{t('settings.downloaders.fill')}</b><br /><span class="hint">{t('settings.downloaders.fillHint')}</span></span>
</label>
{#if on}
	<Field id="st-fill-below" label={t('settings.downloaders.fillBelow')} unit={t('settings.downloaders.unitItems')}>
		<input id="st-fill-below" class="input" type="number" min="0" max="1000" step="1" bind:value={settings.usenet_fill_below} />
	</Field>
	<Field id="st-fill-kbps" label={t('settings.downloaders.crawlKbps')} unit={t('settings.downloaders.unitKbps')}>
		<input id="st-fill-kbps" class="input" type="number" min="0" max="100000" step="1" bind:value={settings.usenet_fill_kbps} />
	</Field>
	<Field id="st-fill-minutes" label={t('settings.downloaders.crawlHours')} unit={t('health.unit.minutes')}>
		<input id="st-fill-minutes" class="input" type="number" min="5" max="1440" step="1" bind:value={settings.usenet_fill_minutes} />
	</Field>
	<Field id="st-fill-percent" label={t('settings.downloaders.fillPercent')} unit="%">
		<input id="st-fill-percent" class="input" type="number" min="0" max="100" step="1" bind:value={settings.usenet_fill_max_percent} />
	</Field>
	<Field id="st-fill-hour" label={t('settings.downloaders.fillPerHour')} hint={t('settings.downloaders.fillPerHourHint')} unit={t('settings.downloaders.unitPerHour')}>
		<input id="st-fill-hour" class="input" type="number" min="1" max="1000" step="1" bind:value={settings.usenet_fill_per_hour} aria-describedby="st-fill-hour-hint" />
	</Field>
{/if}
{/if}
