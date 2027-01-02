import { lastLibraryKind, partOff, partsNow, refreshParts, shelfKinds } from '#lib/mediafiles/index.ts';
import { redirect, type Load } from '@sveltejs/kit';
import { session } from '#lib/core/session.svelte.ts';

// There is no mixed Library page: a link without a kind opens Movies, TV shows, Music or Books (the one used last), keeping any other search words in the link.
export const load: Load = async ({ url }) => {
	const k = url.searchParams.get('kind');
	if (k === 'movie' || k === 'show' || k === 'artist') return;
	// Books open only while they are switched on, so a first load asks before it goes there. With no answer the page itself checks once there is one.
	if (!partsNow.answer && (k === 'book' || lastLibraryKind() === 'book')) await refreshParts();
	if (k === 'book' && (!partsNow.answer || !partOff('books'))) return;
	const next = new URL(url);
	next.searchParams.set('kind', lastLibraryKind(shelfKinds((part) => !partOff(part), !!session.kid)));
	redirect(307, next.pathname + next.search + next.hash);
};
