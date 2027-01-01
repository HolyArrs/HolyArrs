import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DownloaderView } from '#lib/downloads/index.ts';
import { api } from '../core/api.ts';
import type { Plugin } from './types.ts';
import { letReach, pluginHost, pluginIdFor, reachesHost, servedLine, testOnceBack, useBuiltIn, usePlugin } from './plugin-serve.ts';

const d: DownloaderView = {
	id: 7, name: 'Lab Transmission', kind: 'transmission', protocol: 'torrent', url: 'http://transmission:9091', username: 'me', secret: '••••••••',
	category: 'holyarrs', category_movies: 'films', priority: 3, path_map: [], allow_local_network: true, writable: true, writable_locked: false, tags: ['4k'],
	health: { state: 'working', label: 'Working', text: '' }, active_downloads: 1
};
const plugin = (over: Partial<Plugin> = {}) => ({ id: 'transmission', name: 'Transmission', version: '1.0.0', installed: true, running: true, enabled: true, access: null, owner_hosts: ['nas.lan:9091'], ...over }) as Plugin;

describe('a Downloader served by its plugin', () => {
	it.each([
		['http://transmission:9091', 'transmission:9091'],
		['http://NAS.lan./transmission', 'nas.lan:80'],
		['https://box.example.com', 'box.example.com:443'],
		['http://192.168.1.10:9091', null],
		['http://127.1:9091', null],
		['http://[fd00::1]:9091', null],
		['http://localhost:9091', null],
		['http://app.localhost:9091', null],
		['transmission', null]
	])('lets a plugin to %s as %s', (url, want) => expect(pluginHost(url)).toBe(want));

	it('finds the official plugin of a kind, and keeps the one a Downloader names', () => {
		expect(pluginIdFor(d)).toBe('transmission');
		expect(pluginIdFor({ kind: 'transmission', plugin: 'other' })).toBe('other');
		expect(pluginIdFor({ kind: 'qbittorrent' })).toBe('');
	});

	it('reads the ports a host opens the way the server does', () => {
		expect(reachesHost(plugin(), 'nas.lan:9091')).toBe(true);
		expect(reachesHost(plugin(), 'nas.lan:80')).toBe(true);
		expect(reachesHost(plugin(), 'nas.lan:9092')).toBe(false);
		expect(reachesHost(plugin({ owner_hosts: undefined }), 'nas.lan:80')).toBe(false);
	});

	it('says who serves it, and what stops that', () => {
		const served = { ...d, plugin: 'transmission' };
		const ok = plugin({ owner_hosts: ['transmission:9091'] });
		expect(servedLine(served, [ok])).toEqual({ text: 'Served by the Transmission plugin.', bad: false });
		expect(servedLine(served, null)).toEqual({ text: 'Served by the Transmission plugin.', bad: false });
		expect(servedLine(served, [{ ...ok, running: false }])).toMatchObject({ bad: true, text: expect.stringContaining('not running') });
		expect(servedLine(served, [plugin()])).toMatchObject({ bad: true, host: 'transmission:9091' });
	});

	describe('switching', () => {
		const put = vi.spyOn(api, 'put');
		const post = vi.spyOn(api, 'post');
		let hosts: string[];
		beforeEach(() => {
			hosts = ['nas.lan:9091'];
			vi.spyOn(api, 'get').mockImplementation(async () => ({ plugins: [plugin({ owner_hosts: hosts })] }));
			put.mockReset().mockImplementation(async (path, body) => {
				if (path.endsWith('/owner-hosts')) hosts = (body as { hosts: string[] }).hosts;
				return { ...d, plugin: 'transmission' };
			});
			post.mockReset().mockResolvedValue({ ok: true, text: '' });
		});

		it('opens the host, tests the typed password, then saves everything the Downloader had', async () => {
			await usePlugin(d, plugin(), 'transmission:9091', 'typed');
			expect(put.mock.calls[0]).toEqual(['/plugins/transmission/owner-hosts', { hosts: ['nas.lan:9091', 'transmission:9091'] }]);
			const sent = { plugin: 'transmission', secret: 'typed', url: d.url, category: 'holyarrs', category_movies: 'films', priority: 3, tags: ['4k'] };
			expect(post).toHaveBeenCalledWith('/downloaders/7/test', expect.objectContaining(sent));
			expect(put.mock.calls[1]).toEqual(['/downloaders/7', expect.objectContaining(sent)]);
		});

		it('saves nothing and closes the host again when the test fails', async () => {
			post.mockResolvedValue({ ok: false, text: 'Key or password refused', cause: 'auth' });
			await expect(usePlugin(d, plugin(), 'transmission:9091', 'wrong')).rejects.toThrow('Key or password refused');
			expect(put.mock.calls.map((c) => c[0])).toEqual(['/plugins/transmission/owner-hosts', '/plugins/transmission/owner-hosts']);
			expect(put.mock.calls[1][1]).toEqual({ hosts: ['nas.lan:9091'] });
		});

		it('keeps the hosts added since the page was read, before and after', async () => {
			hosts = ['nas.lan:9091', 'new.lan:80'];
			post.mockImplementation(async () => {
				hosts = [...hosts, 'later.lan:80'];
				return { ok: false, text: 'no', cause: 'auth' };
			});
			await expect(usePlugin(d, plugin(), 'transmission:9091', 'x')).rejects.toThrow('no');
			expect(put.mock.calls[0][1]).toEqual({ hosts: ['nas.lan:9091', 'new.lan:80', 'transmission:9091'] });
			expect(hosts).toEqual(['nas.lan:9091', 'new.lan:80', 'later.lan:80']);
		});

		it('takes the host back when the plugin does not start again with it', async () => {
			put.mockImplementationOnce(async (_, body) => {
				hosts = (body as { hosts: string[] }).hosts;
				throw new Error('did not start');
			});
			await expect(usePlugin(d, plugin(), 'transmission:9091', 'x')).rejects.toThrow('did not start');
			expect(hosts).toEqual(['nas.lan:9091']);
			expect(post).not.toHaveBeenCalled();
		});

		it('waits for the plugin to come back from the restart the new host needs', async () => {
			vi.useFakeTimers();
			try {
				post.mockResolvedValueOnce({ ok: false, text: 'It did not answer the last check.', cause: '' });
				const done = usePlugin(d, plugin(), 'transmission:9091', 'typed');
				await vi.advanceTimersByTimeAsync(300);
				await expect(done).resolves.toMatchObject({ plugin: 'transmission' });
				expect(post).toHaveBeenCalledTimes(2);

				post.mockReset().mockResolvedValue({ ok: false, text: 'It did not answer the last check.', cause: '' });
				const given = testOnceBack(d);
				await vi.advanceTimersByTimeAsync(6000);
				await expect(given).resolves.toMatchObject({ ok: false });
			} finally {
				vi.useRealTimers();
			}
		});

		it('leaves a host the owner had already added', async () => {
			post.mockResolvedValue({ ok: false, text: 'no' });
			await expect(usePlugin(d, plugin(), 'nas.lan:9091', 'x')).rejects.toThrow();
			expect(put).not.toHaveBeenCalled();
			expect(await letReach(plugin(), 'nas.lan:9091')).toBe(false);
		});

		it('goes back to the built-in without a password, keeping the rest', async () => {
			await useBuiltIn({ ...d, plugin: 'transmission' });
			expect(put).toHaveBeenCalledExactlyOnceWith('/downloaders/7', expect.objectContaining({ plugin: '', secret: '', category_movies: 'films' }));
		});
	});
});
