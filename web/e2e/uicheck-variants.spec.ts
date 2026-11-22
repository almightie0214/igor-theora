import fs from 'node:fs';
import path from 'node:path';
import type { Page } from '@playwright/test';
import { expect, test } from './test';

type Question = { id: string; screens: string[]; variant: string };
type Screen = { kind: string; path: string };
type Reading = Record<string, boolean | number | string>;

function unescapeGoString(raw: string): string {
  return raw.replace(/\\U([0-9a-fA-F]{8})|\\u([0-9a-fA-F]{4})|\\(["\\])/g, (_, u8: string, u4: string, ch: string) =>
    u8 ? String.fromCodePoint(parseInt(u8, 16)) : u4 ? String.fromCodePoint(parseInt(u4, 16)) : ch);
}

function readUicheckQuestions(): Question[] {
  const source = fs.readFileSync(path.resolve(process.cwd(), '../cmd/theora/uicheck.go'), 'utf8');
  const start = source.indexOf('func uicheckQuestions()');
  const block = source.slice(start, source.indexOf('\n}\n', start));
  const questions: Question[] = [];
  for (const line of block.split('\n')) {
    const id = line.match(/ID:\s*"([^"]+)"/)?.[1];
    const variant = line.match(/Variant:\s*"((?:[^"\\]|\\.)+)"/)?.[1];
    if (!id || !variant) continue;
    const screensMatch = line.match(/Screens:\s*\[\]string\{([^}]+)\}/)?.[1];
    const screens = screensMatch ? [...screensMatch.matchAll(/"([^"]+)"/g)].map(match => match[1]) : [];
    questions.push({ id, screens, variant: unescapeGoString(variant) });
  }
  return questions;
}

async function withVariant(page: Page, id: string, css: string, run: () => Promise<void>) {
  const url = `/assets/uicheck-variant-${id}.css`;
  await page.route(`**${url}`, route => route.fulfill({
    status: 200,
    headers: { 'Content-Type': 'text/css; charset=utf-8', 'Cache-Control': 'no-store' },
    body: css,
  }));
  await page.evaluate(href => new Promise<void>((resolve, reject) => {
    const link = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = href;
    link.dataset.uicheckVariant = '1';
    link.addEventListener('load', () => resolve(), { once: true });
    link.addEventListener('error', () => reject(new Error(`failed to load ${href}`)), { once: true });
    document.head.append(link);
  }), url);
  try { await run(); }
  finally {
    await page.evaluate(() => document.querySelectorAll('link[data-uicheck-variant]').forEach(node => node.remove()));
    await page.unroute(`**${url}`);
  }
}

const measures: Record<string, (page: Page, screen: string) => Promise<Reading>> = {
  clipped: (page, screen) => page.evaluate(screenKind => {
    const title = document.querySelector('.header-title');
    const item = screenKind === 'tasks' ? document.querySelector('.board-content .data-table td')
      : screenKind === 'task' ? document.querySelector('.workspace-choice-title') : title;
    return {
      found: Boolean(title && item),
      width: title?.getBoundingClientRect().width ?? 0,
      textOverflow: title ? getComputedStyle(title).textOverflow : '',
      itemOverflow: item ? getComputedStyle(item).textOverflow : '',
    };
  }, screen),
  overlap: page => page.evaluate(() => {
    const sidebar = document.querySelector('.shell-sidebar');
    const workspace = document.querySelector('.shell-workspace');
    const sr = sidebar?.getBoundingClientRect(), wr = workspace?.getBoundingClientRect();
    return {
      found: Boolean(sidebar && workspace),
      overlaps: Boolean(sr && wr && sr.right > wr.left + 1),
      position: sidebar ? getComputedStyle(sidebar).position : '',
    };
  }),
  rows_uneven: (page, screen) => page.evaluate(screenKind => {
    const row = document.querySelector(screenKind === 'tasks' ? '.board-content .data-table tr.table-row td' : '.workspace-choice.control-button');
    const group = document.querySelector(screenKind === 'tasks' ? '.board-content .data-table tr.table-group td' : '.workspace-group');
    return {
      found: Boolean(row && group),
      rowHeight: row?.getBoundingClientRect().height ?? 0,
      groupHeight: group?.getBoundingClientRect().height ?? 0,
    };
  }, screen),
  status_no_label: (page, screen) => page.evaluate(screenKind => {
    const tag = document.querySelector(screenKind === 'task' ? '.detail-frame .control-status' : '.header-engine .control-status');
    const label = document.querySelector(screenKind === 'tasks' ? '.board-content .table-group-label' : '.workspace-choice .control-status');
    return {
      found: Boolean(tag && label),
      tagFont: tag ? parseFloat(getComputedStyle(tag).fontSize) : -1,
      labelFont: label ? parseFloat(getComputedStyle(label).fontSize) : -1,
    };
  }, screen),
  side_stripe: (page, screen) => page.evaluate(screenKind => {
    const target = document.querySelector(screenKind === 'tasks' ? '.board-content .data-table tr.table-row td:first-child' : '.workspace-choice.control-button');
    const style = target ? getComputedStyle(target) : null;
    return {
      found: Boolean(target),
      borderLeft: style ? parseFloat(style.borderLeftWidth) : -1,
      borderStyle: style?.borderLeftStyle ?? '',
    };
  }, screen),
  emoji_icon: page => page.evaluate(() => {
    const nav = document.querySelector('.shell-nav-icon');
    const svg = nav?.querySelector('svg');
    return {
      found: Boolean(nav && svg),
      svgDisplay: svg ? getComputedStyle(svg).display : '',
      beforeContent: nav ? getComputedStyle(nav, '::before').content : '',
    };
  }),
  header_two_lines: page => page.evaluate(() => {
    const header = document.querySelector('.shell-header');
    return { found: Boolean(header), height: header?.getBoundingClientRect().height ?? 0 };
  }),
  selected_row_unclear: page => page.evaluate(() => {
    const row = document.querySelector('.workspace-choice[aria-current=true]');
    const style = row ? getComputedStyle(row) : null;
    return {
      found: Boolean(row),
      background: style?.backgroundColor ?? '',
      outlineWidth: style ? parseFloat(style.outlineWidth) : -1,
    };
  }),
};

const assertions: Record<string, (before: Reading, after: Reading) => void> = {
  clipped: (before, after) => {
    expect(Number(after.width)).toBeLessThanOrEqual(12.5);
    expect(Number(after.width)).toBeLessThan(Number(before.width));
    expect(after.textOverflow).toBe('clip');
    expect(after.itemOverflow).toBe('clip');
  },
  overlap: (before, after) => {
    expect(before.overlaps).toBe(false);
    expect(after.overlaps).toBe(true);
    expect(after.position).toBe('fixed');
  },
  rows_uneven: (before, after) => {
    expect(Number(before.rowHeight)).toBeGreaterThanOrEqual(30);
    expect(Number(after.rowHeight)).toBeLessThanOrEqual(15);
    expect(Number(after.groupHeight)).toBeGreaterThanOrEqual(30);
  },
  status_no_label: (before, after) => {
    expect(Number(before.tagFont)).toBeGreaterThan(0);
    expect(Number(before.labelFont)).toBeGreaterThan(0);
    expect(after.tagFont).toBe(0);
    expect(after.labelFont).toBe(0);
  },
  side_stripe: (before, after) => {
    expect(before.borderLeft).toBe(0);
    expect(Number(after.borderLeft)).toBeGreaterThanOrEqual(3);
    expect(after.borderStyle).toBe('solid');
  },
  emoji_icon: (before, after) => {
    expect(before.svgDisplay).not.toBe('none');
    expect(after.svgDisplay).toBe('none');
    expect(String(after.beforeContent)).toContain('🙂');
  },
  header_two_lines: (before, after) => {
    expect(Number(after.height)).toBeGreaterThan(Number(before.height) + 16);
  },
  selected_row_unclear: (before, after) => {
    expect(Number(before.outlineWidth)).toBeGreaterThan(0);
    expect(after.outlineWidth).toBe(0);
    expect(after.background).toBe('rgba(0, 0, 0, 0)');
  },
};

test('every uicheck calibration variant mutates its defect target on each applied React screen', async ({ page, request }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const questions = readUicheckQuestions();
  expect(questions.map(q => q.id)).toEqual(Object.keys(measures));
  const design = await request.get('/api/design');
  expect(design.ok()).toBe(true);
  const { chats } = await design.json() as { chats: { id: number }[] };
  expect(chats.length).toBeGreaterThan(0);
  const screens: Screen[] = [
    { kind: 'tasks', path: '/tasks' },
    { kind: 'task', path: '/task/theora-uicheck-board/board-states' },
    { kind: 'settings', path: '/settings' },
    { kind: 'design', path: `/design/${chats[0].id}` },
  ];
  for (const screen of screens) {
    await page.goto(screen.path);
    await expect(page.locator('.shell-sidebar')).toBeVisible();
    await expect(page.locator('.header-title')).toBeVisible();
    if (screen.kind === 'tasks') await expect(page.locator('.board-content .data-table tr.table-row').first()).toBeVisible();
    if (screen.kind === 'task') {
      await expect(page.locator('.workspace-choice[aria-current=true]')).toBeVisible();
      await expect(page.locator('.detail-frame .control-status[data-appearance=tag]')).toBeVisible();
    }
    for (const q of questions.filter(item => item.screens.length === 0 || item.screens.includes(screen.kind))) {
      const before = await measures[q.id](page, screen.kind);
      expect(before.found, `${q.id} target missing on ${screen.kind}`).toBe(true);
      await withVariant(page, `${screen.kind}-${q.id}`, q.variant, async () => {
        assertions[q.id](before, await measures[q.id](page, screen.kind));
      });
    }
  }
});
