import { ltr, t } from '#lib/core/i18n/i18n.svelte.ts';
import type { SourceForm } from './api.ts';
import type { SourceView } from './types.ts';

// The names Usenet sites and Prowlarr give the shared category numbers, kept as
// they write them in every language, so a person finds them again on the site.
// Only the kinds of media HolyArrs reads have one here.
const names: Record<number, string> = {
	2000: 'Movies', 2010: 'Movies/Foreign', 2020: 'Movies/Other', 2030: 'Movies/SD', 2040: 'Movies/HD', 2045: 'Movies/UHD',
	2050: 'Movies/BluRay', 2060: 'Movies/3D', 2070: 'Movies/DVD', 2080: 'Movies/WEB-DL', 2090: 'Movies/x265',
	3000: 'Audio', 3010: 'Audio/MP3', 3020: 'Audio/Video', 3030: 'Audio/Audiobook', 3040: 'Audio/Lossless', 3050: 'Audio/Other', 3060: 'Audio/Foreign',
	5000: 'TV', 5010: 'TV/WEB-DL', 5020: 'TV/Foreign', 5030: 'TV/SD', 5040: 'TV/HD', 5045: 'TV/UHD',
	5050: 'TV/Other', 5060: 'TV/Sport', 5070: 'TV/Anime', 5080: 'TV/Documentary', 5090: 'TV/x265'
};

// feedCategoriesLine says which categories a saved feed address asks for; empty when it names
// none, or while the form is on another kind of feed than the one saved.
export function feedCategoriesLine(saved: Pick<SourceView, 'feed_categories'>, form: Pick<SourceForm, 'format'>): string {
	if (form.format !== 'rss' || !saved.feed_categories?.length) return '';
	const list = saved.feed_categories.map((n) => ltr(names[n] ? `${n} ${names[n]}` : String(n))).join(', ');
	return t('settings.sources.feedCategories', { list });
}
