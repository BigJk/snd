import path from 'node:path';

import { defineConfig } from 'vite';

export default defineConfig({
	root: 'src/',
	resolve: {
		tsconfigPaths: true,
		alias: {
			js: path.resolve(import.meta.dirname, 'src/js'),
			src: path.resolve(import.meta.dirname, 'src'),
		},
	},
	css: {
		lightningcss: {
			// Tachyons still ships the IE7 hack `.cf { *zoom: 1; }`, which is invalid CSS.
			// Recovery drops just that declaration (with a warning) instead of failing the build.
			errorRecovery: true,
		},
	},
	worker: {
		format: 'es',
	},
	build: {
		outDir: '../dist',
		emptyOutDir: true,
	},
	server: {
		host: '127.0.0.1',
		port: 3000,
	},
});
