import inertia from '@inertiajs/vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { fileURLToPath } from 'node:url';
import { defineConfig, lazyPlugins, type Plugin } from 'vite-plus';

// The design system's bundle.css loads Lexend from Google Fonts. We serve
// it ourselves (resources/fonts/lexend), so no page asks another host for
// anything; the design-system file itself stays as delivered. Vite inlines
// local CSS imports before plugins see them, so the remote import is taken
// out of the finished CSS: the build's assets and the dev server's modules.
const googleFonts = /@import\s+(?:url\()?\\?["']https:\/\/fonts\.googleapis\.com[^"'\\]*\\?["']\)?[^;\n]*;\s*/g;

function noGoogleFonts(): Plugin {
    return {
        name: 'newsgeister:no-google-fonts',
        enforce: 'post',
        transform(code, id) {
            if (!id.split('?')[0].endsWith('.css') || !code.includes('fonts.googleapis.com')) {
                return null;
            }
            return { code: code.replace(googleFonts, ''), map: null };
        },
        generateBundle(_options, bundle) {
            for (const file of Object.values(bundle)) {
                if (file.type === 'asset' && file.fileName.endsWith('.css') && typeof file.source === 'string') {
                    file.source = file.source.replace(googleFonts, '');
                    if (file.source.includes('fonts.googleapis.com')) {
                        this.error(`${file.fileName} still loads Google Fonts`);
                    }
                }
            }
        },
    };
}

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
        noGoogleFonts(),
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
        host: 'localhost',
        watch: { ignored: ['**/storage/**'] },
    },
});
