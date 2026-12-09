import { defineTheme } from '@astryxdesign/core/theme'
import { neutralTheme } from '@astryxdesign/theme-neutral/built'
import { createElement } from 'react'
import { Icon } from './icons'

export type Mode = 'light' | 'dark' | 'system'
export const theme = defineTheme({
  name: 'theora-console', extends: neutralTheme,
  icons: { search: createElement(Icon, { name: 'search' }) },
  tokens: {
    '--color-background-body': 'var(--bg)',
    '--color-background-surface': 'var(--raised)',
    '--color-background-card': 'var(--raised)',
    '--color-background-popover': 'var(--raised)',
    '--color-background-muted': 'var(--recess)',
    '--color-neutral': 'var(--recess)',
    '--color-border': 'var(--line)',
    '--color-border-emphasized': 'var(--line-strong)',
    '--color-text-primary': 'var(--ink)',
    '--color-text-secondary': 'var(--soft)',
    '--color-text-disabled': 'var(--muted)',
    '--color-accent': 'var(--accent)',
    '--color-accent-muted': 'var(--sel)',
    '--color-on-accent': 'var(--on-accent)',
    '--color-text-accent': 'var(--accent-fg)',
    '--color-success': 'var(--ok)',
    '--color-warning': 'var(--warn)',
    '--color-error': 'var(--err)',
    '--color-info': 'var(--info)',
    '--font-family-body': 'var(--sans)',
    '--font-family-heading': 'var(--sans)',
    '--font-family-code': 'var(--mono)',
    '--text-body-leading': '1.5',
    '--size-element-sm': '28px',
    '--size-element-md': '32px',
    '--duration-fast-min': 'var(--t-fast)',
    '--duration-fast': 'var(--t-fast)',
    '--duration-fast-max': 'var(--t-fast)',
    '--duration-medium-min': 'var(--t-base)',
    '--duration-medium': 'var(--t-base)',
    '--duration-medium-max': 'var(--t-base)',
    '--duration-slow-min': 'var(--t-slow)',
    '--duration-slow': 'var(--t-slow)',
    '--duration-slow-max': 'var(--t-slow)',
  },
})
