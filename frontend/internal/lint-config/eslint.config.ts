import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import tseslint from 'typescript-eslint'

export default tseslint.config(
  {
    ignores: [
      '**/node_modules/**',
      '**/.next/**',
      '**/.output/**',
      '**/.nitro/**',
      '**/.tanstack/**',
      '**/dist/**',
      '**/generated/**',
      '**/routeTree.gen.ts',
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    plugins: {
      'react-hooks': reactHooks,
    },
    rules: {
      'react-hooks/rules-of-hooks': 'error',
      'react-hooks/exhaustive-deps': 'warn',
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-unused-vars': [
        'warn',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_' },
      ],
      'no-undef': 'off',
    },
  },
  {
    // Enforce @kanri/design-system encapsulation on shared shell, business domains, and desktop-win.
    // apps/web/** remains intentionally exempted for shadcn/ui (@radix-ui/*, sonner, lucide-react).
    files: [
      'packages/app-shell/**/*.{ts,tsx,js,jsx,mjs,cjs}',
      'packages/domains/**/*.{ts,tsx,js,jsx,mjs,cjs}',
      'apps/desktop-win/**/*.{ts,tsx,js,jsx,mjs,cjs}',
    ],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            {
              regex: '^@base-ui(?:/|$)',
              message:
                'Import UI primitives from @kanri/design-system instead of @base-ui/* directly.',
            },
            {
              regex: '^@radix-ui(?:/|$)',
              message:
                'Import UI primitives from @kanri/design-system instead of @radix-ui/* directly.',
            },
            {
              regex: '^sonner(?:/|$)',
              message:
                'Import toast primitives from @kanri/design-system instead of sonner directly.',
            },
            {
              regex: '^lucide-react(?:/|$)',
              message:
                'Import icons from @kanri/design-system instead of lucide-react directly.',
            },
          ],
        },
      ],
    },
  },
)
