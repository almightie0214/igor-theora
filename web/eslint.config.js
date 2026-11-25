import { defineConfig, globalIgnores } from 'eslint/config';
import hooks from 'eslint-plugin-react-hooks';
import tseslint from 'typescript-eslint';

const timeLimitMessage = 'Do not set time limits in tests or test configs; use progress checks or parent cancellation.';

export const testOnlyFiles = [
  '**/*.test.*',
  '**/*-fixture.*',
  '**/*test-helpers*',
  '**/test-harness*',
  '**/testData*',
  'src/test-setup.ts',
  'e2e/**',
];

const configTimeKeySelectors = [
  {
    selector: 'ObjectExpression > Property[key.name=/^(timeout|testTimeout|hookTimeout|actionTimeout|navigationTimeout|globalTimeout)$/]:not([value.type="Literal"][value.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value=/^(timeout|testTimeout|hookTimeout|actionTimeout|navigationTimeout|globalTimeout)$/]:not([value.type="Literal"][value.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.name=/^(teardownTimeout|asyncUtilTimeout)$/]',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value=/^(teardownTimeout|asyncUtilTimeout)$/]',
    message: timeLimitMessage,
  },
];

const testTimeKeySelectors = [
  {
    selector: 'ObjectExpression > Property[key.name="timeout"]:not([value.type="Literal"][value.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value="timeout"]:not([value.type="Literal"][value.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.name=/^(testTimeout|hookTimeout|teardownTimeout|asyncUtilTimeout|actionTimeout|navigationTimeout|globalTimeout)$/]',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value=/^(testTimeout|hookTimeout|teardownTimeout|asyncUtilTimeout|actionTimeout|navigationTimeout|globalTimeout)$/]',
    message: timeLimitMessage,
  },
];

const testSetupTimeKeySelectors = [
  {
    selector: 'ObjectExpression > Property[key.name="timeout"]:not([value.type="Literal"][value.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value="timeout"]:not([value.type="Literal"][value.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.name="asyncUtilTimeout"]:not([value.type="Literal"][value.value=2147483647])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value="asyncUtilTimeout"]:not([value.type="Literal"][value.value=2147483647])',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.name=/^(testTimeout|hookTimeout|teardownTimeout|actionTimeout|navigationTimeout|globalTimeout)$/]',
    message: timeLimitMessage,
  },
  {
    selector: 'ObjectExpression > Property[key.type="Literal"][key.value=/^(testTimeout|hookTimeout|teardownTimeout|actionTimeout|navigationTimeout|globalTimeout)$/]',
    message: timeLimitMessage,
  },
];

const testCallSelectors = [
  {
    selector: 'CallExpression[callee.name=/^(it|test|describe)$/][arguments.length>=3]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="MemberExpression"][callee.object.name=/^(it|test|describe)$/][callee.property.name=/^(skip|only|concurrent|sequential|fails|todo)$/][arguments.length>=3]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="CallExpression"][callee.callee.type="MemberExpression"][callee.callee.property.name="each"][callee.callee.object.name=/^(it|test|describe)$/][arguments.length>=3]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="CallExpression"][callee.callee.type="MemberExpression"][callee.callee.property.name="each"][callee.callee.object.object.name=/^(it|test|describe)$/][arguments.length>=3]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.name=/^(beforeAll|afterAll|beforeEach|afterEach)$/][arguments.length>=2]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="MemberExpression"][callee.property.name=/^(beforeAll|afterAll|beforeEach|afterEach)$/][arguments.length>=2]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="MemberExpression"][callee.property.name="setTimeout"]',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="MemberExpression"][callee.property.name=/^(setDefaultTimeout|setDefaultNavigationTimeout)$/]:not([arguments.length=1][arguments.0.type="Literal"][arguments.0.value=0])',
    message: timeLimitMessage,
  },
  {
    selector: 'CallExpression[callee.type="MemberExpression"][callee.object.name="vi"][callee.property.name=/^(waitFor|waitUntil)$/]',
    message: timeLimitMessage,
  },
  {
    selector: 'AssignmentPattern[left.name=/timeout/i]',
    message: timeLimitMessage,
  },
];

const vitestExpectPollSelector = {
  selector: 'CallExpression[callee.type="MemberExpression"][callee.object.name="expect"][callee.property.name="poll"]',
  message: timeLimitMessage,
};

export default defineConfig(
  globalIgnores(['dist/', 'test-results/', 'playwright-report/']),
  tseslint.configs.recommended,
  { ...hooks.configs.flat.recommended, files: ['src/**/*.{ts,tsx}'] },
  {
    rules: {
      'max-lines': ['error', { max: 600, skipBlankLines: true, skipComments: true }],
      'max-lines-per-function': ['error', {
        max: 100, skipBlankLines: true, skipComments: true, IIFEs: true,
      }],
      complexity: ['error', { max: 15, variant: 'classic' }],
      'max-depth': ['error', 4],
    },
  },
  {
    files: ['vitest.config.ts', 'playwright.config.ts'],
    rules: {
      'no-restricted-syntax': ['error', ...configTimeKeySelectors],
    },
  },
  {
    files: testOnlyFiles,
    ignores: ['src/test-setup.ts', 'e2e/**'],
    rules: {
      'no-restricted-syntax': ['error', ...testTimeKeySelectors, ...testCallSelectors, vitestExpectPollSelector],
    },
  },
  {
    files: ['e2e/**'],
    rules: {
      'no-restricted-syntax': ['error', ...testTimeKeySelectors, ...testCallSelectors],
    },
  },
  {
    files: ['src/test-setup.ts'],
    rules: {
      'no-restricted-syntax': ['error', ...testSetupTimeKeySelectors, ...testCallSelectors, vitestExpectPollSelector],
    },
  },
  {
    files: ['src/**'],
    ignores: ['src/**/*.browser.test.ts'],
    rules: {
      'no-restricted-imports': ['error', {
        paths: [
          { name: 'node:fs', message: 'Import repository assets with Vite (?raw or import.meta.glob) instead of fs.' },
          { name: 'node:fs/promises', message: 'Import repository assets with Vite (?raw or import.meta.glob) instead of fs.' },
          { name: 'fs', message: 'Import repository assets with Vite (?raw or import.meta.glob) instead of fs.' },
          { name: 'fs/promises', message: 'Import repository assets with Vite (?raw or import.meta.glob) instead of fs.' },
        ],
      }],
    },
  },
);
