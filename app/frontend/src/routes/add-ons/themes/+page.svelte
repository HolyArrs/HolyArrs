<!-- Add-ons › Themes: the theme in use, then Browse, Installed, Import and Make your own, each in its own window like Plugins. -->
<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { ThemeHub } from '#lib/accounts/index.ts';
	import AddOnsTabs from '../AddOnsTabs.svelte';
	import '../../(frame)/settings-content.css';
</script>

<svelte:head><title>{t('accounts.theme.themesTitle')} · {t('plugins.title')} · HolyArrs</title></svelte:head>
<h1 class="sr-only">{t('plugins.title')}</h1>
<AddOnsTabs />
<div class="settings-content" data-testid="addons-themes">
	<ThemeHub />
</div>
