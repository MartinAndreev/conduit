import type { Meta, StoryObj } from '@storybook/react';
import { LanguageProblemNotice } from './LanguageProblemNotice';
import { MissingServerNotice } from './MissingServerNotice';

const meta: Meta = {
  title: 'Features / Editor / Notices',
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj;

export const MissingServer: Story = {
  render: () => (
    <div className="space-y-4">
      <MissingServerNotice
        locale="en"
        server={{ id: 'story-gopls', name: 'Go (gopls)', installHint: 'go install golang.org/x/tools/gopls@latest' }}
      />
      <MissingServerNotice locale="bg" server={{ id: 'story-zls', name: 'Zig (zls)', installHint: '' }} />
    </div>
  ),
};

export const LanguageProblems: Story = {
  render: () => (
    <div className="space-y-4">
      {(['too_large', 'invalid', 'too_slow', 'failed'] as const).map((problem) => (
        <LanguageProblemNotice key={problem} locale="en" languageName="Zig" problem={problem} onDismiss={() => {}} />
      ))}
      <LanguageProblemNotice locale="bg" languageName="Zig" problem="too_slow" onDismiss={() => {}} />
    </div>
  ),
};
