import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { EditorTabBar } from './EditorTabBar';

const meta: Meta<typeof EditorTabBar> = {
  title: 'Features / Editor / EditorTabBar',
  component: EditorTabBar,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof EditorTabBar>;

export const MultiFileTabs: Story = {
  render: () => {
    const [tabs, setTabs] = useState([
      'cmd/conduit/main.go',
      'cmd/conduit-gui/main.go',
      'internal/app/approvals/service.go',
      'internal/lspinfra/client.go',
    ]);
    const [active, setActive] = useState('internal/app/approvals/service.go');

    return (
      <div className="max-w-2xl rounded-lg border border-border overflow-hidden bg-background">
        <EditorTabBar
          tabs={tabs}
          activePath={active}
          dirtyByPath={{ 'internal/lspinfra/client.go': true }}
          errorCountByPath={{ 'cmd/conduit/main.go': 2 }}
          onSelectTab={setActive}
          onCloseTab={(p) => {
            const idx = tabs.indexOf(p);
            const next = tabs.filter((t) => t !== p);
            setTabs(next);
            if (active === p) {
              setActive(next[Math.min(idx, next.length - 1)] ?? '');
            }
          }}
          onCloseOtherTabs={(keep) => {
            setTabs([keep]);
            setActive(keep);
          }}
        />
        <div className="p-4 font-mono text-xs text-muted-foreground">Active tab: {active || '(none)'}</div>
      </div>
    );
  },
};
