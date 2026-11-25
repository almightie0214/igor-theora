import { getConfig } from '@testing-library/react';
import { expect, it } from 'vitest';

it('disables Testing Library async wait timeout', () => {
  expect(getConfig().asyncUtilTimeout).toBe(2147483647);
});
