import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { federation } from '@module-federation/vite'
import { splitUtilityLayers } from './vite-plugins/splitUtilityLayers'

// The business module's front end.
//
// It is a module-federation remote the portal shell loads at runtime from
// /plugins/business/. React comes from the host (`import: false`), and the
// stylesheet is this module's own Tailwind build with the plugin layer split:
// the shell's stylesheet already provides the palette and the base rules.
export default defineConfig({
  base: '/plugins/business/',
  plugins: [
    react(),
    tailwindcss(),
    splitUtilityLayers(),
    federation({
      name: 'business',
      filename: 'remoteEntry.js',
      exposes: {
        './page': './src/plugin/page.tsx',
        './todo': './src/plugin/todo.tsx',
        './panels': './src/plugin/panels.tsx',
      },
      shared: {
        react: { singleton: true, import: false },
        'react-dom': { singleton: true, import: false },
      },
    }),
  ],
  publicDir: 'public',
  build: {
    target: 'chrome103',
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: { input: 'plugin.html' },
  },
})
