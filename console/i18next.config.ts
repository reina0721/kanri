export default {
  locales: ['en', 'zh-Hans', 'zh-Hant', 'ja', 'ko'],
  extract: {
    input: ['src/**/*.{ts,tsx}', '!src/**/*.test.{ts,tsx}'],
    output: 'src/locales/{{language}}.json',
    defaultNS: 'translation',
    disablePlurals: true,
  },
}
