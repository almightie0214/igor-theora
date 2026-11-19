import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore, useApi } from '../../data';
import { Requests } from '../../data/test-helpers';
import { useOwnedDraft } from './useTaskDetail';
import type { TaskTarget } from './types';

const target: TaskTarget = { project: 'A', goal: 'g', id: 't' };
function Editor({ target }: { target: TaskTarget }) {
  const api = useApi();
  const draft = useOwnedDraft(JSON.stringify([target.project, target.goal, target.id]));
  function send() {
    const sent = draft.capture();
    void api.post('/task/tell', { task: `${target.goal}/${target.id}`, text: sent.value }, { project: target.project, form: true })
      .then(() => draft.commit(sent), () => {});
  }
  return <>
    <input aria-label="draft" value={draft.value} onChange={event => draft.setValue(event.target.value)} />
    <button onClick={send}>send</button>
  </>;
}
function fixture() {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const tree = (ref: TaskTarget) => <ConsoleDataProvider store={store}><Editor target={ref} /></ConsoleDataProvider>;
  const rendered = render(tree(target));
  const change = (ref: TaskTarget) => rendered.rerender(tree(ref));
  const reply = async (index = 0, status = 200) => {
    await act(async () => { requests.calls[index].reply(status === 200 ? {} : { error: 'refused' }, status); });
  };
  return { requests, store, change, reply, user: userEvent.setup() };
}
const field = () => screen.getByRole<HTMLInputElement>('textbox', { name: 'draft' });
const edit = (value: string) => fireEvent.change(field(), { target: { value } });
const send = () => screen.getByRole('button', { name: 'send' });

it.each(['unchanged', 'edited', 'same text again'] as const)('clears only the sent edit revision after delayed success: %s', async mode => {
  const { requests, reply, user } = fixture();
  await user.type(field(), 'original');
  await user.click(send());
  expect(requests.calls[0].path).toBe('/task/tell?project=A');
  expect(new URLSearchParams(String(requests.calls[0].init.body)).get('text')).toBe('original');
  expect(field().value).toBe('original');
  if (mode !== 'unchanged') edit('new text');
  if (mode === 'same text again') edit('original');
  await reply();
  expect(field().value).toBe(mode === 'unchanged' ? '' : mode === 'edited' ? 'new text' : 'original');
});

it.each([400, 409, 500])('retains both sent and later edited text on HTTP %s failure', async status => {
  const { reply, user } = fixture();
  edit('sent text'); await user.click(send()); await reply(0, status);
  expect(field().value).toBe('sent text');
  await user.click(send()); edit('keep later edit'); await reply(1, status);
  expect(field().value).toBe('keep later edit');
});

it.each([false, true])('keeps draft ownership across source and Task changes while send is pending; edit original=%s', async edited => {
  const { change, reply, user, requests } = fixture();
  edit('A text'); await user.click(send());
  change({ ...target, project: 'B' });
  expect(field().value).toBe(''); edit('B text');
  change({ ...target, id: 'other' }); expect(field().value).toBe(''); edit('other Task');
  change(target); expect(field().value).toBe('A text');
  if (edited) edit('new A text');
  change({ ...target, project: 'B' });
  await reply();
  expect(field().value).toBe('B text');
  change(target); expect(field().value).toBe(edited ? 'new A text' : '');
  change({ ...target, id: 'other' }); expect(field().value).toBe('other Task');
  expect(requests.calls).toHaveLength(1);
});

it('does not reset draft, focus or selection on context SSE and protects against reversed send completion', async () => {
  const { store, reply, user } = fixture();
  edit('first'); await user.click(send());
  edit('second'); await user.click(send());
  field().focus(); field().setSelectionRange(1, 4);
  act(() => store.base({ sources: [{ project: 'A', after: 1, snapshot: { tasks: [{ goal: 'g', id: 't', title: 'new row' }] } }] }));
  expect(document.activeElement).toBe(field());
  expect(field().selectionStart).toBe(1); expect(field().selectionEnd).toBe(4);
  expect(field().value).toBe('second');
  await reply(1); expect(field().value).toBe('');
  edit('third'); await reply(0); expect(field().value).toBe('third');
});
