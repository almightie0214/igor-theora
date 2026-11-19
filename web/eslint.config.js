import { defineConfig, globalIgnores } from 'eslint/config';
import hooks from 'eslint-plugin-react-hooks';
import tseslint from 'typescript-eslint';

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
);
