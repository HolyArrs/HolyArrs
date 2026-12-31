import { beforeEach, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(async () => {}) }));
vi.mock('./api.ts', () => ({ api }));
const { inbox, isReportEvent, markRead, refreshInbox } = await import('./inbox.svelte.ts');

const page = (read = false) => Array.from({ length: 30 }, (_, i) => ({ id: 35 - i, kind: 'ready', text: 'x', created_at: '2026-12-22T20:00:00Z', ...(read && { read_at: '2026-12-23T00:00:00Z' }) }));

beforeEach(async () => {
	api.get.mockReset().mockResolvedValue({ messages: page(), unread: 35 });
	api.post.mockClear();
	await refreshInbox();
});

it('counts older unread messages it has not loaded, until all are read', async () => {
	await markRead(page().map((m) => m.id));
	expect(inbox.unread).toBe(5);
	await markRead();
	expect(inbox.unread).toBe(0);
	expect(api.post).toHaveBeenLastCalledWith('/messages/read', undefined);
});

it('asks again when an answer from before the read arrives after it', async () => {
	let late!: (v: unknown) => void;
	api.get.mockReset().mockReturnValueOnce(new Promise((r) => (late = r))).mockResolvedValue({ messages: page(true), unread: 5 });
	const asked = refreshInbox();
	await markRead(page().map((m) => m.id));
	late({ messages: page(), unread: 35 });
	await asked;
	expect(inbox.unread).toBe(5);
	expect(inbox.messages.every((m) => m.read_at)).toBe(true);
});

it('takes the waiting and report counts the server gives this person, and drops them when it stops', async () => {
	api.get.mockResolvedValue({ messages: [], unread: 0, waiting: 2, reports_open: 3 });
	await refreshInbox();
	expect([inbox.waiting, inbox.reports]).toEqual([2, 3]);
	api.get.mockResolvedValue({ messages: [], unread: 0, waiting: 2 });
	await refreshInbox();
	expect([inbox.waiting, inbox.reports]).toEqual([2, 0]);
});

it('knows the live events that change the number of open reports', () => {
	for (const Kind of ['report_made', 'report_fixed', 'report_reopened']) expect(isReportEvent({ Kind })).toBe(true);
	for (const x of [{ Kind: 'ask_made' }, {}, null, undefined]) expect(isReportEvent(x)).toBe(false);
});
