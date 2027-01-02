import { defineConfig, devices } from '@playwright/test';

const port = process.env.HOLYARRS_E2E_PORT ?? '18741';

// Books, from an empty config folder to the end, on a HolyArrs that the test stops, kills, restarts and updates
// (books-walk-server.mjs). Its data folder is app/tests/.tmp-walk.
export default defineConfig({
	testDir: '..',
	fullyParallel: false,
	workers: 1,
	retries: 0,
	reporter: [['list']],
	outputDir: '../../frontend/test-results/books-walk',
	use: { baseURL: `http://127.0.0.1:${port}`, trace: 'retain-on-failure' },
	webServer: {
		command: 'node books-walk-server.mjs',
		env: { HOLYARRS_FLAGS: 'books' },
		url: `http://127.0.0.1:${port}/readyz`,
		reuseExistingServer: false,
		timeout: 180_000,
		stdout: 'ignore',
		stderr: 'pipe'
	},
	projects: [
		{ name: 'server', testMatch: '**/books/walk-server.spec.ts', use: { ...devices['Desktop Chrome'] } },
		{ name: 'books-walk-setup', testMatch: '**/books/books-walk-setup.spec.ts', use: { ...devices['Desktop Chrome'] }, dependencies: ['server'] }
	]
});
