module.exports = {
  root: true,
  env: {
    browser: true,
    es2021: true,
    node: true
  },
  extends: [
    'eslint:recommended'
  ],
  parserOptions: {
    ecmaVersion: 'latest',
    sourceType: 'module'
  },
  plugins: [
    'svelte'
  ],
  overrides: [
    {
      files: ['*.svelte'],
      extends: ['plugin:svelte/base'],
      parser: 'svelte-eslint-parser',
      parserOptions: {
        ecmaVersion: 'latest',
        sourceType: 'module'
      },
      rules: {
        // svelte-eslint-parser는 script의 root를 Program이 아니라 SvelteScriptElement로
        // 만들어 코어 no-inner-declarations가 오탐한다. parent를 투영하는 확장 규칙이 대체한다.
        'svelte/no-inner-declarations': 'error'
      }
    }
  ],
  rules: {
    'no-unused-vars': 'warn',
    'no-console': 'off',
    'semi': ['error', 'never'],
    'quotes': ['error', 'single']
  }
}
