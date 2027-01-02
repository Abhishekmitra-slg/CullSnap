import js from '@eslint/js';
import jsxA11y from 'eslint-plugin-jsx-a11y-x';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

const eventsOff = {
    group: ['**/wailsjs/runtime/runtime'],
    importNames: ['EventsOff', 'EventsOffAll'],
    message: 'Use useBackendEvent, or the function that EventsOn returns.',
};

// cloudai/runRequest.ts is the one that starts an analysis: with a provider chosen
// it asks first, in the run sheet.
const runAnalysis = {
    group: ['**/wailsjs/go/app/App'],
    importNames: ['RunAIAnalysis'],
    message: 'Start an analysis with requestAnalysis of src/cloudai/runRequest.ts.',
};

const baseUI = {
    group: ['@base-ui/*'],
    message: 'Use the components in src/ui, so that the library can be replaced in one place.',
};

// src/backend.ts names the backend's types, so that a type that moves to another
// Go package changes one line there and no component.
const backendTypes = {
    group: ['**/wailsjs/go/models'],
    message: 'Import the type from src/backend.ts, and add it there if it is missing.',
};

const colourValue = String.raw`/#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?)\(/`;
const colourName = '/^(white|black|red|green|blue|yellow|orange|purple|gray|grey)$/';
const useToken = 'Colour values live in src/styles/tokens.css. Use var(--color-…).';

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
            // The window must load on Safari 15, which throws at a lookbehind.
            'no-restricted-syntax': ['error', ...['Literal[regex.pattern=/[(][?]<[=!]/]', 'Literal[value=/[(][?]<[=!]/]', 'TemplateElement[value.raw=/[(][?]<[=!]/]'].map(
                selector => ({selector, message: 'No lookbehind: macOS 12 can not read it. Match the character before as a group.'}))],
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
            'no-restricted-imports': ['error', {patterns: [eventsOff, runAnalysis, baseUI, backendTypes]}],
        },
    },
    {
        files: ['src/**/*.test.{ts,tsx}'],
        rules: { 'no-restricted-imports': ['error', {patterns: [backendTypes]}] },
    },
    {
        files: ['src/backend.ts'],
        rules: { 'no-restricted-imports': ['error', {patterns: [eventsOff, runAnalysis, baseUI]}] },
    },
    {
        // The gallery only names the type of the whole backend, to stand in for it.
        files: ['src/cloudai/runRequest.ts', 'src/gallery/fakeBackend.ts'],
        rules: {
            'no-restricted-imports': ['error', {patterns: [eventsOff, baseUI, backendTypes]}],
        },
    },
    {
        // The one place that may use the component library.
        files: ['src/ui/**/*.{ts,tsx}'],
        ignores: ['src/**/*.test.{ts,tsx}'],
        rules: {
            'no-restricted-imports': ['error', {patterns: [eventsOff, runAnalysis, backendTypes]}],
        },
    },
    {
        files: ['src/**/*.tsx'],
        ignores: ['src/**/*.test.tsx'],
        rules: {
            'no-restricted-syntax': ['error',
                {selector: `Literal[value=${colourValue}]`, message: useToken},
                {selector: `TemplateElement[value.raw=${colourValue}]`, message: useToken},
                {selector: `Property[key.name=/color|background|fill|stroke/i] Literal[value=${colourName}]`, message: useToken},
                {selector: `JSXAttribute[name.name=/^(color|fill|stroke)$/] > Literal[value=${colourName}]`, message: useToken},
            ],
        },
    },
    {
        // Styles are in CSS files. What stays in style={{…}} is a size or a place
        // that is measured while the app runs. The screen for a crash must look right without any style sheet.
        files: ['src/**/*.tsx'],
        ignores: ['src/**/*.test.tsx', 'src/components/ErrorBoundary.tsx', 'src/gallery/**'],
        rules: {
            'no-restricted-syntax': ['error',
                {selector: `Literal[value=${colourValue}]`, message: useToken},
                {selector: `TemplateElement[value.raw=${colourValue}]`, message: useToken},
                {selector: `Property[key.name=/color|background|fill|stroke/i] Literal[value=${colourName}]`, message: useToken},
                {selector: `JSXAttribute[name.name=/^(color|fill|stroke)$/] > Literal[value=${colourName}]`, message: useToken},
                {selector: "JSXAttribute[name.name='style'] ObjectExpression > Property > Literal.value", message: 'Put fixed styles in a CSS file.'},
            ],
        },
    },
    {
        files: ['src/**/*.tsx'],
        extends: [jsxA11y.configs.recommended],
    },
);
