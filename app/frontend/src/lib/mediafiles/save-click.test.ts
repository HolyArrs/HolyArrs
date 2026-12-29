import { afterEach, describe, expect, it, vi } from 'vitest';
import { toasts } from '#lib/core/toasts.svelte.ts';
import { saveClick } from './save-click.ts';

const href = '/api/v1/titles/7/files/42/save';

function press(over: Partial<MouseEvent> = {}) {
	const e = { button: 0, defaultPrevented: false, currentTarget: { getAttribute: () => href }, preventDefault: vi.fn(), ...over };
	return e as unknown as MouseEvent & { preventDefault: ReturnType<typeof vi.fn> };
}

const JSON_TYPE = 'application/json';
const reply = (status: number, type = '') => ({ status, ok: status < 300, headers: new Headers(type ? { 'Content-Type': type } : {}) });

function page(answer: (href: string, init: RequestInit) => Promise<ReturnType<typeof reply>>) {
	const link = { href: '', download: false as unknown, click: vi.fn() };
	const ask = vi.fn(answer);
	vi.stubGlobal('fetch', ask);
	vi.stubGlobal('document', { createElement: () => link });
	return { link, ask };
}

describe('save click', () => {
	afterEach(() => {
		vi.useRealTimers();
		vi.unstubAllGlobals();
		vi.restoreAllMocks();
	});

	it('asks first, then saves a file that can be sent', async () => {
		const { link, ask } = page(async () => reply(200));
		const push = vi.spyOn(toasts, 'push');
		const e = press();
		await saveClick(e);
		expect(e.preventDefault).toHaveBeenCalled();
		expect(ask).toHaveBeenCalledWith(href, expect.objectContaining({ method: 'HEAD' }));
		expect(link.href).toBe(href);
		expect(link.click).toHaveBeenCalledOnce();
		expect(push).not.toHaveBeenCalled();
	});

	it.each([401, 403, 404, 500])('says so and downloads nothing on %i', async (status) => {
		const { link } = page(async () => reply(status, JSON_TYPE));
		const push = vi.spyOn(toasts, 'push');
		await saveClick(press());
		expect(link.click).not.toHaveBeenCalled();
		expect(push).toHaveBeenCalledWith(expect.any(String), 'fail', expect.anything());
		expect(push.mock.calls[0][0].includes('drive')).toBe(status === 404);
	});

	it('says so when HolyArrs does not answer', async () => {
		const { link } = page(async () => {
			throw new TypeError('offline');
		});
		const push = vi.spyOn(toasts, 'push');
		await saveClick(press());
		expect(link.click).not.toHaveBeenCalled();
		expect(push).toHaveBeenCalledOnce();
	});

	it.each([404, 502, 503, 504, 521, 522, 530])('says HolyArrs is away when a proxy in front answers %i', async (status) => {
		const { link } = page(async () => reply(status, 'text/html'));
		const push = vi.spyOn(toasts, 'push');
		await saveClick(press());
		expect(link.click).not.toHaveBeenCalled();
		expect(push).toHaveBeenCalledWith(expect.any(String), 'fail', { body: expect.any(String) });
	});

	it.each([401, 200])('never saves a sign-in page as the file (%i)', async (status) => {
		const { link } = page(async () => reply(status, 'text/html; charset=utf-8'));
		const push = vi.spyOn(toasts, 'push');
		await saveClick(press());
		expect(link.click).not.toHaveBeenCalled();
		expect(push).toHaveBeenCalledOnce();
	});

	it.each([403, 405, 501])('still saves when something in front refuses the question with %i', async (status) => {
		const { link } = page(async () => reply(status, 'text/html'));
		const push = vi.spyOn(toasts, 'push');
		await saveClick(press());
		expect(link.click).toHaveBeenCalledOnce();
		expect(push).not.toHaveBeenCalled();
	});

	it('still saves when a sign-in refresh leads back to the file', async () => {
		const { link } = page(async () => ({ ...reply(200, 'video/mp4'), redirected: true }));
		await saveClick(press());
		expect(link.click).toHaveBeenCalledOnce();
	});

	it('hands the link to the browser when the answer takes too long', async () => {
		vi.useFakeTimers();
		const { link } = page((_, init) => new Promise((_ok, no) => init.signal?.addEventListener('abort', () => no(new DOMException('Aborted', 'AbortError')))));
		const push = vi.spyOn(toasts, 'push');
		const done = saveClick(press());
		await vi.advanceTimersByTimeAsync(9_000);
		expect(link.click).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(1_500);
		await done;
		expect(link.click).toHaveBeenCalledOnce();
		expect(push).not.toHaveBeenCalled();
	});

	it('saves once for two presses, and again for a later one', async () => {
		const { link, ask } = page(async () => reply(200));
		await Promise.all([saveClick(press()), saveClick(press())]);
		expect(ask).toHaveBeenCalledOnce();
		expect(link.click).toHaveBeenCalledOnce();
		await saveClick(press());
		expect(link.click).toHaveBeenCalledTimes(2);
	});

	it.each([{ button: 1 }, { ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }])('leaves %o to the browser', async (over) => {
		const { ask } = page(async () => reply(200));
		const e = press(over);
		await saveClick(e);
		expect(e.preventDefault).not.toHaveBeenCalled();
		expect(ask).not.toHaveBeenCalled();
	});
});
