#!/usr/bin/env node
// Finds English text written straight into the screens that are shown in
// German too: JSX text and text attributes (label, title, placeholder, …)
// in resources/js outside the English-only dev screens. Texts
// belong in a useTexts({ en, de }) table (resources/js/lib/i18n.ts), whose
// type makes both languages carry the same keys.
//
// Usage: node scripts/check-i18n.mjs   (npm run i18n:check)
// A line that must stay as it is (a brand, a code sample) ends with
// `// i18n-ignore` or carries {/* i18n-ignore */} in front of the text.
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import ts from 'typescript';

const root = new URL('..', import.meta.url).pathname;
const base = join(root, 'resources/js');

// The English-only screens, as englishOnly in resources/js/lib/i18n.ts.
const skipped = ['pages/Dev/'];

// Attributes that carry text a person reads.
const textAttributes = new Set([
    'label',
    'title',
    'placeholder',
    'aria-label',
    'alt',
    'description',
    'hint',
    'help',
    'message',
    'empty',
    'emptyText',
    'confirmLabel',
    'cancelLabel',
    'subtitle',
    'eyebrow',
    'caption',
    'text',
    'heading',
    'actionLabel',
    'meta',
    'kicker',
    'note',
]);

// Words that read the same in both languages.
const allowed = new Set([
    'NewsGeister',
    'English',
    'Deutsch',
    'RSS',
    'Atom',
    'OPML',
    'Mosaic',
    'Mastodon',
    'Bluesky',
    'GitHub',
    'Google',
]);

function files(dir) {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const path = join(dir, entry.name);
        if (entry.isDirectory()) {
            return files(path);
        }

        return entry.name.endsWith('.tsx') ? [path] : [];
    });
}

function isText(value) {
    const text = value.replace(/\s+/g, ' ').trim();
    if (!/[A-Za-z]{2,}/.test(text) || /^[/@#]\S*$/.test(text) || /^\w+:\/\/\S*$/.test(text)) {
        return false;
    }

    return !text.split(/[\s,./·:()–-]+/).every((word) => word === '' || allowed.has(word));
}

// A string in a JSX child expression, also through ?:, && and ??.
function isShown(node) {
    let parent = node.parent;
    while (
        ts.isConditionalExpression(parent) ||
        ts.isParenthesizedExpression(parent) ||
        (ts.isBinaryExpression(parent) && parent.right === node)
    ) {
        if (ts.isConditionalExpression(parent) && parent.condition === node) {
            return false;
        }
        node = parent;
        parent = parent.parent;
    }

    return ts.isJsxExpression(parent) && (ts.isJsxElement(parent.parent) || ts.isJsxFragment(parent.parent));
}

const problems = [];

for (const path of files(base)) {
    const name = relative(base, path);
    if (skipped.some((prefix) => name.startsWith(prefix))) {
        continue;
    }
    const source = readFileSync(path, 'utf8');
    const lines = source.split('\n');
    const file = ts.createSourceFile(path, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);

    const report = (node, text) => {
        const { line } = file.getLineAndCharacterOfPosition(node.getStart());
        const before = source.slice(Math.max(0, node.getFullStart() - 40), node.getStart());
        if (lines[line].includes('i18n-ignore') || before.includes('i18n-ignore')) {
            return;
        }
        problems.push(`${relative(root, path)}:${line + 1}: ${JSON.stringify(text.replace(/\s+/g, ' ').trim())}`);
    };

    const visit = (node) => {
        if (ts.isJsxText(node) && isText(node.text)) {
            report(node, node.text);
        }
        if (ts.isJsxAttribute(node) && node.initializer) {
            const attribute = node.name.getText(file);
            let value = node.initializer;
            if (ts.isJsxExpression(value) && value.expression) {
                value = value.expression;
            }
            if (
                textAttributes.has(attribute) &&
                (ts.isStringLiteral(value) || ts.isNoSubstitutionTemplateLiteral(value)) &&
                isText(value.text)
            ) {
                report(node, value.text);
            }
        }
        if (
            (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) &&
            isText(node.text) &&
            isShown(node)
        ) {
            report(node, node.text);
        }
        ts.forEachChild(node, visit);
    };
    visit(file);
}

if (problems.length > 0) {
    console.error(`English text outside a useTexts table (${problems.length}):`);
    console.error(problems.join('\n'));
    console.error("\nMove it into the file's useTexts({ en, de }) table, see docs/how-to/translations.md.");
    process.exit(1);
}
