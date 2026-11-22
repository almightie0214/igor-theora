import { useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { canClone, existingRepo, inspectBranches, pathName } from './model';
import type { Edit, Inspect } from './model';

function projectFormSnapshot(edit: Edit, values: Omit<Values, 'inspect'>) {
  if (edit.kind === 'remove') return '';
  if (edit.kind === 'prefix') return values.prefix;
  if (edit.kind === 'rename') return values.name;
  if (edit.kind === 'move') return JSON.stringify([values.path, values.start, values.clone]);
  return JSON.stringify([values.name, values.path, values.start, values.clone, values.choice, values.branch]);
}

export function useProjectForm(edit: Edit) {
  const api = useApi(), visible = useDataSelector(state => state.visible);
  const [name, setName] = useState(edit.project?.name ?? ''), edited = useRef(edit.kind !== 'add');
  const [path, setPath] = useState(edit.project?.path ?? '');
  const [prefix, setPrefix] = useState(edit.project?.prefix || 'G');
  const [inspect, setInspect] = useState<{ path: string; data: Inspect } | null>(null);
  const [start, setStart] = useState('init'), [clone, setClone] = useState('');
  const [choice, setChoice] = useState(''), [branch, setBranch] = useState('main');
  const [initial] = useState(() => projectFormSnapshot(edit, { name, path, prefix, start, clone, choice, branch }));
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false), request = useRef<AbortController | null>(null);
  const inflight = useRef<Promise<void> | null>(null);
  const inspectSerial = useRef(0);
  const hasPath = edit.kind === 'add' || edit.kind === 'move';
  useReloadDraft(
    () => projectFormSnapshot(edit, { name, path, prefix, start, clone, choice, branch }) !== initial,
    () => inflight.current ?? Promise.resolve(),
  );
  useEffect(() => {
    if (!hasPath || !path.trim() || !visible || inspect?.path === path) return;
    const controller = new AbortController(), serial = ++inspectSerial.current;
    const owns = () => !controller.signal.aborted && serial === inspectSerial.current && !request.current;
    const timer = setTimeout(() => {
      void api.get<Inspect>('/api/project/inspect?path=' + encodeURIComponent(path), { signal: controller.signal }).then(data => {
        if (!owns()) return;
        setInspect({ path, data }); setError('');
        setChoice(inspectBranches(data).includes(data.branch ?? '') ? data.branch! : '');
        setBranch(existingRepo(data) ? '' : data.branch || 'main');
        if (!canClone(data)) setStart('init');
      }, failure => { if (owns()) setError(failure.message); });
    }, 300);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [api, hasPath, path, visible, inspect]);
  useEffect(() => () => request.current?.abort(), []);
  const changePath = (value: string) => {
    ++inspectSerial.current; setPath(value); setInspect(null); setError('');
    if (!edited.current) setName(pathName(value));
  };
  const cancel = () => { request.current?.abort(); };
  const submit = async (onSuccess: (output: { output?: string; warn?: boolean }) => void) => {
    if (request.current) return;
    try {
      const body = submitBody(edit, { name, prefix, path, inspect, start, clone, choice, branch });
      if (!body) return;
      const controller = new AbortController(); request.current = controller; setBusy(true); setError('');
      const endpoint = { add: 'add', move: 'path', prefix: 'prefix', rename: 'rename', remove: 'remove' }[edit.kind];
      const run = api.post<{ output?: string; warn?: boolean }>('/project/' + endpoint, body, { signal: controller.signal })
        .then(result => { if (!controller.signal.aborted) onSuccess(result); });
      inflight.current = run.catch(() => {});
      await run;
    } catch (failure) {
      if (!request.current?.signal.aborted) setError(failure instanceof Error ? failure.message : String(failure));
    } finally { request.current = null; inflight.current = null; setBusy(false); }
  };
  return { name, changeName: (value: string) => { edited.current = true; setName(value); }, path, changePath,
    prefix, setPrefix, data: inspect?.path === path ? inspect.data : undefined, start, setStart, clone, setClone,
    choice, setChoice, branch, setBranch, error, busy, cancel, submit };
}
type Values = {
  name: string; prefix: string; path: string; inspect: { path: string; data: Inspect } | null;
  start: string; clone: string; choice: string; branch: string;
};
export function submitBody(edit: Edit, values: Values): object | null {
  const name = edit.project?.name;
  if (edit.kind === 'remove') return { name };
  if (edit.kind === 'prefix') return { name, prefix: values.prefix };
  if (edit.kind === 'rename') return { name, new_name: values.name.trim() };
  if (edit.kind === 'add' && values.inspect?.path !== values.path) return null;
  return pathBody(edit, values);
}
function pathBody(edit: Edit, values: Values) {
  const body: Record<string, unknown> = { path: values.path };
  if (edit.kind === 'move') body.name = edit.project?.name;
  else if (values.name.trim()) body.name = values.name.trim();
  if (values.start === 'clone' && canClone(values.inspect?.data)) {
    if (!values.clone.trim()) throw new Error(t('저장소 주소를 입력하세요.'));
    body.clone = values.clone.trim();
  } else if (edit.kind === 'add' && values.inspect) {
    const existing = existingRepo(values.inspect.data), fresh = existing && values.choice === '';
    body.branch = existing && !fresh ? values.choice : values.branch.trim();
    body.new_branch = fresh;
    if (!body.branch) throw new Error(t('브랜치 이름을 입력하세요.'));
  }
  return body;
}
