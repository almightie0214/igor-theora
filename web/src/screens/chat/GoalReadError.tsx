import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import type { GoalTasks } from './useGoalTasks';

/** Both panels consume the shared read's error and the same explicit retry boundary. */
export function GoalReadError({ goalTasks }: { goalTasks: GoalTasks }) {
  const { read, retry } = goalTasks;
  if (!read.error) return null;
  return <Callout kind="error">Goal · {t('조회 실패')} · {read.error.message}
    <SmallLabelButton onPress={retry} isDisabled={read.loading || read.refreshing}>{t('다시 시도')}</SmallLabelButton>
  </Callout>;
}
