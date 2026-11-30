import {
  Play, Square, Pause, ListVideo, RotateCcw, Plus, RefreshCw, Send, ArrowUp,
  Paperclip, Copy, Pencil, Trash2, X, Code, Zap, Link, KeyRound, Eye, EyeOff,
  Power, Filter, CheckCheck, Reply, Forward, Maximize2, Minimize2, ChevronDown,
  SquarePen, Bell, CircleAlert, TriangleAlert, Check, List, ListOrdered, Layers,
  Users, Cpu, Network, Ellipsis, GripVertical, Folder, Columns3, MessageCircle,
  ChartLine, Scale, Settings, Search, LoaderCircle, Globe, Moon, Menu, ALargeSmall,
} from 'lucide-react';
import type { ReactNode } from 'react';
import './controls.css';

// Lucide React 1.75.0 (ISC), pinned in web/package-lock.json.
// Window glyphs and panel retain the console's pixel-aligned geometry (§7).
const lucideIcons = {
  play: Play, square: Square, pause: Pause, playall: ListVideo, retry: RotateCcw,
  plus: Plus, refresh: RefreshCw, send: Send, arrowUp: ArrowUp, clip: Paperclip,
  copy: Copy, pencil: Pencil, trash: Trash2, x: X, code: Code, zap: Zap, link: Link,
  key: KeyRound, eye: Eye, eyeOff: EyeOff, power: Power, filter: Filter,
  checkcheck: CheckCheck, reply: Reply, forward: Forward, expand: Maximize2,
  collapse: Minimize2, down: ChevronDown, newchat: SquarePen, bell: Bell,
  alert: CircleAlert, triangle: TriangleAlert, check: Check, list: List,
  rank: ListOrdered, layers: Layers, users: Users, cpu: Cpu, graph: Network,
  more: Ellipsis, grip: GripVertical, folder: Folder, board: Columns3,
  chat: MessageCircle, chart: ChartLine, compare: Scale, settings: Settings,
  search: Search, spinner: LoaderCircle, globe: Globe, moon: Moon,
  menu: Menu, textSize: ALargeSmall,
};
const windowIcons: Record<'minimize' | 'maximize' | 'restore' | 'close' | 'panel', ReactNode> = {
  minimize: <path d="M5.25 12.75H18.75" />,
  maximize: <rect x="5.25" y="5.25" width="13.5" height="13.5" />,
  restore: <><rect x="5.25" y="8.25" width="10.5" height="10.5" />
    <path d="M8.25 8.25V5.25H18.75V15.75H15.75" /></>,
  close: <path d="M5.25 5.25L18.75 18.75M18.75 5.25L5.25 18.75" />,
  panel: <><rect x="3.75" y="3.75" width="16.5" height="16.5" rx="2" />
    <path d="M15.75 3.75V20.25" /></>,
};
export type IconName = keyof typeof lucideIcons | keyof typeof windowIcons;
export const iconNames: readonly IconName[] = [
  ...Object.keys(lucideIcons) as (keyof typeof lucideIcons)[],
  ...Object.keys(windowIcons) as (keyof typeof windowIcons)[],
];

export function Icon({ name, label, className = '' }: {
  name: IconName; label?: string; className?: string;
}) {
  const props = {
    width: 16, height: 16, className: `control-icon ${className}`,
    'aria-hidden': label ? undefined : true as const,
    'aria-label': label, role: label ? 'img' : undefined,
    focusable: false as const,
  };
  if (name in windowIcons) {
    return <svg {...props} viewBox="0 0 24 24" fill="none" stroke="currentColor"
      strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      {windowIcons[name as keyof typeof windowIcons]}
    </svg>;
  }
  const Glyph = lucideIcons[name as keyof typeof lucideIcons];
  return <Glyph {...props} strokeWidth={2.25} />;
}
