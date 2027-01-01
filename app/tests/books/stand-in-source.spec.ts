import { expect, test } from '@playwright/test';
import { owner, signIn } from '../helpers/helpers.ts';
import { api } from '../helpers/api.ts';
import { indexerKey, indexerPort } from '../fakes/index.mjs';

// The fake Source with books. The app does not search for books yet, so it is added, tested and told to slow down
// through the app, and the book answers are asked for as the app will ask.
const source = `http://127.0.0.1:${indexerPort}`;
type Asked = { t: string; q?: string; cat?: string; status: number };
const asked = async (clear = false) => (await (await fetch(`${source}/asked${clear ? '?clear=1' : ''}`)).json()) as Asked[];

/** The names a search gives, best seeded first or not: in the Source's own order. */
async function names(query: string): Promise<string[]> {
	const r = await fetch(`${source}/api?apikey=${indexerKey}&${query}`);
	expect(r.status).toBe(200);
	return [...(await r.text()).matchAll(/<item><title>(.*?)<\/title>/g)].map((m) => m[1]);
}

test('the Source is asked by the app, says when to slow down, and answers for books by category', async ({ page }) => {
	await signIn(page, owner());
	const call = await api(page);
	const made = await call('POST', '/sources', { name: 'Books stand-in', format: 'torznab', url: `${source}/api`, api_key: indexerKey, allow_local_network: true });
	expect(made.status(), await made.text()).toBe(201);
	const { id } = (await made.json()) as { id: number };
	try {
		await asked(true);
		expect(await (await call('POST', `/sources/${id}/test`)).json()).toMatchObject({ ok: true });
		expect(await asked()).toContainEqual({ path: '/api', t: 'caps', status: 200 });

		await fetch(`${source}/set?slow=1&retry=120`);
		const slow = (await (await call('POST', `/sources/${id}/test`)).json()) as { ok: boolean; text: string };
		expect(slow.ok).toBe(false);
		expect(slow.text).toContain('Request limit reached');
		expect((await asked()).at(-1)).toMatchObject({ t: 'caps', status: 429 });
		expect(await (await call('POST', `/sources/${id}/test`)).json()).toMatchObject({ ok: true });
	} finally {
		await fetch(`${source}/set?slow=0`);
		await call('DELETE', `/sources/${id}`);
	}

	const ebooks = await names('t=search&q=salt+lantern&cat=7020');
	expect(ebooks).toHaveLength(9);
	expect(ebooks).toContain('Hollis Grane - The Salt Lantern (2008) [EPUB]');
	expect(ebooks).toContain('Mara.Ellwood.The.Salt.Lantern.2015.RETAIL.EPUB.eBook-GRP');
	expect(ebooks).toContain('The Salt Lantern by Mara Ellwood [ENG / EPUB MOBI]');
	const allReleases = (await (await fetch(`${source}/releases`)).json()) as { id: string; hash: string }[];
	expect(new Set(allReleases.map((r) => r.hash)).size).toBe(allReleases.length);
	const audiobooks = await names('t=book&author=Ellwood&title=The+Salt+Lantern&cat=3030');
	expect(audiobooks.length).toBeGreaterThan(6);
	expect(audiobooks.filter((n) => /\[EPUB\]|1080p|Observatory/.test(n))).toEqual([]);
	expect(await names('t=search&q=salt+lantern')).toContain('The.Salt.Lantern.2015.1080p.WEB-DL.H264-HOLYARRS');
	expect(await names('t=search&q=salt+lantern&cat=5000')).toEqual([]);
	expect((await asked()).at(-1)).toEqual({ path: '/api', t: 'search', q: 'salt lantern', cat: '5000', status: 200 });
});
