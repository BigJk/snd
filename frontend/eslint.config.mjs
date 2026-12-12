import unusedImports from 'eslint-plugin-unused-imports';
import { defineConfig, globalIgnores } from 'eslint/config';
import globals from 'globals';
import tseslint from 'typescript-eslint';

export default defineConfig([
	globalIgnores(['dist/', 'node_modules/', '**/*.js', '**/*.mjs', '**/*.cjs']),
	{
		files: ['**/*.ts'],
		languageOptions: {
			parser: tseslint.parser,
			ecmaVersion: 2022,
			sourceType: 'module',
			globals: globals.browser,
		},
		plugins: {
			'unused-imports': unusedImports,
		},
		rules: {
			'capitalized-comments': ['error', 'always', { ignoreConsecutiveComments: true }],
			'arrow-body-style': ['error', 'as-needed'],
			'no-duplicate-case': 'error',
			'no-duplicate-imports': 'error',
			'unused-imports/no-unused-imports': 'warn',
		},
	},
]);
