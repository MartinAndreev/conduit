import type { Meta, StoryObj } from '@storybook/react';
import { mockProjectMemory } from '@/shared/test/mock-data';
import { ProjectMemoryInspectorView } from './ProjectMemoryInspectorView';

const meta: Meta<typeof ProjectMemoryInspectorView> = {
  title: 'Features / Memory / ProjectMemoryInspectorView',
  component: ProjectMemoryInspectorView,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof ProjectMemoryInspectorView>;

export const Spec012Inspector: Story = {
  render: () => (
    <div className="h-[580px] border border-border rounded-lg overflow-hidden">
      <ProjectMemoryInspectorView
        projectId="proj_conduit"
        fallbackRecords={mockProjectMemory}
        fallbackProposals={[
          {
            record_id: 'rec_prop_1',
            version_id: 'ver_prop_1',
            content_hash: 'abcdef1234567890abcdef1234567890',
            version: 1,
            category: 'decision',
            status: 'proposed',
            trust: 'agent_claim',
            visibility: 'attempt',
            content: 'Use CodeMirror 6 showTooltip with StateField for cursor-anchored LSP signature help.',
            created_at: new Date().toISOString(),
            no_source: false,
            sources: [{ kind: 'file', path: 'internal/presentation/gui/frontend/src/features/editor/components/CodeMirrorEditor.tsx' }],
          },
          {
            record_id: 'rec_prop_2',
            version_id: 'ver_prop_2',
            content_hash: '1234567890abcdef1234567890abcdef',
            version: 1,
            category: 'gotcha',
            status: 'proposed',
            trust: 'agent_claim',
            visibility: 'attempt',
            content: 'macOS Wails WKWebView suppresses native HTML title attributes; use Radix Tooltip.',
            created_at: new Date().toISOString(),
            no_source: true,
          },
        ]}
        fallbackSuggestions={[
          {
            review_id: 'rev_aud_1',
            record_id: 'mem_legacy_1',
            version_id: 'ver_old_1',
            content_hash: '99887766554433221100',
            record_version: 2,
            category: 'convention',
            status: 'active',
            action: 'archive',
            reason: 'Superseded by the DDD feature-sliced frontend architecture.',
            reviewer: 'auditor',
            reviewed_at: new Date().toISOString(),
          },
        ]}
      />
    </div>
  ),
};
