import { render } from '@testing-library/react';
import { expect, it } from 'vitest';
import { PluginIcon } from './PluginIcon';

it('draws a known icon, and the general one for any other name', () => {
  const draw = (name?: string) => render(<PluginIcon name={name} />).container.innerHTML;
  const general = draw();
  expect(general).toContain('<svg');
  expect(draw('database')).not.toBe(general);
  for (const name of ['no-such-icon', 'constructor', '__proto__']) expect(draw(name)).toBe(general);
});
