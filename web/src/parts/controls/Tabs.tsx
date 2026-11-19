import type { ReactNode } from 'react';
import { Tabs as AriaTabs, TabList, Tab, TabPanel, RadioGroup, Radio } from 'react-aria-components';
import type { TabsProps as AriaTabsProps, RadioGroupProps, Key } from 'react-aria-components';
import { Icon } from './Icon';
import type { IconName } from './Icon';

export type TabItem = { id: Key; label: string; content: ReactNode; isDisabled?: boolean };
export type TabsProps = Omit<AriaTabsProps, 'children' | 'className'> & {
  label: string; items: readonly TabItem[];
};
export function Tabs({ label, items, ...props }: TabsProps) {
  return <AriaTabs {...props} className="control-tabs">
    <TabList aria-label={label} className="control-tab-list">
      {items.map(item => <Tab key={item.id} id={item.id} isDisabled={item.isDisabled}
        className="control-tab">{item.label}</Tab>)}
    </TabList>
    {items.map(item => <TabPanel key={item.id} id={item.id} shouldForceMount
      className="control-tab-panel" render={(domProps, { isInert }) => <div {...domProps} hidden={isInert} />}>
      {item.content}</TabPanel>)}
  </AriaTabs>;
}

export type SegmentItem = { id: string; label: string; icon: IconName; isDisabled?: boolean };
export type SegmentsProps = Omit<RadioGroupProps, 'children' | 'className'> & {
  label: string; items: readonly SegmentItem[];
};
export function Segments({ label, items, ...props }: SegmentsProps) {
  return <RadioGroup orientation="horizontal" {...props} aria-label={label} className="control-segments">
    {items.map(item => <Radio key={item.id} value={item.id} isDisabled={item.isDisabled}
      className="control-segment"><Icon name={item.icon} />{item.label}</Radio>)}
  </RadioGroup>;
}
