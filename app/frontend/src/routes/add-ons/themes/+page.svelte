<!-- Add-ons › Themes: get, make, import and share themes. The same picker as Settings > Appearance, so choosing works in both. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { ThemePicker } from '#lib/accounts/index.ts';
	import AddOnsTabs from '../AddOnsTabs.svelte';
	import '../../(frame)/settings-content.css';
</script>

<svelte:head><title>{t('accounts.theme.themesTitle')} · {t('plugins.title')} · HolyArrs</title></svelte:head>
<h1 class="sr-only">{t('plugins.title')}</h1>
<AddOnsTabs />
<div class="settings-content" data-testid="addons-themes">
	<ThemePicker />
</div>
