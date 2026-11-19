import { useId, useRef, useState } from 'react';
import type { Ref } from 'react';
import { Autocomplete, Collection, Header, Input, ListBox, ListBoxItem, ListBoxSection, SearchField } from 'react-aria-components';
import { Check } from 'lucide-react';
import { t } from '../../app/language';
import type { modelOptions } from './model-calc';
import type { ModelChoice } from './types';
import '../../parts/controls/fields.css';
import './model-controls.css';

export type ModelListPanelProps = {
  // Pass the unfiltered result of modelOptions; selection flags remain the saved selection.
  groups: ReturnType<typeof modelOptions>;
  onSelect: (model: Pick<ModelChoice, 'provider' | 'model'>) => void;
  onEscape?: () => void;
  inputRef?: Ref<HTMLInputElement>;
  autoFocus?: boolean;
  pc?: boolean;
};

const matches = (label: string, query: string) => label.toLowerCase().includes(query.toLowerCase());

export function ModelListPanel({ groups, onSelect, onEscape, inputRef, autoFocus = false, pc = false }: ModelListPanelProps) {
  const [query, setQuery] = useState('');
  const composing = useRef(false);
  const countId = useId();
  const options = groups.flatMap(group => group.options);
  const count = options.filter(option => matches(option.label, query)).length;
  return <div className="chat-model-list-panel" data-pc={pc || undefined}
    onCompositionStart={() => { composing.current = true; }}
    onCompositionEnd={() => { composing.current = false; }}
    onKeyDownCapture={event => {
      const ime = composing.current || event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229;
      if ((event.key === 'Enter' || event.key === 'Escape') && ime) { event.stopPropagation(); return; }
      if (event.key === 'Escape' && !ime && onEscape) {
        event.preventDefault(); event.stopPropagation(); onEscape();
      }
    }}
    onKeyUpCapture={event => {
      if (event.key === 'Enter' && (composing.current || event.nativeEvent.isComposing)) event.stopPropagation();
    }}>
    <Autocomplete inputValue={query} onInputChange={setQuery} filter={matches}>
      <SearchField className="chat-model-search" aria-label={t('모델 검색')} aria-describedby={countId}>
        <Input className="control-input" placeholder={t('모델 검색')} ref={inputRef} autoFocus={autoFocus} />
      </SearchField>
      <span id={countId} className="chat-model-count" role="status">{t('{0}개', count)}</span>
      <ListBox className="chat-model-results" aria-label={t('모델')} items={groups} dependencies={[onSelect]}
        selectionMode="single" selectionBehavior="toggle"
        selectedKeys={options.filter(option => option.selected).map(option => option.value)}
        renderEmptyState={() => <p className="chat-model-empty">{t('일치하는 모델 없음')}</p>}>
        {group => <ListBoxSection id={group.provider} className="chat-model-section">
          <Header className="chat-model-provider">{group.name}</Header>
          <Collection items={group.options} dependencies={[onSelect]}>
            {option => <ListBoxItem id={option.value} textValue={option.label} aria-label={option.label}
              className="chat-model-option"
              onPress={() => onSelect({ provider: option.provider, model: option.model })}>
              <span className="chat-model-check" aria-hidden="true">{option.selected && <Check size={16} strokeWidth={2.25} />}</span>
              <span className="chat-model-name" title={option.label}>{option.model}</span>
            </ListBoxItem>}
          </Collection>
        </ListBoxSection>}
      </ListBox>
    </Autocomplete>
  </div>;
}
