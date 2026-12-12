import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import assert from 'node:assert/strict';

const css = readFileSync(new URL('../ui/static/src/app.css', import.meta.url), 'utf8');

test('dark semantic palette is independent of destination content classes', () => {
  assert.ok(/@media\s*\(prefers-color-scheme:\s*dark\)\s*\{\s*:root\s*\{[^}]*--c-page:\s*#12252a/s.test(css), 'missing document-level dark palette');
  assert.ok(!/(?:\.auth-body|\.app-body):has\([^)]*\)\s*\{[^}]*--c-page:/s.test(css), 'page-content dark palette returned');
});

test('shared shell and legacy surfaces use semantic colours', () => {
  for (const selector of ['.auth-header', '.auth-footer', '.app-rail', '.site-footer', '.calendar-month__day', '.dashboard-card', '.legal-document']) {
    assert.ok(css.includes(selector), `missing ${selector}`);
  }
  assert.ok(/\.calendar-month__day\s*\{[^}]*background:\s*var\(--c-raised\)/s.test(css), 'calendar day not semantic');
  assert.ok(/\.dashboard-card\s*\{[^}]*background:\s*var\(--c-raised\)/s.test(css), 'dashboard card not semantic');
});
