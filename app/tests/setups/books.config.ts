import { defineConfig, devices } from '@playwright/test';

const port = process.env.HOLYARRS_E2E_PORT ?? '18741';

// Books on: a fresh app with the held-back books switch, set up as the main suite does it, then the books specs.
// The main suite runs without the switch and proves that nothing of books shows (the booksoff project).
export default defineConfig({
	testDir: '..',
	fullyParallel: false,
	workers: 1,
	retries: 0,
	reporter: [['list']],
	outputDir: '../../frontend/test-results/books',
	use: { baseURL: `http://127.0.0.1:${port}`, trace: 'retain-on-failure' },
	webServer: {
		command: 'node server.mjs',
		env: { HOLYARRS_FLAGS: 'books' },
		url: `http://127.0.0.1:${port}/readyz`,
		reuseExistingServer: false,
		timeout: 180_000,
		stdout: 'ignore',
		stderr: 'pipe'
	},
	projects: [
		{ name: 'setup', testMatch: '**/whole-app/app.spec.ts', grep: /first run makes the owner, adds the key and folder, then returns Home/, use: { ...devices['Desktop Chrome'] } },
		{ name: 'books', testMatch: ['**/mediafiles/books-folder.spec.ts', '**/mediafiles/books-import.spec.ts', '**/mediafiles/books-library.spec.ts', '**/mediafiles/books-page.spec.ts', '**/mediafiles/books-set.spec.ts'], use: { ...devices['Desktop Chrome'] }, dependencies: ['setup'] },
		{ name: 'books-finding', testMatch: ['**/mediafiles/books-naming.spec.ts', '**/mediafiles/books-finding.spec.ts', '**/mediafiles/books-getting.spec.ts'], use: { ...devices['Desktop Chrome'] }, dependencies: ['books'] },
		{ name: 'books-asking', testMatch: ['**/mediafiles/books-asking.spec.ts'], use: { ...devices['Desktop Chrome'] }, dependencies: ['books-finding'] },
		{ name: 'books-setup', testMatch: ['**/mediafiles/books-setup.spec.ts'], use: { ...devices['Desktop Chrome'] }, dependencies: ['books-asking'] },
		{ name: 'books-own-keys', testMatch: ['**/mediafiles/books-own-keys.spec.ts'], use: { ...devices['Desktop Chrome'] }, dependencies: ['books-setup'] },
		// The stand-ins for a book's way in, each used through this app once.
		{ name: 'standins', testMatch: '**/books/stand-in-*.spec.ts', use: { ...devices['Desktop Chrome'] }, dependencies: ['setup'] }
	]
});
