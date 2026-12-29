import { afterEach, describe, expect, it, vi } from 'vitest';

const plexStart = vi.fn();
const plexFinish = vi.fn();
const closePlexWindow = vi.fn();
const openPlexWindow = vi.fn(() => ({ closed: false }) as unknown as Window);
const sendToPlex = vi.fn();

vi.mock('../core/session.svelte.ts', () => ({
	session: {
		plexStart: (...a: unknown[]) => plexStart(...a),
		plexFinish: (...a: unknown[]) => plexFinish(...a),
		setupPlexStart: vi.fn(),
		setupPlexFinish: vi.fn(),
		load: vi.fn()
	}
}));
vi.mock('./plex-window.ts', () => ({
	closePlexWindow: (...a: unknown[]) => closePlexWindow(...a),
	openPlexWindow: () => openPlexWindow(),
	sendToPlex: (...a: unknown[]) => sendToPlex(...a)
}));

const { plexSignIn } = await import('./signin-plex.ts');

afterEach(() => {
	vi.useRealTimers();
	vi.clearAllMocks();
});

describe('plexSignIn lifecycle', () => {
	it('does not start polling or fire callbacks when stopped during plexStart', async () => {
		let resolveStart: (v: { id: string; auth_url: string }) => void = () => {};
		plexStart.mockReturnValueOnce(new Promise((ok) => (resolveStart = ok)));
		const waiting = vi.fn();
		const done = vi.fn();
		const failed = vi.fn();
		const timedOut = vi.fn();

		const handle = plexSignIn({ setup: false, waiting, done, failed, timedOut });
		handle.stop();
		resolveStart({ id: 'pin-1', auth_url: 'https://plex.example/auth' });
		await Promise.resolve();
		await Promise.resolve();

		expect(sendToPlex).not.toHaveBeenCalled();
		expect(waiting).not.toHaveBeenCalled();
		expect(done).not.toHaveBeenCalled();
		expect(failed).not.toHaveBeenCalled();
		expect(plexFinish).not.toHaveBeenCalled();
	});

	it('suppresses late callbacks when stopped while plexFinish is in flight', async () => {
		vi.useFakeTimers();
		let resolveFinish: (v: { done: true } | 'waiting') => void = () => {};
		plexStart.mockResolvedValueOnce({ id: 'pin-2', auth_url: 'https://plex.example/auth' });
		plexFinish.mockReturnValueOnce(new Promise((ok) => (resolveFinish = ok)));
		const waiting = vi.fn();
		const done = vi.fn();
		const failed = vi.fn();
		const timedOut = vi.fn();

		const handle = plexSignIn({ setup: false, waiting, done, failed, timedOut });
		await Promise.resolve();
		await Promise.resolve();
		expect(waiting).toHaveBeenCalledWith(true);

		await vi.advanceTimersByTimeAsync(2000);
		expect(plexFinish).toHaveBeenCalledTimes(1);
		handle.stop();
		resolveFinish({ done: true });
		await Promise.resolve();
		await Promise.resolve();

		expect(done).not.toHaveBeenCalled();
		expect(failed).not.toHaveBeenCalled();
		expect(timedOut).not.toHaveBeenCalled();
	});
});
