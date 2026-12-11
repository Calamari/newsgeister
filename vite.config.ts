import inertia from '@inertiajs/vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { fileURLToPath } from 'node:url';
import { defineConfig, lazyPlugins } from 'vite-plus';

export default defineConfig({
    lint: {
        ignorePatterns: ['public/**', 'bootstrap/ssr/**', 'storage/**', 'resources/design-system/**'],
        options: { denyWarnings: true, typeAware: true, typeCheck: true },
    },
    fmt: {
        printWidth: 120,
        tabWidth: 4,
        singleQuote: true,
        ignorePatterns: ['**/*.md', 'resources/views/**', 'resources/design-system/**'],
    },
    plugins: lazyPlugins(() => [
        laravel({
            input: ['resources/css/app.css', 'resources/js/app.tsx'],
            refresh: false,
            detectTls: false,
        }),
        inertia(),
        react(),
    ]),
    resolve: {
        alias: {
            '@ds': fileURLToPath(new URL('./resources/design-system/components/src', import.meta.url)),
        },
    },
    server: {
        // In the app container (LARAVEL_SAIL) the plugin listens on all addresses on
        // VITE_PORT. Docker publishes it on 127.0.0.1 only, so the pages load it from
        // there: `localhost` may reach another Vite on ::1.
        ...(process.env.LARAVEL_SAIL ? { hmr: { host: '127.0.0.1' } } : { host: 'localhost' }),
        watch: { ignored: ['**/storage/**'] },
    },
});
