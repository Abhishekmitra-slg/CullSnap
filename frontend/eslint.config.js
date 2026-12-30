import js from '@eslint/js';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

export default tseslint.config(
    { ignores: ['dist', 'wailsjs'] },
    {
        files: ['src/**/*.{ts,tsx}'],
        extends: [js.configs.recommended, ...tseslint.configs.recommended],
        languageOptions: { globals: globals.browser },
        plugins: { 'react-hooks': reactHooks },
        // The components still carry disable comments for rules that are off here.
        linterOptions: { reportUnusedDisableDirectives: 'off' },
        rules: {
            'react-hooks/rules-of-hooks': 'error',
            'react-hooks/exhaustive-deps': 'error',
            // Wails events and older handlers are untyped. Typing them is its own change.
            '@typescript-eslint/no-explicit-any': 'off',
        },
    },
    {
        // EventsOff removes every component's listener for an event, not only the caller's.
        // Tests are left out: they replace the whole runtime module.
        files: ['src/**/*.{ts,tsx}'],
        ignores: ['src/**/*.test.{ts,tsx}'],
        rules: {
            'no-restricted-properties': ['error',
                ...['EventsOff', 'EventsOffAll'].map(property => ({
                    property,
                    message: 'Use useBackendEvent, or the function that EventsOn returns.',
                })),
            ],
            'no-restricted-imports': ['error', {
                patterns: [{
                    group: ['**/wailsjs/runtime/runtime'],
                    importNames: ['EventsOff', 'EventsOffAll'],
                    message: 'Use useBackendEvent, or the function that EventsOn returns.',
                }],
            }],
        },
    },
);
